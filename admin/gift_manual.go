package admin

import (
	"chat/gift"
	"chat/utils"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// Points the site owner gives by hand (after-sales and the like) are not
// recorded by the user admin's "add points"; the margin page records them
// here so they come off the revenue like the other gifts (19.83). Only a
// record: no balance changes.

// ManualGiftListAPI: GET /admin/report/gift/manual?days=30 (or &month=2026-11)
func ManualGiftListAPI(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days < 1 || days > 366 {
		days = 30
	}
	now := time.Now()
	y, m, d := now.Date()
	from := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1)).Format("2006-01-02 15:04:05")
	to := ""
	if month := c.Query("month"); validMonth(month, now) {
		period := periodOf(marginParams{Month: month}, now)
		from, to = period.from, period.to
	}
	list, err := gift.ListManual(utils.GetDBFromContext(c), from, to)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": list})
}

type manualGiftForm struct {
	User   string  `json:"user"`
	Points float64 `json:"points"`
	Date   string  `json:"date"`
	Note   string  `json:"note"`
}

// ManualGiftCreateAPI: POST /admin/report/gift/manual {user, points, date, note}
func ManualGiftCreateAPI(c *gin.Context) {
	var form manualGiftForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "参数不对"})
		return
	}
	g, err := gift.RecordManual(utils.GetDBFromContext(c), form.User, form.Points, form.Date, form.Note, time.Now())
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": g})
}

// ManualGiftDeleteAPI: POST /admin/report/gift/manual/delete {id}
func ManualGiftDeleteAPI(c *gin.Context) {
	var form struct {
		ID int64 `json:"id"`
	}
	if err := c.ShouldBindJSON(&form); err != nil || form.ID <= 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "参数不对"})
		return
	}
	if err := gift.DeleteManual(utils.GetDBFromContext(c), form.ID); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}
