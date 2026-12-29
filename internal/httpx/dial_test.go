// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package httpx_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/httpx"
)

// errNoLoopback is what refusesLoopback refuses a loopback address with.
var errNoLoopback = errors.New("loopback refused")

// refusesLoopback is a dial check that refuses this machine's own
// addresses, noting each address it was asked of.
func refusesLoopback(asked *[]netip.Addr) func(netip.Addr) error {
	return func(address netip.Addr) error {
		*asked = append(*asked, address)
		if address.IsLoopback() {
			return errNoLoopback
		}

		return nil
	}
}

// answering is a plain http server on this machine, counting the requests
// it was sent.
func answering(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var heard atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		heard.Add(1)
		writer.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	return server, &heard
}

// getChecked sends a GET for address through transport, its connections
// checked by check, and is what came of it.
func getChecked(
	t *testing.T, transport http.RoundTripper, address string, check func(netip.Addr) error,
) (*http.Response, error) {
	t.Helper()

	target, err := url.Parse(address)
	if err != nil {
		t.Fatalf("reading %s: %v", address, err)
	}

	ctx := httpx.CheckingDials(t.Context(), target, check)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		t.Fatalf("asking for %s: %v", address, err)
	}

	//nolint:wrapcheck // the test reads the transport's own error.
	return httpx.ClientOver(transport, 5*time.Second).Do(request)
}

func TestCheckedRefusesAConnectionItsCheckRefuses(t *testing.T) {
	t.Parallel()

	// Arrange
	server, heard := answering(t)

	var asked []netip.Addr

	// Act
	response, err := getChecked(t, httpx.Checked(&http.Transport{}), server.URL, refusesLoopback(&asked))

	// Assert
	if err == nil {
		_ = response.Body.Close()
	}

	if !errors.Is(err, errNoLoopback) || heard.Load() != 0 || len(asked) != 1 {
		t.Errorf("a request to %s = %v after asking %v, heard %d; want it refused unheard",
			server.URL, err, asked, heard.Load())
	}
}

func TestCheckedConnectsWhereItsCheckAllows(t *testing.T) {
	t.Parallel()

	// Arrange
	server, heard := answering(t)
	allowing := func(netip.Addr) error { return nil }

	// Act
	response, err := getChecked(t, httpx.Checked(&http.Transport{}), server.URL, allowing)
	// Assert
	if err != nil {
		t.Fatalf("a request to %s = %v; want it answered", server.URL, err)
	}

	_ = response.Body.Close()

	if heard.Load() != 1 {
		t.Errorf("the server heard %d requests, want 1", heard.Load())
	}
}

// A request through a proxy connects to the proxy, which is not checked:
// it is the proxy that connects on, by rules of its own.
func TestCheckedLeavesTheProxyAConnectionGoesThrough(t *testing.T) {
	t.Parallel()

	// Arrange
	proxy, heard := answering(t)
	transport := &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return url.Parse(proxy.URL) }}

	var asked []netip.Addr

	// Act
	response, err := getChecked(t, httpx.Checked(transport), "http://storage.invalid/log", refusesLoopback(&asked))
	// Assert
	if err != nil {
		t.Fatalf("a request through the proxy = %v; want it answered", err)
	}

	_ = response.Body.Close()

	if heard.Load() != 1 || len(asked) != 0 {
		t.Errorf("the proxy heard %d requests and the check was asked of %v; want 1, and none", heard.Load(), asked)
	}
}

// A transport with a proxy that a request does not go through, as one its
// NO_PROXY names, connects to the server itself, which is checked.
func TestCheckedChecksARequestItsProxyLeavesDirect(t *testing.T) {
	t.Parallel()

	// Arrange
	server, heard := answering(t)
	// A proxy that names none for any request, as one NO_PROXY covers.
	transport := &http.Transport{Proxy: http.ProxyURL(nil)}

	var asked []netip.Addr

	// Act
	response, err := getChecked(t, httpx.Checked(transport), server.URL, refusesLoopback(&asked))

	// Assert
	if err == nil {
		_ = response.Body.Close()
	}

	if !errors.Is(err, errNoLoopback) || heard.Load() != 0 {
		t.Errorf("a request %s's proxy leaves direct = %v, heard %d; want it refused unheard",
			server.URL, err, heard.Load())
	}
}

func TestDialableAllowsAnyAddressForARequestNotChecked(t *testing.T) {
	t.Parallel()

	// Act
	err := httpx.Dialable(t.Context(), "127.0.0.1:443")
	// Assert
	if err != nil {
		t.Errorf("Dialable with no check = %v, want nil", err)
	}
}

func TestDialableRefusesAnAddressThatIsNoIPAndPort(t *testing.T) {
	t.Parallel()

	// Arrange
	var asked []netip.Addr

	ctx := httpx.CheckingDials(context.Background(), &url.URL{Scheme: "https", Host: "storage.example"},
		refusesLoopback(&asked))

	// Act
	err := httpx.Dialable(ctx, "storage.example:443")

	// Assert
	if !errors.Is(err, httpx.ErrUnreadableDial) || len(asked) != 0 {
		t.Errorf("Dialable of a name = %v after asking %v; want ErrUnreadableDial, the check never asked", err, asked)
	}
}

// An IPv4 address written as IPv6 is checked as the IPv4 address it is.
func TestDialableChecksAMappedAddressAsItsIPv4(t *testing.T) {
	t.Parallel()

	// Arrange
	var asked []netip.Addr

	ctx := httpx.CheckingDials(t.Context(), &url.URL{Scheme: "https", Host: "storage.example"},
		refusesLoopback(&asked))

	// Act
	err := httpx.Dialable(ctx, "[::ffff:127.0.0.1]:443")

	// Assert
	if !errors.Is(err, errNoLoopback) || len(asked) != 1 || !asked[0].Is4() {
		t.Errorf("Dialable of a mapped loopback = %v after asking %v; want it refused as 127.0.0.1", err, asked)
	}
}
