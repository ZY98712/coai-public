package payment

import (
	"chat/connection"
	"chat/globals"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

const (
	testAPIv3Key   = "0123456789abcdef0123456789ABCDEF"
	testPubKeyID   = "PUB_KEY_ID_0114232134912410000000000000"
	testMchID      = "1900000001"
	testWechatApp  = "wx8888888888888888"
	testAlipayApp  = "2021000000000001"
	testQRWechat   = "weixin://wxpay/bizpayurl?pr=AbCd123"
	testQRAlipay   = "https://qr.alipay.com/bax00000000000000001"
	testUserQuota  = 5.0
	testOrderYuan  = "10.00"
	testOrderFen   = 1000
	testOrderQuota = 100.0 // 10 yuan * 10 points
)

var (
	keysOnce                                               sync.Once
	merchantKey, wechatPlatformKey, appKey, aliPlatformKey *rsa.PrivateKey
)

func testKeys(t *testing.T) {
	t.Helper()
	keysOnce.Do(func() {
		gen := func() *rsa.PrivateKey {
			k, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				panic(err)
			}
			return k
		}
		merchantKey, wechatPlatformKey, appKey, aliPlatformKey = gen(), gen(), gen(), gen()
	})
}

func privatePEM(k *rsa.PrivateKey) string {
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func publicPEM(k *rsa.PrivateKey) string {
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// Alipay's key tool prints bare base64 (PKCS#1 private key, PKIX public key).
func bareBase64Private(k *rsa.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(k))
}

func bareBase64Public(k *rsa.PrivateKey) string {
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return base64.StdEncoding.EncodeToString(der)
}

func mustSign(t *testing.T, k *rsa.PrivateKey, msg string) string {
	t.Helper()
	s, err := signSHA256(k, msg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type env struct {
	db       *sql.DB
	wechat   *httptest.Server
	alipay   *httptest.Server
	queryAns map[string]string // order id -> trade state answered by the fake providers
	mu       sync.Mutex
}

func newEnv(t *testing.T) *env {
	t.Helper()
	testKeys(t)
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "pay.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE, password TEXT, is_banned BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE quota (id INTEGER PRIMARY KEY, user_id INTEGER UNIQUE, quota DECIMAL(24, 6), used DECIMAL(24, 6))`,
		`INSERT INTO auth (id, username, password) VALUES (1, 'alice', 'h'), (2, 'bob', 'h'), (3, 'carol', 'h')`,
		fmt.Sprintf(`INSERT INTO quota (user_id, quota, used) VALUES (1, %g, 0), (2, %g, 0)`, testUserQuota, testUserQuota),
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	connection.CreatePaymentOrderTable(db)
	connection.CreateAffiliateTables(db)

	e := &env{db: db, queryAns: map[string]string{}}
	e.wechat = httptest.NewServer(http.HandlerFunc(e.fakeWechat(t)))
	e.alipay = httptest.NewServer(http.HandlerFunc(e.fakeAlipay(t)))
	t.Cleanup(e.wechat.Close)
	t.Cleanup(e.alipay.Close)

	setConfig(Config{
		NotifyBase: "https://chat.example.com",
		Wechat: WechatConfig{Enabled: true, AppID: testWechatApp, MchID: testMchID, SerialNo: "5157F09EFDC096DE15EBE81A47057A72",
			PrivateKey: privatePEM(merchantKey), APIv3Key: testAPIv3Key, PublicKeyID: testPubKeyID,
			PublicKey: publicPEM(wechatPlatformKey), APIBase: e.wechat.URL},
		Alipay: AlipayConfig{Enabled: true, AppID: testAlipayApp, PrivateKey: bareBase64Private(appKey),
			AlipayPublicKey: bareBase64Public(aliPlatformKey), Gateway: e.alipay.URL + "/gateway.do"},
	})
	t.Cleanup(func() { setConfig(Config{}) })
	return e
}

func (e *env) answer(orderID, state string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.queryAns[orderID] = state
}

func (e *env) answerFor(orderID string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.queryAns[orderID]
}

var authRe = regexp.MustCompile(`(\w+)="([^"]*)"`)

// signWechatResponse signs like WeChat Pay with the platform key.
func signWechatHeaders(t *testing.T, h http.Header, body []byte, ts time.Time) {
	nonce := "nonce" + strconv.FormatInt(ts.UnixNano(), 10)
	tsText := strconv.FormatInt(ts.Unix(), 10)
	h.Set("Wechatpay-Serial", testPubKeyID)
	h.Set("Wechatpay-Timestamp", tsText)
	h.Set("Wechatpay-Nonce", nonce)
	h.Set("Wechatpay-Signature", mustSign(t, wechatPlatformKey, tsText+"\n"+nonce+"\n"+string(body)+"\n"))
}

func (e *env) fakeWechat(t *testing.T) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		// Verify our request signature with the merchant public key.
		fields := map[string]string{}
		for _, m := range authRe.FindAllStringSubmatch(r.Header.Get("Authorization"), -1) {
			fields[m[1]] = m[2]
		}
		msg := r.Method + "\n" + r.URL.RequestURI() + "\n" + fields["timestamp"] + "\n" + fields["nonce_str"] + "\n" + string(body) + "\n"
		if !strings.HasPrefix(r.Header.Get("Authorization"), "WECHATPAY2-SHA256-RSA2048 ") ||
			fields["mchid"] != testMchID || verifySHA256(&merchantKey.PublicKey, msg, fields["signature"]) != nil {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"code":"SIGN_ERROR","message":"bad signature"}`)
			return
		}

		var out []byte
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v3/pay/transactions/native":
			var req struct {
				AppID, MchID, OutTradeNo, NotifyURL, TimeExpire string
				Amount                                          struct{ Total int64 }
			}
			var raw map[string]interface{}
			_ = json.Unmarshal(body, &raw)
			req.AppID, _ = raw["appid"].(string)
			req.NotifyURL, _ = raw["notify_url"].(string)
			req.TimeExpire, _ = raw["time_expire"].(string)
			if req.AppID != testWechatApp || req.NotifyURL != "https://chat.example.com/payment/notify/wechatpay" ||
				!strings.HasSuffix(req.TimeExpire, "+08:00") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"code":"PARAM_ERROR","message":"bad params: `+string(body)+`"}`)
				return
			}
			out = []byte(`{"code_url":"` + testQRWechat + `"}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/"):
			id := strings.TrimPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/")
			state := e.answerFor(id)
			if state == "" {
				state = "NOTPAY"
			}
			out = []byte(fmt.Sprintf(`{"appid":"%s","mchid":"%s","out_trade_no":"%s","transaction_id":"4200000001%s","trade_state":"%s","amount":{"total":%d,"currency":"CNY"}}`,
				testWechatApp, testMchID, id, id[len(id)-6:], state, testOrderFen))
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		signWechatHeaders(t, w.Header(), out, time.Now())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(out)
	}
}

func (e *env) fakeAlipay(t *testing.T) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form := r.PostForm
		if form.Get("app_id") != testAlipayApp || form.Get("sign_type") != "RSA2" ||
			verifySHA256(&appKey.PublicKey, signContent(form, "sign"), form.Get("sign")) != nil {
			_, _ = io.WriteString(w, `{"error_response":{"code":"40002","msg":"Invalid Arguments","sub_code":"isv.invalid-signature","sub_msg":"bad signature"}}`)
			return
		}
		var biz map[string]string
		_ = json.Unmarshal([]byte(form.Get("biz_content")), &biz)
		var key, inner string
		switch form.Get("method") {
		case "alipay.trade.precreate":
			if biz["total_amount"] != testOrderYuan || form.Get("notify_url") != "https://chat.example.com/payment/notify/alipay" {
				inner = `{"code":"40004","msg":"Business Failed","sub_code":"ACQ.INVALID_PARAMETER","sub_msg":"bad params"}`
			} else {
				inner = `{"code":"10000","msg":"Success","out_trade_no":"` + biz["out_trade_no"] + `","qr_code":"` + testQRAlipay + `"}`
			}
			key = "alipay_trade_precreate_response"
		case "alipay.trade.query":
			key = "alipay_trade_query_response"
			if state := e.answerFor(biz["out_trade_no"]); state == "" {
				inner = `{"code":"40004","msg":"Business Failed","sub_code":"ACQ.TRADE_NOT_EXIST","sub_msg":"交易不存在"}`
			} else {
				inner = `{"code":"10000","msg":"Success","trade_no":"2026111622001","out_trade_no":"` + biz["out_trade_no"] + `","trade_status":"` + state + `","total_amount":"` + testOrderYuan + `"}`
			}
		}
		// Alipay signs the raw JSON of the result object.
		_, _ = io.WriteString(w, `{"`+key+`":`+inner+`,"sign":"`+mustSign(t, aliPlatformKey, inner)+`"}`)
	}
}

func balance(t *testing.T, db *sql.DB, userID int64) float64 {
	t.Helper()
	var q float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = ?`, userID).Scan(&q); err != nil {
		t.Fatal(err)
	}
	return q
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// wechatNotification builds a signed, encrypted notification like WeChat Pay.
func wechatNotification(t *testing.T, orderID string, total int64, ts time.Time) (http.Header, []byte) {
	t.Helper()
	plain := fmt.Sprintf(`{"appid":"%s","mchid":"%s","out_trade_no":"%s","transaction_id":"4200000002","trade_state":"SUCCESS","amount":{"total":%d,"payer_total":%d,"currency":"CNY"}}`,
		testWechatApp, testMchID, orderID, total, total)
	block, _ := aes.NewCipher([]byte(testAPIv3Key))
	gcm, _ := cipher.NewGCM(block)
	nonce := "fdasflkja484" // 12 bytes
	ct := gcm.Seal(nil, []byte(nonce), []byte(plain), []byte("transaction"))
	body := []byte(fmt.Sprintf(`{"id":"EV-1","create_time":"2026-11-16T14:00:00+08:00","event_type":"TRANSACTION.SUCCESS","resource_type":"encrypt-resource","resource":{"algorithm":"AEAD_AES_256_GCM","ciphertext":"%s","associated_data":"transaction","original_type":"transaction","nonce":"%s"}}`,
		base64.StdEncoding.EncodeToString(ct), nonce))
	h := http.Header{}
	signWechatHeaders(t, h, body, ts)
	return h, body
}

func alipayNotification(t *testing.T, orderID, total, appID string) url.Values {
	t.Helper()
	form := url.Values{}
	form.Set("notify_time", "2026-11-16 14:00:00")
	form.Set("notify_type", "trade_status_sync")
	form.Set("notify_id", "ac05099524730693a8b330c5ecf72da9786")
	form.Set("app_id", appID)
	form.Set("charset", "utf-8")
	form.Set("version", "1.0")
	form.Set("trade_no", "2026111622001")
	form.Set("out_trade_no", orderID)
	form.Set("trade_status", "TRADE_SUCCESS")
	form.Set("total_amount", total)
	form.Set("subject", "ZMind 充值 10.00 元")
	form.Set("sign_type", "RSA2")
	form.Set("sign", mustSign(t, aliPlatformKey, signContent(form, "sign", "sign_type")))
	return form
}

func TestWechatOrderAndNotification(t *testing.T) {
	e := newEnv(t)
	order, err := CreateOrder(context.Background(), e.db, 1, TypeWechat, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	if order.QRURL != testQRWechat || !near(order.Quota, testOrderQuota) || order.State != StatePending {
		t.Fatalf("order: %+v", order)
	}
	stored, _ := getOrder(e.db, order.OrderID)
	if stored.QRURL != testQRWechat || stored.Amount != testOrderFen {
		t.Fatalf("stored order: %+v", stored)
	}

	// Forged notifications are rejected and credit nothing.
	h, body := wechatNotification(t, order.OrderID, testOrderFen, time.Now())
	badSig := h.Clone()
	badSig.Set("Wechatpay-Signature", base64.StdEncoding.EncodeToString(make([]byte, 256)))
	otherKey := h.Clone()
	otherKey.Set("Wechatpay-Serial", "PUB_KEY_ID_SOMEONE_ELSE")
	oldH, oldBody := wechatNotification(t, order.OrderID, testOrderFen, time.Now().Add(-10*time.Minute))
	wrongH, wrongBody := wechatNotification(t, order.OrderID, 1, time.Now()) // pays 0.01 for a 10.00 order
	for name, c := range map[string]struct {
		h    http.Header
		body []byte
	}{"bad signature": {badSig, body}, "other key": {otherKey, body}, "stale": {oldH, oldBody}, "wrong amount": {wrongH, wrongBody}} {
		if err := HandleWechatNotify(e.db, c.h, c.body); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
	if !near(balance(t, e.db, 1), testUserQuota) {
		t.Fatal("rejected notifications must not credit")
	}

	// The genuine notification credits once, even if delivered again.
	for i := 0; i < 3; i++ {
		if err := HandleWechatNotify(e.db, h, body); err != nil {
			t.Fatalf("delivery %d: %v", i+1, err)
		}
	}
	if got := balance(t, e.db, 1); !near(got, testUserQuota+testOrderQuota) {
		t.Fatalf("balance after payment: %v", got)
	}
	paid, _ := getOrder(e.db, order.OrderID)
	if paid.State != StatePaid || paid.TradeNo != "4200000002" || paid.PaidAt == "" {
		t.Fatalf("paid order: %+v", paid)
	}
}

func TestWechatNotifyEndpointAnswers(t *testing.T) {
	e := newEnv(t)
	order, err := CreateOrder(context.Background(), e.db, 1, TypeWechat, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	call := func(h http.Header, body []byte) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/payment/notify/wechatpay", strings.NewReader(string(body)))
		c.Request.Header = h
		c.Set("db", e.db)
		WechatNotifyAPI(c)
		return w.Code
	}
	h, body := wechatNotification(t, order.OrderID, testOrderFen, time.Now())
	bad := h.Clone()
	bad.Set("Wechatpay-Signature", "AAAA")
	if code := call(bad, body); code != http.StatusInternalServerError {
		t.Fatalf("forged notification must get an error status so it is not acknowledged: %d", code)
	}
	if code := call(h, body); code != http.StatusOK {
		t.Fatalf("genuine notification: %d", code)
	}
}

func TestAlipayOrderAndNotification(t *testing.T) {
	e := newEnv(t)
	order, err := CreateOrder(context.Background(), e.db, 2, TypeAlipay, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	if order.QRURL != testQRAlipay {
		t.Fatalf("qr: %s", order.QRURL)
	}

	good := alipayNotification(t, order.OrderID, testOrderYuan, testAlipayApp)
	tampered := alipayNotification(t, order.OrderID, testOrderYuan, testAlipayApp)
	tampered.Set("total_amount", "1000.00") // changed after signing
	otherApp := alipayNotification(t, order.OrderID, testOrderYuan, "2021999999999999")
	cheap := alipayNotification(t, order.OrderID, "0.01", testAlipayApp)
	for name, form := range map[string]url.Values{"tampered": tampered, "other app": otherApp, "wrong amount": cheap} {
		if err := HandleAlipayNotify(e.db, form); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
	if !near(balance(t, e.db, 2), testUserQuota) {
		t.Fatal("rejected notifications must not credit")
	}

	gin.SetMode(gin.TestMode)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/payment/notify/alipay", strings.NewReader(good.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Set("db", e.db)
		AlipayNotifyAPI(c)
		if w.Body.String() != "success" {
			t.Fatalf("delivery %d answered %q", i+1, w.Body.String())
		}
	}
	if got := balance(t, e.db, 2); !near(got, testUserQuota+testOrderQuota) {
		t.Fatalf("balance after payment (credited once): %v", got)
	}
}

func TestRecheckCreditsAMissedNotification(t *testing.T) {
	e := newEnv(t)
	wx, _ := CreateOrder(context.Background(), e.db, 1, TypeWechat, testOrderFen, "ZMind")
	ali, _ := CreateOrder(context.Background(), e.db, 3, TypeAlipay, testOrderFen, "ZMind") // carol has no quota row yet

	// Not paid yet.
	if paid, changed, err := Recheck(context.Background(), e.db, wx.OrderID); err != nil || paid || changed {
		t.Fatalf("unpaid wechat order: %v %v %v", paid, changed, err)
	}
	if paid, _, err := Recheck(context.Background(), e.db, ali.OrderID); err != nil || paid {
		t.Fatalf("unscanned alipay order: %v %v", paid, err)
	}

	e.answer(wx.OrderID, "SUCCESS")
	e.answer(ali.OrderID, "TRADE_SUCCESS")
	if paid, changed, err := Recheck(context.Background(), e.db, wx.OrderID); err != nil || !paid || !changed {
		t.Fatalf("paid wechat order: %v %v %v", paid, changed, err)
	}
	if paid, changed, err := Recheck(context.Background(), e.db, wx.OrderID); err != nil || !paid || changed {
		t.Fatalf("second recheck must not credit again: %v %v %v", paid, changed, err)
	}
	if paid, changed, err := Recheck(context.Background(), e.db, ali.OrderID); err != nil || !paid || !changed {
		t.Fatalf("paid alipay order: %v %v %v", paid, changed, err)
	}
	if !near(balance(t, e.db, 1), testUserQuota+testOrderQuota) || !near(balance(t, e.db, 3), testOrderQuota) {
		t.Fatalf("balances: %v %v", balance(t, e.db, 1), balance(t, e.db, 3))
	}
}

func TestConcurrentNotificationsCreditOnce(t *testing.T) {
	e := newEnv(t)
	order, _ := CreateOrder(context.Background(), e.db, 1, TypeWechat, testOrderFen, "ZMind")
	h, body := wechatNotification(t, order.OrderID, testOrderFen, time.Now())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = HandleWechatNotify(e.db, h, body)
		}()
	}
	wg.Wait()
	if got := balance(t, e.db, 1); !near(got, testUserQuota+testOrderQuota) {
		t.Fatalf("concurrent deliveries must credit exactly once: %v", got)
	}
}

func TestCreateOrderRules(t *testing.T) {
	e := newEnv(t)
	if _, err := CreateOrder(context.Background(), e.db, 1, "paypal", testOrderFen, ""); err != ErrMethodDisabled {
		t.Fatalf("unknown method: %v", err)
	}
	if _, err := CreateOrder(context.Background(), e.db, 1, TypeWechat, 50, ""); err == nil {
		t.Fatal("below the minimum must be refused")
	}
	if _, err := CreateOrder(context.Background(), e.db, 1, TypeWechat, 600000, ""); err == nil {
		t.Fatal("above the maximum must be refused")
	}
	conf := GetConfig()
	conf.Alipay.Enabled = false
	setConfig(conf)
	if _, err := CreateOrder(context.Background(), e.db, 1, TypeAlipay, testOrderFen, ""); err != ErrMethodDisabled {
		t.Fatalf("disabled method: %v", err)
	}
	if m := GetConfig().Methods(); len(m) != 1 || m[0] != TypeWechat {
		t.Fatalf("methods: %v", m)
	}
}

func TestCheckAPIOnlyShowsOwnOrders(t *testing.T) {
	e := newEnv(t)
	order, _ := CreateOrder(context.Background(), e.db, 1, TypeWechat, testOrderFen, "ZMind")
	gin.SetMode(gin.TestMode)
	check := func(user, agent string) map[string]interface{} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/payment/check/"+order.OrderID, nil)
		c.Params = gin.Params{{Key: "order", Value: order.OrderID}}
		c.Set("db", e.db)
		c.Set("user", user)
		c.Set("agent", agent)
		CheckAPI(c)
		var out map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	if out := check("bob", "token"); out["status"] != false {
		t.Fatalf("another user's order must not be visible: %v", out)
	}
	if out := check("alice", "api"); out["status"] != false {
		t.Fatalf("api keys cannot use payments: %v", out)
	}
	out := check("alice", "token")
	if out["status"] != true || out["order_state"] != false || out["remaining_time"].(float64) <= 0 {
		t.Fatalf("pending order: %v", out)
	}
	h, body := wechatNotification(t, order.OrderID, testOrderFen, time.Now())
	if err := HandleWechatNotify(e.db, h, body); err != nil {
		t.Fatal(err)
	}
	if out := check("alice", "token"); out["order_state"] != true {
		t.Fatalf("paid order: %v", out)
	}
}

func TestAmountParsing(t *testing.T) {
	ok := map[string]int64{"10": 1000, "10.5": 1050, "10.50": 1050, "0.01": 1, "1999.99": 199999}
	for in, want := range ok {
		if got, err := parseYuan(in); err != nil || got != want {
			t.Errorf("parseYuan(%q) = %d, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "-1", "1.234", "abc", "1.2.3", ".5"} {
		if _, err := parseYuan(bad); err == nil {
			t.Errorf("parseYuan(%q) must fail", bad)
		}
	}
	if formatYuan(1050) != "10.50" || formatYuan(1) != "0.01" || formatYuan(100000) != "1000.00" {
		t.Fatal("formatYuan")
	}
}

func TestAdminConfigNeverReturnsSecrets(t *testing.T) {
	testKeys(t)
	conf := Config{
		NotifyBase: "https://chat.example.com",
		Wechat:     WechatConfig{Enabled: true, AppID: testWechatApp, MchID: testMchID, SerialNo: "SN", PrivateKey: privatePEM(merchantKey), APIv3Key: testAPIv3Key, PublicKeyID: testPubKeyID, PublicKey: publicPEM(wechatPlatformKey)},
		Alipay:     AlipayConfig{Enabled: true, AppID: testAlipayApp, PrivateKey: bareBase64Private(appKey), AlipayPublicKey: bareBase64Public(aliPlatformKey)},
	}
	out, _ := json.Marshal(conf.Public())
	for _, secret := range []string{testAPIv3Key, bareBase64Private(appKey)[:40], "PRIVATE KEY"} {
		if strings.Contains(string(out), secret) {
			t.Fatalf("admin view leaks a secret: %s", out)
		}
	}
	if !conf.Public().Wechat.PrivateKeySet || !conf.Public().Wechat.Ready || !conf.Public().Alipay.Ready {
		t.Fatalf("flags: %s", out)
	}

	// Saving the form without re-entering secrets keeps them.
	update := conf
	update.Wechat.PrivateKey, update.Wechat.APIv3Key, update.Alipay.PrivateKey = "", "", ""
	update.Wechat.MchID = " 1900000002 "
	merged := mergeUpdate(conf, update)
	if merged.Wechat.PrivateKey != conf.Wechat.PrivateKey || merged.Wechat.APIv3Key != testAPIv3Key ||
		merged.Alipay.PrivateKey != conf.Alipay.PrivateKey || merged.Wechat.MchID != "1900000002" {
		t.Fatal("empty secret fields must keep the stored secrets")
	}
	if err := merged.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestConfigValidation(t *testing.T) {
	testKeys(t)
	base := Config{NotifyBase: "https://chat.example.com",
		Wechat: WechatConfig{Enabled: true, AppID: "a", MchID: "m", SerialNo: "s", PrivateKey: privatePEM(merchantKey), APIv3Key: testAPIv3Key, PublicKeyID: "p", PublicKey: publicPEM(wechatPlatformKey)}}
	if err := base.validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(c *Config){
		"http notify":   func(c *Config) { c.NotifyBase = "http://chat.example.com" },
		"short v3 key":  func(c *Config) { c.Wechat.APIv3Key = "short" },
		"bad priv key":  func(c *Config) { c.Wechat.PrivateKey = "not a key" },
		"bad pub key":   func(c *Config) { c.Wechat.PublicKey = publicPEM(wechatPlatformKey)[:60] },
		"missing appid": func(c *Config) { c.Wechat.AppID = "" },
		"alipay keys": func(c *Config) {
			c.Alipay = AlipayConfig{Enabled: true, AppID: "x", PrivateKey: "bad", AlipayPublicKey: "bad"}
		},
	}
	for name, mutate := range cases {
		c := base
		mutate(&c)
		if err := c.validate(); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	if (Config{}).validate() != nil {
		t.Fatal("an empty (disabled) configuration is valid")
	}
}

func TestSaveConfigRoundTripsThroughConfigFile(t *testing.T) {
	testKeys(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config", "config.yaml"), []byte("serve_static: true\nsecret: keep-me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd); viper.Reset(); setConfig(Config{}) })
	viper.Reset()
	viper.SetConfigFile("config/config.yaml")
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}

	conf := Config{NotifyBase: "https://chat.example.com", MinAmount: 2, MaxAmount: 999,
		Wechat: WechatConfig{Enabled: true, AppID: testWechatApp, MchID: testMchID, SerialNo: "SN1", PrivateKey: privatePEM(merchantKey),
			APIv3Key: testAPIv3Key, PublicKeyID: testPubKeyID, PublicKey: publicPEM(wechatPlatformKey)},
		Alipay: AlipayConfig{Enabled: true, AppID: testAlipayApp, PrivateKey: bareBase64Private(appKey), AlipayPublicKey: bareBase64Public(aliPlatformKey)}}
	if err := SaveConfig(conf); err != nil {
		t.Fatal(err)
	}

	// Read the file back from scratch.
	viper.Reset()
	viper.SetConfigFile("config/config.yaml")
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	var loaded Config
	if err := viper.UnmarshalKey("payment", &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.Wechat != conf.Wechat || loaded.Alipay != conf.Alipay || loaded.NotifyBase != conf.NotifyBase ||
		loaded.MinAmount != 2 || loaded.MaxAmount != 999 {
		t.Fatalf("config did not round-trip:\n%+v\n%+v", loaded, conf)
	}
	if viper.GetString("secret") != "keep-me" || !viper.GetBool("serve_static") {
		t.Fatal("other settings must be kept")
	}
	if got := loaded.notifyURL(TypeAlipay); got != "https://chat.example.com/api/payment/notify/alipay" {
		t.Fatalf("notify url with serve_static: %s", got)
	}
}

const (
	testXunhuWechatID     = "201906100001"
	testXunhuWechatSecret = "wechat-secret-0123456789abcdef"
	testXunhuAlipayID     = "201906100002"
	testXunhuAlipaySecret = "alipay-secret-0123456789abcdef"
	testXunhuQR           = "https://api.xunhupay.com/payments/wechat/qrcode?id=20191&nonce=abc"
	testXunhuPayURL       = "https://api.xunhupay.com/payments/wechat/index?id=20191"
)

// newXunhuEnv adds a fake 虎皮椒 API that checks our hashes.
func newXunhuEnv(t *testing.T) (*env, *httptest.Server) {
	t.Helper()
	e := newEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || r.Header.Get("Content-Type") != "application/json" {
			_, _ = io.WriteString(w, `{"errcode":400,"errmsg":"bad body"}`)
			return
		}
		secret := map[string]string{testXunhuWechatID: testXunhuWechatSecret, testXunhuAlipayID: testXunhuAlipaySecret}[req["appid"]]
		if secret == "" || !xunhuHashOK(req, secret) || req["nonce_str"] == "" || req["time"] == "" {
			_, _ = io.WriteString(w, `{"errcode":500,"errmsg":"invalid sign!"}`)
			return
		}
		var resp map[string]string
		switch r.URL.Path {
		case "/payment/do.html":
			if req["version"] != "1.1" || req["total_fee"] != testOrderYuan ||
				req["notify_url"] != "https://chat.example.com/payment/notify/xunhupay" || strings.Contains(req["title"], "%") {
				_, _ = io.WriteString(w, `{"errcode":400,"errmsg":"bad params"}`)
				return
			}
			resp = map[string]string{"openid": "2019081202", "url_qrcode": testXunhuQR, "url": testXunhuPayURL, "errcode": "0", "errmsg": "success!"}
		case "/payment/query.html":
			status := e.answerFor(req["out_trade_order"])
			if status == "" {
				status = "WP"
			}
			_, _ = io.WriteString(w, `{"errcode":0,"data":{"status":"`+status+`","open_order_id":"XH9001","total_fee":"`+testOrderYuan+`"},"errmsg":"success!","hash":"x"}`)
			return
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp["hash"] = xunhuHash(resp, secret)
		out, _ := json.Marshal(resp)
		_, _ = w.Write([]byte(strings.Replace(string(out), `"errcode":"0"`, `"errcode":0`, 1)))
	}))
	t.Cleanup(server.Close)

	conf := GetConfig()
	conf.Xunhu = XunhuConfig{Endpoint: server.URL, WechatEnabled: true, WechatAppID: testXunhuWechatID, WechatAppSecret: testXunhuWechatSecret,
		AlipayEnabled: true, AlipayAppID: testXunhuAlipayID, AlipayAppSecret: testXunhuAlipaySecret}
	setConfig(conf)
	return e, server
}

func signedXunhuForm(appID, secret, orderID, fee, status string) url.Values {
	params := map[string]string{
		"trade_order_id": orderID, "total_fee": fee, "transaction_id": "4200000088", "open_order_id": "XH9001",
		"order_title": "ZMind 充值 10.00 元", "status": status, "appid": appID,
		"time": strconv.FormatInt(time.Now().Unix(), 10), "nonce_str": "abcdef123456",
	}
	params["hash"] = xunhuHash(params, secret)
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	return form
}

func TestXunhuHashMatchesDocumentedAlgorithm(t *testing.T) {
	// md5("a=1&b=2&c=x" + "secret"): empty values and hash are skipped,
	// keys sorted.
	got := xunhuHash(map[string]string{"c": "x", "a": "1", "b": "2", "empty": "", "hash": "zzz"}, "secret")
	sum := md5.Sum([]byte("a=1&b=2&c=xsecret"))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash: %s", got)
	}
	if strings.ToLower(got) != got || len(got) != 32 {
		t.Fatal("hash must be 32 lowercase hex characters")
	}
}

func TestXunhuOrderAndNotification(t *testing.T) {
	e, _ := newXunhuEnv(t)
	order, err := CreateOrder(context.Background(), e.db, 1, TypeXunhuWechat, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	if order.QRURL != testXunhuQR || order.PayURL != testXunhuPayURL {
		t.Fatalf("order links: %+v", order)
	}
	created, _ := time.ParseInLocation(timeLayout, order.CreatedAt, time.Local)
	expires, _ := time.ParseInLocation(timeLayout, order.ExpiredAt, time.Local)
	if expires.Sub(created) != xunhuOrderLifetime {
		t.Fatalf("虎皮椒 QR codes last 5 minutes; order window %v", expires.Sub(created))
	}

	good := signedXunhuForm(testXunhuWechatID, testXunhuWechatSecret, order.OrderID, testOrderYuan, "OD")
	tampered := signedXunhuForm(testXunhuWechatID, testXunhuWechatSecret, order.OrderID, testOrderYuan, "OD")
	tampered.Set("total_fee", "1000.00")
	otherSecret := signedXunhuForm(testXunhuWechatID, "wrong-secret", order.OrderID, testOrderYuan, "OD")
	unknownApp := signedXunhuForm("999999", testXunhuWechatSecret, order.OrderID, testOrderYuan, "OD")
	cheap := signedXunhuForm(testXunhuWechatID, testXunhuWechatSecret, order.OrderID, "0.01", "OD")
	wrongChannel := signedXunhuForm(testXunhuAlipayID, testXunhuAlipaySecret, order.OrderID, testOrderYuan, "OD") // alipay channel, wechat order
	for name, form := range map[string]url.Values{"tampered": tampered, "wrong secret": otherSecret, "unknown app": unknownApp,
		"wrong amount": cheap, "wrong channel": wrongChannel} {
		if err := HandleXunhuNotify(e.db, form); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
	// A refund notification for this order credits nothing.
	if err := HandleXunhuNotify(e.db, signedXunhuForm(testXunhuWechatID, testXunhuWechatSecret, order.OrderID, testOrderYuan, "CD")); err != nil {
		t.Fatal(err)
	}
	if !near(balance(t, e.db, 1), testUserQuota) {
		t.Fatal("nothing may be credited before a valid paid notification")
	}

	gin.SetMode(gin.TestMode)
	for i := 0; i < 3; i++ {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/payment/notify/xunhupay", strings.NewReader(good.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Set("db", e.db)
		XunhuNotifyAPI(c)
		if w.Body.String() != "success" {
			t.Fatalf("delivery %d answered %q", i+1, w.Body.String())
		}
	}
	if got := balance(t, e.db, 1); !near(got, testUserQuota+testOrderQuota) {
		t.Fatalf("balance after payment (credited once): %v", got)
	}
	paid, _ := getOrder(e.db, order.OrderID)
	if paid.State != StatePaid || paid.TradeNo != "4200000088" {
		t.Fatalf("paid order: %+v", paid)
	}
}

func TestXunhuRecheckAndMethods(t *testing.T) {
	e, _ := newXunhuEnv(t)
	if m := GetConfig().Methods(); len(m) != 4 || m[2] != TypeXunhuWechat || m[3] != TypeXunhuAlipay {
		t.Fatalf("methods: %v", m)
	}
	order, err := CreateOrder(context.Background(), e.db, 2, TypeXunhuAlipay, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	if paid, _, err := Recheck(context.Background(), e.db, order.OrderID); err != nil || paid {
		t.Fatalf("waiting order: %v %v", paid, err)
	}
	e.answer(order.OrderID, "OD")
	if paid, changed, err := Recheck(context.Background(), e.db, order.OrderID); err != nil || !paid || !changed {
		t.Fatalf("paid order: %v %v %v", paid, changed, err)
	}
	if got := balance(t, e.db, 2); !near(got, testUserQuota+testOrderQuota) {
		t.Fatalf("balance: %v", got)
	}

	// Saving the form without re-entering the secrets keeps them; the
	// admin view never contains them.
	conf := GetConfig()
	update := conf
	update.Xunhu.WechatAppSecret, update.Xunhu.AlipayAppSecret = "", ""
	merged := mergeUpdate(conf, update)
	if merged.Xunhu.WechatAppSecret != testXunhuWechatSecret || merged.Xunhu.AlipayAppSecret != testXunhuAlipaySecret {
		t.Fatal("empty xunhupay secrets must keep the stored values")
	}
	out, _ := json.Marshal(conf.Public())
	if strings.Contains(string(out), testXunhuWechatSecret) || strings.Contains(string(out), testXunhuAlipaySecret) {
		t.Fatalf("admin view leaks a xunhupay secret: %s", out)
	}
	bad := conf
	bad.Xunhu.Endpoint = "http://api.xunhupay.com"
	if bad.validate() == nil {
		t.Fatal("a plain-http gateway must be rejected")
	}
}

// TestPaidTopUpPaysTheInviterOnce: bob (user 2) was invited by alice (user
// 1); bob's paid top-up gives alice a 10% rebate exactly once.
func TestPaidTopUpPaysTheInviterOnce(t *testing.T) {
	e := newEnv(t)
	viper.Set("affiliate", map[string]interface{}{"enabled": true, "commissionrate": 0.1})
	t.Cleanup(func() { viper.Set("affiliate", nil) })
	for _, stmt := range []string{
		`INSERT INTO affiliate_user (user_id, invite_code, inviter_id, created_at) VALUES (1, 'alicecod', 0, '2026-11-17 00:00:00')`,
		`INSERT INTO affiliate_user (user_id, invite_code, inviter_id, created_at) VALUES (2, 'bobcode1', 1, '2026-11-17 00:00:00')`,
	} {
		if _, err := e.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	order, err := CreateOrder(context.Background(), e.db, 2, TypeWechat, testOrderFen, "ZMind")
	if err != nil {
		t.Fatal(err)
	}
	h, body := wechatNotification(t, order.OrderID, testOrderFen, time.Now())
	for i := 0; i < 3; i++ {
		if err := HandleWechatNotify(e.db, h, body); err != nil {
			t.Fatal(err)
		}
	}
	var rebate, total int64
	if err := e.db.QueryRow(`SELECT balance, total FROM affiliate_user WHERE user_id = 1`).Scan(&rebate, &total); err != nil {
		t.Fatal(err)
	}
	if rebate != testOrderFen/10 || total != testOrderFen/10 {
		t.Fatalf("inviter rebate: balance %d total %d, want %d", rebate, total, testOrderFen/10)
	}
	if got := balance(t, e.db, 2); !near(got, testUserQuota+testOrderQuota) {
		t.Fatalf("invitee credited: %v", got)
	}
}

// When 虎皮椒 refuses an order (for example "您已欠费" when the merchant
// account is in arrears), the customer gets a plain message, the order is
// "failed" with the reason (not a pending order that later shows as
// expired), and the admin warning counts it.
func TestXunhuRefusedOrderIsFailed(t *testing.T) {
	e, _ := newXunhuEnv(t)
	_, err := CreateOrder(context.Background(), e.db, 1, TypeXunhuWechat, testOrderFen+100, "ZMind")
	if err != ErrProviderUnavailable {
		t.Fatalf("the customer gets the plain message, got %v", err)
	}
	var state, note string
	if err := e.db.QueryRow(`SELECT state, refund_note FROM payment_order ORDER BY created_at DESC LIMIT 1`).Scan(&state, &note); err != nil {
		t.Fatal(err)
	}
	if state != StateFailed || !strings.Contains(note, "bad params") {
		t.Fatalf("refused order: state %q, reason %q", state, note)
	}
	order := &Order{State: state, ExpiredAt: time.Now().Add(-time.Hour).Format(timeLayout)}
	if order.Expired(time.Now()) {
		t.Fatal("a failed order is not shown as expired")
	}
	if s := recentFailures(e.db, time.Now()); s.Count != 1 || !strings.Contains(s.Reason, "bad params") || s.LastAt == "" {
		t.Fatalf("admin warning: %+v", s)
	}
	if !near(balance(t, e.db, 1), testUserQuota) {
		t.Fatal("nothing is credited")
	}
}
