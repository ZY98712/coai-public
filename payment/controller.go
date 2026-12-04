package payment

import (
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/risk"
	"chat/utils"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func Register(app *gin.RouterGroup) {
	app.GET("/payment/methods", MethodsAPI)
	app.POST("/payment/create", CreateAPI)
	app.GET("/payment/check/:order", CheckAPI)
	app.GET("/payment/plans", PlansAPI)
	app.POST("/payment/plan/create", CreatePlanAPI)
	app.POST("/payment/notify/wechatpay", WechatNotifyAPI)
	app.POST("/payment/notify/alipay", AlipayNotifyAPI)
	app.POST("/payment/notify/xunhupay", XunhuNotifyAPI)

	app.GET("/admin/payment/view", AdminOrdersAPI)
	app.GET("/admin/payment/health", AdminHealthAPI)
	app.GET("/admin/payment/recheck", AdminRecheckAPI)
	app.GET("/admin/payment/refund", AdminRefundPreviewAPI)
	app.POST("/admin/payment/refund", AdminRefundAPI)
	app.GET("/admin/payment/config", AdminConfigAPI)
	app.POST("/admin/payment/config", AdminUpdateConfigAPI)
	app.GET("/admin/payment/plans", AdminPlansAPI)
	app.POST("/admin/payment/plans", AdminUpdatePlansAPI)
	app.GET("/admin/payment/plan-extend", AdminPlanExtensionsAPI)
	app.POST("/admin/payment/plan-extend", AdminExtendPlansAPI)
}

// PlansAPI lists the plans on sale and the user's current monthly card.
func PlansAPI(c *gin.Context) {
	_, userID := sessionUser(c)
	if userID == 0 {
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"data": gin.H{
			"plans":    EnabledPlans(),
			"current":  GetPlanStatus(utils.GetDBFromContext(c), userID, time.Now()),
			"examples": PlanUsageExamples(),
		},
	})
}

type createPlanForm struct {
	Type   string `json:"type" binding:"required"`
	PlanID string `json:"plan_id" binding:"required"`
}

// CreatePlanAPI creates an order for a plan; the response is the same as
// CreateAPI's, so the page pays and polls it the same way.
func CreatePlanAPI(c *gin.Context) {
	_, userID := sessionUser(c)
	if userID == 0 {
		return
	}
	var form createPlanForm
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	order, err := CreatePlanOrder(ctx, utils.GetDBFromContext(c), userID, form.Type, form.PlanID, channel.SystemInstance.GetAppName())
	if err != nil {
		risk.PaymentFailed(utils.GetDBFromContext(c), utils.GetCacheFromContext(c), userID, err.Error())
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": orderView(order)})
}

// AdminPlansAPI and AdminUpdatePlansAPI are under /admin, which the auth
// middleware keeps to admins.
func AdminPlansAPI(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":          true,
		"data":            GetPlans(),
		"points_per_yuan": PointsPerYuan,
		"cost_per_point":  PlanCostPerPoint(),
		"payment_fee":     paymentFeeRate,
		"target_margin":   targetMargin,
	})
}

func AdminUpdatePlansAPI(c *gin.Context) {
	var list []Plan
	if err := c.ShouldBindJSON(&list); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	saved, err := SavePlans(list)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": saved})
}

// AdminPlanExtensionsAPI: how many monthly cards are running, and the
// extensions made before (outage compensation).
func AdminPlanExtensionsAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"running": RunningPlanCount(db, time.Now()),
		"data":    ListPlanExtensions(db, 20),
	})
}

// AdminExtendPlansAPI extends every running monthly card by some days.
func AdminExtendPlansAPI(c *gin.Context) {
	var form struct {
		Days   int    `json:"days"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	n, err := ExtendRunningPlans(utils.GetDBFromContext(c), form.Days, form.Reason, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "extended": n})
}

func fail(c *gin.Context, err error) {
	c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
}

// sessionUser returns the logged-in website user. Payments cannot be made
// with an API key.
func sessionUser(c *gin.Context) (*auth.User, int64) {
	user := auth.GetUserByCtx(c)
	if user == nil {
		return nil, 0
	}
	if c.GetString("agent") != "token" {
		fail(c, errors.New("please top up from the website"))
		return nil, 0
	}
	id := user.GetID(utils.GetDBFromContext(c))
	if id <= 0 {
		fail(c, errors.New("user not found"))
		return nil, 0
	}
	return user, id
}

// MethodsAPI lists the enabled payment methods and the amount limits.
func MethodsAPI(c *gin.Context) {
	conf := GetConfig()
	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"data": gin.H{
			"methods":         conf.Methods(),
			"min_amount":      conf.minAmount(),
			"max_amount":      conf.maxAmount(),
			"points_per_yuan": PointsPerYuan,
		},
	})
}

type createForm struct {
	Type   string `json:"type" binding:"required"`
	Amount string `json:"amount" binding:"required"` // yuan, up to two decimals
}

// CreateAPI creates an order and returns the QR code content to pay it.
func CreateAPI(c *gin.Context) {
	_, userID := sessionUser(c)
	if userID == 0 {
		return
	}
	var form createForm
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	amount, err := parseYuan(form.Amount)
	if err != nil {
		fail(c, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	order, err := CreateOrder(ctx, utils.GetDBFromContext(c), userID, form.Type, amount, channel.SystemInstance.GetAppName())
	if err != nil {
		risk.PaymentFailed(utils.GetDBFromContext(c), utils.GetCacheFromContext(c), userID, err.Error())
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": orderView(order)})
}

// orderView is what the page needs to pay a new order.
func orderView(order *Order) gin.H {
	return gin.H{
		"order_id":   order.OrderID,
		"type":       order.Type,
		"amount":     formatYuan(order.Amount),
		"quota":      order.Quota,
		"qr_url":     order.QRURL,
		"qr_image":   isXunhuType(order.Type) && order.QRURL != order.PayURL,
		"pay_url":    order.PayURL,
		"expired_at": order.ExpiredAt,
		"expires_in": int(lifetimeFor(order.Type) / time.Second),
		"plan_id":    order.PlanID,
	}
}

// CheckAPI reports whether the user's order is paid. While the user waits,
// it also asks the provider directly now and then, in case the
// notification is delayed or never arrives.
func CheckAPI(c *gin.Context) {
	_, userID := sessionUser(c)
	if userID == 0 {
		return
	}
	db := utils.GetDBFromContext(c)
	order, err := getOrder(db, c.Param("order"))
	if err != nil || order.UserID != userID {
		fail(c, ErrOrderNotFound)
		return
	}

	now := time.Now()
	if !order.Settled() && shouldPollQuery(order, now) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		if paid, _, err := Recheck(ctx, db, order.OrderID); err == nil && paid {
			order.State = StatePaid
		}
		cancel()
	}

	remaining := 0
	if at, err := time.ParseInLocation(timeLayout, order.ExpiredAt, time.Local); err == nil && order.State != StatePaid {
		if left := int(at.Sub(now) / time.Second); left > 0 {
			remaining = left
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"status":         true,
		"order_state":    order.State == StatePaid,
		"expired":        order.Expired(now),
		"remaining_time": remaining,
		"quota":          order.Quota,
	})
}

// WechatNotifyAPI receives WeChat Pay notifications. A non-2xx answer makes
// WeChat Pay retry later.
func WechatNotifyAPI(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
	if err == nil {
		err = HandleWechatNotify(utils.GetDBFromContext(c), c.Request.Header, body)
	}
	if err != nil {
		globals.Warn(fmt.Sprintf("[payment] wechat pay notification rejected: %s", err.Error()))
		risk.NotifyRejected(utils.GetDBFromContext(c), "微信支付", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"code": "FAIL", "message": "rejected"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "OK"})
}

// AlipayNotifyAPI receives Alipay notifications; Alipay retries until it
// reads "success".
func AlipayNotifyAPI(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusOK, "fail")
		return
	}
	if err := HandleAlipayNotify(utils.GetDBFromContext(c), c.Request.PostForm); err != nil {
		globals.Warn(fmt.Sprintf("[payment] alipay notification rejected: %s", err.Error()))
		risk.NotifyRejected(utils.GetDBFromContext(c), "支付宝", err.Error())
		c.String(http.StatusOK, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}

// XunhuNotifyAPI receives 虎皮椒 notifications; 虎皮椒 retries until it
// reads "success".
func XunhuNotifyAPI(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusOK, "fail")
		return
	}
	if err := HandleXunhuNotify(utils.GetDBFromContext(c), c.Request.PostForm); err != nil {
		globals.Warn(fmt.Sprintf("[payment] xunhupay notification rejected: %s", err.Error()))
		risk.NotifyRejected(utils.GetDBFromContext(c), "虎皮椒", err.Error())
		c.String(http.StatusOK, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}

// Admin endpoints (the auth middleware only lets admins reach /admin).

// AdminHealthAPI: orders the provider refused in the last day (the admin
// pages show a warning while there are any).
func AdminHealthAPI(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": true, "data": recentFailures(utils.GetDBFromContext(c), time.Now())})
}

func AdminOrdersAPI(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))
	orders, total, err := listOrders(utils.GetDBFromContext(c), page, c.Query("search"))
	if err != nil {
		fail(c, err)
		return
	}
	now := time.Now()
	for i := range orders {
		if orders[i].Expired(now) {
			orders[i].State = "expired"
		}
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": orders, "total": total, "page_size": adminPageSize})
}

func AdminRecheckAPI(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	paid, changed, err := Recheck(ctx, utils.GetDBFromContext(c), c.Query("order"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "order_state": paid, "is_changed": changed})
}

// AdminRefundPreviewAPI shows what refunding an order would take back.
func AdminRefundPreviewAPI(c *gin.Context) {
	preview, _, err := previewRefund(utils.GetDBFromContext(c), strings.TrimSpace(c.Query("order")), time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": preview})
}

// AdminRefundAPI records a refund made on the payment platform and takes
// back the order's points and rebate.
func AdminRefundAPI(c *gin.Context) {
	var form struct {
		OrderID string `json:"order_id"`
		Note    string `json:"note"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	db := utils.GetDBFromContext(c)
	result, err := refundOrder(db, strings.TrimSpace(form.OrderID), form.Note, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	var owner int64
	if globals.QueryRowDb(db, `SELECT user_id FROM payment_order WHERE order_id = ?`, strings.TrimSpace(form.OrderID)).Scan(&owner) == nil {
		go risk.Refunded(db, owner)
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": result})
}

func AdminConfigAPI(c *gin.Context) {
	conf := GetConfig()
	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"data":   conf.Public(),
		"notify": gin.H{"wechatpay": conf.notifyURL(TypeWechat), "alipay": conf.notifyURL(TypeAlipay), "xunhupay": conf.notifyURL("xunhupay")},
	})
}

func AdminUpdateConfigAPI(c *gin.Context) {
	var update Config
	if err := c.ShouldBindJSON(&update); err != nil {
		fail(c, errors.New("invalid settings"))
		return
	}
	if err := SaveConfig(mergeUpdate(GetConfig(), update)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}
