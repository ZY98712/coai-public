package affiliate

import (
	"chat/auth"
	"chat/gift"
	"chat/globals"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Info is a user's referral overview. Amounts are in fen.
type Info struct {
	Enabled    bool   `json:"enabled"`
	InviteCode string `json:"invite_code"`
	Bound      bool   `json:"bound"`
	Referrals  int    `json:"referrals"`
	Balance    int64  `json:"balance"`
	Total      int64  `json:"total"`
	Converted  int64  `json:"converted"`
	Withdrawn  int64  `json:"withdrawn"`
	Pending    int64  `json:"pending"`
	// Maturing: rebates of the last 7 days, part of the balance but not yet
	// usable (a top-up can still be refunded in that time)
	Maturing           int64   `json:"maturing"`
	CommissionRate     float64 `json:"commission_rate"`
	WithdrawEnabled    bool    `json:"withdraw_enabled"`
	MinWithdraw        int64   `json:"min_withdraw"`
	AllowExistingBind  bool    `json:"allow_existing_bind"`
	PlanCommissionRate float64 `json:"plan_commission_rate"` // rebate on monthly card orders
}

func GetInfo(db *sql.DB, userID int64) (*Info, error) {
	conf := GetConfig()
	info := &Info{
		Enabled: conf.Enabled, CommissionRate: conf.CommissionRate, WithdrawEnabled: conf.WithdrawEnabled,
		MinWithdraw: conf.minWithdrawFen(), AllowExistingBind: conf.AllowExistingBind,
		PlanCommissionRate: conf.PlanCommissionRate,
	}
	if !conf.Enabled {
		return info, nil
	}
	code, err := auth.EnsureAffiliateUser(db, userID)
	if err != nil {
		return nil, err
	}
	info.InviteCode = code

	var inviter int64
	if err := globals.QueryRowDb(db, `
		SELECT inviter_id, balance, total, converted, withdrawn FROM affiliate_user WHERE user_id = ?
	`, userID).Scan(&inviter, &info.Balance, &info.Total, &info.Converted, &info.Withdrawn); err != nil {
		return nil, err
	}
	info.Bound = inviter > 0
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM affiliate_user WHERE inviter_id = ?`, userID).Scan(&info.Referrals); err != nil {
		return nil, err
	}
	if err := globals.QueryRowDb(db, `
		SELECT COALESCE(SUM(amount), 0) FROM affiliate_withdrawal WHERE user_id = ? AND state = ?
	`, userID, StatePending).Scan(&info.Pending); err != nil {
		return nil, err
	}
	if info.Maturing, err = maturing(db, userID); err != nil {
		return nil, err
	}
	return info, nil
}

// MaturingDays: a rebate can be converted or withdrawn this many days after
// the top-up it came from (refunds within that time take it back before it
// is spent).
const MaturingDays = 7

type queryer interface {
	Query(query string, args ...interface{}) (*sql.Rows, error)
}

// maturing is the part of the rebate balance from the last MaturingDays
// days (rebates of orders refunded since are not counted).
func maturing(q queryer, userID int64) (int64, error) {
	cutoff := time.Now().AddDate(0, 0, -MaturingDays).Format(timeLayout)
	rows, err := q.Query(pre(`SELECT order_id, commission FROM affiliate_commission WHERE inviter_id = ? AND created_at > ?`), userID, cutoff)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	recent := map[string]int64{}
	reversed := map[string]bool{}
	for rows.Next() {
		var order string
		var commission int64
		if err := rows.Scan(&order, &commission); err != nil {
			return 0, err
		}
		if strings.HasSuffix(order, refundSuffix) {
			reversed[strings.TrimSuffix(order, refundSuffix)] = true
		} else if commission > 0 {
			recent[order] = commission
		}
	}
	var total int64
	for order, commission := range recent {
		if !reversed[order] {
			total += commission
		}
	}
	return total, rows.Err()
}

// spendable checks, inside the transaction, that amount (fen) is covered by
// the balance without the rebates still maturing.
func spendable(tx *sql.Tx, userID, amount int64) error {
	// the row is locked first (MySQL), so requests made at the same moment
	// wait for each other instead of all passing this check before any of
	// them took the money (19.71: the 7-day wait could be skipped that way)
	lock := " FOR UPDATE"
	if globals.SqliteEngine {
		lock = ""
	}
	var balance int64
	if err := tx.QueryRow(pre(`SELECT balance FROM affiliate_user WHERE user_id = ?`+lock), userID).Scan(&balance); err != nil {
		return err
	}
	held, err := maturing(tx, userID)
	if err != nil {
		return err
	}
	if balance-held < amount {
		if balance >= amount {
			return ErrMaturing
		}
		return ErrBalance
	}
	return nil
}

// Commission is one rebate, shown to the inviter.
type Commission struct {
	Invitee    string `json:"invitee"`
	Paid       int64  `json:"paid"`
	Commission int64  `json:"commission"`
	CreatedAt  string `json:"created_at"`
}

// Withdrawal is a cash withdrawal request.
type Withdrawal struct {
	Id          int64  `json:"id"`
	UserID      int64  `json:"user_id,omitempty"`
	Username    string `json:"username,omitempty"`
	Amount      int64  `json:"amount"`
	Account     string `json:"account"`
	State       string `json:"state"`
	Note        string `json:"note"`
	CreatedAt   string `json:"created_at"`
	ProcessedAt string `json:"processed_at"`
}

// maskName hides most of a username: "alice" -> "a***e".
func maskName(name string) string {
	r := []rune(name)
	switch {
	case len(r) == 0:
		return ""
	case len(r) <= 2:
		return string(r[:1]) + "*"
	default:
		return string(r[:1]) + "***" + string(r[len(r)-1:])
	}
}

func formatTime(v sql.NullString) string {
	if !v.Valid {
		return ""
	}
	s := strings.Replace(v.String, "T", " ", 1)
	if len(s) > 19 {
		s = s[:19]
	}
	return s
}

func ListCommissions(db *sql.DB, userID int64, page int) ([]Commission, int, error) {
	if page < 0 {
		page = 0
	}
	var total int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM affiliate_commission WHERE inviter_id = ?`, userID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := globals.QueryDb(db, `
		SELECT a.username, c.paid, c.commission, c.created_at
		FROM affiliate_commission c LEFT JOIN auth a ON a.id = c.invitee_id
		WHERE c.inviter_id = ? ORDER BY c.id DESC LIMIT ? OFFSET ?
	`, userID, pageSize, page*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := make([]Commission, 0)
	for rows.Next() {
		var c Commission
		var name, created sql.NullString
		if err := rows.Scan(&name, &c.Paid, &c.Commission, &created); err != nil {
			return nil, 0, err
		}
		c.Invitee, c.CreatedAt = maskName(name.String), formatTime(created)
		list = append(list, c)
	}
	return list, total, rows.Err()
}

func scanWithdrawals(rows *sql.Rows, withUser bool) ([]Withdrawal, error) {
	defer rows.Close()
	list := make([]Withdrawal, 0)
	for rows.Next() {
		var w Withdrawal
		var created, processed, name sql.NullString
		dest := []interface{}{&w.Id, &w.UserID, &w.Amount, &w.Account, &w.State, &w.Note, &created, &processed}
		if withUser {
			dest = append(dest, &name)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		w.CreatedAt, w.ProcessedAt, w.Username = formatTime(created), formatTime(processed), name.String
		list = append(list, w)
	}
	return list, rows.Err()
}

const withdrawalColumns = `w.id, w.user_id, w.amount, w.account, w.state, w.note, w.created_at, w.processed_at`

func ListUserWithdrawals(db *sql.DB, userID int64, page int) ([]Withdrawal, int, error) {
	if page < 0 {
		page = 0
	}
	var total int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM affiliate_withdrawal WHERE user_id = ?`, userID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := globals.QueryDb(db, `SELECT `+withdrawalColumns+` FROM affiliate_withdrawal w
		WHERE w.user_id = ? ORDER BY w.id DESC LIMIT ? OFFSET ?`, userID, pageSize, page*pageSize)
	if err != nil {
		return nil, 0, err
	}
	list, err := scanWithdrawals(rows, false)
	for i := range list {
		list[i].UserID = 0
	}
	return list, total, err
}

// Convert moves amount (fen) from the rebate balance into points.
func Convert(db *sql.DB, userID int64, amount int64) (float64, error) {
	if !GetConfig().Enabled {
		return 0, ErrDisabled
	}
	if amount <= 0 {
		return 0, ErrInvalidAmount
	}
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := spendable(tx, userID, amount); err != nil {
		return 0, err
	}
	res, err := tx.Exec(pre(`
		UPDATE affiliate_user SET balance = balance - ?, converted = converted + ? WHERE user_id = ? AND balance >= ?
	`), amount, amount, userID, amount)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n != 1 {
		return 0, ErrBalance
	}
	points := float64(amount) / 100 * PointsPerYuan
	if err := addQuotaTx(tx, userID, points); err != nil {
		return 0, err
	}
	// the commission spent as points: points nobody paid for (19.68)
	if err := gift.RecordTx(tx, userID, gift.Commission, points); err != nil {
		globals.Warn(fmt.Sprintf("[gift] cannot record the commission of user %d: %s", userID, err.Error()))
	}
	return points, tx.Commit()
}

// RequestWithdraw holds amount (fen) from the rebate balance in a pending
// withdrawal for an admin to pay.
func RequestWithdraw(db *sql.DB, userID int64, amount int64, account string) (*Withdrawal, error) {
	conf := GetConfig()
	if !conf.Enabled {
		return nil, ErrDisabled
	}
	if !conf.WithdrawEnabled {
		return nil, ErrWithdrawOff
	}
	account = strings.TrimSpace(account)
	if account == "" {
		return nil, ErrAccountRequired
	}
	if len([]rune(account)) > 120 {
		return nil, errors.New("the account description is too long")
	}
	if amount < conf.minWithdrawFen() {
		return nil, errors.New("the amount is below the minimum withdrawal")
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := spendable(tx, userID, amount); err != nil {
		return nil, err
	}
	res, err := tx.Exec(pre(`UPDATE affiliate_user SET balance = balance - ? WHERE user_id = ? AND balance >= ?`), amount, userID, amount)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, ErrBalance
	}
	w := &Withdrawal{Amount: amount, Account: account, State: StatePending, CreatedAt: now()}
	r, err := tx.Exec(pre(`
		INSERT INTO affiliate_withdrawal (user_id, amount, account, state, created_at) VALUES (?, ?, ?, ?, ?)
	`), userID, amount, account, StatePending, w.CreatedAt)
	if err != nil {
		return nil, err
	}
	w.Id, _ = r.LastInsertId()
	return w, tx.Commit()
}

// Bind binds an existing account to an inviter, when the admin allows it.
func Bind(db *sql.DB, userID int64, code string) error {
	conf := GetConfig()
	if !conf.Enabled {
		return ErrDisabled
	}
	if !conf.AllowExistingBind {
		return errors.New("invite codes can only be used when registering")
	}
	return auth.BindInviter(db, userID, code)
}
