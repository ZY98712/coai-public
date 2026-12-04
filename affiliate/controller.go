package affiliate

import (
	"chat/auth"
	"chat/utils"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

func Register(app *gin.RouterGroup) {
	app.GET("/affiliate/info", InfoAPI)
	app.GET("/affiliate/records", RecordsAPI)
	app.POST("/affiliate/bind", BindAPI)
	app.POST("/affiliate/convert", ConvertAPI)
	app.POST("/affiliate/withdraw", WithdrawAPI)
	app.GET("/agent/info", AgentInfoAPI)
	app.POST("/agent/generate", AgentGenerateAPI)
	app.GET("/agent/codes", AgentCodesAPI)

	app.GET("/admin/affiliate/config", AdminConfigAPI)
	app.POST("/admin/affiliate/config", AdminUpdateConfigAPI)
	app.GET("/admin/affiliate/withdrawals", AdminWithdrawalsAPI)
	app.POST("/admin/affiliate/withdrawal", AdminProcessWithdrawalAPI)
	app.GET("/admin/agent/list", AdminAgentsAPI)
	app.POST("/admin/agent/save", AdminSaveAgentAPI)
}

func fail(c *gin.Context, err error) {
	c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
}

// sessionUserID returns the logged-in website user; API keys cannot use
// these endpoints.
func sessionUserID(c *gin.Context) int64 {
	user := auth.GetUserByCtx(c)
	if user == nil {
		return 0
	}
	if c.GetString("agent") != "token" {
		fail(c, errors.New("please use the website"))
		return 0
	}
	id := user.GetID(utils.GetDBFromContext(c))
	if id <= 0 {
		fail(c, errors.New("user not found"))
	}
	return id
}

func page(c *gin.Context) int {
	p, _ := strconv.Atoi(c.DefaultQuery("page", "0"))
	return p
}

func InfoAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	info, err := GetInfo(utils.GetDBFromContext(c), userID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": info})
}

func RecordsAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	db := utils.GetDBFromContext(c)
	var data interface{}
	var total int
	var err error
	if c.Query("type") == "withdrawal" {
		data, total, err = ListUserWithdrawals(db, userID, page(c))
	} else {
		data, total, err = ListCommissions(db, userID, page(c))
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": data, "total": total, "page_size": pageSize})
}

func BindAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	if err := Bind(utils.GetDBFromContext(c), userID, form.Code); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

type amountForm struct {
	Amount  string `json:"amount"`
	Account string `json:"account"`
}

func ConvertAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form amountForm
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	amount, err := parseYuan(form.Amount)
	if err != nil {
		fail(c, err)
		return
	}
	points, err := Convert(utils.GetDBFromContext(c), userID, amount)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "points": points})
}

func WithdrawAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form amountForm
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	amount, err := parseYuan(form.Amount)
	if err != nil {
		fail(c, err)
		return
	}
	w, err := RequestWithdraw(utils.GetDBFromContext(c), userID, amount, form.Account)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": w})
}

func AgentInfoAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	agent, err := GetAgent(utils.GetDBFromContext(c), userID)
	if errors.Is(err, ErrNotAgent) {
		c.JSON(http.StatusOK, gin.H{"status": true, "data": gin.H{"is_agent": false}})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": gin.H{
		"is_agent": true, "enabled": agent.Enabled, "discount": agent.Discount,
		"max_codes": MaxCodesPerBatch, "min_quota": MinCodeQuota, "max_quota": MaxCodeQuota,
		"locked_points": LockedPlanPoints(utils.GetDBFromContext(c), userID),
	}})
}

func AgentGenerateAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form struct {
		Count int     `json:"count"`
		Quota float64 `json:"quota"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	codes, cost, err := GenerateCodes(utils.GetDBFromContext(c), userID, form.Count, form.Quota)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": codes, "cost": cost})
}

func AgentCodesAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	codes, total, err := ListAgentCodes(utils.GetDBFromContext(c), userID, c.Query("state"), page(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": codes, "total": total, "page_size": 50})
}

// Admin endpoints (the auth middleware only lets admins reach /admin).

func AdminConfigAPI(c *gin.Context) {
	conf := GetConfig()
	if conf.MinWithdraw <= 0 {
		conf.MinWithdraw = defaultMinWithdraw
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": conf})
}

func AdminUpdateConfigAPI(c *gin.Context) {
	var conf Config
	if err := c.ShouldBindJSON(&conf); err != nil {
		fail(c, errors.New("invalid settings"))
		return
	}
	if err := SaveConfig(conf); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

func AdminWithdrawalsAPI(c *gin.Context) {
	list, total, err := ListWithdrawals(utils.GetDBFromContext(c), c.Query("state"), page(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": list, "total": total, "page_size": pageSize})
}

func AdminProcessWithdrawalAPI(c *gin.Context) {
	var form struct {
		Id     int64  `json:"id"`
		Action string `json:"action"` // "paid" or "reject"
		Note   string `json:"note"`
	}
	if err := c.ShouldBindJSON(&form); err != nil || (form.Action != "paid" && form.Action != "reject") {
		fail(c, errors.New("invalid request"))
		return
	}
	if err := ProcessWithdrawal(utils.GetDBFromContext(c), form.Id, form.Action == "paid", form.Note); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

func AdminAgentsAPI(c *gin.Context) {
	list, err := ListAgents(utils.GetDBFromContext(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": list})
}

func AdminSaveAgentAPI(c *gin.Context) {
	var form struct {
		Username string  `json:"username"`
		Discount float64 `json:"discount"`
		Enabled  bool    `json:"enabled"`
		Note     string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	if err := SaveAgent(utils.GetDBFromContext(c), form.Username, form.Discount, form.Enabled, form.Note); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}
