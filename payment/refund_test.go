package payment

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/spf13/viper"
)

// paidOrderWithInviter: bob (user 2), invited by alice (user 1), pays one
// order through WeChat Pay; alice gets a 10% rebate.
func paidOrderWithInviter(t *testing.T) (*env, string) {
	t.Helper()
	e := newEnv(t)
	viper.Set("affiliate", map[string]interface{}{"enabled": true, "commissionrate": 0.1})
	t.Cleanup(func() { viper.Set("affiliate", nil) })
	for _, stmt := range []string{
		`INSERT INTO affiliate_user (user_id, invite_code, inviter_id, created_at) VALUES (1, 'alicecod', 0, '2026-11-17 00:00:00')`,
		`INSERT INTO affiliate_user (user_id, invite_code, inviter_id, created_at) VALUES (2, 'bobcode1', 1, '2026-11-17 00:00:00')`,
	} {
		if _, err := e.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	order, err := CreateOrder(context.Background(), e.db, 2, TypeWechat, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	h, body := wechatNotification(t, order.OrderID, testOrderFen, time.Now())
	if err := HandleWechatNotify(e.db, h, body); err != nil {
		t.Fatal(err)
	}
	return e, order.OrderID
}

func rebateOf(t *testing.T, e *env, user int) (int64, int64) {
	t.Helper()
	var balance, total int64
	if err := e.db.QueryRow(`SELECT balance, total FROM affiliate_user WHERE user_id = ?`, user).Scan(&balance, &total); err != nil {
		t.Fatal(err)
	}
	return balance, total
}

func TestRefundTakesBackPointsAndRebate(t *testing.T) {
	e, orderID := paidOrderWithInviter(t)

	preview, _, err := previewRefund(e.db, orderID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !near(preview.Quota, testOrderQuota) || !near(preview.Balance, testUserQuota+testOrderQuota) ||
		!near(preview.After, testUserQuota) || preview.Commission != testOrderFen/10 {
		t.Fatalf("preview: %+v", preview)
	}

	if _, err := refundOrder(e.db, orderID, "用户申请退款", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, e.db, 2); !near(got, testUserQuota) {
		t.Fatalf("points not taken back: %v", got)
	}
	if b, total := rebateOf(t, e, 1); b != 0 || total != 0 {
		t.Fatalf("rebate not reversed: balance %d total %d", b, total)
	}
	var paid, commission int64
	if err := e.db.QueryRow(`SELECT paid, commission FROM affiliate_commission WHERE order_id = ?`, orderID+":refund").Scan(&paid, &commission); err != nil {
		t.Fatal(err)
	}
	if paid != -testOrderFen || commission != -testOrderFen/10 {
		t.Fatalf("reversal record: %d %d", paid, commission)
	}
	order, _ := getOrder(e.db, orderID)
	if order.State != StateRefunded || order.RefundedAt == "" || order.RefundNote != "用户申请退款" {
		t.Fatalf("order: %+v", order)
	}

	// Refunding again, or a late paid notification, changes nothing.
	if _, err := refundOrder(e.db, orderID, "", time.Now()); !errors.Is(err, ErrNotRefundable) {
		t.Fatalf("second refund: %v", err)
	}
	h, body := wechatNotification(t, orderID, testOrderFen, time.Now())
	if err := HandleWechatNotify(e.db, h, body); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, e.db, 2); !near(got, testUserQuota) {
		t.Fatalf("a refunded order was credited again: %v", got)
	}
	if paid, _, err := Recheck(context.Background(), e.db, orderID); err != nil || paid {
		t.Fatalf("recheck of a refunded order: %v %v", paid, err)
	}
	if order, _ := getOrder(e.db, orderID); order.State != StateRefunded || order.Expired(time.Now().Add(time.Hour)) {
		t.Fatalf("refunded order state: %+v", order)
	}
}

func TestRefundMayTakeTheBalanceBelowZero(t *testing.T) {
	e, orderID := paidOrderWithInviter(t)
	if _, err := e.db.Exec(`UPDATE quota SET quota = 1 WHERE user_id = 2`); err != nil { // points spent
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE affiliate_user SET balance = 0 WHERE user_id = 1`); err != nil { // rebate converted
		t.Fatal(err)
	}
	_, _ = e.db.Exec(`UPDATE quota SET quota = 100 WHERE user_id = 1`)
	inviterPoints := balance(t, e.db, 1)
	if _, err := refundOrder(e.db, orderID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, e.db, 2); !near(got, 1-testOrderQuota) {
		t.Fatalf("balance: %v", got)
	}
	// the rebate was already converted: the inviter's points pay it back
	if b, _ := rebateOf(t, e, 1); b != 0 {
		t.Fatalf("inviter balance: %d", b)
	}
	if got := balance(t, e.db, 1); !near(got, inviterPoints-float64(testOrderFen/10)/100*10) {
		t.Fatalf("inviter points: %v", got)
	}

	// points that cannot cover it: what is missing stays as a negative
	// rebate balance
	e2, order2 := paidOrderWithInviter(t)
	_, _ = e2.db.Exec(`UPDATE affiliate_user SET balance = 0 WHERE user_id = 1`)
	_, _ = e2.db.Exec(`UPDATE quota SET quota = 2 WHERE user_id = 1`) // 2 points = 20 fen
	if _, err := refundOrder(e2.db, order2, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if b, _ := rebateOf(t, e2, 1); b != -testOrderFen/10+20 {
		t.Fatalf("inviter balance: %d", b)
	}
	if got := balance(t, e2.db, 1); !near(got, 0) {
		t.Fatalf("inviter points: %v", got)
	}
}

func TestOnlyPaidOrdersCanBeRefunded(t *testing.T) {
	e := newEnv(t)
	order, err := CreateOrder(context.Background(), e.db, 2, TypeWechat, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := refundOrder(e.db, order.OrderID, "", time.Now()); !errors.Is(err, ErrNotRefundable) {
		t.Fatalf("pending order: %v", err)
	}
	if _, err := refundOrder(e.db, "ZM-missing", "", time.Now()); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("unknown order: %v", err)
	}
}

func TestConcurrentRefundsTakeBackOnce(t *testing.T) {
	e, orderID := paidOrderWithInviter(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := refundOrder(e.db, orderID, "", time.Now()); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("%d refunds succeeded", ok)
	}
	if got := balance(t, e.db, 2); !near(got, testUserQuota) {
		t.Fatalf("points taken back more than once: %v", got)
	}
	if b, _ := rebateOf(t, e, 1); b != 0 {
		t.Fatalf("rebate reversed more than once: %d", b)
	}
}
