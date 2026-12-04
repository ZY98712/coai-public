package utils

import "net"

// IPBucket is the address counted by per-address limits: an IPv4 address
// as is, an IPv6 address by its /64 (19.71: every IPv6 user has a whole /64
// and could rotate addresses for new sign-up gifts and throttle budget).
func IPBucket(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() != nil {
		return ip
	}
	return parsed.Mask(net.CIDRMask(64, 128)).String() + "/64"
}
