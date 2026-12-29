// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// A stand-in gh or glab that speaks HTTP as each does: through Go's own
// client, which follows a redirect and honors the proxy variables. gh signs a
// request, and each hop that keeps its Host, with "Authorization: token";
// glab puts its access token in a PRIVATE-TOKEN header on the request, which
// Go copies onto every hop, to whatever host. The test binary is the
// program: TestMain runs it as one when fakeCLIVariable names a flavor.
//
// Every name it reaches is mapped to a test server's address by
// fakeHostsVariable, so a forge can sit at a name no proxy variable passes
// over, as a loopback address is.

import (
	"cmp"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The variables the stand-in reads: which CLI it is, the login it signs
// with, the address each name it reaches maps to, as name:port=address
// pairs separated by commas, and for glab the api_host its login keeps for
// the host it is handed, where that holds a port.
const (
	fakeCLIVariable     = "WORKFLOW_TEST_FAKE_FORGE_CLI"
	fakeLoginVariable   = "WORKFLOW_TEST_FAKE_FORGE_LOGIN"
	fakeHostsVariable   = "WORKFLOW_TEST_FAKE_FORGE_HOSTS"
	fakeAPIHostVariable = "WORKFLOW_TEST_FAKE_FORGE_API_HOST"
)

// fakeLogin is the token the stand-in's own login holds.
const fakeLogin = "login-the-cli-keeps"

// fakeCall is an `api` invocation as the stand-in reads it.
type fakeCall struct {
	hostname string
	method   string
	endpoint string
	input    bool
}

// readFakeCall reads gh's or glab's `api` arguments.
func readFakeCall(args []string) fakeCall {
	call := fakeCall{method: http.MethodGet}

	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "api", "--include":
		case "--hostname":
			index++
			call.hostname = args[index]
		case "-X":
			index++
			call.method = args[index]
		case "--input":
			index++
			call.input = true
		default:
			call.endpoint = args[index]
		}
	}

	return call
}

// runFakeForgeCLI runs the stand-in as flavor, gh or glab, with args, and
// returns its exit status: the answer with its headers on standard output,
// as `api --include` writes it, or 1 and the failure on standard error.
func runFakeForgeCLI(flavor string, args []string) int {
	call := readFakeCall(args)

	address := call.endpoint
	if flavor == glabProgram {
		address = "https://" + cmp.Or(os.Getenv(fakeAPIHostVariable), call.hostname) + "/api/v4/" + call.endpoint
	}

	var body io.Reader
	if call.input {
		body = os.Stdin
	}

	request, err := http.NewRequestWithContext(context.Background(), call.method, address, body)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 1
	}

	if flavor == glabProgram {
		request.Header.Set("Private-Token", os.Getenv(fakeLoginVariable))
	}

	response, err := (&http.Client{Transport: fakeTransport(flavor)}).Do(request)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 1
	}

	defer func() { _ = response.Body.Close() }()

	_ = response.Write(os.Stdout)

	return 0
}

// fakeTransport is Go's transport, honoring the proxy variables, dialing the
// names fakeHostsVariable maps, trusting the test servers' certificates, and
// for gh signing each hop that keeps the Host of the one before it. glab
// sends every request through the proxy $GLAB_PROXY names, where it names
// one, past the other variables.
func fakeTransport(flavor string) http.RoundTripper {
	transport := &http.Transport{
		Proxy:       http.ProxyFromEnvironment,
		DialContext: mappedDial(os.Getenv(fakeHostsVariable)),
		// A test's stand-in, reaching only its own test servers.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}

	if flavor == glabProgram {
		proxy, err := url.Parse(os.Getenv("GLAB_PROXY"))
		if err == nil && proxy.Host != "" {
			transport.Proxy = http.ProxyURL(proxy)
		}

		return transport
	}

	return ghSigning{next: transport, login: os.Getenv(fakeLoginVariable)}
}

// ghSigning signs a request as gh's AddAuthTokenHeader does: the first, and
// any redirect that keeps the Host of the hop before it, whatever its scheme.
type ghSigning struct {
	next  http.RoundTripper
	login string
}

var _ http.RoundTripper = ghSigning{}

// RoundTrip signs request where gh would, then sends it.
func (g ghSigning) RoundTrip(request *http.Request) (*http.Response, error) {
	previous := request.Response
	if previous == nil || requestHost(previous.Request) == requestHost(request) {
		request = request.Clone(request.Context())
		request.Header.Set("Authorization", "token "+g.login)
	}

	return g.next.RoundTrip(request) //nolint:wrapcheck // a stand-in passes the transport's failure on as gh does
}

// requestHost is the host a request is for, as gh reads it: its Host, or
// with none set, its URL's.
func requestHost(request *http.Request) string {
	if request.Host != "" {
		return request.Host
	}

	return request.URL.Host
}

// mappedDial dials a name hosts maps to its address, and anything else, a
// proxy's address among them, as it is.
func mappedDial(hosts string) func(ctx context.Context, network, address string) (net.Conn, error) {
	mapped := map[string]string{}

	for pair := range strings.SplitSeq(hosts, ",") {
		name, to, found := strings.Cut(pair, "=")
		if found {
			mapped[name] = to
		}
	}

	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if to, found := mapped[address]; found {
			address = to
		}

		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
}

// installGoForgeCLI puts on PATH a stand-in flavor, gh or glab, signing in
// with fakeLogin, that reaches each name of hosts, name:port, at its
// address, and for glab reaches the host it is handed at apiHost, where
// that is not empty.
func installGoForgeCLI(t *testing.T, flavor string, hosts map[string]string, apiHost string) {
	t.Helper()

	pairs := make([]string, 0, len(hosts))
	for name, address := range hosts {
		pairs = append(pairs, name+"="+address)
	}

	slices.Sort(pairs)

	dir := t.TempDir()
	write(t, filepath.Join(dir, flavor), "#!/bin/sh\nexec env "+
		fakeCLIVariable+"="+flavor+" "+fakeLoginVariable+"="+fakeLogin+" "+fakeAPIHostVariable+"='"+apiHost+"' "+
		fakeHostsVariable+"='"+strings.Join(pairs, ",")+"' '"+os.Args[0]+"' \"$@\"\n", 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
