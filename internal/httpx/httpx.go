// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package httpx is the HTTP transport the Jira, forge and messaging clients share:
// the one-method Doer seam they accept, and a client that refuses redirects so a
// credential never follows one.
package httpx

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrRedirected reports a redirect this client declined to follow.
var ErrRedirected = errors.New("refused to follow a redirect")

// cause strips net/http's *url.Error down to what actually went wrong. Its
// message quotes the whole request URL first — for a search, a long line of
// encoded query a pane would clip — so the clients show the inner error rather
// than let the address bury it, and read the same way while doing so.
func cause(err error) error {
	transportErr, ok := errors.AsType[*url.Error](err)
	if ok {
		return transportErr.Err
	}

	return err
}

// Unreachable turns a transport error into a message that reads the way what
// happened warrants. A refused redirect means the server DID answer — with a
// redirect this client declines to follow — so it is not "could not reach"; it
// is reported as ErrRedirected. Anything else wraps the caller's own unreachable
// sentinel (whose noun names the service). base is named when non-empty; a
// client whose address is itself a credential — a Slack webhook — passes "".
func Unreachable(unreachable error, base string, err error) error {
	underlying := cause(err)

	atBase := ""
	if base != "" {
		atBase = " at " + base
	}

	if errors.Is(underlying, ErrRedirected) {
		return fmt.Errorf("the server%s redirected the request: %w", atBase, ErrRedirected)
	}

	return fmt.Errorf("%w%s: %w", unreachable, atBase, underlying)
}

// ErrRateLimited reports a server that asked the caller to wait: a 429 Too Many
// Requests, or a forge's 403 whose headers ask for a wait. It is its own error
// so a caller is told to wait rather than that its credential was refused,
// which a shared 403/429 branch would say.
var ErrRateLimited = errors.New("rate limited; wait and try again")

// RateLimited reports a rate limit, naming how long to wait when the server
// said so in a Retry-After header. The header's other, HTTP-date form — which
// these APIs do not use for a rate limit — and a missing or unreadable value
// fall back to the bare ErrRateLimited, so a caller always gets an error that
// errors.Is matches.
func RateLimited(header http.Header) error {
	wait, ok := retryAfter(header.Get("Retry-After"))
	if !ok {
		return ErrRateLimited
	}

	return &RateLimitError{Wait: wait}
}

// RateLimitError is a rate limit that named how long to wait, so a caller
// that can wait knows how long. It is ErrRateLimited to errors.Is.
type RateLimitError struct {
	Wait time.Duration
}

var _ error = (*RateLimitError)(nil)

// Error says to wait, and how long.
func (e *RateLimitError) Error() string {
	return fmt.Sprintf("%s (in %s)", ErrRateLimited, e.Wait)
}

// Unwrap is ErrRateLimited.
func (e *RateLimitError) Unwrap() error {
	return ErrRateLimited
}

// retryAfter reads the delta-seconds form of a Retry-After header.
func retryAfter(value string) (time.Duration, bool) {
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || seconds <= 0 {
		return 0, false
	}

	return time.Duration(seconds) * time.Second, true
}

// Doer sends one HTTP request. *http.Client's Do method satisfies it.
//
// A function type rather than an interface because it is a single method, which
// is the seam shape this project prefers; it exists so a caller can supply the
// redirect-refusing, deadline-bearing client below rather than the default one.
type Doer func(*http.Request) (*http.Response, error)

// Client is the transport a credential may travel over, each request bounded
// by timeout: whole, or part by part for a Streaming one; see ClientOver.
//
// Each Client sends through a transport of its own, a copy of Go's default
// with its proxy, dial and TLS settings, so that nothing outside it can close
// the connections it keeps: anything may call CloseIdleConnections on the
// shared default, as every httptest server's Close does, which breaks a request
// about to reuse one. So a caller builds one Client per connection it keeps,
// not one per request. It speaks as Transport says under this process's
// GODEBUG.
func Client(timeout time.Duration) *http.Client {
	return ClientOver(Transport(os.Getenv), timeout)
}

// Transport is a copy of http.DefaultTransport no other client shares,
// connecting as Checked does, and speaking HTTP/1.1 alone while the GODEBUG
// getenv reads asks net/http to log HTTP/2: under http2debug=1 or 2 its
// HTTP/2 client logs every header it sends, the Authorization header among
// them, to stderr, where a credential must never go. Were http.DefaultTransport replaced by something other than
// an *http.Transport, which workflow never does, it would be that replacement
// itself.
func Transport(getenv func(string) string) http.RoundTripper {
	shared, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}

	own := Checked(shared)

	if logsHTTP2Headers(getenv("GODEBUG")) {
		inHTTP1(own)
	}

	return own
}

// inHTTP1 has transport speak HTTP/1.1 alone, and offer nothing else in its
// TLS handshake: Clone sets the default up for HTTP/2 before it copies it,
// so the copy's TLS settings offer h2, and a server that picks it would be
// answered in HTTP/1.1.
func inHTTP1(transport *http.Transport) {
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)

	// Under GODEBUG=http2client=0 net/http sets nothing up, and the copy has
	// no TLS settings, which are then the zero tls.Config's.
	transport.TLSClientConfig = cmp.Or(transport.TLSClientConfig, new(tls.Config))
	transport.TLSClientConfig.NextProtos = nil
}

// logsHTTP2Headers reports a GODEBUG under which net/http logs each HTTP/2
// header, read as net/http reads it: by the settings it holds anywhere in it.
func logsHTTP2Headers(godebug string) bool {
	return strings.Contains(godebug, "http2debug=1") || strings.Contains(godebug, "http2debug=2")
}

// ClientOver is Client sending through next, for a caller that sends some
// other way, as a test does, keeping all Client holds a request to.
//
// It refuses redirects, and that is the point rather than a convenience: Go's
// default client forwards the Authorization header to any redirect target
// sharing a HOSTNAME, ignoring both the port and the scheme. A service behind a
// misconfigured proxy that redirects HTTPS to HTTP on the same host would hand
// the token to the plaintext hop with nothing in the code looking wrong.
func ClientOver(next http.RoundTripper, timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: deadlines{next: next, timeout: timeout},
		CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			if showsRedirect(next.Context()) {
				return http.ErrUseLastResponse
			}

			return ErrRedirected
		},
	}
}

// redirectShown is the context key a request carries to be shown its redirect.
type redirectShown struct{}

// ShowingRedirect is ctx for a request that is shown a redirect, its status and
// Location, rather than having it refused — for a caller that follows it
// itself, deciding what the next request carries. Nothing is followed for it.
func ShowingRedirect(ctx context.Context) context.Context {
	return context.WithValue(ctx, redirectShown{}, true)
}

// showsRedirect reports a request that asked to be shown its redirect.
func showsRedirect(ctx context.Context) bool {
	shown, _ := ctx.Value(redirectShown{}).(bool)

	return shown
}

// ErrAnswerTooLarge reports an answer longer than the most a client reads.
var ErrAnswerTooLarge = errors.New("the answer was larger than the most that is read")

// Read reads an answer's body whole when it holds no more than limit bytes.
// Past that it reads one byte more, to tell, and reports ErrAnswerTooLarge:
// cut at the limit, an answer would decode as broken JSON, which says the
// server sent nonsense rather than that it sent too much.
func Read(body io.Reader, limit int64) ([]byte, error) {
	read, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("the answer broke off: %w", err)
	}

	if int64(len(read)) > limit {
		return nil, fmt.Errorf("%w (%d bytes)", ErrAnswerTooLarge, limit)
	}

	return read, nil
}

// OnThisMachine reports a host name, without its port, that only this machine
// answers to: localhost, or a loopback address. A credential is sent over
// plain http only to such a host, where it never crosses a network.
func OnThisMachine(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}
