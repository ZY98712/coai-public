package payment

import (
	"chat/auth"
	"chat/channel"
	"chat/gift"
	"chat/globals"
	"chat/utils"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
)

// Plans (monthly cards). Buying a plan adds its points to the balance at
// once and opens a period of Days days; whatever of those points is still
// unused when the period ends is taken back. Plans give more points per
// yuan than a top-up (12 instead of 10 since version 19.18, when model
// prices went up 20%), and the admin page shows the gross margin of each
// plan when all its points are used, so it can be kept at 30% or more;
// points that expire unused only add to it.
//
// How much of a plan is used is read from the quota table's "used" column
// (it grows by every settled charge): used now minus used when the period
// began. The per-request billing code is not involved at all.
type Plan struct {
	ID          string  `json:"id" mapstructure:"id" yaml:"id"`
	Name        string  `json:"name" mapstructure:"name" yaml:"name"`
	Price       float64 `json:"price" mapstructure:"price" yaml:"price"`    // yuan
	Points      float64 `json:"points" mapstructure:"points" yaml:"points"` // added per purchase
	Days        int     `json:"days" mapstructure:"days" yaml:"days"`
	Description string  `json:"description" mapstructure:"description" yaml:"description"`
	Enabled     bool    `json:"enabled" mapstructure:"enabled" yaml:"enabled"`
	// Featured marks the plan the wallet page recommends (badge and
	// highlight); the admin orders the plans as they are shown.
	Featured bool `json:"featured" mapstructure:"featured" yaml:"featured"`
}

const (
	planConfigKey   = "plans"
	maxPlans        = 10
	defaultPlanDays = 30
	maxPlanDays     = 366
	maxPlanPrice    = 50000 // yuan
	maxPlanPoints   = 10000000
)

// Gross margin of a plan, checked on the admin page: one point costs
// costCNYPerUSD / UpstreamPointsPerUSD yuan upstream (the site charges
// UpstreamPointsPerUSD points per official dollar) and the payment platform
// keeps paymentFeeRate of the price.
const (
	costCNYPerUSD  = 7.0
	paymentFeeRate = 0.026
	targetMargin   = 0.30
)

// PlanCostPerPoint is the upstream cost of one point, in yuan.
func PlanCostPerPoint() float64 { return costCNYPerUSD / utils.UpstreamPointsPerUSD }

// PlanMargin is the gross margin of a plan whose points are all used.
func PlanMargin(price, points float64) float64 {
	if price <= 0 {
		return 0
	}
	return 1 - paymentFeeRate - points*PlanCostPerPoint()/price
}

var (
	ErrPlanNotFound = errors.New("这个套餐不存在或已下架（plan not found）")
	planIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

	planMu     sync.RWMutex
	planList   []Plan
	planLoaded bool
)

// GetPlans returns every configured plan, enabled or not.
func GetPlans() []Plan {
	planMu.Lock()
	defer planMu.Unlock()
	if !planLoaded {
		var list []Plan
		if err := viper.UnmarshalKey(planConfigKey, &list); err != nil {
			globals.Warn(fmt.Sprintf("[payment] cannot read plans: %s", err.Error()))
		}
		planList, planLoaded = normalizePlans(list), true
	}
	return append([]Plan(nil), planList...)
}

// EnabledPlans returns the plans users can buy.
func EnabledPlans() []Plan {
	out := []Plan{}
	for _, p := range GetPlans() {
		if p.Enabled {
			out = append(out, p)
		}
	}
	return out
}

func findPlan(id string) (Plan, bool) {
	for _, p := range GetPlans() {
		if p.ID == id {
			return p, true
		}
	}
	return Plan{}, false
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func randomPlanID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("plan-%x", b)
}

// normalizePlans trims and rounds the fields and fills in defaults.
func normalizePlans(list []Plan) []Plan {
	out := make([]Plan, 0, len(list))
	for _, p := range list {
		p.ID = strings.ToLower(strings.TrimSpace(p.ID))
		p.Name = strings.TrimSpace(p.Name)
		p.Description = strings.TrimSpace(p.Description)
		p.Price = round2(p.Price)
		p.Points = round2(p.Points)
		if p.Days == 0 {
			p.Days = defaultPlanDays
		}
		out = append(out, p)
	}
	return out
}

// validatePlans checks an admin's plan list; missing ids are generated.
func validatePlans(list []Plan) ([]Plan, error) {
	list = normalizePlans(list)
	if len(list) > maxPlans {
		return nil, fmt.Errorf("最多 %d 个套餐", maxPlans)
	}
	seen := map[string]bool{}
	for i := range list {
		p := &list[i]
		if p.ID == "" {
			p.ID = randomPlanID()
		}
		switch {
		case !planIDPattern.MatchString(p.ID):
			return nil, fmt.Errorf("套餐编号只能用小写字母、数字和 -（%s）", p.ID)
		case seen[p.ID]:
			return nil, fmt.Errorf("套餐编号重复：%s", p.ID)
		case p.Name == "" || len([]rune(p.Name)) > 20:
			return nil, errors.New("套餐名称要填 1～20 个字")
		case len([]rune(p.Description)) > 200:
			return nil, fmt.Errorf("「%s」的说明最多 200 个字", p.Name)
		case p.Price < 0.01 || p.Price > maxPlanPrice:
			return nil, fmt.Errorf("「%s」的价格要在 0.01～%d 元之间", p.Name, maxPlanPrice)
		case p.Points <= 0 || p.Points > maxPlanPoints:
			return nil, fmt.Errorf("「%s」的点数要大于 0", p.Name)
		case p.Days < 1 || p.Days > maxPlanDays:
			return nil, fmt.Errorf("「%s」的有效天数要在 1～%d 天之间", p.Name, maxPlanDays)
		}
		seen[p.ID] = true
	}
	return list, nil
}

// SavePlans validates, stores and applies a new plan list.
func SavePlans(list []Plan) ([]Plan, error) {
	list, err := validatePlans(list)
	if err != nil {
		return nil, err
	}
	planMu.Lock()
	defer planMu.Unlock()
	if err := utils.SaveConfig(planConfigKey, list); err != nil {
		return nil, err
	}
	planList, planLoaded = list, true
	return append([]Plan(nil), list...), nil
}

// setPlansForTest replaces the plan list without touching the config file.
func setPlansForTest(list []Plan) {
	planMu.Lock()
	defer planMu.Unlock()
	planList, planLoaded = normalizePlans(list), true
}

// forUpdate locks the selected rows on MySQL (SQLite has no FOR UPDATE; it
// serialises writers itself).
func forUpdate() string {
	if globals.SqliteEngine {
		return ""
	}
	return " FOR UPDATE"
}

func queryRowTx(tx *sql.Tx, query string, args ...interface{}) *sql.Row {
	return tx.QueryRow(globals.PreflightSql(query), args...)
}

func parseTime(value sql.NullString) (time.Time, bool) {
	text := formatTime(value)
	if text == "" {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(timeLayout, text, time.Local)
	return t, err == nil
}

type planRow struct {
	exists    bool
	points    float64
	usedStart float64
	startedAt time.Time
	expiresAt time.Time
	settled   bool
	takenBack float64
}

func readPlanTx(tx *sql.Tx, userID int64) (planRow, error) {
	var r planRow
	var started, expires sql.NullString
	err := queryRowTx(tx, `SELECT points, used_start, started_at, expires_at, settled, taken_back FROM user_plan WHERE user_id = ?`+forUpdate(), userID).
		Scan(&r.points, &r.usedStart, &started, &expires, &r.settled, &r.takenBack)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	r.exists = true
	r.startedAt, _ = parseTime(started)
	r.expiresAt, _ = parseTime(expires)
	return r, nil
}

// lockQuotaTx locks the user's quota row. Every path that changes both
// tables locks quota before user_plan (markPaid credits the quota first), so
// two of them on the same user cannot deadlock on MySQL.
func lockQuotaTx(tx *sql.Tx, userID int64) error {
	var q float64
	err := queryRowTx(tx, `SELECT quota FROM quota WHERE user_id = ?`+forUpdate(), userID).Scan(&q)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// running reports a period that has not ended yet.
func (r planRow) running(now time.Time) bool {
	return r.exists && !r.settled && r.expiresAt.After(now)
}

// planRefundQuota is how many points refunding a paid plan order takes
// back, read with the period already settled if it has ended. While the
// order's period runs it is all of them (like a top-up refund; the balance
// may go below zero if they were spent). Once the period has ended its
// unused points were taken back already, so only this order's share of the
// points that were used is taken; for an order from an earlier period
// (another one was bought since) nothing is taken, as the record of that
// period is gone. The note explains the number to the admin.
func planRefundQuota(r planRow, order *Order, now time.Time) (float64, string) {
	if !r.exists {
		return order.Quota, ""
	}
	paid, err := time.ParseInLocation(timeLayout, order.PaidAt, time.Local)
	if err == nil && paid.Before(r.startedAt) {
		return 0, "这笔点卡订单所在的周期已经结束（之后又开过新周期），不再收回点数"
	}
	if r.running(now) {
		return order.Quota, ""
	}
	share := 0.0
	if r.points > 0 {
		share = math.Min(1, r.takenBack/r.points)
	}
	quota := math.Floor(order.Quota*(1-share)*1e6) / 1e6
	return quota, fmt.Sprintf("这笔点卡订单的周期已经结束，到期时已收回未用完的 %g 点，这里只收回本单已用掉的部分", round2(order.Quota-quota))
}

// takeBackTx ends a period: the plan points not used since it began are
// taken back, but never more than the current balance (a request may hold
// part of it), so the balance does not go below zero because of this.
func takeBackTx(tx *sql.Tx, userID int64, r planRow, now time.Time) (float64, error) {
	var balance, used float64
	err := queryRowTx(tx, `SELECT quota, used FROM quota WHERE user_id = ?`+forUpdate(), userID).Scan(&balance, &used)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	// points held by running requests count as used (they are paid for
	// when the request ends), so they are not taken back and then billed
	// too (19.71: the period is settled on time even while requests run)
	unused := r.points - (used - r.usedStart) - heldPointsTx(tx, userID)
	taken := math.Max(0, math.Min(unused, balance))
	taken = math.Floor(taken*1e6) / 1e6
	if taken > 0 {
		if _, err := execTx(tx, `UPDATE quota SET quota = quota - ? WHERE user_id = ?`, taken, userID); err != nil {
			return 0, err
		}
		// paid for but not used: revenue with no cost (margin report, 19.71)
		if err := gift.ReturnTx(tx, userID, gift.PlanReturn, taken); err != nil {
			globals.Warn(fmt.Sprintf("[plan] cannot record the points taken back from user %d: %s", userID, err.Error()))
		}
	}
	if _, err := execTx(tx, `UPDATE user_plan SET settled = ?, taken_back = ?, updated_at = ? WHERE user_id = ?`,
		true, taken, now.Format(timeLayout), userID); err != nil {
		return 0, err
	}
	return taken, nil
}

// grantPlanTx records a paid plan order whose points were just added to the
// balance (same transaction). While a period runs, buying again adds the
// points and moves the end date back by the plan's days; otherwise a new
// period starts now (a period that ended but was not settled yet is
// settled first).
func grantPlanTx(tx *sql.Tx, userID int64, planID string, points float64, now time.Time) error {
	name, days := planID, defaultPlanDays
	if p, ok := findPlan(planID); ok {
		name, days = p.Name, p.Days
	}
	r, err := readPlanTx(tx, userID)
	if err != nil {
		return err
	}
	active := r.running(now)
	if r.exists && !r.settled && !active {
		if _, err := takeBackTx(tx, userID, r, now); err != nil {
			return err
		}
	}
	stamp := now.Format(timeLayout)
	if active {
		expires := r.expiresAt.AddDate(0, 0, days).Format(timeLayout)
		_, err = execTx(tx, `UPDATE user_plan SET plan_id = ?, plan_name = ?, points = points + ?, expires_at = ?, updated_at = ?
			WHERE user_id = ?`, planID, name, points, expires, stamp, userID)
		return err
	}

	var used float64
	if err := queryRowTx(tx, `SELECT used FROM quota WHERE user_id = ?`, userID).Scan(&used); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	expires := now.AddDate(0, 0, days).Format(timeLayout)
	if r.exists {
		_, err = execTx(tx, `UPDATE user_plan SET plan_id = ?, plan_name = ?, points = ?, used_start = ?, started_at = ?,
			expires_at = ?, settled = ?, taken_back = 0, updated_at = ? WHERE user_id = ?`,
			planID, name, points, used, stamp, expires, false, stamp, userID)
		return err
	}
	_, err = execTx(tx, `INSERT INTO user_plan (user_id, plan_id, plan_name, points, used_start, started_at, expires_at, settled, taken_back, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`, userID, planID, name, points, used, stamp, expires, false, stamp)
	return err
}

// reducePlanTx takes a refunded plan order's points out of the running
// period, so they are not taken back a second time when it ends.
// The days the order added come off the period too (buying a card again
// while one runs adds its days, so a refund takes them back); when that
// reaches today, the period ends now and the rest is settled as usual.
func reducePlanTx(tx *sql.Tx, userID int64, points float64, planID string, now time.Time) error {
	r, err := readPlanTx(tx, userID)
	if err != nil || !r.running(now) {
		return err
	}
	days := defaultPlanDays
	if p, ok := findPlan(planID); ok {
		days = p.Days
	}
	expires := r.expiresAt.AddDate(0, 0, -days)
	if expires.Before(now) {
		expires = now
	}
	left := math.Max(0, r.points-points)
	_, err = execTx(tx, `UPDATE user_plan SET points = ?, settled = ?, expires_at = ?, updated_at = ? WHERE user_id = ?`,
		left, left == 0, expires.Format(timeLayout), now.Format(timeLayout), userID)
	return err
}

// SettleExpiredPlans takes back the unused points of every period that has
// ended. It returns how many periods were settled.
func SettleExpiredPlans(db *sql.DB, now time.Time) (int, error) {
	rows, err := globals.QueryDb(db, `SELECT user_id FROM user_plan WHERE settled = ? AND expires_at <= ?`, false, now.Format(timeLayout))
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()

	settled := 0
	for _, id := range ids {
		// settled on time even while requests hold points (19.71, the
		// owner's choice: an idle voice call used to keep a card from ever
		// ending); takeBackTx leaves the held points alone
		taken, done, err := settleOne(db, id, now)
		if err != nil {
			globals.Warn(fmt.Sprintf("[plan] cannot settle the plan of user %d: %s", id, err.Error()))
			continue
		}
		if done {
			settled++
			globals.Info(fmt.Sprintf("[plan] plan period of user %d ended, %g unused points taken back", id, taken))
		}
	}
	return settled, nil
}

// heldPointsTx is what requests of the user hold right now: in this
// program, or recorded in quota_hold (left by an earlier run).
func heldPointsTx(tx *sql.Tx, userID int64) float64 {
	held := float64(auth.FrozenQuota(userID))
	var recorded sql.NullFloat64
	if err := queryRowTx(tx, `SELECT SUM(amount) FROM quota_hold WHERE user_id = ?`, userID).Scan(&recorded); err == nil && recorded.Float64 > held {
		held = recorded.Float64 // the larger of the two (the same holds are in both)
	}
	return held
}

func settleOne(db *sql.DB, userID int64, now time.Time) (float64, bool, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockQuotaTx(tx, userID); err != nil {
		return 0, false, err
	}
	r, err := readPlanTx(tx, userID)
	if err != nil {
		return 0, false, err
	}
	if !r.exists || r.settled || r.running(now) {
		return 0, false, nil // renewed or settled meanwhile
	}
	taken, err := takeBackTx(tx, userID, r, now)
	if err != nil {
		return 0, false, err
	}
	return taken, true, tx.Commit()
}

// RunPlanWorker settles ended periods every few minutes.
func RunPlanWorker(db *sql.DB) {
	if db == nil {
		return
	}
	time.Sleep(30 * time.Second)
	for {
		if _, err := SettleExpiredPlans(db, time.Now()); err != nil {
			globals.Warn(fmt.Sprintf("[plan] settle failed: %s", err.Error()))
		}
		time.Sleep(10 * time.Minute)
	}
}

// PlanStatus is a user's current monthly card, for the wallet page.
type PlanStatus struct {
	Active    bool    `json:"active"`
	PlanID    string  `json:"plan_id"`
	PlanName  string  `json:"plan_name"`
	Points    float64 `json:"points"`    // plan points in this period
	Remaining float64 `json:"remaining"` // not used yet; taken back at the end
	ExpiresAt string  `json:"expires_at"`
	DaysLeft  int     `json:"days_left"`
}

// GetPlanStatus reads the user's period; Active is false without one.
func GetPlanStatus(db *sql.DB, userID int64, now time.Time) PlanStatus {
	var s PlanStatus
	var usedStart, used float64
	var expires sql.NullString
	var settled bool
	err := globals.QueryRowDb(db, `SELECT p.plan_id, p.plan_name, p.points, p.used_start, p.expires_at, p.settled, COALESCE(q.used, 0)
		FROM user_plan p LEFT JOIN quota q ON q.user_id = p.user_id WHERE p.user_id = ?`, userID).
		Scan(&s.PlanID, &s.PlanName, &s.Points, &usedStart, &expires, &settled, &used)
	if err != nil {
		return PlanStatus{}
	}
	at, ok := parseTime(expires)
	if !ok || settled || !at.After(now) {
		return PlanStatus{PlanID: s.PlanID, PlanName: s.PlanName}
	}
	s.Active = true
	s.ExpiresAt = at.Format(timeLayout)
	s.Remaining = math.Max(0, round2(s.Points-(used-usedStart)))
	s.DaysLeft = int(math.Ceil(at.Sub(now).Hours() / 24))
	return s
}

// Usage examples for the wallet page ("about N chat turns or M images"),
// from the current prices so they follow any price change: a normal chat
// turn (2,000 input and 800 output tokens, as on the pricing page) with the
// main chat model, and one picture with the cheap image model. A model
// without a price is left out.
// Since 19.85 the cards also name Claude Sonnet (when it costs the same as
// the main model) and the dearest chat model, Claude Fable: a buyer who
// only uses Fable gets about a quarter of the turns.
const (
	exampleChatModel  = "gpt-6.2-sol"
	exampleAltModel   = "claude-sonnet-5-5"
	exampleTopModel   = "claude-fable-5-2"
	exampleImageModel = "grok-imagine-image"
	exampleTurnInput  = 2000
	exampleTurnOutput = 800
)

type UsageExamples struct {
	ChatModel   string  `json:"chat_model,omitempty"`
	ChatPoints  float64 `json:"chat_points,omitempty"` // points per normal turn
	AltModel    string  `json:"alt_model,omitempty"`   // a model that costs the same per turn (19.85)
	AltPoints   float64 `json:"alt_points,omitempty"`
	TopModel    string  `json:"top_model,omitempty"` // the dearest chat model (19.85)
	TopPoints   float64 `json:"top_points,omitempty"`
	ImageModel  string  `json:"image_model,omitempty"`
	ImagePoints float64 `json:"image_points,omitempty"` // points per picture
}

// turnPoints: what a normal chat turn costs with a model (0 when it is not
// priced per token).
func turnPoints(model string) float64 {
	ch := channel.ChargeInstance.GetCharge(model)
	if !ch.IsBillingType(globals.TokenBilling) {
		return 0
	}
	points := (float64(ch.GetInput())*exampleTurnInput + float64(ch.GetOutput())*exampleTurnOutput) / 1000
	return math.Round(points*1e6) / 1e6
}

func PlanUsageExamples() UsageExamples {
	var e UsageExamples
	if points := turnPoints(exampleChatModel); points > 0 {
		e.ChatModel, e.ChatPoints = exampleChatModel, points
	}
	if points := turnPoints(exampleAltModel); points > 0 {
		e.AltModel, e.AltPoints = exampleAltModel, points
	}
	if points := turnPoints(exampleTopModel); points > 0 && points > e.ChatPoints {
		e.TopModel, e.TopPoints = exampleTopModel, points
	}
	if ch := channel.ChargeInstance.GetCharge(exampleImageModel); ch.IsBillingType(globals.TimesBilling) && ch.GetOutput() > 0 {
		e.ImageModel, e.ImagePoints = exampleImageModel, math.Round(float64(ch.GetOutput())*1e6)/1e6
	}
	return e
}
