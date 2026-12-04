package admin

import (
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
)

// AuthLike is to solve the problem of import cycle
type AuthLike struct {
	ID int64 `json:"id"`
}

func (a *AuthLike) GetID(_ *sql.DB) int64 {
	return a.ID
}

func (a *AuthLike) HitID() int64 {
	return a.ID
}

// UserFilter is the admin user list's filter dialog (19.71: it was sent but
// never read, so the list ignored it). Values outside the lists are
// ignored.
type UserFilter struct {
	Admin string // all, yes, no
	Ban   string // all, yes, no
	Sort  string // id-asc, id-desc, quota-asc, quota-desc, used-quota-asc, used-quota-desc
}

var userSorts = map[string]string{
	"id-asc":          "auth.id ASC",
	"id-desc":         "auth.id DESC",
	"quota-asc":       "COALESCE(quota.quota, 0) ASC, auth.id ASC",
	"quota-desc":      "COALESCE(quota.quota, 0) DESC, auth.id ASC",
	"used-quota-asc":  "COALESCE(quota.used, 0) ASC, auth.id ASC",
	"used-quota-desc": "COALESCE(quota.used, 0) DESC, auth.id ASC",
}

func (f UserFilter) where() string {
	where := "auth.username LIKE ?"
	switch f.Admin {
	case "yes":
		where += " AND auth.is_admin = TRUE"
	case "no":
		where += " AND (auth.is_admin = FALSE OR auth.is_admin IS NULL)"
	}
	switch f.Ban {
	case "yes":
		where += " AND auth.is_banned = TRUE"
	case "no":
		where += " AND (auth.is_banned = FALSE OR auth.is_banned IS NULL)"
	}
	return where
}

func (f UserFilter) order() string {
	if order, ok := userSorts[f.Sort]; ok {
		return order
	}
	return "auth.id ASC"
}

func getUsersForm(db *sql.DB, page int64, search string, filter UserFilter) PaginationForm {
	// if search is empty, then search all users

	var users []interface{}
	var total int64

	if err := globals.QueryRowDb(db, `
		SELECT COUNT(*) FROM auth
		WHERE `+filter.where(), "%"+search+"%").Scan(&total); err != nil {
		return PaginationForm{
			Status:  false,
			Message: err.Error(),
		}
	}

	rows, err := globals.QueryDb(db, `
		SELECT 
		    auth.id, auth.username, auth.email, auth.is_admin,
		    quota.quota, quota.used,
		    subscription.expired_at, subscription.total_month, subscription.enterprise, subscription.level,
		    auth.is_banned, (test_account.user_id IS NOT NULL)
		FROM auth
		LEFT JOIN quota ON quota.user_id = auth.id
		LEFT JOIN test_account ON test_account.user_id = auth.id
		LEFT JOIN subscription ON subscription.user_id = auth.id
		WHERE `+filter.where()+`
		ORDER BY `+filter.order()+` LIMIT ? OFFSET ?
	`, "%"+search+"%", pagination, page*pagination)
	if err != nil {
		return PaginationForm{
			Status:  false,
			Message: err.Error(),
		}
	}

	defer rows.Close() // also on an early return (19.71)

	for rows.Next() {
		var user UserData
		var (
			email             sql.NullString
			expired           []uint8
			quota             sql.NullFloat64
			usedQuota         sql.NullFloat64
			totalMonth        sql.NullInt64
			isEnterprise      sql.NullBool
			subscriptionLevel sql.NullInt64
			isBanned          sql.NullBool
		)
		if err := rows.Scan(&user.Id, &user.Username, &email, &user.IsAdmin, &quota, &usedQuota, &expired, &totalMonth, &isEnterprise, &subscriptionLevel, &isBanned, &user.IsTest); err != nil {
			return PaginationForm{
				Status:  false,
				Message: err.Error(),
			}
		}
		if email.Valid {
			user.Email = email.String
		}
		if quota.Valid {
			user.Quota = float32(quota.Float64)
		}
		if usedQuota.Valid {
			user.UsedQuota = float32(usedQuota.Float64)
		}
		if totalMonth.Valid {
			user.TotalMonth = totalMonth.Int64
		}
		if subscriptionLevel.Valid {
			user.Level = int(subscriptionLevel.Int64)
		}
		stamp := utils.ConvertTime(expired)
		if stamp != nil {
			user.IsSubscribed = stamp.After(time.Now())
			user.ExpiredAt = stamp.Format("2006-01-02 15:04:05")
		}
		user.Enterprise = isEnterprise.Valid && isEnterprise.Bool
		user.IsBanned = isBanned.Valid && isBanned.Bool

		users = append(users, user)
	}

	return PaginationForm{
		Status: true,
		Total:  int(math.Ceil(float64(total) / float64(pagination))),
		Data:   users,
	}
}

// clearUserCache clears all cache keys starting with nio:user:
func clearUserCache(cache *redis.Client) error {
	ctx := context.Background()
	iter := cache.Scan(ctx, 0, "nio:user:*", 100).Iterator()
	for iter.Next(ctx) {
		if err := cache.Del(ctx, iter.Val()).Err(); err != nil {
			return fmt.Errorf("failed to delete cache key %s: %v", iter.Val(), err)
		}
	}
	return iter.Err()
}

func passwordMigration(db *sql.DB, cache *redis.Client, id int64, password string) error {
	password = strings.TrimSpace(password)
	if len(password) < 6 || len(password) > 36 {
		return fmt.Errorf("password length must be between 6 and 36")
	}
	hash_passwd, err := auth.HashPassword(password)
	if err != nil {
		return err
	}

	// Update password in database
	_, err = globals.ExecDb(db, `
		UPDATE auth SET password = ? WHERE id = ?
	`, hash_passwd, id)

	if err != nil {
		return err
	}

	// Clear all user related cache
	if err := clearUserCache(cache); err != nil {
		return fmt.Errorf("failed to clear user cache: %v", err)
	}

	return nil
}

func emailMigration(db *sql.DB, id int64, email string) error {
	_, err := globals.ExecDb(db, `
		UPDATE auth SET email = ? WHERE id = ?
	`, email, id)

	return err
}

func setAdmin(db *sql.DB, id int64, isAdmin bool) error {
	_, err := globals.ExecDb(db, `
		UPDATE auth SET is_admin = ? WHERE id = ?
	`, isAdmin, id)

	return err
}

func banUser(db *sql.DB, cache *redis.Client, id int64, isBanned bool) error {
	if _, err := globals.ExecDb(db, `
		UPDATE auth SET is_banned = ? WHERE id = ?
	`, isBanned, id); err != nil {
		return err
	}

	// a logged-in account is remembered for 30 minutes: forget it, so the
	// ban works at once
	var username string
	if err := globals.QueryRowDb(db, "SELECT username FROM auth WHERE id = ?", id).Scan(&username); err == nil {
		auth.ForgetUser(cache, username)
	}
	return nil
}

func quotaMigration(db *sql.DB, id int64, quota float32, override bool) error {
	err := changeQuota(db, id, quota, override)
	if err == nil && quota > 0 {
		// points added by the admin (paid another way): API keys allowed
		auth.UnlockAPI(db, id, "admin")
	}
	return err
}

func changeQuota(db *sql.DB, id int64, quota float32, override bool) error {
	// if quota is negative, then decrease quota
	// if quota is positive, then increase quota

	if override {
		// points held by running answers come back when they are billed:
		// set the balance so that it is the amount asked for after that
		// (it used to end up higher by what was held)
		quota -= auth.FrozenQuota(id)
		_, err := globals.ExecDb(db, `
			INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?)
			ON DUPLICATE KEY UPDATE quota = ?
		`, id, quota, 0., quota)

		return err
	}

	_, err := globals.ExecDb(db, `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?) 
		ON DUPLICATE KEY UPDATE quota = quota + ?
	`, id, quota, 0., quota)

	return err
}

func subscriptionMigration(db *sql.DB, id int64, expired string) error {
	_, err := globals.ExecDb(db, `
		INSERT INTO subscription (user_id, expired_at) VALUES (?, ?)
		ON DUPLICATE KEY UPDATE expired_at = ?
	`, id, expired, expired)
	return err
}

func subscriptionLevelMigration(db *sql.DB, id int64, level int64) error {
	if level < 0 || level > 3 {
		return fmt.Errorf("invalid subscription level")
	}

	_, err := globals.ExecDb(db, `
		INSERT INTO subscription (user_id, level) VALUES (?, ?)
		ON DUPLICATE KEY UPDATE level = ?
	`, id, level, level)

	return err
}

func releaseUsage(db *sql.DB, cache *redis.Client, id int64) error {
	var level sql.NullInt64
	if err := globals.QueryRowDb(db, `
		SELECT level FROM subscription WHERE user_id = ?
	`, id).Scan(&level); err != nil {
		return err
	}

	if !level.Valid || level.Int64 == 0 {
		return fmt.Errorf("user is not subscribed")
	}

	u := &AuthLike{ID: id}

	plan := channel.PlanInstance.GetPlan(int(level.Int64))
	if !plan.ReleaseAll(u, cache) {
		return fmt.Errorf("cannot release usage")
	}

	return nil
}

func UpdateRootPassword(db *sql.DB, cache *redis.Client, password string) error {
	password = strings.TrimSpace(password)
	if len(password) < 6 || len(password) > 36 {
		return fmt.Errorf("password length must be between 6 and 36")
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if _, err := globals.ExecDb(db, `
		UPDATE auth SET password = ? WHERE username = 'root'
	`, hash); err != nil {
		return err
	}

	// Clear all user related cache
	if err := clearUserCache(cache); err != nil {
		return fmt.Errorf("failed to clear user cache: %v", err)
	}

	return nil
}
