package payment

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"chat/globals"
)

func warnf(format string, args ...interface{}) {
	globals.Warn(fmt.Sprintf(format, args...))
}

// 虎皮椒 (XunhuPay) personal payment API: https://www.xunhupay.com/doc/api/pay.html
// (create + notification) and https://www.xunhupay.com/doc/api/search.html
// (query), read 2026-11-16. WeChat Pay and Alipay are separate 虎皮椒
// channels, each with its own APPID and APPSECRET.

const (
	TypeXunhuWechat = "xunhupay-wechat"
	TypeXunhuAlipay = "xunhupay-alipay"

	defaultXunhuEndpoint = "https://api.xunhupay.com"
	// The 虎皮椒 QR code is valid for 5 minutes, so these orders are too.
	xunhuOrderLifetime = 5 * time.Minute
)

// XunhuConfig holds the 虎皮椒 channels.
type XunhuConfig struct {
	Endpoint        string `json:"endpoint" mapstructure:"endpoint" yaml:"endpoint"`
	WechatEnabled   bool   `json:"wechat_enabled" mapstructure:"wechatenabled" yaml:"wechatenabled"`
	WechatAppID     string `json:"wechat_app_id" mapstructure:"wechatappid" yaml:"wechatappid"`
	WechatAppSecret string `json:"wechat_app_secret" mapstructure:"wechatappsecret" yaml:"wechatappsecret"` // secret
	AlipayEnabled   bool   `json:"alipay_enabled" mapstructure:"alipayenabled" yaml:"alipayenabled"`
	AlipayAppID     string `json:"alipay_app_id" mapstructure:"alipayappid" yaml:"alipayappid"`
	AlipayAppSecret string `json:"alipay_app_secret" mapstructure:"alipayappsecret" yaml:"alipayappsecret"` // secret
}

func (x XunhuConfig) endpoint() string {
	if e := strings.TrimSuffix(strings.TrimSpace(x.Endpoint), "/"); e != "" {
		return e
	}
	return defaultXunhuEndpoint
}

func (x XunhuConfig) WechatReady() bool {
	return x.WechatEnabled && x.WechatAppID != "" && x.WechatAppSecret != ""
}

func (x XunhuConfig) AlipayReady() bool {
	return x.AlipayEnabled && x.AlipayAppID != "" && x.AlipayAppSecret != ""
}

// credentials returns the channel APPID and APPSECRET for a payment type.
func (x XunhuConfig) credentials(payType string) (appID, secret string, ok bool) {
	switch payType {
	case TypeXunhuWechat:
		return x.WechatAppID, x.WechatAppSecret, x.WechatReady()
	case TypeXunhuAlipay:
		return x.AlipayAppID, x.AlipayAppSecret, x.AlipayReady()
	}
	return "", "", false
}

// channelForAppID finds which channel a notification belongs to.
func (x XunhuConfig) channelForAppID(appID string) (payType, secret string, ok bool) {
	if appID == "" {
		return "", "", false
	}
	if x.WechatReady() && appID == x.WechatAppID {
		return TypeXunhuWechat, x.WechatAppSecret, true
	}
	if x.AlipayReady() && appID == x.AlipayAppID {
		return TypeXunhuAlipay, x.AlipayAppSecret, true
	}
	return "", "", false
}

func isXunhuType(payType string) bool {
	return payType == TypeXunhuWechat || payType == TypeXunhuAlipay
}

// xunhuHash: non-empty parameters except hash, sorted by name, joined as
// k=v with "&", APPSECRET appended, MD5 as 32 lowercase hex characters.
func xunhuHash(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k != "hash" && v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params[k])
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + secret))
	return hex.EncodeToString(sum[:])
}

func xunhuHashOK(params map[string]string, secret string) bool {
	got := strings.ToLower(strings.TrimSpace(params["hash"]))
	want := xunhuHash(params, secret)
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

type xunhuClient struct {
	conf XunhuConfig
	http *http.Client
	now  func() time.Time
}

func newXunhuClient(conf XunhuConfig) *xunhuClient {
	return &xunhuClient{conf: conf, http: &http.Client{Timeout: 20 * time.Second}, now: time.Now}
}

// stringify turns decoded JSON values into the strings the hash covers.
func stringify(raw map[string]interface{}) map[string]string {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		switch t := v.(type) {
		case nil:
		case string:
			out[k] = t
		case json.Number:
			out[k] = t.String()
		case bool:
			if t {
				out[k] = "1"
			}
		default:
			if b, err := json.Marshal(t); err == nil {
				out[k] = string(b)
			}
		}
	}
	return out
}

func (x *xunhuClient) post(ctx context.Context, path string, params map[string]string) (map[string]interface{}, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, x.conf.endpoint()+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := x.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var out map[string]interface{}
	if err := decoder.Decode(&out); err != nil {
		return nil, fmt.Errorf("xunhupay returned an invalid response (HTTP %d)", resp.StatusCode)
	}
	if code := fmt.Sprint(out["errcode"]); code != "0" {
		return nil, fmt.Errorf("xunhupay error %s: %v", code, out["errmsg"])
	}
	return out, nil
}

func (x *xunhuClient) baseParams(appID string) map[string]string {
	return map[string]string{
		"appid":     appID,
		"time":      strconv.FormatInt(x.now().Unix(), 10),
		"nonce_str": randomNonce(),
	}
}

type xunhuOrder struct {
	QRImage string // url_qrcode: an image of the QR code (PC)
	PayURL  string // url: the payment page for mobile browsers
}

// create starts a payment. returnURL is where the browser goes after
// paying (mobile).
func (x *xunhuClient) create(ctx context.Context, order *Order, title, notifyURL, returnURL string) (*xunhuOrder, error) {
	appID, secret, ok := x.conf.credentials(order.Type)
	if !ok {
		return nil, ErrMethodDisabled
	}
	params := x.baseParams(appID)
	params["version"] = "1.1"
	params["trade_order_id"] = order.OrderID
	params["total_fee"] = formatYuan(order.Amount)
	params["title"] = title
	params["notify_url"] = notifyURL
	params["return_url"] = returnURL
	params["hash"] = xunhuHash(params, secret)

	out, err := x.post(ctx, "/payment/do.html", params)
	if err != nil {
		return nil, err
	}
	// The response hash only guards what is displayed; crediting relies on
	// the signed notification or a query, so a mismatch is only logged.
	if !xunhuHashOK(stringify(out), secret) {
		warnf("[payment] xunhupay response hash did not verify for order %s", order.OrderID)
	}
	result := &xunhuOrder{}
	result.QRImage, _ = out["url_qrcode"].(string)
	result.PayURL, _ = out["url"].(string)
	if result.QRImage == "" && result.PayURL == "" {
		return nil, errors.New("xunhupay returned no payment link")
	}
	return result, nil
}

// query returns the 虎皮椒 status of an order ("OD" paid, "WP" waiting,
// "CD" cancelled) and the amount when the response includes it.
func (x *xunhuClient) query(ctx context.Context, order *Order) (status string, amount int64, tradeNo string, err error) {
	appID, secret, ok := x.conf.credentials(order.Type)
	if !ok {
		return "", 0, "", ErrMethodDisabled
	}
	params := x.baseParams(appID)
	params["out_trade_order"] = order.OrderID
	params["hash"] = xunhuHash(params, secret)

	out, err := x.post(ctx, "/payment/query.html", params)
	if err != nil {
		return "", 0, "", err
	}
	data, _ := out["data"].(map[string]interface{})
	fields := stringify(data)
	if fee := fields["total_fee"]; fee != "" {
		if amount, err = parseYuan(fee); err != nil {
			return "", 0, "", err
		}
	}
	return fields["status"], amount, fields["open_order_id"], nil
}

type xunhuNotification struct {
	PayType       string
	TradeOrderID  string
	Amount        int64
	Status        string
	TransactionID string
}

// parseXunhuNotify verifies a notification (form POST) against the channel
// named by its appid.
func parseXunhuNotify(conf XunhuConfig, form url.Values) (*xunhuNotification, error) {
	params := map[string]string{}
	for k := range form {
		params[k] = form.Get(k)
	}
	payType, secret, ok := conf.channelForAppID(params["appid"])
	if !ok {
		return nil, errors.New("notification for an unknown xunhupay channel")
	}
	if !xunhuHashOK(params, secret) {
		return nil, errors.New("xunhupay hash does not match")
	}
	amount, err := parseYuan(params["total_fee"])
	if err != nil {
		return nil, err
	}
	tradeNo := params["transaction_id"]
	if tradeNo == "" {
		tradeNo = params["open_order_id"]
	}
	return &xunhuNotification{
		PayType:       payType,
		TradeOrderID:  params["trade_order_id"],
		Amount:        amount,
		Status:        params["status"],
		TransactionID: tradeNo,
	}, nil
}
