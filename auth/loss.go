package auth

import (
	"chat/globals"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Upstream cost nobody was charged for (19.63): the provider was paid, but
// no user's points went down. The margin report lists it as "异常损耗" so the
// margin is not just "every token billed is revenue". Points are what the
// call would have cost a user at the site's prices; the report turns them
// into upstream cost.
const (
	LossHelper    = "helper"    // memory helper calls (remember, summaries): the site pays by design
	LossEmpty     = "empty"     // the model used tokens (thinking) but wrote nothing: not charged
	LossPartial   = "partial"   // a non-streamed API answer broke off after part was written: not charged
	LossImage     = "image"     // the provider answered but no picture came back: not charged
	LossVideo     = "video"     // the provider started the video but it was not delivered: hold returned
	LossAnonymous = "anonymous" // a free model used without logging in
	LossOverdraft = "overdraft" // the part of a cost the balance could not cover (19.70)
	LossProbe     = "probe"     // the scheduled line check (19.80): the site pays by design
	// LossDisconnect: the client hung up before any answer came back; the
	// provider bills what it had read (19.94), nobody was charged
	LossDisconnect = "disconnect"
)

// LossEntry is one call the site paid for alone.
type LossEntry struct {
	UserID       int64
	Model        string
	Kind         string
	InputTokens  int
	OutputTokens int
	Points       float32
	Reason       string // why the model stopped, for empty answers (19.72)
}

// CreateLossTable is called at startup.
func CreateLossTable(db *sql.DB) {
	columns := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL DEFAULT 0,
		  model VARCHAR(128) NOT NULL DEFAULT '',
		  kind VARCHAR(16) NOT NULL DEFAULT '',
		  input_tokens INT NOT NULL DEFAULT 0,
		  output_tokens INT NOT NULL DEFAULT 0,
		  points DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  created_at DATETIME NOT NULL`
	if globals.SqliteEngine {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS usage_loss (` + columns + `)`,
			`CREATE INDEX IF NOT EXISTS idx_usage_loss_time ON usage_loss (created_at)`,
		} {
			if _, err := globals.ExecDb(db, stmt); err != nil {
				fmt.Println(err)
			}
		}
		addLossReasonColumn(db)
		return
	}
	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS usage_loss (`+columns+`,
		  INDEX idx_usage_loss_time (created_at)
		)`); err != nil {
		fmt.Println(err)
	}
	addLossReasonColumn(db)
}

// addLossReasonColumn: why the model stopped (19.72; "length" when the
// thinking used up the reply's length, "content_filter" when the provider
// refused, "stop" when it ended without text).
func addLossReasonColumn(db *sql.DB) {
	if _, err := globals.ExecDb(db, `ALTER TABLE usage_loss ADD COLUMN reason VARCHAR(32) NOT NULL DEFAULT ''`); err != nil &&
		!strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
		fmt.Println(err)
	}
}

// RecordLoss stores one call the site paid for alone. It never fails the
// request.
func RecordLoss(db *sql.DB, e LossEntry) {
	if db == nil || (e.Points <= 0 && e.InputTokens <= 0 && e.OutputTokens <= 0) {
		return
	}
	if len(e.Model) > maxUsageModelLen {
		e.Model = e.Model[:maxUsageModelLen]
	}
	if e.Points < 0 {
		e.Points = 0
	}
	if len(e.Reason) > 32 {
		e.Reason = e.Reason[:32]
	}
	if _, err := globals.ExecDb(db, `INSERT INTO usage_loss (user_id, model, kind, input_tokens, output_tokens, points, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, e.UserID, e.Model, e.Kind, e.InputTokens, e.OutputTokens, e.Points, e.Reason, usageTime(time.Now())); err != nil {
		globals.Warn(fmt.Sprintf("[usage] cannot record a loss (%s, %s): %s", e.Kind, e.Model, err.Error()))
	}
}
