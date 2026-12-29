// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package httpx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// ErrUnreadableDial reports a connection a check was asked of whose address is
// no IP address and port, which is not made.
var ErrUnreadableDial = errors.New("a connection was asked for to no IP address, so it was not made")

// How Checked connects: as Go's default transport does.
const (
	dialTimeout   = 30 * time.Second
	dialKeepAlive = 30 * time.Second
)

// dialGuarded is the context key a request carries whose connections are
// checked.
type dialGuarded struct{}

// dialGuard is how a request's connections are checked: the address the
// request is for, and the check each address it connects to answers to.
type dialGuard struct {
	target *url.URL
	check  func(netip.Addr) error
}

// CheckingDials is ctx for a request to target whose every connection is
// asked of check first, with the address it would reach once its name is
// looked up: a check at the connection itself, which no name that points
// one way when it is read and another when it is followed gets past. A
// transport that connects as Checked's does refuses a connection check
// refuses, with check's error; any other ignores it.
func CheckingDials(ctx context.Context, target *url.URL, check func(netip.Addr) error) context.Context {
	return context.WithValue(ctx, dialGuarded{}, dialGuard{target: target, check: check})
}

// Dialable is nil where the request ctx belongs to may connect to address, an
// IP address and port, and otherwise why not: the error its check refused the
// address with, or ErrUnreadableDial where address is no IP address and port.
// An IPv4 address written as IPv6 is checked as itself. A request not
// CheckingDials may connect anywhere.
func Dialable(ctx context.Context, address string) error {
	guard, guarded := ctx.Value(dialGuarded{}).(dialGuard)
	if !guarded {
		return nil
	}

	addressPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadableDial, err)
	}

	return guard.check(addressPort.Addr().Unmap())
}

// Checked is a copy of transport that connects as Go's default transport
// does, asking Dialable of each address it connects to for a request: a
// request CheckingDials connects only where its check allows. A connection to
// the proxy a request goes through is not checked, since the proxy, not this
// machine, connects on to the request's address.
func Checked(transport *http.Transport) *http.Transport {
	own := transport.Clone()
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: dialKeepAlive, ControlContext: controlDial}

	own.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		guard, guarded := ctx.Value(dialGuarded{}).(dialGuard)
		if guarded && throughProxy(own.Proxy, guard.target) {
			ctx = context.WithValue(ctx, dialGuarded{}, nil)
		}

		return dialer.DialContext(ctx, network, address)
	}

	return own
}

// controlDial refuses a connection to address the request ctx belongs to may
// not make, as Dialable says, before it is made.
func controlDial(ctx context.Context, _, address string, _ syscall.RawConn) error {
	return Dialable(ctx, address)
}

// throughProxy reports a request to target that proxy sends through a proxy.
func throughProxy(proxy func(*http.Request) (*url.URL, error), target *url.URL) bool {
	if proxy == nil {
		return false
	}

	// The transport asked proxy the same before it connected, and failed the
	// request had it failed, so a failure here is never met.
	via, _ := proxy(&http.Request{URL: target})

	return via != nil
}
