package auth

import (
	"chat/globals"
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Referral binding (the rest of the referral program is in package
// affiliate). A user registering through an invite link is bound to the
// inviter; the inviter then earns a rebate on that user's online top-ups.

var (
	ErrAffiliateDisabled = errors.New("the referral program is not enabled")
	ErrInviteCodeInvalid = errors.New("invite code not found")
	ErrInviteSelf        = errors.New("you cannot use your own invite code")
	ErrInviterBound      = errors.New("an inviter is already bound to this account")
)

const inviteCodeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no look-alike characters

// affiliateEnabled reads the switch the same way the affiliate package does.
// After the admin saves the settings, viper holds the "affiliate" key as a
// struct until the next restart, so viper.GetBool("affiliate.enabled")
// would not see the change.
func affiliateEnabled() bool {
	var conf struct {
		Enabled bool `mapstructure:"enabled"`
	}
	_ = viper.UnmarshalKey("affiliate", &conf)
	return conf.Enabled
}

func newInviteCode() string {
	buf := make([]byte, 8)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(inviteCodeAlphabet))))
		if err != nil {
			n = big.NewInt(time.Now().UnixNano() % int64(len(inviteCodeAlphabet)))
		}
		buf[i] = inviteCodeAlphabet[n.Int64()]
	}
	return string(buf)
}

// EnsureAffiliateUser creates the user's referral record (with a fresh
// invite code) if it does not exist yet, and returns the invite code.
func EnsureAffiliateUser(db *sql.DB, userID int64) (string, error) {
	var code string
	err := globals.QueryRowDb(db, `SELECT invite_code FROM affiliate_user WHERE user_id = ?`, userID).Scan(&code)
	if err == nil {
		return code, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	for i := 0; i < 5; i++ {
		code = newInviteCode()
		_, err = globals.ExecDb(db, `
			INSERT INTO affiliate_user (user_id, invite_code, created_at) VALUES (?, ?, ?)
		`, userID, code, time.Now().Format(tokenTimeLayout))
		if err == nil {
			return code, nil
		}
		// Either the code collided or another request created the row.
		var existing string
		if globals.QueryRowDb(db, `SELECT invite_code FROM affiliate_user WHERE user_id = ?`, userID).Scan(&existing) == nil {
			return existing, nil
		}
	}
	return "", err
}

// BindInviter binds userID to the owner of an invite code. A user can be
// bound only once, never to themselves or to someone they invited.
func BindInviter(db *sql.DB, userID int64, code string) error {
	if !affiliateEnabled() {
		return ErrAffiliateDisabled
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" || len(code) > 16 {
		return ErrInviteCodeInvalid
	}
	var inviterID, inviterOfInviter int64
	if err := globals.QueryRowDb(db, `SELECT user_id, inviter_id FROM affiliate_user WHERE invite_code = ?`, code).
		Scan(&inviterID, &inviterOfInviter); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInviteCodeInvalid
		}
		return err
	}
	if inviterID == userID || sameMailbox(db, inviterID, userID) {
		return ErrInviteSelf
	}
	if inviterOfInviter == userID {
		return errors.New("you cannot bind someone you invited")
	}
	if _, err := EnsureAffiliateUser(db, userID); err != nil {
		return err
	}
	res, err := globals.ExecDb(db, `
		UPDATE affiliate_user SET inviter_id = ?, bound_at = ? WHERE user_id = ? AND inviter_id = 0
	`, inviterID, time.Now().Format(tokenTimeLayout), userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrInviterBound
	}
	return nil
}
