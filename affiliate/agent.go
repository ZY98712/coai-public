package affiliate

import (
	"chat/gift"
	"chat/globals"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
)

// Withdrawal review (admin).

func ListWithdrawals(db *sql.DB, state string, page int) ([]Withdrawal, int, error) {
	if page < 0 {
		page = 0
	}
	where, args := "1 = 1", []interface{}{}
	if state != "" {
		where, args = "w.state = ?", append(args, state)
	}
	var total int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM affiliate_withdrawal w WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := globals.QueryDb(db, `SELECT `+withdrawalColumns+`, a.username FROM affiliate_withdrawal w
		LEFT JOIN auth a ON a.id = w.user_id WHERE `+where+` ORDER BY w.id DESC LIMIT ? OFFSET ?`,
		append(args, pageSize, page*pageSize)...)
	if err != nil {
		return nil, 0, err
	}
	list, err := scanWithdrawals(rows, true)
	return list, total, err
}

// ProcessWithdrawal marks a pending withdrawal paid (after the admin has
// transferred the money) or rejects it and returns the amount to the
// user's rebate balance.
func ProcessWithdrawal(db *sql.DB, id int64, approve bool, note string) error {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 120 {
		note = string([]rune(note)[:120])
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var userID, amount int64
	if err := tx.QueryRow(pre(`SELECT user_id, amount FROM affiliate_withdrawal WHERE id = ?`), id).Scan(&userID, &amount); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	state := StateRejected
	if approve {
		state = StatePaid
	}
	res, err := tx.Exec(pre(`UPDATE affiliate_withdrawal SET state = ?, note = ?, processed_at = ? WHERE id = ? AND state = ?`),
		state, note, now(), id, StatePending)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return ErrAlreadyHandled
	}
	if approve {
		_, err = tx.Exec(pre(`UPDATE affiliate_user SET withdrawn = withdrawn + ? WHERE user_id = ?`), amount, userID)
	} else {
		_, err = tx.Exec(pre(`UPDATE affiliate_user SET balance = balance + ? WHERE user_id = ?`), amount, userID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Agents.

const (
	MaxCodesPerBatch = 100
	MinCodeQuota     = 1.0
	MaxCodeQuota     = 100000.0
	codeAlphabet     = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"
)

var ErrNotAgent = errors.New("this account is not an agent")

type Agent struct {
	UserID    int64   `json:"user_id"`
	Username  string  `json:"username,omitempty"`
	Discount  float64 `json:"discount"`
	Enabled   bool    `json:"enabled"`
	Note      string  `json:"note"`
	CreatedAt string  `json:"created_at"`
	Codes     int     `json:"codes"`
	UsedCodes int     `json:"used_codes"`
	Spent     float64 `json:"spent"` // points
}

func GetAgent(db *sql.DB, userID int64) (*Agent, error) {
	var a Agent
	var created sql.NullString
	err := globals.QueryRowDb(db, `SELECT user_id, discount, enabled, note, created_at FROM agent_profile WHERE user_id = ?`, userID).
		Scan(&a.UserID, &a.Discount, &a.Enabled, &a.Note, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotAgent
	}
	if err != nil {
		return nil, err
	}
	a.CreatedAt = formatTime(created)
	return &a, nil
}

// SaveAgent makes a user an agent or updates their discount (0.1 to 1).
func SaveAgent(db *sql.DB, username string, discount float64, enabled bool, note string) error {
	if discount < 0.1 || discount > 1 {
		return errors.New("the discount must be between 0.1 and 1 (for example 0.8 for 20% off)")
	}
	var userID int64
	if err := globals.QueryRowDb(db, `SELECT id FROM auth WHERE username = ?`, strings.TrimSpace(username)).Scan(&userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("user not found")
		}
		return err
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 120 {
		note = string([]rune(note)[:120])
	}
	res, err := globals.ExecDb(db, `UPDATE agent_profile SET discount = ?, enabled = ?, note = ? WHERE user_id = ?`,
		discount, enabled, note, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = globals.ExecDb(db, `INSERT INTO agent_profile (user_id, discount, enabled, note, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, discount, enabled, note, now())
	return err
}

func ListAgents(db *sql.DB) ([]Agent, error) {
	rows, err := globals.QueryDb(db, `
		SELECT p.user_id, a.username, p.discount, p.enabled, p.note, p.created_at,
			(SELECT COUNT(*) FROM agent_code c WHERE c.agent_id = p.user_id),
			(SELECT COUNT(*) FROM agent_code c INNER JOIN redeem r ON r.code = c.code WHERE c.agent_id = p.user_id AND r.used = TRUE),
			(SELECT COALESCE(SUM(c.cost), 0) FROM agent_code c WHERE c.agent_id = p.user_id)
		FROM agent_profile p LEFT JOIN auth a ON a.id = p.user_id ORDER BY p.created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]Agent, 0)
	for rows.Next() {
		var a Agent
		var name, created sql.NullString
		if err := rows.Scan(&a.UserID, &name, &a.Discount, &a.Enabled, &a.Note, &created, &a.Codes, &a.UsedCodes, &a.Spent); err != nil {
			return nil, err
		}
		a.Username, a.CreatedAt = name.String, formatTime(created)
		list = append(list, a)
	}
	return list, rows.Err()
}

func newRedeemCode() (string, error) {
	buf := make([]byte, 24)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		if err != nil {
			return "", err
		}
		buf[i] = codeAlphabet[n.Int64()]
	}
	return "zm-" + string(buf), nil
}

// GenerateCodes lets an agent buy count redeem codes worth quota points
// each, paying quota*count*discount points from their balance. The charge
// and the codes are created in one transaction.
func GenerateCodes(db *sql.DB, userID int64, count int, quota float64) ([]string, float64, error) {
	agent, err := GetAgent(db, userID)
	if err != nil {
		return nil, 0, err
	}
	if !agent.Enabled {
		return nil, 0, errors.New("this agent account is disabled")
	}
	if count < 1 || count > MaxCodesPerBatch {
		return nil, 0, fmt.Errorf("you can generate 1 to %d codes at a time", MaxCodesPerBatch)
	}
	if quota < MinCodeQuota || quota > MaxCodeQuota || math.Round(quota) != quota {
		return nil, 0, fmt.Errorf("each code must be worth a whole number of points between %g and %g", MinCodeQuota, MaxCodeQuota)
	}
	unitCost := math.Round(quota*agent.Discount*10000) / 10000
	cost := math.Round(unitCost*float64(count)*10000) / 10000

	tx, err := db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	// Points still on a monthly card can't buy codes: card points are
	// cheaper than top-ups and expire, codes would be neither.
	locked, err := lockedPlanPoints(tx, userID)
	if err != nil {
		return nil, 0, err
	}
	res, err := tx.Exec(pre(`UPDATE quota SET quota = quota - ? WHERE user_id = ? AND quota >= ?`), cost, userID, cost+locked)
	if err != nil {
		return nil, 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, 0, err
	} else if n != 1 {
		if locked > 0 {
			return nil, 0, fmt.Errorf("点数不够：这批要 %g 点，点卡里还没用完的 %g 点不能用来生成兑换码，请直接充值后再生成（not enough points: %g needed, %g monthly card points can't be used for codes）",
				cost, locked, cost, locked)
		}
		return nil, 0, fmt.Errorf("not enough points: this batch costs %g points", cost)
	}

	codes := make([]string, 0, count)
	created := now()
	for len(codes) < count {
		code, err := newRedeemCode()
		if err != nil {
			return nil, 0, err
		}
		if _, err := tx.Exec(pre(`INSERT INTO redeem (code, quota) VALUES (?, ?)`), code, quota); err != nil {
			return nil, 0, err
		}
		if _, err := tx.Exec(pre(`INSERT INTO agent_code (code, agent_id, quota, cost, created_at) VALUES (?, ?, ?, ?, ?)`),
			code, userID, quota, unitCost, created); err != nil {
			return nil, 0, err
		}
		codes = append(codes, code)
	}
	// the codes are worth more points than the agent paid: the difference
	// is a discount, like a gift (margin report, 19.71)
	if discount := quota*float64(count) - cost; discount > 0 {
		if err := gift.RecordTx(tx, userID, gift.AgentCode, discount); err != nil {
			globals.Warn(fmt.Sprintf("[affiliate] cannot record the code discount of agent %d: %s", userID, err.Error()))
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	globals.Info(fmt.Sprintf("[affiliate] agent %d generated %d codes of %g points for %g points", userID, count, quota, cost))
	return codes, cost, nil
}

type AgentCode struct {
	Code      string  `json:"code"`
	Quota     float64 `json:"quota"`
	Cost      float64 `json:"cost"`
	Used      bool    `json:"used"`
	CreatedAt string  `json:"created_at"`
}

// ListAgentCodes lists an agent's codes; state is "", "used" or "unused".
func ListAgentCodes(db *sql.DB, userID int64, state string, page int) ([]AgentCode, int, error) {
	if page < 0 {
		page = 0
	}
	where := "c.agent_id = ?"
	switch state {
	case "used":
		where += " AND r.used = TRUE"
	case "unused":
		where += " AND r.used = FALSE"
	}
	var total int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM agent_code c INNER JOIN redeem r ON r.code = c.code WHERE `+where, userID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := globals.QueryDb(db, `
		SELECT c.code, c.quota, c.cost, r.used, c.created_at
		FROM agent_code c INNER JOIN redeem r ON r.code = c.code
		WHERE `+where+` ORDER BY c.created_at DESC, c.code LIMIT ? OFFSET ?
	`, userID, 50, page*50)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := make([]AgentCode, 0)
	for rows.Next() {
		var c AgentCode
		var created sql.NullString
		if err := rows.Scan(&c.Code, &c.Quota, &c.Cost, &c.Used, &created); err != nil {
			return nil, 0, err
		}
		c.CreatedAt = formatTime(created)
		list = append(list, c)
	}
	return list, total, rows.Err()
}

type rowQuerier interface {
	QueryRow(query string, args ...interface{}) *sql.Row
}

// lockedPlanPoints is what is left of the user's monthly card period (not
// settled yet, even if it has just ended and waits to be taken back):
// plan points minus what was used since the period began.
func lockedPlanPoints(q rowQuerier, userID int64) (float64, error) {
	var points, usedStart, used float64
	var settled bool
	err := q.QueryRow(pre(`SELECT p.points, p.used_start, p.settled, COALESCE(u.used, 0)
		FROM user_plan p LEFT JOIN quota u ON u.user_id = p.user_id WHERE p.user_id = ?`), userID).
		Scan(&points, &usedStart, &settled, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if settled {
		return 0, nil
	}
	return math.Max(0, math.Round((points-(used-usedStart))*10000)/10000), nil
}

// LockedPlanPoints is lockedPlanPoints outside a transaction (agent page).
func LockedPlanPoints(db *sql.DB, userID int64) float64 {
	locked, err := lockedPlanPoints(db, userID)
	if err != nil {
		return 0
	}
	return locked
}
