package payment

import (
	"context"
	"crypto/rsa"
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
)

// Alipay open platform, 当面付 (alipay.trade.precreate) with RSA2 keys:
// https://opendocs.alipay.com/open/02ekfg (precreate),
// https://opendocs.alipay.com/common/02mse7 (signature verification).

var chinaTime = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

type alipayClient struct {
	conf AlipayConfig
	key  *rsa.PrivateKey
	pub  *rsa.PublicKey
	http *http.Client
	now  func() time.Time
}

func newAlipayClient(conf AlipayConfig) (*alipayClient, error) {
	if !conf.Ready() {
		return nil, errors.New("alipay is not configured")
	}
	key, err := parsePrivateKey(conf.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("alipay app private key: %w", err)
	}
	pub, err := parsePublicKey(conf.AlipayPublicKey)
	if err != nil {
		return nil, fmt.Errorf("alipay public key: %w", err)
	}
	return &alipayClient{conf: conf, key: key, pub: pub, http: &http.Client{Timeout: 20 * time.Second}, now: time.Now}, nil
}

// signContent is the string Alipay signs: every non-empty parameter except
// the excluded ones, sorted by name, as name=value joined with "&".
func signContent(params url.Values, exclude ...string) string {
	skip := map[string]bool{}
	for _, k := range exclude {
		skip[k] = true
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		if !skip[k] && params.Get(k) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params.Get(k))
	}
	return strings.Join(parts, "&")
}

type alipayResult struct {
	Code        string `json:"code"`
	Msg         string `json:"msg"`
	SubCode     string `json:"sub_code"`
	SubMsg      string `json:"sub_msg"`
	OutTradeNo  string `json:"out_trade_no"`
	QRCode      string `json:"qr_code"`
	TradeNo     string `json:"trade_no"`
	TradeStatus string `json:"trade_status"`
	TotalAmount string `json:"total_amount"`
}

func (r *alipayResult) err() error {
	msg := r.SubMsg
	if msg == "" {
		msg = r.Msg
	}
	return fmt.Errorf("alipay error %s %s: %s", r.Code, r.SubCode, msg)
}

// call invokes an Alipay API method and verifies the signed response.
func (a *alipayClient) call(ctx context.Context, method string, biz map[string]interface{}, notifyURL string) (*alipayResult, error) {
	bizJSON, err := json.Marshal(biz)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("app_id", a.conf.AppID)
	params.Set("method", method)
	params.Set("format", "JSON")
	params.Set("charset", "utf-8")
	params.Set("sign_type", "RSA2")
	params.Set("timestamp", a.now().In(chinaTime).Format(timeLayout))
	params.Set("version", "1.0")
	params.Set("biz_content", string(bizJSON))
	if notifyURL != "" {
		params.Set("notify_url", notifyURL)
	}
	sign, err := signSHA256(a.key, signContent(params, "sign"))
	if err != nil {
		return nil, err
	}
	params.Set("sign", sign)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.conf.gateway(), strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	// The signature covers the raw JSON of "<method>_response".
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf("alipay returned an invalid response (HTTP %d)", resp.StatusCode)
	}
	raw := envelope[strings.ReplaceAll(method, ".", "_")+"_response"]
	if len(raw) == 0 {
		return nil, errors.New("alipay response is missing the result")
	}
	var result alipayResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, errors.New("alipay result is not valid JSON")
	}

	var signature string
	if s, ok := envelope["sign"]; ok {
		_ = json.Unmarshal(s, &signature)
	}
	if signature == "" {
		if result.Code != "10000" {
			return &result, result.err() // gateway-level errors are not signed
		}
		return nil, errors.New("alipay response is not signed")
	}
	if err := verifySHA256(a.pub, string(raw), signature); err != nil {
		return nil, fmt.Errorf("alipay response signature: %w", err)
	}
	return &result, nil
}

// precreate creates a face-to-face order and returns the qr_code URL.
func (a *alipayClient) precreate(ctx context.Context, order *Order, subject, notifyURL string) (string, error) {
	result, err := a.call(ctx, "alipay.trade.precreate", map[string]interface{}{
		"out_trade_no":    order.OrderID,
		"total_amount":    formatYuan(order.Amount),
		"subject":         subject,
		"timeout_express": fmt.Sprintf("%dm", int(orderLifetime/time.Minute)),
	}, notifyURL)
	if err != nil {
		return "", err
	}
	if result.Code != "10000" {
		return "", result.err()
	}
	if result.QRCode == "" {
		return "", errors.New("alipay returned no qr_code")
	}
	return result.QRCode, nil
}

// query asks Alipay for the state of an order. A trade that does not exist
// yet (nobody scanned the code) is reported with an empty TradeStatus.
func (a *alipayClient) query(ctx context.Context, orderID string) (*alipayResult, error) {
	result, err := a.call(ctx, "alipay.trade.query", map[string]interface{}{"out_trade_no": orderID}, "")
	if err != nil {
		if result != nil && result.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return &alipayResult{OutTradeNo: orderID}, nil
		}
		return nil, err
	}
	if result.Code != "10000" {
		if result.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return &alipayResult{OutTradeNo: orderID}, nil
		}
		return nil, result.err()
	}
	return result, nil
}

// parseNotify verifies an asynchronous notification (form POST).
func (a *alipayClient) parseNotify(form url.Values) (*alipayResult, error) {
	if form.Get("sign_type") != "RSA2" {
		return nil, errors.New("unsupported sign type")
	}
	if err := verifySHA256(a.pub, signContent(form, "sign", "sign_type"), form.Get("sign")); err != nil {
		return nil, err
	}
	if form.Get("app_id") != a.conf.AppID {
		return nil, errors.New("notification belongs to another app")
	}
	return &alipayResult{
		OutTradeNo:  form.Get("out_trade_no"),
		TradeNo:     form.Get("trade_no"),
		TradeStatus: form.Get("trade_status"),
		TotalAmount: form.Get("total_amount"),
	}, nil
}

func alipayPaid(status string) bool {
	return status == "TRADE_SUCCESS" || status == "TRADE_FINISHED"
}

// formatYuan writes an amount in fen as yuan with two decimals.
func formatYuan(fen int64) string {
	return fmt.Sprintf("%d.%02d", fen/100, fen%100)
}

// parseYuan reads a decimal yuan amount ("10", "10.5", "10.50") into fen
// without floating point.
func parseYuan(text string) (int64, error) {
	text = strings.TrimSpace(text)
	whole, frac, _ := strings.Cut(text, ".")
	if whole == "" || len(frac) > 2 || strings.HasPrefix(whole, "-") {
		return 0, fmt.Errorf("invalid amount %q", text)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", text)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", text)
	}
	return w*100 + f, nil
}
