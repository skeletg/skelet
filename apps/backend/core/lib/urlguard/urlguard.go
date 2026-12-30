// Package urlguard is the SSRF guard for outbound HTTP to admin-supplied URLs - webhook targets, remote-provider endpoints, flow and destination callbacks Two layers, both required: ValidateTargetURL runs at create and update time for friendly admin errors, and SafeTransport guards at dial time against the ACTUAL resolved IP, so a hostname that passes validation and is later re-pointed at an internal address still fails at connect allowPrivate, wired to APP_ENV=development, disables the IP-range checks so local-dev callbacks against localhost keep working - scheme and shape validation always apply
package urlguard

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Rejects URLs that aren't plain http(s) endpoints, or whose host resolves to a private, loopback, link-local or otherwise non-global address
func ValidateTargetURL(raw string, allowPrivate bool) error {
	u, err := CheckShape(raw)
	if err != nil {
		return err
	}
	host := u.Hostname()
	refused := DisallowedIP
	if allowPrivate {
		refused = alwaysDisallowed
	}
	if ip := net.ParseIP(host); ip != nil {
		if refused(ip) {
			return apperr.Invalid("target url must not point at a private or internal address")
		}
		return nil
	}
	// Best-effort resolution at save time - the dial-time guard is authoritative, so an NXDOMAIN here passes and an admin can register an endpoint before its DNS record exists
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil
	}
	if slices.ContainsFunc(ips, refused) {
		return apperr.Invalid("target url must not resolve to a private or internal address")
	}
	return nil
}

// CheckShape is ValidateTargetURL without the DNS lookup - for a request about to go out through SafeTransport, whose dial-time check already covers the address
func CheckShape(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, apperr.Invalidf("invalid target url: %s", apperr.Quote(err))
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, apperr.Invalid("target url must use http or https")
	}
	if u.Hostname() == "" {
		return nil, apperr.Invalid("target url must include a host")
	}
	if u.User != nil {
		return nil, apperr.Invalid("target url must not include credentials")
	}
	return u, nil
}

// AllowPrivateFromEnv is the one policy for outbound calls an operator configures - ALLOW_PRIVATE_WEBHOOK_TARGETS wins, else only development reaches private addresses
func AllowPrivateFromEnv() bool {
	if v := os.Getenv("ALLOW_PRIVATE_WEBHOOK_TARGETS"); v != "" {
		b, err := strconv.ParseBool(v)
		return err == nil && b
	}
	return os.Getenv("APP_ENV") == "development"
}

// An *http.Transport cloned from the default, whose dialer refuses connections to non-global addresses - checking the resolved IP at connect time closes the DNS-rebinding gap that save-time validation leaves
func SafeTransport(allowPrivate bool) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	refused := DisallowedIP
	if allowPrivate {
		refused = alwaysDisallowed
	}
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("guarded dial: %w", err)
			}
			ip := net.ParseIP(host)
			if ip == nil || refused(ip) {
				return apperr.Invalid("target resolves to a private or internal address")
			}
			return nil
		},
	}
	t.DialContext = dialer.DialContext
	return t
}

// Carrier-grade NAT space reads as global unicast, but Tailscale and many cloud networks put internal services there
var sharedAddressSpace = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// What stays refused even in development - link-local holds the cloud metadata endpoint, and no local callback lives there
func alwaysDisallowed(ip net.IP) bool {
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

// Anything other than a global unicast address - loopback, RFC1918 and ULA private ranges, carrier-grade NAT, link-local including the 169.254.169.254 cloud metadata address, multicast, unspecified and broadcast all refuse
func DisallowedIP(ip net.IP) bool {
	return !ip.IsGlobalUnicast() || ip.IsPrivate() || sharedAddressSpace.Contains(ip)
}
