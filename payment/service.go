package payment

import (
	"chat/globals"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	ErrMethodDisabled = errors.New("this payment method is not available")
	// ErrProviderUnavailable: the provider refused to create the order (the
	// admin sees the reason on the orders page).
	ErrProviderUnavailable = errors.New("这个支付方式暂时不可用，请稍后再试或换一种支付方式（已通知管理员）")
	ErrOrderNotFound       = errors.New("order not found")
)

// Clients are built from the current configuration on use, so a settings
// change applies immediately. Tests replace these constructors.
var (
	wechatClientFor = func(c Config) (*wechatClient, error) { return newWechatClient(c.Wechat) }
	alipayClientFor = func(c Config) (*alipayClient, error) { return newAlipayClient(c.Alipay) }
	xunhuClientFor  = func(c Config) *xunhuClient { return newXunhuClient(c.Xunhu) }
)

func methodEnabled(conf Config, payType string) bool {
	for _, m := range conf.Methods() {
		if m == payType {
			return true
		}
	}
	return false
}

// CreateOrder creates an order for amount (fen) and asks the provider for
// the QR code to pay it.
func CreateOrder(ctx context.Context, db *sql.DB, userID int64, payType string, amount int64, siteName string) (*Order, error) {
	conf := GetConfig()
	if !methodEnabled(conf, payType) {
		return nil, ErrMethodDisabled
	}
	min, max := int64(conf.minAmount()*100+0.5), int64(conf.maxAmount()*100+0.5)
	if amount < min || amount > max {
		return nil, fmt.Errorf("amount must be between %s and %s yuan", formatYuan(min), formatYuan(max))
	}
	if siteName == "" {
		siteName = "CoAI"
	}
	quota := float64(amount) / 100 * PointsPerYuan
	return placeOrder(ctx, db, conf, userID, payType, amount, quota, "", fmt.Sprintf("%s 充值 %s 元", siteName, formatYuan(amount)))
}

// CreatePlanOrder creates an order for an enabled plan: its price and
// points come from the plan, never from the request.
func CreatePlanOrder(ctx context.Context, db *sql.DB, userID int64, payType, planID, siteName string) (*Order, error) {
	conf := GetConfig()
	if !methodEnabled(conf, payType) {
		return nil, ErrMethodDisabled
	}
	plan, ok := findPlan(planID)
	if !ok || !plan.Enabled {
		return nil, ErrPlanNotFound
	}
	if siteName == "" {
		siteName = "CoAI"
	}
	amount := int64(math.Round(plan.Price * 100))
	description := fmt.Sprintf("%s %s（%d 天）", siteName, plan.Name, plan.Days)
	return placeOrder(ctx, db, conf, userID, payType, amount, plan.Points, plan.ID, description)
}

// placeOrder stores the order and asks the provider for the QR code or
// payment page.
func placeOrder(ctx context.Context, db *sql.DB, conf Config, userID int64, payType string, amount int64, quota float64, planID, description string) (*Order, error) {
	now := time.Now()
	order, err := createOrder(db, userID, payType, amount, quota, planID, now)
	if err != nil {
		return nil, err
	}
	expire := now.Add(lifetimeFor(payType))

	var qr string
	switch payType {
	case TypeWechat:
		client, cerr := wechatClientFor(conf)
		if cerr != nil {
			return nil, cerr
		}
		qr, err = client.nativeOrder(ctx, order, description, conf.notifyURL(TypeWechat), expire)
	case TypeAlipay:
		client, cerr := alipayClientFor(conf)
		if cerr != nil {
			return nil, cerr
		}
		qr, err = client.precreate(ctx, order, description, conf.notifyURL(TypeAlipay))
	case TypeXunhuWechat, TypeXunhuAlipay:
		var res *xunhuOrder
		res, err = xunhuClientFor(conf).create(ctx, order, xunhuTitle(description), conf.notifyURL("xunhupay"),
			strings.TrimSuffix(conf.NotifyBase, "/")+"/wallet")
		if err == nil {
			qr, order.PayURL = res.QRImage, res.PayURL
			if qr == "" {
				qr = res.PayURL
			}
		}
	}
	if err != nil {
		globals.Warn(fmt.Sprintf("[payment] cannot create %s order %s: %s", payType, order.OrderID, err.Error()))
		markOrderFailed(db, order.OrderID, err.Error())
		return nil, ErrProviderUnavailable
	}
	if err := setOrderQR(db, order.OrderID, qr); err != nil {
		return nil, err
	}
	order.QRURL = qr
	return order, nil
}

// HandleWechatNotify verifies a WeChat Pay notification and credits a paid
// order. A nil error means the notification can be acknowledged.
func HandleWechatNotify(db *sql.DB, header http.Header, body []byte) error {
	client, err := wechatClientFor(GetConfig())
	if err != nil {
		return err
	}
	tx, err := client.parseNotify(header, body)
	if err != nil {
		return err
	}
	if tx.TradeState != "SUCCESS" {
		return nil
	}
	return settle(db, TypeWechat, tx.OutTradeNo, tx.TransactionID, tx.Amount.Total, "notify")
}

// HandleAlipayNotify verifies an Alipay notification and credits a paid
// order.
func HandleAlipayNotify(db *sql.DB, form url.Values) error {
	client, err := alipayClientFor(GetConfig())
	if err != nil {
		return err
	}
	result, err := client.parseNotify(form)
	if err != nil {
		return err
	}
	if !alipayPaid(result.TradeStatus) {
		return nil
	}
	amount, err := parseYuan(result.TotalAmount)
	if err != nil {
		return err
	}
	return settle(db, TypeAlipay, result.OutTradeNo, result.TradeNo, amount, "notify")
}

// HandleXunhuNotify verifies a 虎皮椒 notification and credits a paid order.
func HandleXunhuNotify(db *sql.DB, form url.Values) error {
	n, err := parseXunhuNotify(GetConfig().Xunhu, form)
	if err != nil {
		return err
	}
	if n.Status != "OD" {
		return nil // refunds and other states credit nothing
	}
	return settle(db, n.PayType, n.TradeOrderID, n.TransactionID, n.Amount, "notify")
}

// xunhuTitle keeps a title within 虎皮椒's limits (42 characters, no "%").
func xunhuTitle(title string) string {
	title = strings.ReplaceAll(title, "%", "")
	if r := []rune(title); len(r) > 42 {
		title = string(r[:42])
	}
	return title
}

// settle credits a payment confirmed by the provider. An unknown order is
// acknowledged (it may belong to another site on the same merchant).
func settle(db *sql.DB, payType, orderID, tradeNo string, amount int64, source string) error {
	order, err := getOrder(db, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		globals.Warn(fmt.Sprintf("[payment] %s %s for unknown order %s ignored", payType, source, orderID))
		return nil
	}
	if err != nil {
		return err
	}
	if order.Type != payType {
		return fmt.Errorf("order %s was not created for %s", orderID, payType)
	}
	if _, err := markPaid(db, orderID, tradeNo, amount, time.Now()); err != nil {
		globals.Warn(fmt.Sprintf("[payment] cannot settle order %s (%s): %s", orderID, source, err.Error()))
		return err
	}
	return nil
}

// Recheck queries the provider for an unpaid order and credits it if it was
// paid (covers notifications that never arrived). changed reports whether
// this call credited the order.
func Recheck(ctx context.Context, db *sql.DB, orderID string) (paid bool, changed bool, err error) {
	order, err := getOrder(db, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, ErrOrderNotFound
	}
	if err != nil {
		return false, false, err
	}
	if order.Settled() {
		return order.State == StatePaid, false, nil
	}

	conf := GetConfig()
	var tradeNo string
	var amount int64
	switch order.Type {
	case TypeWechat:
		client, err := wechatClientFor(conf)
		if err != nil {
			return false, false, err
		}
		tx, err := client.query(ctx, orderID)
		if err != nil {
			return false, false, err
		}
		if tx.TradeState != "SUCCESS" {
			return false, false, nil
		}
		tradeNo, amount = tx.TransactionID, tx.Amount.Total
	case TypeAlipay:
		client, err := alipayClientFor(conf)
		if err != nil {
			return false, false, err
		}
		result, err := client.query(ctx, orderID)
		if err != nil {
			return false, false, err
		}
		if !alipayPaid(result.TradeStatus) {
			return false, false, nil
		}
		if amount, err = parseYuan(result.TotalAmount); err != nil {
			return false, false, err
		}
		tradeNo = result.TradeNo
	case TypeXunhuWechat, TypeXunhuAlipay:
		status, paidAmount, no, err := xunhuClientFor(conf).query(ctx, order)
		if err != nil {
			return false, false, err
		}
		if status != "OD" {
			return false, false, nil
		}
		// The query result comes over TLS from the 虎皮椒 API; when it does
		// not include the amount, the order amount is used.
		if paidAmount == 0 {
			paidAmount = order.Amount
		}
		tradeNo, amount = no, paidAmount
	default:
		return false, false, fmt.Errorf("unknown payment type %q", order.Type)
	}

	credited, err := markPaid(db, orderID, tradeNo, amount, time.Now())
	if err != nil {
		return false, false, err
	}
	return true, credited, nil
}

// pollQuery limits the provider queries made while a user waits on the
// payment dialog: at most one per order every pollQueryEvery.
var (
	pollMu         sync.Mutex
	lastPollQuery  = map[string]time.Time{}
	pollQueryEvery = 10 * time.Second
	pollQueryAfter = 15 * time.Second
)

func shouldPollQuery(order *Order, now time.Time) bool {
	created, err := time.ParseInLocation(timeLayout, order.CreatedAt, time.Local)
	if err != nil || now.Sub(created) < pollQueryAfter || order.Expired(now) {
		return false
	}
	pollMu.Lock()
	defer pollMu.Unlock()
	for id, at := range lastPollQuery { // forget old entries
		if now.Sub(at) > 2*orderLifetime {
			delete(lastPollQuery, id)
		}
	}
	if at, ok := lastPollQuery[order.OrderID]; ok && now.Sub(at) < pollQueryEvery {
		return false
	}
	lastPollQuery[order.OrderID] = now
	return true
}
