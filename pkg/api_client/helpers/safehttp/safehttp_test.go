package safehttp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestIsPublic(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false,
		"::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "fd00::1": false, "fe80::1": false,
		"8.8.8.8": true, "145.21.0.1": true, "::ffff:8.8.8.8": true, "2a00:1450:4001::1": true,
	}
	for address, want := range cases {
		if got := IsPublic(netip.MustParseAddr(address)); got != want {
			t.Errorf("IsPublic(%s) = %v, want %v", address, got, want)
		}
	}
}

func TestClientRefusesLoopbackOutsideTests(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++ }))
	defer server.Close()

	AllowLoopback = false
	t.Cleanup(func() { AllowLoopback = true })

	for _, target := range []string{server.URL, "http://localhost:" + server.URL[len("http://127.0.0.1:"):]} {
		_, err := NewClient(0).Get(target)
		if !errors.Is(err, ErrNotPublic) {
			t.Fatalf("GET %s: verwacht ErrNotPublic, kreeg %v", target, err)
		}
	}
	if hits != 0 {
		t.Fatalf("server is %d keer bereikt", hits)
	}
}

func TestClientChecksRedirectTarget(t *testing.T) {
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	defer redirect.Close()
	if _, err := NewClient(0).Get(redirect.URL); err == nil {
		t.Fatal("verwacht een fout bij een redirect naar file://")
	}
}
