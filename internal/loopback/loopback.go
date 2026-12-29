// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package loopback catches the one redirect a browser login sends back to
// this machine: it listens on 127.0.0.1 and ::1 at one port, the two
// addresses localhost names, answers the first request for the redirect's
// path with a short page, and hands its query back.
//
// It starts no goroutine and serves no http.Server: the caller's own
// goroutine accepts each connection in turn, under deadlines short enough to
// see the caller's context end, and reads one request from it.
package loopback

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	// ErrPortInUse reports a port another program on this machine already
	// listens on, at 127.0.0.1 or ::1.
	ErrPortInUse = errors.New("another program on this machine is listening on the port")
	// ErrTimedOut reports a wait that no redirect ended in time.
	ErrTimedOut = errors.New("no browser came back")
	// errSlowRequest reports a connection that sent no whole request in time.
	errSlowRequest = errors.New("the request did not arrive in time")
)

const (
	// poll is how long one accept or read waits before the context and the
	// bound are looked at again.
	poll = 50 * time.Millisecond
	// requestPatience is how long a connection has to send its request: a
	// browser on this machine sends it at once, and one that holds an idle
	// connection open holds the wait up no longer than this.
	requestPatience = 2 * time.Second
	// requestLimit bounds how much of a request is read.
	requestLimit = 16 << 10
	// ipv4Loopback is the IPv4 address localhost names.
	ipv4Loopback = "127.0.0.1"
)

// Listen listens at an address, as net.ListenTCP does.
type Listen func(network string, address *net.TCPAddr) (*net.TCPListener, error)

// Receiver listens for one redirect at 127.0.0.1 and, where the machine has
// IPv6, ::1, at the same port.
type Receiver struct {
	listeners []*net.TCPListener
	port      int
}

// Open listens through listen at port on 127.0.0.1, then on ::1 at the port
// that took, so a browser that resolves localhost to either reaches it; zero
// is a free port. A port another program holds at either address is
// ErrPortInUse, naming it. A machine with no IPv6 is listened on at
// 127.0.0.1 alone.
func Open(listen Listen, port int) (*Receiver, error) {
	first, err := listen("tcp4", &net.TCPAddr{IP: net.ParseIP(ipv4Loopback), Port: port})
	if err != nil {
		return nil, refused(port, err)
	}

	bound := first.Addr().(*net.TCPAddr).Port //nolint:forcetypeassert // a TCP listener's address is TCP

	second, err := listen("tcp6", &net.TCPAddr{IP: net.IPv6loopback, Port: bound})

	switch {
	case err == nil:
		return &Receiver{listeners: []*net.TCPListener{first, second}, port: bound}, nil
	case errors.Is(err, syscall.EADDRINUSE):
		return nil, errors.Join(refused(bound, err), first.Close())
	default:
		// No ::1 to listen on is a machine without IPv6, where no browser
		// reaches localhost there either.
		return &Receiver{listeners: []*net.TCPListener{first}, port: bound}, nil
	}
}

// refused is a listen's failure at port: ErrPortInUse where another program
// holds it, and otherwise the failure, naming the port.
func refused(port int, err error) error {
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("%w: %d; stop it, then try again", ErrPortInUse, port)
	}

	return fmt.Errorf("listening on port %d of this machine: %w", port, err)
}

// Flow is the way a login goes through the receiver: the browser is sent to
// Start, which sends it on to Onward, and comes back to Back.
type Flow struct {
	// Start is the path the browser is first sent to, which is the address a
	// person is shown, so what Onward carries is shown nowhere but the
	// browser's own address bar.
	Start string
	// Onward is the address Start sends the browser on to.
	Onward string
	// Back is the path the browser comes back on.
	Back string
}

// URL is path at the receiver, as a browser on this machine reaches it:
// http://localhost:<port><path>.
func (r *Receiver) URL(path string) string {
	return "http://" + net.JoinHostPort("localhost", strconv.Itoa(r.port)) + path
}

// Port is the port the receiver listens on.
func (r *Receiver) Port() int {
	return r.port
}

// Close stops listening.
func (r *Receiver) Close() error {
	var err error
	for _, listener := range r.listeners {
		err = errors.Join(err, listener.Close())
	}

	return err
}

// Await waits, for no longer than within or ctx allows, for a GET of
// flow.Back, and hands back its query once judge has looked at it: the
// browser is answered that the login is done, or, where judge refused it,
// that it did not finish, with nothing of the query in either page. A GET of
// flow.Start is sent on to flow.Onward and waited past; so is any other
// request, answered, and a connection that sends none. A request naming a
// host other than this machine's at the receiver's port, as a page that
// rebinds a name of its own to 127.0.0.1 would, is refused, never sent on.
func (r *Receiver) Await(
	ctx context.Context, flow Flow, within time.Duration, judge func(url.Values) error,
) (url.Values, error) {
	until := time.Now().Add(within)

	for {
		conn, err := r.next(ctx, until)
		if err != nil {
			return nil, err
		}

		query, done, err := r.serve(ctx, conn, exchange{flow: flow, until: until, judge: judge})
		if done {
			return query, err
		}
	}
}

// exchange is what serving one connection of a wait needs: the login's
// flow, when the wait ends, and the judge of its redirect.
type exchange struct {
	flow  Flow
	until time.Time
	judge func(url.Values) error
}

// next is the next connection either listener takes, looking at each in
// turn for poll at a time until ctx ends or until passes, which is
// ErrTimedOut.
func (r *Receiver) next(ctx context.Context, until time.Time) (*net.TCPConn, error) {
	for {
		for _, listener := range r.listeners {
			err := waiting(ctx, until)
			if err != nil {
				return nil, err
			}

			unsettable := listener.SetDeadline(time.Now().Add(poll))

			conn, err := listener.AcceptTCP()
			if err == nil {
				return conn, nil
			}

			if !errors.Is(err, os.ErrDeadlineExceeded) {
				return nil, fmt.Errorf("waiting for the browser: %w", errors.Join(unsettable, err))
			}
		}
	}
}

// waiting is why a wait must end now: ctx's end, or until passed, which is
// ErrTimedOut.
func waiting(ctx context.Context, until time.Time) error {
	err := ctx.Err()
	if err != nil {
		return fmt.Errorf("waiting for the browser: %w", err)
	}

	if !time.Now().Before(until) {
		return ErrTimedOut
	}

	return nil
}

// serve reads one request from conn and answers it, then closes conn. It is
// done when the request was the redirect, with its query and the judge's
// verdict, or when ctx ended or the wait's end passed as it read; any other
// request, or none, is not done.
func (r *Receiver) serve(ctx context.Context, conn *net.TCPConn, with exchange) (url.Values, bool, error) {
	defer func() { _ = conn.Close() }()

	patience := time.Now().Add(min(requestPatience, time.Until(with.until)))
	reader := bufio.NewReader(io.LimitReader(patientReader{ctx: ctx, conn: conn, patience: patience}, requestLimit))

	request, err := http.ReadRequest(reader)
	if err != nil {
		ended := waiting(ctx, with.until)

		return nil, ended != nil, ended
	}

	switch {
	case !r.local(request.Host):
		answer(conn, http.StatusMisdirectedRequest, notFoundPage, "")
	case request.Method != http.MethodGet:
		answer(conn, http.StatusMethodNotAllowed, notFoundPage, "")
	case request.URL.Path == with.flow.Start:
		answer(conn, http.StatusFound, onwardPage, with.flow.Onward)
	case request.URL.Path == with.flow.Back:
		return redirected(conn, request.URL.Query(), with.judge)
	default:
		answer(conn, http.StatusNotFound, notFoundPage, "")
	}

	return nil, false, nil
}

// local reports a Host header naming this machine at the receiver's port:
// localhost, 127.0.0.1 or ::1.
func (r *Receiver) local(host string) bool {
	port := strconv.Itoa(r.port)
	for _, name := range []string{"localhost", ipv4Loopback, "::1"} {
		if strings.EqualFold(host, net.JoinHostPort(name, port)) {
			return true
		}
	}

	return false
}

// redirected answers the redirect, whose query is query, as judge finds it,
// on conn, and is done with it.
func redirected(conn *net.TCPConn, query url.Values, judge func(url.Values) error) (url.Values, bool, error) {
	err := judge(query)
	if err != nil {
		// Every refusal ends the wait, one carrying another login's state
		// too, rather than waiting past it: the person sees at once why the
		// browser that came back did not log in, as from a tab an earlier
		// login left open, instead of waiting out the bound for a redirect
		// that will not come. Any page the browser visits meanwhile can send
		// it here with a state of its own and so end a login, but only that:
		// nothing is exchanged, and the next login proves itself afresh.
		answer(conn, http.StatusBadRequest, failedPage, "")

		return nil, true, err
	}

	answer(conn, http.StatusOK, donePage, "")

	return query, true, nil
}

// The pages a browser is answered with. None holds anything of the request,
// so a code or a state never comes back to the browser, nor into its history.
const (
	donePage     = "Slack sent you back. Go back to the terminal to see the login end; you can close this tab."
	failedPage   = "The login did not finish. Go back to the terminal to see why."
	onwardPage   = "Going on to log in."
	notFoundPage = "Not found."
)

// answer writes page to conn with status, sending the browser on to onward
// where it is set. A browser that left before its answer was written loses
// only the page: the redirect is what the login needs, and it is read by
// then, so a failed write is no failure of it.
func answer(conn *net.TCPConn, status int, page, onward string) {
	body := "<!doctype html><meta charset=utf-8><title>workflow</title><p>" + page + "</p>\n"
	response := &http.Response{
		StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Close: true,
		ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body)),
		Header: http.Header{
			"Content-Type":    {"text/html; charset=utf-8"},
			"Cache-Control":   {"no-store"},
			"Referrer-Policy": {"no-referrer"},
			"Content-Length":  {strconv.Itoa(len(body))},
		},
	}

	if onward != "" {
		response.Header.Set("Location", onward)
	}

	_ = conn.SetWriteDeadline(time.Now().Add(requestPatience))
	_ = response.Write(conn)
}

// patientReader reads conn poll at a time, so a read sees ctx end, until
// patience passes, which is errSlowRequest.
type patientReader struct {
	ctx      context.Context //nolint:containedctx // the reader http.ReadRequest reads through ends with the wait
	conn     *net.TCPConn
	patience time.Time
}

// Read reads what conn has, waiting poll at a time while ctx lives and
// patience has not passed.
func (p patientReader) Read(into []byte) (int, error) {
	for {
		err := waiting(p.ctx, p.patience)
		if errors.Is(err, ErrTimedOut) {
			return 0, errSlowRequest
		}

		if err != nil {
			return 0, err
		}

		unsettable := p.conn.SetReadDeadline(time.Now().Add(poll))

		read, err := p.conn.Read(into)
		if read > 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
			return read, errors.Join(unsettable, err)
		}
	}
}
