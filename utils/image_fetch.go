package utils

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// Pictures given as links in a message are downloaded by the server (to
// send them to Claude, and to count them for billing). The download used to
// have no time limit, no size limit and no status check, and could reach
// the server's own network: a dead link turned an error page into a broken
// "image" and failed the request (and the next turns of the conversation).

const (
	maxImageBytes   = 20 << 20
	imageFetchLimit = 15 * time.Second
)

var errPrivateAddress = errors.New("the address is not public")

// allowPrivateImages lets tests use a local server.
var allowPrivateImages = false

// publicOnly refuses connections to loopback, private, link-local and other
// non-public addresses (also after a redirect or a DNS answer that points
// inside).
func publicOnly(network, address string, _ syscall.RawConn) error {
	if allowPrivateImages {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return errPrivateAddress
	}
	for _, n := range nonPublicNets {
		if n.Contains(ip) {
			return errPrivateAddress
		}
	}
	return nil
}

// nonPublicNets are ranges the checks above miss (19.71): shared address
// space used inside clouds (Alibaba Cloud's metadata is 100.100.100.200),
// benchmark networks, "this network" and the IPv4 addresses mapped into
// NAT64.
var nonPublicNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, s := range []string{"100.64.0.0/10", "198.18.0.0/15", "0.0.0.0/8", "192.0.0.0/24", "64:ff9b::/96"} {
		if _, n, err := net.ParseCIDR(s); err == nil {
			out = append(out, n)
		}
	}
	return out
}()

var imageClient = &http.Client{
	Timeout: imageFetchLimit,
	Transport: &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, Control: publicOnly}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: imageFetchLimit,
		MaxIdleConnsPerHost:   4,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

// FetchImage downloads a picture from a public link: at most 20 MB, within
// 15 seconds, only a successful answer that is a picture.
func FetchImage(url string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), imageFetchLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; CoAI image fetch)")
	res, err := imageClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("the link answered %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxImageBytes {
		return nil, "", errors.New("the picture is larger than 20 MB")
	}
	kind := strings.ToLower(strings.TrimSpace(strings.SplitN(res.Header.Get("Content-Type"), ";", 2)[0]))
	if !strings.HasPrefix(kind, "image/") {
		kind = http.DetectContentType(data)
		if !strings.HasPrefix(kind, "image/") {
			return nil, "", fmt.Errorf("the link is not a picture (%s)", kind)
		}
	}
	return data, kind, nil
}
