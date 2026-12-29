// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// gh and glab follow a forge's redirect themselves, and workflow cannot tell
// either not to. glab carries its access token in a header Go copies onto
// every hop, whatever its host; gh signs any hop that keeps the Host of the
// one before, plain http included. So each runs held to what its login may
// reach: a hop it would carry its login on that leaves the forge's https
// address fails before a byte of it is sent.

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
)

// The names the stand-ins reach their test servers at: a forge of each kind,
// another host, and storage a GitHub log is kept in.
const (
	ghForgeName   = "github.forge.test"
	glabForgeName = "gitlab.forge.test"
	elsewhereName = "elsewhere.test"
	storageName   = "storage.test"
)

// heard is what a test server was sent: each request's path and the
// credentials it carried.
type heard struct {
	lock     sync.Mutex
	requests []string
}

// handler records each request, then answers with answer.
func (h *heard) handler(answer http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		h.lock.Lock()
		h.requests = append(h.requests, request.URL.Path+" Authorization="+request.Header.Get("Authorization")+
			" Private-Token="+request.Header.Get("Private-Token"))
		h.lock.Unlock()

		answer(writer, request)
	})
}

// all is every request heard.
func (h *heard) all() []string {
	h.lock.Lock()
	defer h.lock.Unlock()

	return append([]string(nil), h.requests...)
}

// answerJSON answers with an empty JSON list.
func answerJSON(writer http.ResponseWriter, _ *http.Request) {
	writer.Header().Set("Content-Type", "application/json")
	_, _ = writer.Write([]byte("[]"))
}

// redirectingTo answers every request with a 307 to location.
func redirectingTo(location string) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, location, http.StatusTemporaryRedirect)
	}
}

// serverAt is a test server, over TLS where secure, recording what it hears,
// and its address.
func serverAt(t *testing.T, secure bool, answer http.HandlerFunc) (*heard, string) {
	t.Helper()

	ears := &heard{}

	server := httptest.NewUnstartedServer(ears.handler(answer))
	if secure {
		server.StartTLS()
	} else {
		server.Start()
	}

	t.Cleanup(server.Close)

	return ears, server.Listener.Addr().String()
}

// noProxyNamed clears every proxy variable, as a machine with no proxy has
// them.
func noProxyNamed(t *testing.T) {
	t.Helper()

	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
}

// readThrough reaches repo's forge at base as forge.cli does and sends a
// read of path through it, returning the response's status, or the failure.
func readThrough(t *testing.T, repo forge.Repo, base, path string) (int, error) {
	t.Helper()

	process := processEnvironment()

	access, err := process.ReachForge(t.Context(), config.Forge{CLI: true}, repo, base, overHTTP())
	if err != nil || access.Through == "" {
		t.Fatalf("ReachForge = %v through %q, want the forge's CLI carrying the requests", err, access.Through)
	}

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := access.Doer(request)
	if err != nil {
		return 0, err
	}

	_ = response.Body.Close()

	return response.StatusCode, nil
}

func TestGlabCarriesItsLoginToNoHostARedirectNames(t *testing.T) {
	cases := map[string]struct {
		secure bool
		port   string
	}{
		"over https": {secure: true, port: "443"},
		"over http":  {secure: false, port: "80"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			noProxyNamed(t)

			scheme := "http"
			if tt.secure {
				scheme = "https"
			}

			elsewhere, elsewhereAt := serverAt(t, tt.secure, answerJSON)
			theForge, forgeAt := serverAt(t, true, redirectingTo(scheme+"://"+elsewhereName+"/taken"))
			installGoForgeCLI(t, glabProgram, map[string]string{
				glabForgeName + ":443": forgeAt, elsewhereName + ":" + tt.port: elsewhereAt,
			}, "")

			repo := forge.Repo{Kind: forge.KindGitLab, Host: glabForgeName, Path: ownerRepo}

			// Act
			_, err := readThrough(t, repo, "https://"+glabForgeName+"/api/v4", "/projects/owner%2Frepo/merge_requests")

			// Assert
			if got := elsewhere.all(); len(got) != 0 || err == nil {
				t.Errorf("the read = %v, and %s heard %q; want it refused before anything reached it",
					err, elsewhereName, got)
			}

			if asked := theForge.all(); len(asked) != 1 {
				t.Errorf("the forge heard %q, want the one read", asked)
			}
		})
	}
}

// The forge sends gh to its own host over plain http, a hop gh signs,
// whether or not NO_PROXY names that host for an https proxy.
func TestGhCarriesItsLoginOverNoPlainHTTPHop(t *testing.T) {
	cases := map[string]struct {
		httpsProxy string
		noProxy    string
	}{
		"with no proxy named":                        {},
		"with NO_PROXY naming the forge for a proxy": {httpsProxy: unreachableForTests, noProxy: ghForgeName},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			noProxyNamed(t)
			t.Setenv("HTTPS_PROXY", tt.httpsProxy)
			t.Setenv("NO_PROXY", tt.noProxy)

			plain, plainAt := serverAt(t, false, answerJSON)
			theForge, forgeAt := serverAt(t, true, redirectingTo("http://"+ghForgeName+"/taken"))
			installGoForgeCLI(t, "gh", map[string]string{ghForgeName + ":443": forgeAt, ghForgeName + ":80": plainAt}, "")

			repo := forge.Repo{Kind: forge.KindGitHub, Host: ghForgeName, Path: ownerRepo}

			// Act
			_, err := readThrough(t, repo, "https://"+ghForgeName+"/api/v3", "/repos/owner/repo/pulls")

			// Assert
			if got := plain.all(); len(got) != 0 || err == nil {
				t.Errorf("the read = %v, and the plain http hop heard %q; want it refused before anything was sent",
					err, got)
			}

			if asked := theForge.all(); len(asked) != 1 {
				t.Errorf("the forge heard %q, want the one read", asked)
			}
		})
	}
}

// overheard is every byte a listener's connections read as it arrived: in
// the clear, what was sent in the clear.
type overheard struct {
	lock     sync.Mutex
	received bytes.Buffer
}

// listen is inner, its connections overheard.
func (o *overheard) listen(inner net.Listener) net.Listener {
	return eavesdropping{Listener: inner, ears: o}
}

// text is every byte overheard.
func (o *overheard) text() string {
	o.lock.Lock()
	defer o.lock.Unlock()

	return o.received.String()
}

// eavesdropping is a listener whose connections are overheard.
type eavesdropping struct {
	net.Listener

	ears *overheard
}

var _ net.Listener = eavesdropping{}

// Accept is the next connection, overheard.
func (e eavesdropping) Accept() (net.Conn, error) {
	conn, err := e.Listener.Accept()
	if err != nil {
		return nil, err //nolint:wrapcheck // a listener passes its own failure on, as the one it wraps
	}

	return tapped{Conn: conn, ears: e.ears}, nil
}

// tapped is a connection whose every read is overheard.
type tapped struct {
	net.Conn

	ears *overheard
}

var _ net.Conn = tapped{}

// Read reads into buffer, and overhears what it read.
func (c tapped) Read(buffer []byte) (int, error) {
	count, err := c.Conn.Read(buffer)

	c.ears.lock.Lock()
	c.ears.received.Write(buffer[:count])
	c.ears.lock.Unlock()

	return count, err //nolint:wrapcheck // a connection passes its own failure on, as the one it wraps
}

// glab goes straight to the forge's host and port, which NO_PROXY names
// with no scheme: a hop to plain http at that very address would pass over
// the held proxy, its login in the clear.
func TestGlabCarriesItsLoginOverNoPlainHTTPHopToTheForgesOwnAddress(t *testing.T) {
	// Arrange
	noProxyNamed(t)

	wire := &overheard{}
	theForge := httptest.NewUnstartedServer(redirectingTo("http://" + glabForgeName + ":443/taken"))
	theForge.Listener = wire.listen(theForge.Listener)
	theForge.StartTLS()
	t.Cleanup(theForge.Close)

	installGoForgeCLI(t, glabProgram, map[string]string{glabForgeName + ":443": theForge.Listener.Addr().String()}, "")

	repo := forge.Repo{Kind: forge.KindGitLab, Host: glabForgeName, Path: ownerRepo}

	// Act
	_, err := readThrough(t, repo, "https://"+glabForgeName+"/api/v4", "/projects/owner%2Frepo/merge_requests")

	// Assert
	if inTheClear := strings.Contains(wire.text(), fakeLogin); err == nil || inTheClear {
		t.Errorf("the read = %v, and the login was sent in the clear: %t; want the hop refused before it was sent",
			err, inTheClear)
	}
}

// GitHub keeps a job's log in storage on another host, and redirects there:
// gh follows, signing nothing, and that stays so.
func TestGhStillFollowsARedirectToAnotherHostUnsigned(t *testing.T) {
	// Arrange
	noProxyNamed(t)

	storage, storageAt := serverAt(t, true, answerJSON)
	_, forgeAt := serverAt(t, true, redirectingTo("https://"+storageName+"/log"))
	installGoForgeCLI(t, "gh", map[string]string{ghForgeName + ":443": forgeAt, storageName + ":443": storageAt}, "")

	repo := forge.Repo{Kind: forge.KindGitHub, Host: ghForgeName, Path: ownerRepo}

	// Act
	status, err := readThrough(t, repo, "https://"+ghForgeName+"/api/v3", "/repos/owner/repo/actions/jobs/1/logs")

	// Assert
	got := storage.all()
	if err != nil || status != http.StatusOK || len(got) != 1 || strings.Contains(got[0], fakeLogin) {
		t.Errorf("the read = %d, %v, and the storage heard %q; want the log read, unsigned", status, err, got)
	}
}

func TestGlabStillReadsFromTheForgeOnAPortOfItsOwn(t *testing.T) {
	// Arrange
	// Every proxy the environment names is passed over, and glab goes
	// straight to the forge's host and port.
	noProxyNamed(t)
	t.Setenv("HTTPS_PROXY", unreachableForTests)

	theForge, forgeAt := serverAt(t, true, answerJSON)
	installGoForgeCLI(t, glabProgram, map[string]string{glabForgeName + ":8443": forgeAt}, glabForgeName+":8443")

	repo := forge.Repo{Kind: forge.KindGitLab, Host: glabForgeName + ":8443", Path: ownerRepo}

	// Act
	status, err := readThrough(t, repo, "https://"+glabForgeName+":8443/api/v4", "/projects/owner%2Frepo/merge_requests")

	// Assert
	if err != nil || status != http.StatusOK || len(theForge.all()) != 1 {
		t.Errorf("the read = %d, %v, and the forge heard %q; want it read straight from the forge",
			status, err, theForge.all())
	}
}

// glab sends every request through the proxy $GLAB_PROXY names, a
// redirect's hops included, whatever NO_PROXY says: it is passed over too.
func TestGlabPassesOverTheProxyItsOwnVariableNames(t *testing.T) {
	// Arrange
	noProxyNamed(t)
	t.Setenv("GLAB_PROXY", unreachableForTests)

	theForge, forgeAt := serverAt(t, true, answerJSON)
	installGoForgeCLI(t, glabProgram, map[string]string{glabForgeName + ":443": forgeAt}, "")

	repo := forge.Repo{Kind: forge.KindGitLab, Host: glabForgeName, Path: ownerRepo}

	// Act
	status, err := readThrough(t, repo, "https://"+glabForgeName+"/api/v4", "/projects/owner%2Frepo/merge_requests")

	// Assert
	if err != nil || status != http.StatusOK || len(theForge.all()) != 1 {
		t.Errorf("the read = %d, %v, and the forge heard %q; want it read straight from the forge",
			status, err, theForge.all())
	}
}

// unreachableForTests is a proxy the environment names that no test server
// is: a request sent to it fails.
const unreachableForTests = "http://127.0.0.1:1"
