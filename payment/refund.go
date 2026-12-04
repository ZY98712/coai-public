package payment

import (
	"chat/affiliate"
	"chat/globals"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrNotRefundable = errors.New("only paid orders can be refunded")

// RefundPreview is what refunding an order would undo, shown to the admin
// before confirming.
type RefundPreview struct {
	OrderID    string  `json:"order_id"`
	Username   string  `json:"username"`
	Amount     int64   `json:"amount"`     // fen
	Quota      float64 `json:"quota"`      // points taken back
	Balance    float64 `json:"balance"`    // user's points now
	After      float64 `json:"after"`      // user's points after the refund
	Commission int64   `json:"commission"` // inviter rebate taken back, fen
	Inviter    string  `json:"inviter"`    // inviter username, if any
	PlanNote   string  `json:"plan_note"`  // why a plan order takes back fewer points
}

func previewRefund(db *sql.DB, orderID string, now time.Time) (*RefundPreview, *Order, error) {
	order, err := getOrder(db, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrOrderNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if order.State != StatePaid {
		return nil, nil, ErrNotRefundable
	}

	p := &RefundPreview{OrderID: order.OrderID, Amount: order.Amount, Quota: order.Quota}
	if order.PlanID != "" {
		// Settle the period first if it has ended, so the number shown is
		// the one refundOrder will use.
		if _, _, err := settleOne(db, order.UserID, now); err != nil {
			return nil, nil, err
		}
		tx, err := db.Begin()
		if err != nil {
			return nil, nil, err
		}
		r, err := readPlanTx(tx, order.UserID)
		_ = tx.Rollback()
		if err != nil {
			return nil, nil, err
		}
		p.Quota, p.PlanNote = planRefundQuota(r, order, now)
	}
	var name sql.NullString
	_ = globals.QueryRowDb(db, `SELECT username FROM auth WHERE id = ?`, order.UserID).Scan(&name)
	p.Username = name.String
	_ = globals.QueryRowDb(db, `SELECT quota FROM quota WHERE user_id = ?`, order.UserID).Scan(&p.Balance)
	p.After = p.Balance - p.Quota

	commission, inviterID, err := affiliate.CommissionForOrder(db, orderID)
	if err != nil {
		return nil, nil, err
	}
	if commission > 0 {
		p.Commission = commission
		var inviter sql.NullString
		_ = globals.QueryRowDb(db, `SELECT username FROM auth WHERE id = ?`, inviterID).Scan(&inviter)
		p.Inviter = inviter.String
	}
	return p, order, nil
}

// refundOrder records a refund the admin made on the payment platform: in
// one transaction the order becomes refunded, its points are taken back from
// the user (the balance may go below zero if they were already spent), and
// the inviter's rebate for the order is reversed. Each order can be refunded
// once, and a refunded order is never credited again.
func refundOrder(db *sql.DB, orderID, note string, now time.Time) (*RefundPreview, error) {
	preview, order, err := previewRefund(db, orderID, now)
	if err != nil {
		return nil, err
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		note = string([]rune(note)[:200])
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := execTx(tx, `
		UPDATE payment_order SET state = ?, refunded_at = ?, refund_note = ?
		WHERE order_id = ? AND state = ?
	`, StateRefunded, now.Format(timeLayout), note, orderID, StatePaid)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, ErrNotRefundable // refunded by another request just now
	}

	// A plan order takes back what planRefundQuota says (read again inside
	// the transaction); the points leave the running period too.
	quota := order.Quota
	if order.PlanID != "" {
		if err := lockQuotaTx(tx, order.UserID); err != nil {
			return nil, err
		}
		r, err := readPlanTx(tx, order.UserID)
		if err != nil {
			return nil, err
		}
		if r.exists && !r.settled && !r.running(now) {
			if _, err := takeBackTx(tx, order.UserID, r, now); err != nil {
				return nil, err
			}
			if r, err = readPlanTx(tx, order.UserID); err != nil {
				return nil, err
			}
		}
		quota, preview.PlanNote = planRefundQuota(r, order, now)
		preview.Quota, preview.After = quota, preview.Balance-quota
		// only an order of the running period takes its points and days
		// out of it (19.71: refunding an older card order, which takes back
		// nothing, used to end the card running now)
		if r.running(now) && quota > 0 {
			if err := reducePlanTx(tx, order.UserID, quota, order.PlanID, now); err != nil {
				return nil, err
			}
		}
	}

	if quota != 0 { // nothing to take back: no write (19.71)
		res, err = execTx(tx, `UPDATE quota SET quota = quota - ? WHERE user_id = ?`, quota, order.UserID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := execTx(tx, `INSERT INTO quota (user_id, quota, used) VALUES (?, ?, 0)`, order.UserID, -quota); err != nil {
				return nil, err
			}
		}
	}

	if _, _, err := affiliate.ReverseCommissionTx(tx, orderID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	globals.Info(fmt.Sprintf("[payment] order %s refunded (user: %d, amount: %.2f yuan, points taken back: %g, rebate reversed: %.2f yuan, note: %s)",
		orderID, order.UserID, float64(order.Amount)/100, quota, float64(preview.Commission)/100, note))
	return preview, nil
}
