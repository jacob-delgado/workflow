// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package loopback_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/loopback"
)

// redirectPath is the path the tests' redirect comes back on, startPath the
// one the browser is first sent to, and onward where that sends it on.
const (
	redirectPath = "/slack/callback"
	startPath    = "/slack/login"
	onward       = "https://slack.example/oauth/v2/authorize?state=the-state"
)

// testFlow is the way the tests' login goes through the receiver.
func testFlow() loopback.Flow {
	return loopback.Flow{Start: startPath, Onward: onward, Back: redirectPath}
}

// errRefusedByJudge is a judge's refusal of a redirect.
var errRefusedByJudge = errors.New("the state did not match")

// opened is a receiver listening on a free port, closed when the test ends.
func opened(t *testing.T) *loopback.Receiver {
	t.Helper()

	receiver, err := loopback.Open(net.ListenTCP, 0)
	if err != nil {
		t.Fatalf("Open = %v", err)
	}

	t.Cleanup(func() { _ = receiver.Close() })

	return receiver
}

// answer is what a browser was answered, or why it was not.
type answer struct {
	status   int
	page     string
	location string
	err      error
}

// browse asks for address as a browser would, on a goroutine of its own, the
// way a browser asks while workflow waits, and hands back its answer.
func browse(address string) <-chan answer {
	return browsing(0, "", address)
}

// browseAfter is browse once delay has passed, so what the test did first is
// what the receiver takes first.
func browseAfter(delay time.Duration, address string) <-chan answer {
	return browsing(delay, "", address)
}

// browseAs is browse naming host in its Host header.
func browseAs(host, address string) <-chan answer {
	return browsing(0, host, address)
}

// browsing asks for address once delay has passed, naming host, or the
// address's own where it is empty, and follows no redirect.
func browsing(delay time.Duration, host, address string) <-chan answer {
	answered := make(chan answer, 1)

	go func() {
		time.Sleep(delay)

		answered <- get(host, address)
	}()

	return answered
}

// get is the answer to a GET of address naming host, following no redirect.
func get(host, address string) answer {
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, address, nil)
	if err != nil {
		return answer{err: err}
	}

	if host != "" {
		request.Host = host
	}

	response, err := client.Do(request)
	if err != nil {
		return answer{err: err}
	}
	defer func() { _ = response.Body.Close() }()

	page, err := io.ReadAll(response.Body)

	return answer{status: response.StatusCode, page: string(page), location: response.Header.Get("Location"), err: err}
}

// at is the address of path on receiver's port at 127.0.0.1.
func at(receiver *loopback.Receiver, pathAndQuery string) string {
	return "http://127.0.0.1:" + strconv.Itoa(receiver.Port()) + pathAndQuery
}

// dialed is a connection to receiver at 127.0.0.1, closed when the test ends.
func dialed(t *testing.T, receiver *loopback.Receiver) net.Conn {
	t.Helper()

	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", "127.0.0.1:"+strconv.Itoa(receiver.Port()))
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	return conn
}

// idlePatience is longer than a receiver waits on a connection that sends
// nothing, so a request made after it is taken only once that wait is over.
const idlePatience = 2300 * time.Millisecond

// accepting is a judge that accepts every redirect.
func accepting(url.Values) error { return nil }

func TestAwaitHandsBackTheRedirectsQueryAndSaysItIsDone(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	answered := browse(at(receiver, redirectPath+"?code=the-code&state=the-state"))

	// Act
	query, err := receiver.Await(t.Context(), testFlow(), time.Minute, accepting)

	// Assert
	if err != nil || query.Get("code") != "the-code" || query.Get("state") != "the-state" {
		t.Errorf("Await = %v, %v; want the redirect's code and state", query, err)
	}

	got := <-answered
	if got.err != nil || got.status != http.StatusOK || !strings.Contains(got.page, "Go back to the terminal") ||
		strings.Contains(got.page, "Logged in") {
		t.Errorf("the browser was answered %d %q (%v), want 200 sending the person back to the terminal, "+
			"claiming nothing of how the login ends", got.status, got.page, got.err)
	}
}

func TestAwaitAnswersARefusedRedirectWithAPageThatHoldsNothingOfIt(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	answered := browse(at(receiver, redirectPath+"?code=secret-code-1234&state=secret-state-5678"))

	// Act
	_, err := receiver.Await(t.Context(), testFlow(), time.Minute, func(url.Values) error { return errRefusedByJudge })

	// Assert
	if !errors.Is(err, errRefusedByJudge) {
		t.Errorf("Await = %v, want the judge's refusal", err)
	}

	got := <-answered
	if got.err != nil || got.status != http.StatusBadRequest || !strings.Contains(got.page, "did not finish") ||
		strings.Contains(got.page, "secret-") {
		t.Errorf("the browser was answered %d %q (%v), want 400 saying the login did not finish, and nothing of "+
			"the redirect", got.status, got.page, got.err)
	}
}

func TestAwaitAnswersAnotherPathNotFoundAndWaitsOn(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	elsewhere := browse(at(receiver, "/favicon.ico"))
	judged := 0

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	// Act
	_, err := receiver.Await(ctx, testFlow(), time.Minute, func(url.Values) error {
		judged++

		return nil
	})

	// Assert
	got := <-elsewhere
	if got.err != nil || got.status != http.StatusNotFound {
		t.Errorf("another path was answered %d (%v), want 404", got.status, got.err)
	}

	if !errors.Is(err, context.DeadlineExceeded) || judged != 0 {
		t.Errorf("Await = %v after judging %d; want it still waiting until its context ended", err, judged)
	}
}

func TestAwaitSendsTheBrowserOnFromTheStartAddressAndWaitsOn(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	started := browse(at(receiver, startPath))
	answered := browseAfter(200*time.Millisecond, at(receiver, redirectPath+"?code=c"))

	// Act
	query, err := receiver.Await(t.Context(), testFlow(), time.Minute, accepting)

	// Assert
	got := <-started
	if got.err != nil || got.status != http.StatusFound || got.location != onward {
		t.Errorf("the start address was answered %d to %q (%v), want 302 to %s", got.status, got.location, got.err, onward)
	}

	if err != nil || query.Get("code") != "c" {
		t.Errorf("Await = %v, %v; want the redirect that came after", query, err)
	}

	<-answered
}

func TestAwaitRefusesARequestNamingAnotherHostAndWaitsOn(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	rebound := browseAs("slack.attacker.example:"+strconv.Itoa(receiver.Port()), at(receiver, startPath))
	judged := 0

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	// Act
	_, err := receiver.Await(ctx, testFlow(), time.Minute, func(url.Values) error {
		judged++

		return nil
	})

	// Assert
	got := <-rebound
	if got.err != nil || got.status != http.StatusMisdirectedRequest || got.location != "" {
		t.Errorf("a request for another host was answered %d to %q (%v), want 421 and sent nowhere",
			got.status, got.location, got.err)
	}

	if !errors.Is(err, context.DeadlineExceeded) || judged != 0 {
		t.Errorf("Await = %v after judging %d; want it still waiting until its context ended", err, judged)
	}
}

func TestAwaitAnswersAMethodOtherThanGetAndWaitsOn(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	posted := make(chan int, 1)

	go func() {
		client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}

		//nolint:noctx // the client's timeout bounds it
		response, err := client.Post(at(receiver, redirectPath), "text/plain", strings.NewReader("x"))
		if err != nil {
			posted <- 0

			return
		}

		_ = response.Body.Close()
		posted <- response.StatusCode
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	// Act
	_, err := receiver.Await(ctx, testFlow(), time.Minute, accepting)

	// Assert
	if status := <-posted; status != http.StatusMethodNotAllowed {
		t.Errorf("a POST was answered %d, want 405", status)
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Await = %v, want it still waiting until its context ended", err)
	}
}

func TestAwaitWaitsOnPastAConnectionThatSendsNoRequest(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)

	dialed(t, receiver) // held open, idle, while the browser asks

	answered := browseAfter(idlePatience, at(receiver, redirectPath+"?code=c&state=s"))

	// Act
	query, err := receiver.Await(t.Context(), testFlow(), time.Minute, accepting)

	// Assert
	if err != nil || query.Get("code") != "c" {
		t.Errorf("Await = %v, %v; want the redirect after the idle connection", query, err)
	}

	if got := <-answered; got.status != http.StatusOK {
		t.Errorf("the browser was answered %d (%v), want 200", got.status, got.err)
	}
}

func TestAwaitWaitsOnPastAConnectionClosedWithNoRequest(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	_ = dialed(t, receiver).Close()

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()

	// Act
	_, err := receiver.Await(ctx, testFlow(), time.Minute, accepting)

	// Assert
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Await = %v, want it still waiting past the connection that closed", err)
	}
}

func TestAwaitWaitsOnPastARequestItCannotRead(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)

	garbled := dialed(t, receiver)

	_, err := garbled.Write([]byte("not a request at all\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}

	_ = garbled.Close()
	answered := browseAfter(100*time.Millisecond, at(receiver, redirectPath+"?code=c&state=s"))

	// Act
	query, err := receiver.Await(t.Context(), testFlow(), time.Minute, accepting)

	// Assert
	if err != nil || query.Get("code") != "c" {
		t.Errorf("Await = %v, %v; want the redirect after the unreadable request", query, err)
	}

	<-answered
}

func TestAwaitEndsWithItsContext(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)

	defer cancel()

	// Act
	_, err := receiver.Await(ctx, testFlow(), time.Minute, accepting)

	// Assert
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Await = %v, want its context's end", err)
	}
}

func TestAwaitEndsWithItsContextWhileARequestIsHalfSent(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)

	half := dialed(t, receiver)

	_, err := half.Write([]byte("GET " + redirectPath + " HTTP/1.1\r\n"))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()

	started := time.Now()

	// Act
	_, err = receiver.Await(ctx, testFlow(), time.Minute, accepting)

	// Assert
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 2*time.Second {
		t.Errorf("Await = %v after %v, want its context's end, at once", err, time.Since(started))
	}
}

func TestAwaitGivesUpAtItsBound(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)

	// Act
	_, err := receiver.Await(t.Context(), testFlow(), 150*time.Millisecond, accepting)

	// Assert
	if !errors.Is(err, loopback.ErrTimedOut) {
		t.Errorf("Await = %v, want loopback.ErrTimedOut", err)
	}
}

func TestAwaitOnAClosedReceiverFails(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)

	err := receiver.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Act
	_, err = receiver.Await(t.Context(), testFlow(), time.Minute, accepting)

	// Assert
	if err == nil || errors.Is(err, loopback.ErrTimedOut) {
		t.Errorf("Await on a closed receiver = %v, want the listener's failure", err)
	}
}

func TestAReceiversAddressIsAtLocalhost(t *testing.T) {
	t.Parallel()

	// Arrange
	receiver := opened(t)

	// Act
	address := receiver.URL(redirectPath)

	// Assert
	if want := "http://localhost:" + strconv.Itoa(receiver.Port()) + redirectPath; address != want {
		t.Errorf("URL = %q, want %q", address, want)
	}
}

func TestOpenRefusesAPortInUseNamingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	taken, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = taken.Close() })

	port, isTCP := taken.Addr().(*net.TCPAddr)
	if !isTCP {
		t.Fatalf("listened at %v, want a TCP address", taken.Addr())
	}

	// Act
	_, err = loopback.Open(net.ListenTCP, port.Port)

	// Assert
	if !errors.Is(err, loopback.ErrPortInUse) || !strings.Contains(err.Error(), strconv.Itoa(port.Port)) {
		t.Errorf("Open on a port in use = %v, want loopback.ErrPortInUse naming %d", err, port.Port)
	}
}

// tcp6 is the network ::1 is listened on.
const tcp6 = "tcp6"

// refusedWith is a listen's refusal for errno.
func refusedWith(errno syscall.Errno) error {
	return &net.OpError{Op: "listen", Net: tcp6, Err: errno}
}

// listeningAs is a listen that answers tcp4 as net.ListenTCP does and tcp6
// with v6, so a test chooses what ::1 does on a machine that may have none.
func listeningAs(
	v6 func(address *net.TCPAddr) (*net.TCPListener, error),
) func(string, *net.TCPAddr) (*net.TCPListener, error) {
	return func(network string, address *net.TCPAddr) (*net.TCPListener, error) {
		if network == tcp6 {
			return v6(address)
		}

		return net.ListenTCP(network, address)
	}
}

func TestOpenRefusesAPortInUseAtIPv6AndLetsGoOfIPv4(t *testing.T) {
	t.Parallel()

	// Arrange
	inUse := listeningAs(func(*net.TCPAddr) (*net.TCPListener, error) {
		return nil, refusedWith(syscall.EADDRINUSE)
	})

	// Act
	_, err := loopback.Open(inUse, 0)

	// Assert
	if !errors.Is(err, loopback.ErrPortInUse) {
		t.Errorf("Open with ::1's port in use = %v, want loopback.ErrPortInUse", err)
	}
}

func TestOpenWithNoIPv6ListensAt127Alone(t *testing.T) {
	t.Parallel()

	// Arrange
	noIPv6 := listeningAs(func(*net.TCPAddr) (*net.TCPListener, error) {
		return nil, refusedWith(syscall.EAFNOSUPPORT)
	})

	receiver, err := loopback.Open(noIPv6, 0)
	if err != nil {
		t.Fatalf("Open with no IPv6 = %v, want 127.0.0.1 alone", err)
	}

	t.Cleanup(func() { _ = receiver.Close() })

	answered := browse(at(receiver, redirectPath+"?code=c"))

	// Act
	query, err := receiver.Await(t.Context(), testFlow(), time.Minute, accepting)

	// Assert
	if err != nil || query.Get("code") != "c" {
		t.Errorf("Await = %v, %v; want the redirect at 127.0.0.1", query, err)
	}

	<-answered
}

func TestAwaitTakesTheRedirectAtEitherAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	// The second listener stands in for ::1 on a machine that may have no
	// IPv6, at 127.0.0.1 on a port of its own, so the redirect reaches it alone.
	var second *net.TCPListener

	asIPv6 := listeningAs(func(*net.TCPAddr) (*net.TCPListener, error) {
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		second = listener

		return listener, err //nolint:wrapcheck // a stand-in for net.ListenTCP answers as it does
	})

	receiver, err := loopback.Open(asIPv6, 0)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = receiver.Close() })

	address := "http://" + second.Addr().String() + redirectPath + "?code=c"
	answered := browseAs("localhost:"+strconv.Itoa(receiver.Port()), address)

	// Act
	query, err := receiver.Await(t.Context(), testFlow(), time.Minute, accepting)

	// Assert
	if err != nil || query.Get("code") != "c" {
		t.Errorf("Await = %v, %v; want the redirect the second address took", query, err)
	}

	<-answered
}

func TestOpenPassesOnAFailureOtherThanAPortInUse(t *testing.T) {
	t.Parallel()

	// Arrange
	refusing := func(string, *net.TCPAddr) (*net.TCPListener, error) {
		return nil, refusedWith(syscall.EACCES)
	}

	// Act
	_, err := loopback.Open(refusing, 8794)

	// Assert
	if !errors.Is(err, syscall.EACCES) || errors.Is(err, loopback.ErrPortInUse) ||
		!strings.Contains(err.Error(), "8794") {
		t.Errorf("Open = %v, want the listen's own failure, naming the port", err)
	}
}
