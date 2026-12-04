package auth

import (
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-redis/redis/v8"
)

const (
	ErrNotAuthenticated = "请先登录再使用该模型（not authenticated error, model: %s）"
	ErrNotSetPrice      = "该模型暂未设置价格，暂时不能使用，请联系管理员（the price of the model is not set, model: %s）"
	ErrNotEnoughQuota   = "user quota is not enough error (model: %s, minimum quota: %0.2f, your quota: %0.2f)"
	// Shown to users (Chinese first; the English part keeps the old wording
	// for API clients). Use estimatedCostError / tokenQuotaError.
	ErrEstimatedCost = "余额不足：本次请求预计需要 %0.2f 点，当前余额 %0.2f 点，请充值后再试（estimated cost exceeds user quota, model: %s）"
	ErrTokenQuota    = "这把 API Key 的剩余额度不足：本次请求预计需要 %0.2f 点，请在“我的令牌”里调高额度（estimated cost exceeds the remaining quota of this api key, model: %s）"
)

// QuotaError means the balance, or the remaining quota of the API key,
// cannot cover the hold for a request. API handlers report it as a billing
// problem (402 on the Messages API) rather than as a refused credential.
type QuotaError struct{ msg string }

func (e *QuotaError) Error() string { return e.msg }

// IsQuotaError reports whether err is (or wraps) a QuotaError.
func IsQuotaError(err error) bool {
	var quota *QuotaError
	return errors.As(err, &quota)
}

func estimatedCostError(model string, cost, quota float32) error {
	return &QuotaError{fmt.Sprintf(ErrEstimatedCost, cost, quota, model)}
}

func tokenQuotaError(model string, cost float32) error {
	return &QuotaError{fmt.Sprintf(ErrTokenQuota, cost, model)}
}

// checkModelAccess runs the price and login checks shared by CanEnableModel
// and ReserveModelQuota. billing is false when no quota needs to be held.
func checkModelAccess(
	db *sql.DB,
	user *User,
	model string,
	messages []globals.Message,
) (charge *channel.Charge, inputTokens int, billing bool, err error) {
	isAuth := user != nil

	charge = channel.ChargeInstance.GetCharge(model)
	if err := globals.CheckRetiredModel(model); err != nil {
		return charge, 0, false, err
	}
	isAdmin := isAuth && user.IsAdmin(db)

	if charge.IsUnsetType() && !isAdmin {
		return charge, 0, false, fmt.Errorf(ErrNotSetPrice, model)
	}

	if !charge.IsBilling() {
		// Return when the user is authenticated
		// or anonymous access is allowed for this model.
		if charge.SupportAnonymous() || isAuth {
			return charge, 0, false, nil
		}

		return charge, 0, false, fmt.Errorf(ErrNotAuthenticated, model)
	}

	if !isAuth {
		return charge, 0, false, fmt.Errorf(ErrNotAuthenticated, model)
	}

	inputTokens = utils.NumTokensFromMessages(
		messages,
		model,
		false,
	)

	return charge, inputTokens, true, nil
}

// ReserveModelQuota checks access like CanEnableModel and then atomically
// holds the estimated cost (input estimate plus an output allowance) from the
// user's balance. The caller must Settle or Release the reservation; a nil
// reservation means nothing was held (free model, unset price for admins).
func ReserveModelQuota(
	db *sql.DB,
	user *User,
	tokenID int64,
	model string,
	messages []globals.Message,
	maxTokens *int,
) (*QuotaReservation, error) {
	charge, inputTokens, billing, err := checkModelAccess(db, user, model, messages)
	if err != nil || !billing {
		return nil, err
	}

	amount := utils.EstimateReserveQuota(model, charge, inputTokens, maxTokens)
	reservation, err := user.ReserveQuotaWithToken(db, amount, tokenID)
	if err == errInsufficientTokenQuota {
		return nil, tokenQuotaError(model, amount)
	}
	if err != nil {
		return nil, reserveError(model, amount, user.GetQuota(db), err)
	}

	return reservation, nil
}

// ReserveVideoQuota checks access like ReserveModelQuota and holds the
// estimated cost of a video: seconds x the per-second price at the chosen
// resolution. record writes the hold to quota_hold, so it is refunded after
// a restart: true for videos made in a chat (19.67); the /v1/videos job
// keeps the hold in its own table (and resumes after a restart) instead.
func ReserveVideoQuota(db *sql.DB, user *User, tokenID int64, model string, seconds int, resolution string, record bool) (*QuotaReservation, error) {
	charge, _, billing, err := checkModelAccess(db, user, model, nil)
	if err != nil {
		return nil, err
	}
	// a video is always paid for (19.71, the owner's choice): without a
	// per-second price it used to run with no hold and no balance check
	if !billing || charge == nil || !charge.IsBillingType(globals.TimesBilling) || charge.GetOutput() <= 0 {
		return nil, fmt.Errorf("视频模型 %s 还没有设置按秒计费的价格，暂时不能生成，请联系站长（no per-second price is set for the video model %s）", model, model)
	}

	amount := utils.EstimateVideoQuota(model, charge, seconds, resolution)
	reservation, err := user.reserve(db, amount, tokenID, record)
	if err == errInsufficientTokenQuota {
		return nil, tokenQuotaError(model, amount)
	}
	if err != nil {
		return nil, reserveError(model, amount, user.GetQuota(db), err)
	}
	return reservation, nil
}

// ReserveModelQuotaWithSubscription uses the subscription first; otherwise
// it reserves quota like ReserveModelQuota.
func ReserveModelQuotaWithSubscription(
	db *sql.DB,
	cache *redis.Client,
	user *User,
	tokenID int64,
	model string,
	messages []globals.Message,
	maxTokens *int,
) (reservation *QuotaReservation, usePlan bool, err error) {
	// a sub-key with a spending cap pays from the balance so the cap counts
	// (19.101: a subscription use reserved nothing, so the key's used points
	// never grew and its cap was never reached)
	if _, capped := tokenQuotaLeft(db, user, tokenID); user != nil && !capped &&
		HandleSubscriptionUsage(db, cache, user, model) {
		return nil, true, nil
	}

	reservation, err = ReserveModelQuota(db, user, tokenID, model, messages, maxTokens)
	return reservation, false, err
}

// reserveError: "balance too low" only when it is; a database error (a lock
// timeout...) was also reported as a low balance, and not logged.
func reserveError(model string, amount, quota float32, err error) error {
	if errors.Is(err, errInsufficientQuota) {
		return estimatedCostError(model, amount, quota)
	}
	globals.Warn(fmt.Sprintf("[quota] could not hold %.4f points for %s: %s", amount, model, err.Error()))
	return fmt.Errorf("暂时无法扣点（服务器繁忙），本次没有扣点，请稍后再试")
}

// BalanceCapTokens: with no reply length limit, one long answer could cost
// far more than the hold and push the balance below zero. A reply is
// limited to what the balance can pay for once that falls below this many
// tokens (a well-funded account is not limited; every model takes it).
const BalanceCapTokens = 64000

// AffordableOutputTokens is how many output tokens the user's balance (plus
// what this request already holds) can pay for after the request's input,
// for a token-billed model; 0 when no limit is needed (another billing, a
// free model, or a balance that covers BalanceCapTokens). A sub-key with a
// quota limits it the same way (19.71: one long answer used to run far
// past the key's limit). There is no floor any more: the balance pays for
// what the reply may cost and never goes below 0 (19.71).
func AffordableOutputTokens(db *sql.DB, user *User, model string, messages []globals.Message, held float32, tokenID int64) int {
	charge, inputTokens, billing, err := checkModelAccess(db, user, model, messages)
	if err != nil || !billing || charge == nil || !charge.IsBillingType(globals.TokenBilling) || charge.GetOutput() <= 0 {
		return 0
	}
	available := user.GetQuota(db) + held
	if left, limited := tokenQuotaLeft(db, user, tokenID); limited && left+held < available {
		available = left + held
	}
	input := utils.CountInputQuotaForModel(model, charge, inputTokens)
	_, outputMultiplier := utils.GetTokenBillingMultipliers(model, inputTokens)
	perThousand := charge.GetOutput() * outputMultiplier
	tokens := int((available - input) / perThousand * 1000)
	if tokens >= BalanceCapTokens {
		return 0
	}
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}

// tokenQuotaLeft is what a sub-key with a quota limit has left (its hold
// already counted as used); limited is false for no key or an unlimited one.
func tokenQuotaLeft(db *sql.DB, user *User, tokenID int64) (left float32, limited bool) {
	if tokenID <= 0 || user == nil {
		return 0, false
	}
	var quota, used float64
	var infinite bool
	if err := globals.QueryRowDb(db, `SELECT quota, used_quota, infinite_quota FROM api_token WHERE id = ? AND user_id = ?`,
		tokenID, user.GetID(db)).Scan(&quota, &used, &infinite); err != nil || infinite {
		return 0, false
	}
	return float32(quota - used), true
}
