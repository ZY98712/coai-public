package admin

import (
	"chat/globals"
	"chat/risk"
	"chat/utils"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// Risk control (19.57): alerts and settings.

// RiskAlertsAPI lists alerts. Query: page (from 0), unseen=1 for the
// unseen ones only.
func RiskAlertsAPI(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))
	if page < 0 {
		page = 0
	}
	const size = 20
	list, total, err := risk.ListAlerts(utils.GetDBFromContext(c), page, size, c.Query("unseen") == "1")
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error(), "data": list})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": list, "total": total, "page": page, "page_size": size})
}

// RiskUnseenAPI is the number of unseen alerts (the red dot).
func RiskUnseenAPI(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": true, "count": risk.UnseenCount(utils.GetDBFromContext(c))})
}

// RiskSeenAPI marks an alert as seen ({"id": 0} for all).
func RiskSeenAPI(c *gin.Context) {
	var form struct {
		Id int64 `json:"id"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	if err := risk.MarkSeen(utils.GetDBFromContext(c), form.Id); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

// RiskConfigAPI returns the settings.
func RiskConfigAPI(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": true, "data": risk.Current()})
}

// RiskUpdateConfigAPI saves the settings.
func RiskUpdateConfigAPI(c *gin.Context) {
	var form risk.Config
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	if err := risk.Save(form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": risk.Current()})
}

// ResetTwoFactorAPI removes an account's two-step verification (the user
// lost the phone and the backup codes). An admin account must bind it again
// before using the admin panel.
func ResetTwoFactorAPI(c *gin.Context) {
	var form struct {
		Id int64 `json:"id"`
	}
	if err := c.ShouldBindJSON(&form); err != nil || form.Id <= 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid user id"})
		return
	}
	if refuseProtected(c, form.Id) {
		return
	}
	if _, err := globals.ExecDb(utils.GetDBFromContext(c), `DELETE FROM user_totp WHERE user_id = ?`, form.Id); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	globals.Info(fmt.Sprintf("[2fa] admin reset the two-step verification of user %d", form.Id))
	c.JSON(http.StatusOK, gin.H{"status": true})
}

// SecurityAPI: the pages' security policy setting and the violations the
// browsers reported (19.77).
func SecurityAPI(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": true, "csp": utils.CSPMode(), "reports": utils.CSPReports()})
}

// SecurityUpdateAPI saves the setting ({"csp": "off" | "report" | "enforce"}),
// or clears the report list ({"clear": true}).
func SecurityUpdateAPI(c *gin.Context) {
	var form struct {
		CSP   string `json:"csp"`
		Clear bool   `json:"clear"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	if form.Clear {
		utils.ClearCSPReports()
	}
	if form.CSP != "" {
		if err := utils.SaveCSPMode(form.CSP); err != nil {
			c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
			return
		}
		globals.Info(fmt.Sprintf("[security] page security policy set to %s", utils.CSPMode()))
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "csp": utils.CSPMode(), "reports": utils.CSPReports()})
}
