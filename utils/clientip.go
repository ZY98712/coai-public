package utils

import (
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// The address of the person making a request (rate limits, wrong-key
// blocks, sub-key IP allow lists, anonymous limits, logs).
//
// Requests reach the program through Cloudflare and the server's nginx, so
// the connection itself comes from nginx and the user's address is in
// X-Forwarded-For. Gin used to take the leftmost address of that header,
// which is whatever the client wrote there: anyone could pick their own
// address. Now the header is read from the right, only past the hops this
// site controls or trusts (the server's own network, then Cloudflare), and
// the first other address is the user's. Addresses a client put in the
// header itself are left of the ones Cloudflare and nginx added, so they
// are never reached. A request that does not come from a trusted hop (some
// other machine connecting directly) is known only by its connection.

// cloudflareRanges: https://www.cloudflare.com/ips-v4 and /ips-v6 (read
// 2026-11-20). More ranges can be added with "trusted_proxies" in
// config.yaml.
var cloudflareRanges = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

// localRanges: the server itself and its private networks (nginx reaches
// the program over a Docker network).
var localRanges = []string{
	"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10",
	"::1/128", "fc00::/7", "fe80::/10",
}

type ipRanges []*net.IPNet

func parseRanges(list []string) ipRanges {
	var out ipRanges
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			if ip := net.ParseIP(s); ip != nil {
				if ip.To4() != nil {
					s += "/32"
				} else {
					s += "/128"
				}
			}
		}
		if _, n, err := net.ParseCIDR(s); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (r ipRanges) contains(ip net.IP) bool {
	for _, n := range r {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

var (
	rangesOnce sync.Once
	localNets  ipRanges // the server and the extra trusted proxies
	cfNets     ipRanges
)

func loadRanges() {
	rangesOnce.Do(func() {
		localNets = parseRanges(append(append([]string{}, localRanges...), viper.GetStringSlice("trusted_proxies")...))
		cfNets = parseRanges(cloudflareRanges)
	})
}

func parseIP(s string) net.IP {
	s = strings.TrimSpace(s)
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[]")
	return net.ParseIP(s)
}

// RealClientIP works out the user's address from the connection's address
// and the forwarding headers (see above).
func RealClientIP(remoteAddr string, header http.Header) string {
	loadRanges()
	peer := parseIP(remoteAddr)
	if peer == nil {
		return remoteAddr
	}
	if !localNets.contains(peer) {
		// a direct connection: its own address, whatever the headers say
		return peer.String()
	}

	// the hops, nearest last, from X-Forwarded-For as received. X-Real-IP
	// is not read (19.70): Caddy passes it through as the client sent it,
	// so anyone could choose the address the site saw (per-IP limits,
	// key IP lists, the sign-up gift)
	var hops []net.IP
	for _, part := range strings.Split(header.Get("X-Forwarded-For"), ",") {
		if ip := parseIP(part); ip != nil {
			hops = append(hops, ip)
		}
	}

	viaCloudflare := false
	for i := len(hops) - 1; i >= 0; i-- {
		ip := hops[i]
		if localNets.contains(ip) {
			continue
		}
		if cfNets.contains(ip) {
			viaCloudflare = true
			continue
		}
		return ip.String()
	}
	// nothing left of Cloudflare in the header (nginx kept only Cloudflare's
	// address): Cloudflare's own header names the user
	if viaCloudflare {
		if ip := parseIP(header.Get("CF-Connecting-IP")); ip != nil {
			return ip.String()
		}
		return hops[len(hops)-1].String()
	}
	return peer.String()
}

// UseRealClientIP makes c.ClientIP() return the address found by
// RealClientIP everywhere: the request's address is set to it before any
// handler runs, and gin no longer reads the forwarding headers itself.
// (With serve_static a request passes through the engine twice; the second
// pass finds the address already set, which is not a trusted hop, and
// keeps it.)
func UseRealClientIP(engine *gin.Engine) {
	_ = engine.SetTrustedProxies(nil)
	engine.Use(func(c *gin.Context) {
		ip := RealClientIP(c.Request.RemoteAddr, c.Request.Header)
		c.Request.RemoteAddr = net.JoinHostPort(ip, "0")
		c.Request.Header.Del("X-Forwarded-For")
		c.Request.Header.Del("X-Real-IP")
		c.Next()
	})
}
