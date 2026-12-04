package payment

import (
	"chat/affiliate"
	"chat/auth"
	"chat/globals"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

const (
	StatePending  = "pending"
	StatePaid     = "paid"
	StateRefunded = "refunded" // paid, then refunded by an admin
	// StateFailed: the provider refused to create the order (for example a
	// 虎皮椒 account in arrears); nothing could be paid. The reason is kept in
	// refund_note.
	StateFailed = "failed"

	orderLifetime = 15 * time.Minute
	timeLayout    = "2006-01-02 15:04:05"
	adminPageSize = 20
)

var ErrAmountMismatch = errors.New("paid amount does not match the order")

// Order is one top-up. Amount is in fen (0.01 yuan).
type Order struct {
	OrderID   string  `json:"order_id"`
	UserID    int64   `json:"user_id"`
	Username  string  `json:"username,omitempty"`
	Type      string  `json:"type"`
	Amount    int64   `json:"amount"`
	Quota     float64 `json:"quota"`
	State     string  `json:"state"`
	TradeNo   string  `json:"trade_no"`
	QRURL     string  `json:"-"`
	PayURL    string  `json:"-"` // mobile payment page (虎皮椒), not stored
	CreatedAt string  `json:"created_at"`
	ExpiredAt string  `json:"expired_at"`
	PaidAt    string  `json:"paid_at"`

	RefundedAt string `json:"refunded_at"`
	RefundNote string `json:"refund_note"`
	PlanID     string `json:"plan_id"` // set for a plan (monthly card) purchase
}

// Settled reports an order that was paid (and maybe refunded since); it
// must never be credited again.
func (o *Order) Settled() bool {
	return o.State == StatePaid || o.State == StateRefunded
}

// Expired reports whether an unpaid order is past its payment window.
func (o *Order) Expired(now time.Time) bool {
	if o.Settled() || o.State == StateFailed {
		return false
	}
	at, err := time.ParseInLocation(timeLayout, o.ExpiredAt, time.Local)
	return err == nil && !now.Before(at)
}

// lifetimeFor is how long an order can be paid.
func lifetimeFor(payType string) time.Duration {
	if isXunhuType(payType) {
		return xunhuOrderLifetime
	}
	return orderLifetime
}

// newOrderID returns a 24-character id accepted by both providers
// (letters and digits only).
func newOrderID(now time.Time) string {
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		n = big.NewInt(now.UnixNano() % 100000000)
	}
	return fmt.Sprintf("ZM%s%08d", now.Format("20060102150405"), n.Int64())
}

// createOrder stores a pending order. quota is the points it credits
// (amount / 100 x PointsPerYuan for a top-up, the plan's points for a plan).
func createOrder(db *sql.DB, userID int64, payType string, amount int64, quota float64, planID string, now time.Time) (*Order, error) {
	order := &Order{
		OrderID:   newOrderID(now),
		UserID:    userID,
		Type:      payType,
		Amount:    amount,
		Quota:     quota,
		State:     StatePending,
		CreatedAt: now.Format(timeLayout),
		ExpiredAt: now.Add(lifetimeFor(payType)).Format(timeLayout),
		PlanID:    planID,
	}
	_, err := globals.ExecDb(db, `
		INSERT INTO payment_order (order_id, user_id, type, amount, quota, state, created_at, expired_at, plan_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, order.OrderID, order.UserID, order.Type, order.Amount, order.Quota, order.State, order.CreatedAt, order.ExpiredAt, order.PlanID)
	if err != nil {
		return nil, err
	}
	return order, nil
}

// markOrderFailed records that the provider could not create the order.
func markOrderFailed(db *sql.DB, orderID, reason string) {
	if len([]rune(reason)) > 200 {
		reason = string([]rune(reason)[:200])
	}
	_, _ = globals.ExecDb(db, `UPDATE payment_order SET state = ?, refund_note = ? WHERE order_id = ? AND state = ?`,
		StateFailed, reason, orderID, StatePending)
}

// FailureSummary: orders the provider refused in the last day, for the
// admin warning ("支付通道下单失败").
type FailureSummary struct {
	Count  int    `json:"count"`
	LastAt string `json:"last_at"`
	Reason string `json:"reason"`
	PaidAt string `json:"paid_at"` // the last paid order, to see if it recovered
}

func recentFailures(db *sql.DB, now time.Time) FailureSummary {
	var s FailureSummary
	since := now.Add(-24 * time.Hour).Format(timeLayout)
	_ = globals.QueryRowDb(db, `SELECT COUNT(*) FROM payment_order WHERE state = ? AND created_at >= ?`, StateFailed, since).Scan(&s.Count)
	if s.Count > 0 {
		var at, reason sql.NullString
		_ = globals.QueryRowDb(db, `SELECT created_at, refund_note FROM payment_order WHERE state = ? ORDER BY created_at DESC LIMIT 1`, StateFailed).Scan(&at, &reason)
		s.LastAt, s.Reason = formatTime(at), reason.String
	}
	var paid sql.NullString
	_ = globals.QueryRowDb(db, `SELECT paid_at FROM payment_order WHERE state = ? ORDER BY paid_at DESC LIMIT 1`, StatePaid).Scan(&paid)
	s.PaidAt = formatTime(paid)
	return s
}

func setOrderQR(db *sql.DB, orderID, qr string) error {
	_, err := globals.ExecDb(db, `UPDATE payment_order SET qr_url = ? WHERE order_id = ?`, qr, orderID)
	return err
}

const orderColumns = `o.order_id, o.user_id, o.type, o.amount, o.quota, o.state, o.trade_no, o.qr_url,
	o.created_at, o.expired_at, o.paid_at, o.refunded_at, o.refund_note, o.plan_id`

func scanOrder(scanner interface{ Scan(...interface{}) error }, extra ...interface{}) (*Order, error) {
	var o Order
	var qr, created, expired, paid, refunded, note sql.NullString
	dest := append([]interface{}{&o.OrderID, &o.UserID, &o.Type, &o.Amount, &o.Quota, &o.State, &o.TradeNo,
		&qr, &created, &expired, &paid, &refunded, &note, &o.PlanID}, extra...)
	if err := scanner.Scan(dest...); err != nil {
		return nil, err
	}
	o.QRURL = qr.String
	o.CreatedAt = formatTime(created)
	o.ExpiredAt = formatTime(expired)
	o.PaidAt = formatTime(paid)
	o.RefundedAt = formatTime(refunded)
	o.RefundNote = note.String
	return &o, nil
}

// formatTime reads DATETIME values (MySQL without parseTime, or SQLite).
func formatTime(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	for _, layout := range []string{timeLayout, time.RFC3339, "2006-01-02T15:04:05Z07:00"} {
		if t, err := time.ParseInLocation(layout, value.String, time.Local); err == nil {
			return t.Format(timeLayout)
		}
	}
	return value.String
}

func getOrder(db *sql.DB, orderID string) (*Order, error) {
	return scanOrder(globals.QueryRowDb(db, `SELECT `+orderColumns+` FROM payment_order o WHERE o.order_id = ?`, orderID))
}

func execTx(tx *sql.Tx, query string, args ...interface{}) (sql.Result, error) {
	return tx.Exec(globals.PreflightSql(query), args...)
}

// markPaid records a confirmed payment and credits the points, in one
// transaction. It returns credited=true only for the call that changed the
// order to paid, so a repeated notification or query never credits twice.
// paidAmount (fen) must equal the order amount.
func markPaid(db *sql.DB, orderID, tradeNo string, paidAmount int64, now time.Time) (credited bool, err error) {
	order, err := getOrder(db, orderID)
	if err != nil {
		return false, err
	}
	if paidAmount != order.Amount {
		return false, ErrAmountMismatch
	}
	if order.Settled() {
		return false, nil
	}

	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := execTx(tx, `
		UPDATE payment_order SET state = ?, trade_no = ?, paid_at = ?
		WHERE order_id = ? AND state <> ? AND state <> ?
	`, StatePaid, tradeNo, now.Format(timeLayout), orderID, StatePaid, StateRefunded)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return false, err
	} else if n != 1 {
		return false, nil // another notification got here first
	}

	res, err = execTx(tx, `UPDATE quota SET quota = quota + ? WHERE user_id = ?`, order.Quota, order.UserID)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return false, err
	} else if n == 0 {
		if _, err := execTx(tx, `INSERT INTO quota (user_id, quota, used) VALUES (?, ?, 0)`, order.UserID, order.Quota); err != nil {
			return false, err
		}
	}

	// A plan order also opens (or extends) the monthly card period.
	if order.PlanID != "" {
		if err := grantPlanTx(tx, order.UserID, order.PlanID, order.Quota, now); err != nil {
			return false, err
		}
	}

	// The inviter's rebate is paid in the same transaction, so it happens
	// exactly when (and only when) this order is credited.
	// (monthly card orders use the card rebate rate)
	if err := affiliate.CreditCommissionTx(tx, order.UserID, orderID, order.Amount, order.PlanID != "", now); err != nil {
		return false, err
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	// a paying account may use API keys (new accounts cannot before)
	auth.UnlockAPI(db, order.UserID, "paid")
	globals.Info(fmt.Sprintf("[payment] order %s paid via %s (user: %d, amount: %.2f yuan, quota: %g, trade: %s)",
		orderID, order.Type, order.UserID, float64(order.Amount)/100, order.Quota, tradeNo))
	return true, nil
}

// listOrders returns one admin page of orders, newest first. search matches
// the order id, the provider trade number or the username.
func listOrders(db *sql.DB, page int, search string) ([]Order, int, error) {
	if page < 0 {
		page = 0
	}
	where := "1 = 1"
	var args []interface{}
	if search = strings.TrimSpace(search); search != "" {
		where = "(o.order_id = ? OR o.trade_no = ? OR a.username = ?)"
		args = append(args, search, search, search)
	}

	var total int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM payment_order o LEFT JOIN auth a ON a.id = o.user_id WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := globals.QueryDb(db, `
		SELECT `+orderColumns+`, a.username
		FROM payment_order o LEFT JOIN auth a ON a.id = o.user_id
		WHERE `+where+`
		ORDER BY o.id DESC LIMIT ? OFFSET ?
	`, append(args, adminPageSize, page*adminPageSize)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	orders := make([]Order, 0)
	for rows.Next() {
		var username sql.NullString
		o, err := scanOrder(rows, &username)
		if err != nil {
			return nil, 0, err
		}
		o.Username = username.String
		orders = append(orders, *o)
	}
	return orders, total, rows.Err()
}
