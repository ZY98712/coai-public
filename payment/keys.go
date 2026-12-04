package payment

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var spaceRe = regexp.MustCompile(`\s+`)

// pemBlock accepts a PEM text or bare base64 (as Alipay's key tool prints
// it) and returns the DER bytes.
func pemBlock(text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("empty key")
	}
	if strings.Contains(text, "-----BEGIN") {
		block, _ := pem.Decode([]byte(text))
		if block == nil {
			return nil, errors.New("invalid PEM")
		}
		return block.Bytes, nil
	}
	der, err := base64.StdEncoding.DecodeString(spaceRe.ReplaceAllString(text, ""))
	if err != nil {
		return nil, errors.New("key is neither PEM nor base64")
	}
	return der, nil
}

// parsePrivateKey reads an RSA private key in PKCS#8 or PKCS#1 form.
func parsePrivateKey(text string) (*rsa.PrivateKey, error) {
	der, err := pemBlock(text)
	if err != nil {
		return nil, err
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("private key is not RSA")
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("cannot parse RSA private key")
}

// parsePublicKey reads an RSA public key (PKIX or PKCS#1) or the public key
// of an X.509 certificate.
func parsePublicKey(text string) (*rsa.PublicKey, error) {
	der, err := pemBlock(text)
	if err != nil {
		return nil, err
	}
	if key, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("public key is not RSA")
	}
	if key, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return key, nil
	}
	if cert, err := x509.ParseCertificate(der); err == nil {
		if rsaKey, ok := cert.PublicKey.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
	}
	return nil, errors.New("cannot parse RSA public key")
}

func signSHA256(key *rsa.PrivateKey, message string) (string, error) {
	sum := sha256.Sum256([]byte(message))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func verifySHA256(key *rsa.PublicKey, message, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return errors.New("signature is not base64")
	}
	sum := sha256.Sum256([]byte(message))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return errors.New("signature does not match")
	}
	return nil
}

// validate checks that every enabled method has usable settings.
func (c Config) validate() error {
	if c.Wechat.Enabled || c.Alipay.Enabled || c.Xunhu.WechatEnabled || c.Xunhu.AlipayEnabled {
		u, err := url.Parse(strings.TrimSpace(c.NotifyBase))
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("notify base must be the site's https address, for example https://chat.zmindai.com")
		}
	}
	if c.MinAmount < 0 || c.MaxAmount < 0 || (c.MaxAmount > 0 && c.minAmount() > c.MaxAmount) {
		return errors.New("invalid amount limits")
	}
	if c.Wechat.Enabled {
		w := c.Wechat
		if w.AppID == "" || w.MchID == "" || w.SerialNo == "" || w.PublicKeyID == "" {
			return errors.New("wechat pay: app id, merchant id, certificate serial number and public key id are required")
		}
		if len(w.APIv3Key) != 32 {
			return errors.New("wechat pay: the APIv3 key must be 32 characters")
		}
		if _, err := parsePrivateKey(w.PrivateKey); err != nil {
			return fmt.Errorf("wechat pay merchant private key: %w", err)
		}
		if _, err := parsePublicKey(w.PublicKey); err != nil {
			return fmt.Errorf("wechat pay public key: %w", err)
		}
	}
	if x := c.Xunhu; x.WechatEnabled || x.AlipayEnabled {
		if e := strings.TrimSpace(x.Endpoint); e != "" {
			if u, err := url.Parse(e); err != nil || u.Scheme != "https" || u.Host == "" {
				return errors.New("xunhupay: the gateway must be an https address")
			}
		}
		if x.WechatEnabled && (x.WechatAppID == "" || x.WechatAppSecret == "") {
			return errors.New("xunhupay wechat: APPID and APPSECRET are required")
		}
		if x.AlipayEnabled && (x.AlipayAppID == "" || x.AlipayAppSecret == "") {
			return errors.New("xunhupay alipay: APPID and APPSECRET are required")
		}
	}
	if c.Alipay.Enabled {
		a := c.Alipay
		if a.AppID == "" {
			return errors.New("alipay: app id is required")
		}
		if _, err := parsePrivateKey(a.PrivateKey); err != nil {
			return fmt.Errorf("alipay app private key: %w", err)
		}
		if _, err := parsePublicKey(a.AlipayPublicKey); err != nil {
			return fmt.Errorf("alipay public key: %w", err)
		}
	}
	return nil
}
