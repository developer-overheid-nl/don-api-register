// Package safehttp haalt door gebruikers opgegeven URL's op (oasUrl en externe
// $refs in een OAS) zonder dat interne adressen bereikbaar zijn: geen loopback,
// privénetwerken, link-local (cloud metadata), CGNAT of andere speciale ranges.
// Het adres wordt gecontroleerd op het moment van verbinden, dus ook na DNS en
// na elke redirect.
package safehttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

// ErrNotPublic betekent dat een adres niet publiek bereikbaar is.
var ErrNotPublic = errors.New("adres is niet publiek bereikbaar")

// AllowLoopback staat loopback toe. Alleen waar onder `go test`, zodat tests
// met httptest-servers blijven werken; in productie altijd false.
var AllowLoopback = testing.Testing()

var blocked = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"::/128", "::1/128", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23",
		"2001:db8::/32", "2002::/16", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// IsPublic geeft true als addr publiek routeerbaar is.
func IsPublic(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return false
	}
	for _, prefix := range blocked {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func allowed(addr netip.Addr) bool {
	if AllowLoopback && addr.Unmap().IsLoopback() {
		return true
	}
	return IsPublic(addr)
}

func control(_, address string, _ syscall.RawConn) error {
	addrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotPublic, address)
	}
	if !allowed(addrPort.Addr()) {
		return fmt.Errorf("%w: %s", ErrNotPublic, addrPort.Addr())
	}
	return nil
}

// NewClient geeft een http.Client die alleen met publieke adressen verbindt,
// geen proxy gebruikt en alleen http(s)-redirects volgt (hooguit 5).
func NewClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: control}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("meer dan 5 redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("redirect naar %s:// is niet toegestaan", req.URL.Scheme)
			}
			return nil
		},
	}
}

// Client is de gedeelde client voor door gebruikers opgegeven URL's.
var Client = NewClient(60 * time.Second)
