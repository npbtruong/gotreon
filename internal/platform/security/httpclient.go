package security

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

var errPrivateAddress = errors.New("địa chỉ nội bộ không được phép")

// PublicHTTPClient is used for every URL supplied by a user (webhooks, RSS
// import). The address check runs after DNS resolution, right before connecting,
// so neither redirects nor DNS rebinding can reach the internal network.
func PublicHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !allowPrivate {
		dialer.ControlContext = func(_ context.Context, _, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			ip := ap.Addr().Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || sharedRange.Contains(ip) {
				return errPrivateAddress
			}
			return nil
		}
	}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second}}
}

var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// IsHTTPURL accepts absolute http(s) URLs only.
func IsHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}
