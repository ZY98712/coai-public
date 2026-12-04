package payment

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// WeChat Pay API v3 (Native payment) in public key mode:
// https://pay.weixin.qq.com/doc/v3/merchant/4012791874 (request signing),
// .../4013070756 (WeChat Pay public key verification).

const signatureMaxSkew = 5 * time.Minute

type wechatClient struct {
	conf WechatConfig
	key  *rsa.PrivateKey
	pub  *rsa.PublicKey
	http *http.Client
	now  func() time.Time
}

func newWechatClient(conf WechatConfig) (*wechatClient, error) {
	if !conf.Ready() {
		return nil, errors.New("wechat pay is not configured")
	}
	key, err := parsePrivateKey(conf.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("wechat pay merchant private key: %w", err)
	}
	pub, err := parsePublicKey(conf.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("wechat pay public key: %w", err)
	}
	return &wechatClient{conf: conf, key: key, pub: pub, http: &http.Client{Timeout: 20 * time.Second}, now: time.Now}, nil
}

func randomNonce() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(buf)
}

func (w *wechatClient) authorization(method, path string, body []byte, ts int64, nonce string) (string, error) {
	message := method + "\n" + path + "\n" + strconv.FormatInt(ts, 10) + "\n" + nonce + "\n" + string(body) + "\n"
	sig, err := signSHA256(w.key, message)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",signature="%s",timestamp="%d",serial_no="%s"`,
		w.conf.MchID, nonce, sig, ts, w.conf.SerialNo), nil
}

// verify checks a WeChat Pay signature (responses and notifications).
func (w *wechatClient) verify(header http.Header, body []byte) error {
	serial := header.Get("Wechatpay-Serial")
	if serial != w.conf.PublicKeyID {
		return fmt.Errorf("unexpected wechat pay key id %q", serial)
	}
	tsText := header.Get("Wechatpay-Timestamp")
	ts, err := strconv.ParseInt(tsText, 10, 64)
	if err != nil {
		return errors.New("missing wechat pay timestamp")
	}
	if skew := w.now().Sub(time.Unix(ts, 0)); skew > signatureMaxSkew || skew < -signatureMaxSkew {
		return errors.New("wechat pay timestamp is too old")
	}
	message := tsText + "\n" + header.Get("Wechatpay-Nonce") + "\n" + string(body) + "\n"
	return verifySHA256(w.pub, message, header.Get("Wechatpay-Signature"))
}

type wechatAPIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (w *wechatClient) do(ctx context.Context, method, path string, payload interface{}) ([]byte, error) {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return nil, err
		}
	}
	auth, err := w.authorization(method, path, body, w.now().Unix(), randomNonce())
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, method, w.conf.apiBase()+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Wechatpay-Serial", w.conf.PublicKeyID)
	req.Header.Set("User-Agent", "coai-payment/1.0")

	resp, err := w.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var apiErr wechatAPIError
		_ = json.Unmarshal(data, &apiErr)
		if apiErr.Message == "" {
			apiErr.Message = strings.TrimSpace(string(data))
		}
		return nil, fmt.Errorf("wechat pay error %d %s: %s", resp.StatusCode, apiErr.Code, apiErr.Message)
	}
	if err := w.verify(resp.Header, data); err != nil {
		return nil, fmt.Errorf("wechat pay response signature: %w", err)
	}
	return data, nil
}

// nativeOrder creates a Native order and returns the code_url to show as a
// QR code.
func (w *wechatClient) nativeOrder(ctx context.Context, order *Order, description, notifyURL string, expire time.Time) (string, error) {
	payload := map[string]interface{}{
		"appid":        w.conf.AppID,
		"mchid":        w.conf.MchID,
		"description":  description,
		"out_trade_no": order.OrderID,
		"time_expire":  expire.In(chinaTime).Format(time.RFC3339),
		"notify_url":   notifyURL,
		"amount":       map[string]interface{}{"total": order.Amount, "currency": "CNY"},
	}
	data, err := w.do(ctx, http.MethodPost, "/v3/pay/transactions/native", payload)
	if err != nil {
		return "", err
	}
	var resp struct {
		CodeURL string `json:"code_url"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.CodeURL == "" {
		return "", errors.New("wechat pay returned no code_url")
	}
	return resp.CodeURL, nil
}

// wechatTransaction is the decrypted payment result (notification or query).
type wechatTransaction struct {
	AppID         string `json:"appid"`
	MchID         string `json:"mchid"`
	OutTradeNo    string `json:"out_trade_no"`
	TransactionID string `json:"transaction_id"`
	TradeState    string `json:"trade_state"`
	Amount        struct {
		Total    int64  `json:"total"`
		Currency string `json:"currency"`
	} `json:"amount"`
}

func (w *wechatClient) checkOwner(tx *wechatTransaction) error {
	if tx.AppID != w.conf.AppID || tx.MchID != w.conf.MchID {
		return errors.New("transaction belongs to another merchant or app")
	}
	return nil
}

// query asks WeChat Pay for the state of an order.
func (w *wechatClient) query(ctx context.Context, orderID string) (*wechatTransaction, error) {
	path := "/v3/pay/transactions/out-trade-no/" + url.PathEscape(orderID) + "?mchid=" + url.QueryEscape(w.conf.MchID)
	data, err := w.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var tx wechatTransaction
	if err := json.Unmarshal(data, &tx); err != nil {
		return nil, err
	}
	return &tx, w.checkOwner(&tx)
}

type wechatNotify struct {
	EventType string `json:"event_type"`
	Resource  struct {
		Algorithm      string `json:"algorithm"`
		Ciphertext     string `json:"ciphertext"`
		AssociatedData string `json:"associated_data"`
		Nonce          string `json:"nonce"`
	} `json:"resource"`
}

// parseNotify verifies and decrypts a payment notification.
func (w *wechatClient) parseNotify(header http.Header, body []byte) (*wechatTransaction, error) {
	if err := w.verify(header, body); err != nil {
		return nil, err
	}
	var notify wechatNotify
	if err := json.Unmarshal(body, &notify); err != nil {
		return nil, errors.New("invalid notification body")
	}
	if notify.Resource.Algorithm != "AEAD_AES_256_GCM" {
		return nil, fmt.Errorf("unsupported algorithm %q", notify.Resource.Algorithm)
	}
	plain, err := decryptAESGCM(w.conf.APIv3Key, notify.Resource.Nonce, notify.Resource.AssociatedData, notify.Resource.Ciphertext)
	if err != nil {
		return nil, err
	}
	var tx wechatTransaction
	if err := json.Unmarshal(plain, &tx); err != nil {
		return nil, errors.New("invalid transaction in notification")
	}
	return &tx, w.checkOwner(&tx)
}

func decryptAESGCM(key, nonce, associated, ciphertext string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, errors.New("ciphertext is not base64")
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("invalid nonce")
	}
	plain, err := gcm.Open(nil, []byte(nonce), data, []byte(associated))
	if err != nil {
		return nil, errors.New("cannot decrypt notification (check the APIv3 key)")
	}
	return plain, nil
}
