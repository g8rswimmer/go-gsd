package worker

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"
)

// deliveryTimeout bounds one delivery attempt.
const deliveryTimeout = 10 * time.Second

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// blockedAddress says whether outbound webhooks may not connect to ip: private,
// loopback, link-local (including the cloud metadata address), and similar
// internal ranges. Without this a project admin could aim a webhook at
// services inside the network that run the server.
func blockedAddress(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || cgnat.Contains(ip)
}

// NewClient builds the HTTP client webhooks are sent with. The address check
// runs on the connection about to be made, after name resolution, so a name
// that resolves to an internal address (or changes to one) is refused too.
// Redirects are not followed, and proxies are ignored.
func NewClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("unexpected address %q", address)
			}
			if !allowPrivate && blockedAddress(ip) {
				return errors.New("the address is on a private or internal network; webhooks to those are not allowed (set GSD_WEBHOOK_ALLOW_PRIVATE=true to permit them)")
			}
			return nil
		},
	}
	return &http.Client{
		Timeout: deliveryTimeout,
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         dialer.DialContext,
			TLSHandshakeTimeout: 5 * time.Second,
			DisableKeepAlives:   true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
