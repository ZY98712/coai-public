// Package payment implements top-ups through official WeChat Pay (Native,
// API v3) and Alipay (当面付 / face-to-face precreate) merchant accounts.
// A user creates an order, pays by scanning a QR code, and the provider's
// signed notification (or an order query) credits the points exactly once.
package payment

import (
	"chat/utils"
	"strings"
	"sync"

	"github.com/spf13/viper"
)

const (
	// PointsPerYuan is the site's exchange rate (1 yuan = 10 points).
	PointsPerYuan = 10

	TypeWechat = "wechatpay"
	TypeAlipay = "alipay"

	defaultMinAmount = 1    // yuan
	defaultMaxAmount = 5000 // yuan

	defaultWechatAPIBase = "https://api.mch.weixin.qq.com"
	defaultAlipayGateway = "https://openapi.alipay.com/gateway.do"
)

// WechatConfig is a WeChat Pay merchant using API v3 with the WeChat Pay
// public key (公钥模式) to verify responses and notifications.
type WechatConfig struct {
	Enabled     bool   `json:"enabled" mapstructure:"enabled" yaml:"enabled"`
	AppID       string `json:"app_id" mapstructure:"appid" yaml:"appid"`
	MchID       string `json:"mch_id" mapstructure:"mchid" yaml:"mchid"`
	SerialNo    string `json:"serial_no" mapstructure:"serialno" yaml:"serialno"`           // merchant API certificate serial number
	PrivateKey  string `json:"private_key" mapstructure:"privatekey" yaml:"privatekey"`     // apiclient_key.pem (secret)
	APIv3Key    string `json:"apiv3_key" mapstructure:"apiv3key" yaml:"apiv3key"`           // 32-byte APIv3 key (secret)
	PublicKeyID string `json:"public_key_id" mapstructure:"publickeyid" yaml:"publickeyid"` // PUB_KEY_ID_...
	PublicKey   string `json:"public_key" mapstructure:"publickey" yaml:"publickey"`        // WeChat Pay public key PEM
	APIBase     string `json:"-" mapstructure:"apibase" yaml:"apibase,omitempty"`
}

// AlipayConfig is an Alipay open-platform app signed up for 当面付.
type AlipayConfig struct {
	Enabled         bool   `json:"enabled" mapstructure:"enabled" yaml:"enabled"`
	AppID           string `json:"app_id" mapstructure:"appid" yaml:"appid"`
	PrivateKey      string `json:"private_key" mapstructure:"privatekey" yaml:"privatekey"`                 // app private key, RSA2 (secret)
	AlipayPublicKey string `json:"alipay_public_key" mapstructure:"alipaypublickey" yaml:"alipaypublickey"` // Alipay public key
	Gateway         string `json:"-" mapstructure:"gateway" yaml:"gateway,omitempty"`
}

// Config is stored under the "payment" key of config.yaml. NotifyBase is
// the public site address the providers call back, e.g.
// https://chat.zmindai.com (the /api prefix is added when serve_static is on).
type Config struct {
	NotifyBase string       `json:"notify_base" mapstructure:"notifybase" yaml:"notifybase"`
	MinAmount  float64      `json:"min_amount" mapstructure:"minamount" yaml:"minamount"`
	MaxAmount  float64      `json:"max_amount" mapstructure:"maxamount" yaml:"maxamount"`
	Wechat     WechatConfig `json:"wechat" mapstructure:"wechat" yaml:"wechat"`
	Alipay     AlipayConfig `json:"alipay" mapstructure:"alipay" yaml:"alipay"`
	Xunhu      XunhuConfig  `json:"xunhupay" mapstructure:"xunhupay" yaml:"xunhupay"`
}

var (
	configMu sync.RWMutex
	current  *Config
)

// GetConfig returns a copy of the payment configuration.
func GetConfig() Config {
	configMu.RLock()
	if current != nil {
		defer configMu.RUnlock()
		return *current
	}
	configMu.RUnlock()

	configMu.Lock()
	defer configMu.Unlock()
	if current == nil {
		conf := &Config{}
		_ = viper.UnmarshalKey("payment", conf)
		current = conf
	}
	return *current
}

func setConfig(conf Config) {
	configMu.Lock()
	defer configMu.Unlock()
	current = &conf
}

func (c Config) minAmount() float64 {
	if c.MinAmount > 0 {
		return c.MinAmount
	}
	return defaultMinAmount
}

func (c Config) maxAmount() float64 {
	if c.MaxAmount > 0 {
		return c.MaxAmount
	}
	return defaultMaxAmount
}

func (w WechatConfig) apiBase() string {
	if base := strings.TrimSuffix(strings.TrimSpace(w.APIBase), "/"); base != "" {
		return base
	}
	return defaultWechatAPIBase
}

func (a AlipayConfig) gateway() string {
	if gw := strings.TrimSpace(a.Gateway); gw != "" {
		return gw
	}
	return defaultAlipayGateway
}

// Ready reports whether every field the method needs is filled in.
func (w WechatConfig) Ready() bool {
	return w.Enabled && w.AppID != "" && w.MchID != "" && w.SerialNo != "" &&
		w.PrivateKey != "" && len(w.APIv3Key) == 32 && w.PublicKeyID != "" && w.PublicKey != ""
}

func (a AlipayConfig) Ready() bool {
	return a.Enabled && a.AppID != "" && a.PrivateKey != "" && a.AlipayPublicKey != ""
}

// Methods lists the payment types users can choose.
func (c Config) Methods() []string {
	methods := make([]string, 0, 2)
	if c.Wechat.Ready() {
		methods = append(methods, TypeWechat)
	}
	if c.Alipay.Ready() {
		methods = append(methods, TypeAlipay)
	}
	if c.Xunhu.WechatReady() {
		methods = append(methods, TypeXunhuWechat)
	}
	if c.Xunhu.AlipayReady() {
		methods = append(methods, TypeXunhuAlipay)
	}
	return methods
}

// notifyURL is the callback address for a payment type.
func (c Config) notifyURL(payType string) string {
	base := strings.TrimSuffix(strings.TrimSpace(c.NotifyBase), "/")
	prefix := ""
	if viper.GetBool("serve_static") {
		prefix = "/api"
	}
	return base + prefix + "/payment/notify/" + payType
}

// Public is the configuration shown in the admin panel: secrets are never
// sent back, only whether they are set.
type Public struct {
	NotifyBase string       `json:"notify_base"`
	MinAmount  float64      `json:"min_amount"`
	MaxAmount  float64      `json:"max_amount"`
	Wechat     PublicWechat `json:"wechat"`
	Alipay     PublicAlipay `json:"alipay"`
	Xunhu      PublicXunhu  `json:"xunhupay"`
}

type PublicXunhu struct {
	Endpoint        string `json:"endpoint"`
	WechatEnabled   bool   `json:"wechat_enabled"`
	WechatAppID     string `json:"wechat_app_id"`
	WechatSecretSet bool   `json:"wechat_secret_set"`
	WechatReady     bool   `json:"wechat_ready"`
	AlipayEnabled   bool   `json:"alipay_enabled"`
	AlipayAppID     string `json:"alipay_app_id"`
	AlipaySecretSet bool   `json:"alipay_secret_set"`
	AlipayReady     bool   `json:"alipay_ready"`
}

type PublicWechat struct {
	Enabled       bool   `json:"enabled"`
	AppID         string `json:"app_id"`
	MchID         string `json:"mch_id"`
	SerialNo      string `json:"serial_no"`
	PublicKeyID   string `json:"public_key_id"`
	PublicKey     string `json:"public_key"`
	PrivateKeySet bool   `json:"private_key_set"`
	APIv3KeySet   bool   `json:"apiv3_key_set"`
	Ready         bool   `json:"ready"`
}

type PublicAlipay struct {
	Enabled         bool   `json:"enabled"`
	AppID           string `json:"app_id"`
	AlipayPublicKey string `json:"alipay_public_key"`
	PrivateKeySet   bool   `json:"private_key_set"`
	Ready           bool   `json:"ready"`
}

func (c Config) Public() Public {
	return Public{
		NotifyBase: c.NotifyBase,
		MinAmount:  c.minAmount(),
		MaxAmount:  c.maxAmount(),
		Wechat: PublicWechat{
			Enabled: c.Wechat.Enabled, AppID: c.Wechat.AppID, MchID: c.Wechat.MchID,
			SerialNo: c.Wechat.SerialNo, PublicKeyID: c.Wechat.PublicKeyID, PublicKey: c.Wechat.PublicKey,
			PrivateKeySet: c.Wechat.PrivateKey != "", APIv3KeySet: c.Wechat.APIv3Key != "",
			Ready: c.Wechat.Ready(),
		},
		Alipay: PublicAlipay{
			Enabled: c.Alipay.Enabled, AppID: c.Alipay.AppID, AlipayPublicKey: c.Alipay.AlipayPublicKey,
			PrivateKeySet: c.Alipay.PrivateKey != "", Ready: c.Alipay.Ready(),
		},
		Xunhu: PublicXunhu{
			Endpoint:      c.Xunhu.endpoint(),
			WechatEnabled: c.Xunhu.WechatEnabled, WechatAppID: c.Xunhu.WechatAppID,
			WechatSecretSet: c.Xunhu.WechatAppSecret != "", WechatReady: c.Xunhu.WechatReady(),
			AlipayEnabled: c.Xunhu.AlipayEnabled, AlipayAppID: c.Xunhu.AlipayAppID,
			AlipaySecretSet: c.Xunhu.AlipayAppSecret != "", AlipayReady: c.Xunhu.AlipayReady(),
		},
	}
}

// mergeUpdate applies an admin update: empty secret fields keep the stored
// value, so secrets never have to be sent back to the browser.
func mergeUpdate(old, update Config) Config {
	trim := func(s *string) { *s = strings.TrimSpace(*s) }
	for _, s := range []*string{&update.NotifyBase, &update.Wechat.AppID, &update.Wechat.MchID,
		&update.Wechat.SerialNo, &update.Wechat.APIv3Key, &update.Wechat.PublicKeyID, &update.Wechat.PublicKey,
		&update.Wechat.PrivateKey, &update.Alipay.AppID, &update.Alipay.PrivateKey, &update.Alipay.AlipayPublicKey,
		&update.Xunhu.Endpoint, &update.Xunhu.WechatAppID, &update.Xunhu.WechatAppSecret,
		&update.Xunhu.AlipayAppID, &update.Xunhu.AlipayAppSecret} {
		trim(s)
	}
	update.Wechat.APIBase = old.Wechat.APIBase
	update.Alipay.Gateway = old.Alipay.Gateway
	if update.Wechat.PrivateKey == "" {
		update.Wechat.PrivateKey = old.Wechat.PrivateKey
	}
	if update.Wechat.APIv3Key == "" {
		update.Wechat.APIv3Key = old.Wechat.APIv3Key
	}
	if update.Alipay.PrivateKey == "" {
		update.Alipay.PrivateKey = old.Alipay.PrivateKey
	}
	if update.Xunhu.WechatAppSecret == "" {
		update.Xunhu.WechatAppSecret = old.Xunhu.WechatAppSecret
	}
	if update.Xunhu.AlipayAppSecret == "" {
		update.Xunhu.AlipayAppSecret = old.Xunhu.AlipayAppSecret
	}
	return update
}

// SaveConfig validates, stores and applies a new configuration.
func SaveConfig(conf Config) error {
	if err := conf.validate(); err != nil {
		return err
	}
	if err := utils.SaveConfig("payment", conf); err != nil {
		return err
	}
	setConfig(conf)
	return nil
}
