package admin

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
)

// 19.101: every admin could change any account, root's included: its
// password, email, two-step verification, admin flag or ban. A second admin
// (or a stolen second-admin login) could take root over. Now only root
// changes root or another admin; an admin still manages ordinary users and
// their own account.

const rootUsername = "root"

// mayManage tells whether the signed-in admin may change account id.
func mayManage(db *sql.DB, actor string, id int64) bool {
	if actor == rootUsername {
		return true
	}
	var username string
	var isAdmin bool
	if err := globals.QueryRowDb(db, `SELECT username, is_admin FROM auth WHERE id = ?`, id).Scan(&username, &isAdmin); err != nil {
		// no such account: the action itself reports it
		return err == sql.ErrNoRows
	}
	if username == actor {
		return true
	}
	return username != rootUsername && !isAdmin
}

// refuseProtected answers and returns true when the change is not allowed.
func refuseProtected(c *gin.Context, id int64) bool {
	actor := utils.GetUserFromContext(c)
	if mayManage(utils.GetDBFromContext(c), actor, id) {
		return false
	}
	globals.Warn(fmt.Sprintf("[admin] %s tried to change protected account %d (root or another admin)", actor, id))
	message := "只有 root 能修改 root 或其他管理员的账号（only root can change root or another admin）"
	c.JSON(http.StatusOK, gin.H{"status": false, "error": message, "message": message})
	return true
}
