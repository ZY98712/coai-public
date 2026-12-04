package admin

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Test accounts (19.107): accounts the owner marks as their own tests (a
// second account, a friend helping to test). They are left out of the
// margin report entirely - usage, losses, gifts and orders - whatever the
// report's admin setting, and out of the sign-up source report; the margin
// report shows their requests and upstream cost on a line of their own.
// Unlike making the account an admin, the mark gives no rights.

// notTestAccount leaves test accounts out of a query that joins auth as "a".
const notTestAccount = ` AND NOT EXISTS (SELECT 1 FROM test_account ta WHERE ta.user_id = a.id)`

// IsTestAccount: whether the user is marked as a test account.
func IsTestAccount(db *sql.DB, id int64) bool {
	var n int
	_ = globals.QueryRowDb(db, `SELECT COUNT(*) FROM test_account WHERE user_id = ?`, id).Scan(&n)
	return n > 0
}

// SetTestAccount marks the user as a test account, or takes the mark off.
func SetTestAccount(db *sql.DB, id int64, test bool) error {
	if !test {
		_, err := globals.ExecDb(db, `DELETE FROM test_account WHERE user_id = ?`, id)
		return err
	}
	if IsTestAccount(db, id) {
		return nil
	}
	_, err := globals.ExecDb(db, `INSERT INTO test_account (user_id, created_at) VALUES (?, ?)`,
		id, time.Now().Format("2006-01-02 15:04:05"))
	return err
}

// countTestAccounts: how many accounts are marked.
func countTestAccounts(db *sql.DB) int {
	var n int
	_ = globals.QueryRowDb(db, `SELECT COUNT(*) FROM test_account`).Scan(&n)
	return n
}

// SetTestAccountAPI: POST /admin/user/test {"id": 63, "test": true}
func SetTestAccountAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	var form struct {
		Id   int64 `json:"id"`
		Test bool  `json:"test"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": err.Error()})
		return
	}
	var exists int
	if globals.QueryRowDb(db, `SELECT COUNT(*) FROM auth WHERE id = ?`, form.Id).Scan(&exists) != nil || exists == 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "user not found"})
		return
	}
	if err := SetTestAccount(db, form.Id, form.Test); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}
