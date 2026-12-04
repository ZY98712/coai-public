package payment

import (
	"chat/auth"
	"chat/connection"
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
)

var testPlans = []Plan{
	{ID: "month", Name: "月卡", Price: 30, Points: 300, Days: 30, Enabled: true},
	{ID: "old", Name: "旧套餐", Price: 10, Points: 100, Days: 30, Enabled: false},
}

func newPlanEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	connection.CreateUserPlanTable(e.db)
	setPlansForTest(testPlans)
	t.Cleanup(func() { setPlansForTest(nil) })
	return e
}

// buyPlan places a plan order for the user and marks it paid at the given time.
func buyPlan(t *testing.T, e *env, userID int64, planID string, at time.Time) *Order {
	t.Helper()
	order, err := CreatePlanOrder(context.Background(), e.db, userID, TypeWechat, planID, "")
	if err != nil {
		t.Fatal(err)
	}
	if credited, err := markPaid(e.db, order.OrderID, "T"+order.OrderID, order.Amount, at); err != nil || !credited {
		t.Fatalf("mark paid: %v %v", credited, err)
	}
	return order
}

// spend simulates settled charges: the balance goes down and "used" goes up.
func spend(t *testing.T, db *sql.DB, userID int64, points float64) {
	t.Helper()
	if _, err := db.Exec(`UPDATE quota SET quota = quota - ?, used = used + ? WHERE user_id = ?`, points, points, userID); err != nil {
		t.Fatal(err)
	}
}

func setBalance(t *testing.T, db *sql.DB, userID int64, points float64) {
	t.Helper()
	if _, err := db.Exec(`UPDATE quota SET quota = ? WHERE user_id = ?`, points, userID); err != nil {
		t.Fatal(err)
	}
}

func TestPlanValidation(t *testing.T) {
	list, err := validatePlans([]Plan{{Name: " 月卡 ", Price: 29.999, Points: 300}})
	if err != nil {
		t.Fatal(err)
	}
	if p := list[0]; !strings.HasPrefix(p.ID, "plan-") || p.Name != "月卡" || p.Price != 30 || p.Days != defaultPlanDays {
		t.Fatalf("normalized: %+v", p)
	}
	for name, bad := range map[string][]Plan{
		"bad id":       {{ID: "Month Card", Name: "a", Price: 1, Points: 10}},
		"duplicate id": {{ID: "a", Name: "a", Price: 1, Points: 10}, {ID: "a", Name: "b", Price: 1, Points: 10}},
		"no name":      {{ID: "a", Price: 1, Points: 10}},
		"long name":    {{ID: "a", Name: strings.Repeat("长", 21), Price: 1, Points: 10}},
		"no price":     {{ID: "a", Name: "a", Points: 10}},
		"no points":    {{ID: "a", Name: "a", Price: 1}},
		"too long":     {{ID: "a", Name: "a", Price: 1, Points: 10, Days: 400}},
		"negative day": {{ID: "a", Name: "a", Price: 1, Points: 10, Days: -1}},
	} {
		if _, err := validatePlans(bad); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	many := make([]Plan, maxPlans+1)
	for i := range many {
		many[i] = Plan{Name: "a", Price: 1, Points: 10}
	}
	if _, err := validatePlans(many); err == nil {
		t.Error("too many plans must be refused")
	}
}

func TestCreatePlanOrderRules(t *testing.T) {
	e := newPlanEnv(t)
	if _, err := CreatePlanOrder(context.Background(), e.db, 1, TypeWechat, "old", ""); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("disabled plan: %v", err)
	}
	if _, err := CreatePlanOrder(context.Background(), e.db, 1, TypeWechat, "nope", ""); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("unknown plan: %v", err)
	}
	if _, err := CreatePlanOrder(context.Background(), e.db, 1, "paypal", "month", ""); err != ErrMethodDisabled {
		t.Fatalf("unknown method: %v", err)
	}
	order, err := CreatePlanOrder(context.Background(), e.db, 1, TypeWechat, "month", "")
	if err != nil {
		t.Fatal(err)
	}
	if order.Amount != 3000 || order.Quota != 300 || order.PlanID != "month" {
		t.Fatalf("order: %+v", order)
	}
	stored, err := getOrder(e.db, order.OrderID)
	if err != nil || stored.PlanID != "month" || stored.Quota != 300 {
		t.Fatalf("stored: %+v %v", stored, err)
	}
	if got := EnabledPlans(); len(got) != 1 || got[0].ID != "month" {
		t.Fatalf("enabled plans: %+v", got)
	}
}

func TestPlanPeriodTakesBackUnusedPoints(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().Truncate(time.Second)
	buyPlan(t, e, 1, "month", start)
	if b := balance(t, e.db, 1); !near(b, testUserQuota+300) {
		t.Fatalf("balance after purchase: %v", b)
	}
	s := GetPlanStatus(e.db, 1, start)
	if !s.Active || s.PlanName != "月卡" || s.Remaining != 300 || s.DaysLeft != 30 {
		t.Fatalf("status: %+v", s)
	}

	spend(t, e.db, 1, 100)
	if s := GetPlanStatus(e.db, 1, start.Add(time.Hour)); s.Remaining != 200 {
		t.Fatalf("remaining after spending: %+v", s)
	}
	if n, err := SettleExpiredPlans(e.db, start.AddDate(0, 0, 29)); err != nil || n != 0 {
		t.Fatalf("settled too early: %d %v", n, err)
	}
	end := start.AddDate(0, 0, 30)
	if n, err := SettleExpiredPlans(e.db, end); err != nil || n != 1 {
		t.Fatalf("settle: %d %v", n, err)
	}
	if b := balance(t, e.db, 1); !near(b, testUserQuota) {
		t.Fatalf("balance after expiry: %v (the 200 unused plan points must be taken back)", b)
	}
	if s := GetPlanStatus(e.db, 1, end); s.Active {
		t.Fatalf("still active: %+v", s)
	}
	if n, _ := SettleExpiredPlans(e.db, end.Add(time.Hour)); n != 0 {
		t.Fatal("a period must be settled only once")
	}
}

func TestPlanTakeBackNeverGoesBelowZero(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().Truncate(time.Second)
	buyPlan(t, e, 1, "month", start)
	spend(t, e.db, 1, 100)
	setBalance(t, e.db, 1, 50) // e.g. a running request holds the rest
	if _, err := SettleExpiredPlans(e.db, start.AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, e.db, 1); !near(b, 0) {
		t.Fatalf("balance: %v, want 0", b)
	}

	// Spending more than the plan gave takes nothing back.
	buyPlan(t, e, 2, "month", start)
	spend(t, e.db, 2, 302)
	if _, err := SettleExpiredPlans(e.db, start.AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, e.db, 2); !near(b, testUserQuota-2) {
		t.Fatalf("balance: %v", b)
	}
}

func TestPlanRenewal(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().Truncate(time.Second)
	buyPlan(t, e, 1, "month", start)
	buyPlan(t, e, 1, "month", start.AddDate(0, 0, 10))
	s := GetPlanStatus(e.db, 1, start.AddDate(0, 0, 10))
	if s.Points != 600 || s.ExpiresAt != start.AddDate(0, 0, 60).Format(timeLayout) {
		t.Fatalf("renewal must add points and 30 days: %+v", s)
	}
	spend(t, e.db, 1, 250)
	if n, _ := SettleExpiredPlans(e.db, start.AddDate(0, 0, 45)); n != 0 {
		t.Fatal("renewed period ended early")
	}

	// Buying after the end (before the worker ran) settles the old period
	// first: 350 unused points go, then a new period of 300 starts.
	later := start.AddDate(0, 0, 61)
	buyPlan(t, e, 1, "month", later)
	if b := balance(t, e.db, 1); !near(b, testUserQuota+600-250-350+300) {
		t.Fatalf("balance: %v", b)
	}
	s = GetPlanStatus(e.db, 1, later)
	if !s.Active || s.Points != 300 || s.Remaining != 300 {
		t.Fatalf("new period: %+v", s)
	}
}

func TestPlanRefundWhilePeriodRuns(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	order := buyPlan(t, e, 1, "month", start)
	spend(t, e.db, 1, 100)
	preview, _, err := previewRefund(e.db, order.OrderID, time.Now())
	if err != nil || preview.Quota != 300 || preview.PlanNote != "" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	if _, err := refundOrder(e.db, order.OrderID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, e.db, 1); !near(b, testUserQuota-100) {
		t.Fatalf("balance after refund: %v", b)
	}
	if s := GetPlanStatus(e.db, 1, time.Now()); s.Active {
		t.Fatalf("refunding the only order must end the period: %+v", s)
	}
	if _, err := SettleExpiredPlans(e.db, start.AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, e.db, 1); !near(b, testUserQuota-100) {
		t.Fatalf("refunded points taken back twice: %v", b)
	}
}

func TestPlanRefundAfterPeriodEnded(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().AddDate(0, 0, -40).Truncate(time.Second)
	order := buyPlan(t, e, 1, "month", start)
	spend(t, e.db, 1, 100)
	// The worker has not run yet: the preview settles the period (200 back)
	// and only the 100 used points of this order are left to take.
	preview, _, err := previewRefund(e.db, order.OrderID, time.Now())
	if err != nil || !near(preview.Quota, 100) || preview.PlanNote == "" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	if b := balance(t, e.db, 1); !near(b, testUserQuota) {
		t.Fatalf("balance after settling: %v", b)
	}
	result, err := refundOrder(e.db, order.OrderID, "", time.Now())
	if err != nil || !near(result.Quota, 100) {
		t.Fatalf("refund: %+v %v", result, err)
	}
	if b := balance(t, e.db, 1); !near(b, testUserQuota-100) {
		t.Fatalf("balance after refund: %v", b)
	}

	// An order from an earlier period (another plan was bought since) takes
	// nothing: that period's record is gone.
	old := buyPlan(t, e, 2, "month", start)
	buyPlan(t, e, 2, "month", start.AddDate(0, 0, 35))
	before := balance(t, e.db, 2)
	result, err = refundOrder(e.db, old.OrderID, "", time.Now())
	if err != nil || result.Quota != 0 || result.PlanNote == "" {
		t.Fatalf("old refund: %+v %v", result, err)
	}
	if b := balance(t, e.db, 2); !near(b, before) {
		t.Fatalf("balance changed: %v -> %v", before, b)
	}
}

func TestPlanMarginAtTwelvePointsPerYuan(t *testing.T) {
	// Cards give 12 points per yuan: even with every point used the margin
	// stays at 30% or more, the same as top-ups had before prices went up.
	if m := PlanMargin(30, 360); m < targetMargin || m > 0.32 {
		t.Fatalf("margin of 360 points for 30 yuan: %.4f", m)
	}
	if m := PlanMargin(1, PointsPerYuan); m < 0.42 || m > 0.43 {
		t.Fatalf("top-up margin: %.4f", m)
	}
	if m := PlanMargin(30, 400); m >= targetMargin {
		t.Fatalf("400 points for 30 yuan must be below the target: %.4f", m)
	}
}

// A monthly card order pays the card rebate rate (none unless the admin
// sets one); a top-up pays the normal rate.
func TestPlanOrdersAndRebates(t *testing.T) {
	e := newPlanEnv(t)
	for _, stmt := range []string{
		`INSERT INTO affiliate_user (user_id, invite_code, inviter_id, created_at) VALUES (1, 'alicecod', 0, '2026-11-17 00:00:00')`,
		`INSERT INTO affiliate_user (user_id, invite_code, inviter_id, created_at) VALUES (2, 'bobcode1', 1, '2026-11-17 00:00:00')`,
	} {
		if _, err := e.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	rebate := func() int64 {
		var total int64
		if err := e.db.QueryRow(`SELECT total FROM affiliate_user WHERE user_id = 1`).Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	now := time.Now().Truncate(time.Second)

	viper.Set("affiliate", map[string]interface{}{"enabled": true, "commissionrate": 0.1})
	t.Cleanup(func() { viper.Set("affiliate", nil) })
	buyPlan(t, e, 2, "month", now) // ¥30 card
	if got := rebate(); got != 0 {
		t.Fatalf("card order paid a rebate by default: %d fen", got)
	}

	viper.Set("affiliate", map[string]interface{}{"enabled": true, "commissionrate": 0.1, "plancommissionrate": 0.05})
	buyPlan(t, e, 2, "month", now.Add(time.Minute))
	if got := rebate(); got != 150 {
		t.Fatalf("card rebate 5%% of ¥30: %d fen", got)
	}

	// a top-up pays a rebate either way
	viper.Set("affiliate", map[string]interface{}{"enabled": true, "commissionrate": 0.1})
	order, err := CreateOrder(context.Background(), e.db, 2, TypeWechat, testOrderFen, "")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := markPaid(e.db, order.OrderID, "T1", order.Amount, now); err != nil || !ok {
		t.Fatal(err)
	}
	if got := rebate(); got != 150+testOrderFen/10 {
		t.Fatalf("top-up rebate: %d fen", got)
	}
}

func TestRefundingARenewalTakesItsDaysBack(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	buyPlan(t, e, 1, "month", start)
	second := buyPlan(t, e, 1, "month", start.Add(time.Minute))
	if s := GetPlanStatus(e.db, 1, time.Now()); s.ExpiresAt != start.AddDate(0, 0, 60).Format(timeLayout) {
		t.Fatalf("two cards: %+v", s)
	}
	if _, err := refundOrder(e.db, second.OrderID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	s := GetPlanStatus(e.db, 1, time.Now())
	if !s.Active || s.Points != 300 || s.ExpiresAt != start.AddDate(0, 0, 30).Format(timeLayout) {
		t.Fatalf("after refunding the second card: %+v", s)
	}
}

// 19.71 (the owner's choice): a period is settled on time even while an
// answer holds points (an idle voice call used to keep a card from ever
// ending). The held points count as used: they are not taken back.
func TestPlanIsSettledOnTimeWhileAnAnswerHoldsPoints(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().Truncate(time.Second)
	buyPlan(t, e, 1, "month", start)
	// an answer running: 20 points held from the balance
	hold, err := (&auth.User{ID: 1}).ReserveQuota(e.db, 20)
	if err != nil {
		t.Fatal(err)
	}
	before := balance(t, e.db, 1)
	if n, _ := SettleExpiredPlans(e.db, start.AddDate(0, 0, 31)); n != 1 {
		t.Fatal("not settled while points are held")
	}
	// 300 card points, 20 held: 280 taken back, the hold is left alone
	if got := before - balance(t, e.db, 1); got < 279.99 || got > 280.01 {
		t.Fatalf("taken back %v, want 280", got)
	}
	hold.Settle(e.db, 12) // the answer ends: 12 paid out of the hold
	if n, _ := SettleExpiredPlans(e.db, start.AddDate(0, 0, 31)); n != 0 {
		t.Fatal("settled twice")
	}
}

// 19.71: refunding a card order of an earlier period takes back nothing and
// must not end the card running now (it used to move its end date to now,
// and the worker then took back all the unused points of the new card).
func TestOldPeriodRefundKeepsCurrentCard(t *testing.T) {
	e := newPlanEnv(t)
	start := time.Now().AddDate(0, 0, -40).Truncate(time.Second)
	old := buyPlan(t, e, 2, "month", start)            // period 1, long over
	buyPlan(t, e, 2, "month", start.AddDate(0, 0, 35)) // period 2: 25 days left
	before := balance(t, e.db, 2)

	res, err := refundOrder(e.db, old.OrderID, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res.Quota != 0 {
		t.Fatalf("an old period's order takes back %v", res.Quota)
	}
	after := GetPlanStatus(e.db, 2, time.Now().Add(time.Second))
	SettleExpiredPlans(e.db, time.Now().Add(2*time.Second))
	if !after.Active || after.DaysLeft < 24 || balance(t, e.db, 2) < before-1e-6 {
		t.Fatalf("the current card was cut short: %+v, balance %v -> %v", after, before, balance(t, e.db, 2))
	}
}
