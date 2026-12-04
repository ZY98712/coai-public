// Package affiliate implements the referral program and agents.
//
// Referral: every user has an invite code. Someone who registers through an
// invite link is bound to the inviter (package auth), and each online
// top-up they pay earns the inviter a rebate (commission_rate of the amount
// paid). Rebates collect in a balance the inviter can convert to points or
// ask to withdraw as cash; withdrawals are paid by an admin by hand and then
// marked done. Redeem codes do not earn rebates.
//
// Agents: accounts an admin marks as agents can spend their points to
// generate redeem codes at a discount and sell them on.
//
// Money is kept in fen (0.01 yuan) as integers.
package affiliate

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

const (
	PointsPerYuan = 10
	timeLayout    = "2006-01-02 15:04:05"
	pageSize      = 20

	defaultMinWithdraw = 10.0 // yuan
	maxCommissionRate  = 0.5

	StatePending  = "pending"
	StatePaid     = "paid"
	StateRejected = "rejected"
)

var (
	ErrDisabled        = errors.New("the referral program is not enabled")
	ErrWithdrawOff     = errors.New("cash withdrawals are not enabled")
	ErrBalance         = errors.New("not enough rebate balance")
	ErrMaturing        = errors.New("返利在充值 7 天后才能转点数或提现（这期间对方还可能退款），请稍后再试（rebates can be used 7 days after the top-up）")
	ErrNotFound        = errors.New("not found")
	ErrAlreadyHandled  = errors.New("this withdrawal has already been processed")
	ErrInvalidAmount   = errors.New("invalid amount")
	ErrAccountRequired = errors.New("please enter the account to receive the money")
)

// Config is stored under the "affiliate" key of config.yaml.
type Config struct {
	Enabled           bool    `json:"enabled" mapstructure:"enabled" yaml:"enabled"`
	CommissionRate    float64 `json:"commission_rate" mapstructure:"commissionrate" yaml:"commissionrate"`
	WithdrawEnabled   bool    `json:"withdraw_enabled" mapstructure:"withdrawenabled" yaml:"withdrawenabled"`
	MinWithdraw       float64 `json:"min_withdraw" mapstructure:"minwithdraw" yaml:"minwithdraw"` // yuan
	AllowExistingBind bool    `json:"allow_existing_bind" mapstructure:"allowexistingbind" yaml:"allowexistingbind"`
	// PlanCommissionRate is the rebate on monthly card orders, kept apart
	// from CommissionRate (top-ups): card points already cost less, so the
	// same rebate would take a card sale well below the 30% margin. 0 (the
	// default) pays none.
	PlanCommissionRate float64 `json:"plan_commission_rate" mapstructure:"plancommissionrate" yaml:"plancommissionrate"`
}

// GetConfig reads the current configuration.
func GetConfig() Config {
	var conf Config
	_ = viper.UnmarshalKey("affiliate", &conf)
	return conf
}

func (c Config) minWithdrawFen() int64 {
	if c.MinWithdraw > 0 {
		return int64(math.Round(c.MinWithdraw * 100))
	}
	return int64(defaultMinWithdraw * 100)
}

func (c Config) validate() error {
	if c.CommissionRate < 0 || c.CommissionRate > maxCommissionRate {
		return fmt.Errorf("the rebate rate must be between 0 and %g", maxCommissionRate)
	}
	if c.PlanCommissionRate < 0 || c.PlanCommissionRate > maxCommissionRate {
		return fmt.Errorf("the monthly card rebate rate must be between 0 and %g", maxCommissionRate)
	}
	if c.MinWithdraw < 0 {
		return errors.New("invalid minimum withdrawal")
	}
	return nil
}

// SaveConfig validates and stores the configuration.
func SaveConfig(conf Config) error {
	if err := conf.validate(); err != nil {
		return err
	}
	return utils.SaveConfig("affiliate", conf)
}

func pre(query string) string { return globals.PreflightSql(query) }

func now() string { return time.Now().Format(timeLayout) }

// parseYuan reads a decimal yuan amount ("10", "10.5", "10.50") into fen.
func parseYuan(text string) (int64, error) {
	text = strings.TrimSpace(text)
	whole, frac, _ := strings.Cut(text, ".")
	if whole == "" || len(frac) > 2 || strings.HasPrefix(whole, "-") {
		return 0, ErrInvalidAmount
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, ErrInvalidAmount
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, ErrInvalidAmount
	}
	if w > 1_000_000_000 {
		return 0, ErrInvalidAmount
	}
	return w*100 + f, nil
}

// addQuotaTx adds points to a user's balance inside a transaction.
func addQuotaTx(tx *sql.Tx, userID int64, points float64) error {
	res, err := tx.Exec(pre(`UPDATE quota SET quota = quota + ? WHERE user_id = ?`), points, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		if _, err := tx.Exec(pre(`INSERT INTO quota (user_id, quota, used) VALUES (?, ?, 0)`), userID, points); err != nil {
			return err
		}
	}
	return nil
}

// CreditCommissionTx pays the inviter's rebate for a top-up that was just
// confirmed. It runs inside the payment's crediting transaction, which runs
// once per order; order_id is also unique in affiliate_commission.
func CreditCommissionTx(tx *sql.Tx, inviteeID int64, orderID string, paidFen int64, plan bool, at time.Time) error {
	conf := GetConfig()
	rate := conf.CommissionRate
	if plan { // a monthly card order has its own rate
		rate = conf.PlanCommissionRate
	}
	if !conf.Enabled || rate <= 0 || paidFen <= 0 {
		return nil
	}
	var inviterID int64
	err := tx.QueryRow(pre(`SELECT inviter_id FROM affiliate_user WHERE user_id = ?`), inviteeID).Scan(&inviterID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && inviterID == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	var exists int
	if err := tx.QueryRow(pre(`SELECT COUNT(*) FROM affiliate_commission WHERE order_id = ?`), orderID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	commission := int64(math.Floor(float64(paidFen) * rate))
	if commission <= 0 {
		return nil
	}

	res, err := tx.Exec(pre(`UPDATE affiliate_user SET balance = balance + ?, total = total + ? WHERE user_id = ?`),
		commission, commission, inviterID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return err // inviter record missing: no rebate
	}
	_, err = tx.Exec(pre(`
		INSERT INTO affiliate_commission (inviter_id, invitee_id, order_id, paid, commission, rate, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`), inviterID, inviteeID, orderID, paidFen, commission, rate, at.Format(timeLayout))
	if err == nil {
		globals.Info(fmt.Sprintf("[affiliate] order %s: rebate %.2f yuan to user %d (invitee %d)",
			orderID, float64(commission)/100, inviterID, inviteeID))
	}
	return err
}

// refundSuffix marks the row that reverses an order's rebate; order_id is
// unique, so a rebate can be reversed only once.
const refundSuffix = ":refund"

// CommissionForOrder returns the rebate (fen) paid for an order and the
// inviter it went to; 0, 0 when the order paid no rebate.
func CommissionForOrder(db *sql.DB, orderID string) (int64, int64, error) {
	var commission, inviterID int64
	err := globals.QueryRowDb(db, `SELECT commission, inviter_id FROM affiliate_commission WHERE order_id = ?`, orderID).
		Scan(&commission, &inviterID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return commission, inviterID, err
}

// ReverseCommissionTx takes back the rebate paid for a refunded order inside
// the refund transaction: the inviter's balance and lifetime total go down
// by the rebate (the balance may go below zero if it was already converted
// or withdrawn, which blocks further conversions and withdrawals until new
// rebates cover it), and a negative record shows the reversal in their
// rebate list. It returns the amount reversed (0 if the order paid none).
func ReverseCommissionTx(tx *sql.Tx, orderID string, at time.Time) (int64, int64, error) {
	var inviterID, inviteeID, paid, commission int64
	var rate float64
	err := tx.QueryRow(pre(`SELECT inviter_id, invitee_id, paid, commission, rate FROM affiliate_commission WHERE order_id = ?`), orderID).
		Scan(&inviterID, &inviteeID, &paid, &commission, &rate)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	if commission <= 0 {
		return 0, 0, nil
	}

	if _, err := tx.Exec(pre(`
		INSERT INTO affiliate_commission (inviter_id, invitee_id, order_id, paid, commission, rate, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`), inviterID, inviteeID, orderID+refundSuffix, -paid, -commission, rate, at.Format(timeLayout)); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(pre(`UPDATE affiliate_user SET balance = balance - ?, total = total - ? WHERE user_id = ?`),
		commission, commission, inviterID); err != nil {
		return 0, 0, err
	}
	globals.Info(fmt.Sprintf("[affiliate] order %s refunded: rebate %.2f yuan taken back from user %d",
		orderID, float64(commission)/100, inviterID))
	if err := coverShortfallTx(tx, inviterID, commission, orderID); err != nil {
		return 0, 0, err
	}
	return commission, inviterID, nil
}

// coverShortfallTx: when the rebate taken back was already converted into
// points or withdrawn (the rebate balance went below zero), the missing
// part (at most this rebate) is taken from the inviter's points, as far as
// they go; what the points cannot cover stays as a negative rebate balance,
// paid off by later rebates.
func coverShortfallTx(tx *sql.Tx, inviterID, commission int64, orderID string) error {
	var balance int64
	if err := tx.QueryRow(pre(`SELECT balance FROM affiliate_user WHERE user_id = ?`), inviterID).Scan(&balance); err != nil {
		return err
	}
	if balance >= 0 {
		return nil
	}
	shortfall := -balance
	if shortfall > commission {
		shortfall = commission
	}
	var points float64
	if err := tx.QueryRow(pre(`SELECT quota FROM quota WHERE user_id = ?`), inviterID).Scan(&points); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	// only points bought with money cover it, not monthly-card points that
	// expire anyway (19.71, the owner's choice: the debt must be paid in cash)
	if locked, err := lockedPlanPoints(tx, inviterID); err == nil {
		points -= locked
	} // no monthly-card table: no card points

	if points <= 0 {
		return nil
	}
	fen := shortfall
	if need := float64(fen) / 100 * PointsPerYuan; need > points {
		fen = int64(math.Floor(points / PointsPerYuan * 100))
	}
	if fen <= 0 {
		return nil
	}
	take := float64(fen) / 100 * PointsPerYuan
	if _, err := tx.Exec(pre(`UPDATE quota SET quota = quota - ? WHERE user_id = ?`), take, inviterID); err != nil {
		return err
	}
	if _, err := tx.Exec(pre(`UPDATE affiliate_user SET balance = balance + ? WHERE user_id = ?`), fen, inviterID); err != nil {
		return err
	}
	globals.Info(fmt.Sprintf("[affiliate] order %s: the rebate was already used; %g points taken from user %d to cover %.2f yuan",
		orderID, take, inviterID, float64(fen)/100))
	return nil
}
