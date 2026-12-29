// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// throughCLI is how requests reach repo's forge at base through the forge's
// own CLI, gh or glab, which signs each with the login it already holds, held
// to the forge's address (heldToTheForge), each run bounded by requests'
// timeout and the most read of an answer; false where the CLI is not
// installed.
func (e Environment) throughCLI(repo forge.Repo, base string, requests Requests) (ForgeAccess, bool) {
	program, known := forge.CLIProgram(repo.Kind)
	if !known || !e.Available(program) {
		return ForgeAccess{}, false
	}

	route := cliRoute{
		program: program, base: base, kind: repo.Kind,
		env: append(withoutTokenVariables(), heldToTheForge(repo)...),
	}

	return ForgeAccess{
		Doer:    forgeCLIDoer(e.captureAnswer(requests.Timeout), route),
		Token:   cliToken,
		Via:     "through " + program + "'s own login",
		Through: program,
	}, true
}

// cliHeadersLimit bounds the status line and headers a CLI writes ahead of
// an answer's body, as net/http's own client bounds a response's headers.
const cliHeadersLimit = 1 << 20

// captureAnswer is capture bounded by timeout, and by the most the forge
// client reads of an answer, with its headers: past it, the CLI is stopped
// as it writes, rather than its answer held whole before the client refuses
// it.
func (e Environment) captureAnswer(timeout time.Duration) forgeCapture {
	bounds := proc.Bounds{Time: timeout, Output: forge.BodyLimit + cliHeadersLimit}

	return func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
		found, err := e.found(program)
		if err != nil {
			return nil, err
		}

		return proc.CaptureBounded(ctx, bounds, found, input)
	}
}

// cliToken stands in for the forge client's token when the CLI carries the
// authentication itself. The client refuses to send a request with no token, and
// the CLI transport never reads this one, so a placeholder satisfies the guard
// without a real credential. The client masks its token wherever a forge's
// reason quotes it, so the placeholder is no word a forge writes.
const cliToken = "workflow-signed-by-the-forge-cli"

// forgeCapture runs a program with a request body on standard input and returns
// its standard output, the seam the CLI transport is tested through.
type forgeCapture func(ctx context.Context, program proc.Command, input []byte) ([]byte, error)

// cliRoute is how a forge's requests run through its CLI: the program, the
// forge's kind and API base, and the environment it runs in.
type cliRoute struct {
	program string
	base    string
	kind    forge.Kind
	env     []string
}

// forgeCLIDoer routes a forge request through gh or glab's `api` command instead
// of net/http, so the login the shell already holds — which an SSO gateway may
// require — carries the request. The command is asked to include the response
// headers, which parse straight back into the HTTP response the forge client
// reads. It runs under the request's own context, as net/http would, and
// capture bounds it as the HTTP client bounds a request: the transport
// outlives the call that chose it, kept with its connection. The CLI hands
// back its answer whole, a job log's too, so the bounds are on the whole
// request, where over HTTP a log is bounded part by part: its time, and its
// size, which past the most the client reads stops the CLI as it writes.
func forgeCLIDoer(capture forgeCapture, route cliRoute) forge.Doer {
	return func(request *http.Request) (*http.Response, error) {
		body, err := requestBody(request)
		if err != nil {
			return nil, err
		}

		command := proc.Command{
			Name: route.program, Args: cliArgs(request, route.base, route.kind, len(body) > 0), Env: route.env,
		}

		out, runErr := capture(request.Context(), command, body)

		response, parseErr := http.ReadResponse(bufio.NewReader(bytes.NewReader(out)), request)
		if parseErr != nil {
			return nil, cliFailure(route.program, runErr)
		}

		return response, nil
	}
}

// requestBody reads a request's body, or nil when it has none.
func requestBody(request *http.Request) ([]byte, error) {
	if request.Body == nil {
		return nil, nil
	}

	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the request body: %w", err)
	}

	return body, nil
}

// errUnreadableReply is a CLI's answer that is no HTTP response.
var errUnreadableReply = errors.New("unreadable response: not an HTTP answer")

// cliFailure explains a CLI transport that produced nothing to parse: the run's
// own error where there was one, otherwise that the answer was unreadable. The
// parse's own error is left out: it quotes what the program printed, which
// could be anything, a credential among it, and a failure reaches the screen.
func cliFailure(program string, runErr error) error {
	if errors.Is(runErr, proc.ErrOutputTooLarge) {
		return fmt.Errorf("%s api: %w (%d bytes)", program, httpx.ErrAnswerTooLarge, forge.BodyLimit)
	}

	if runErr != nil {
		return fmt.Errorf("%s api: %w", program, runErr)
	}

	return fmt.Errorf("%s api: %w", program, errUnreadableReply)
}

// cliArgs builds the `api` invocation for a request: the method, the body on
// standard input when there is one, the response headers included so the status
// survives, the host for glab, and the endpoint the CLI understands.
func cliArgs(request *http.Request, base string, kind forge.Kind, hasBody bool) []string {
	args := []string{"api", "--include"}

	// glab otherwise asks the host the working directory's remote names, which
	// need not be the repository's: the web serves several from one directory.
	// It refuses a port there, keeping a GitLab's port in its login's api_host,
	// so the name goes alone. gh takes the full URL, its host with it.
	if kind == forge.KindGitLab {
		args = append(args, "--hostname", request.URL.Hostname())
	}

	if request.Method != http.MethodGet {
		args = append(args, "-X", request.Method)
	}

	if hasBody {
		args = append(args, "--input", "-")
	}

	return append(args, cliEndpoint(request, base, kind))
}

// cliEndpoint is the endpoint each CLI takes: gh accepts the full URL, so a
// GitHub Enterprise host is reached with nothing more; glab takes the path under
// its own API root, so the base is trimmed off.
func cliEndpoint(request *http.Request, base string, kind forge.Kind) string {
	full := request.URL.String()
	if kind == forge.KindGitLab {
		return strings.TrimPrefix(full, base+"/")
	}

	return full
}

// withoutTokenVariables is the environment gh and glab run with: every
// variable either reads a token from, or signs in from, set empty, which each
// reads as unset. Each prefers such a variable to the login it keeps, and
// sends it to whatever host a request names, so without this a token
// workflow ignores where a keychain keeps credentials, or keeps from a host
// it is not for, would carry the request all the same. With them empty, the
// tool's own login carries it, or nothing does.
func withoutTokenVariables() []string {
	names := append(forge.TokenVariables(), "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN", "GLAB_ENABLE_CI_AUTOLOGIN")

	emptied := make([]string, 0, len(names))
	for _, name := range names {
		emptied = append(emptied, name+"=")
	}

	return emptied
}

// unreachableProxy is a proxy nothing answers at, since nothing listens on
// port 0: a request gh or glab sends through it fails before a byte of it,
// a login among them, leaves the machine.
const unreachableProxy = "http://127.0.0.1:0"

// heldToTheForge is the proxy environment gh or glab runs in for repo's
// forge, which keeps the login it signs with off any address but the
// forge's https one. Each follows a forge's redirect itself, and neither can
// be told not to; Go, which each is written in, sends a request to the proxy
// its variables name unless NO_PROXY passes over the host, and https
// straight to this machine's own addresses.
//
// Neither sends a plain http request, whatever its host: gh would sign a
// hop to http on the forge's own host, and NO_PROXY, which reads no scheme,
// would pass a hop to http://forge:443 over as readily as the https forge.
// So $HTTP_PROXY names unreachableProxy and $REQUEST_METHOD is set, which
// has Go take the program for a CGI script and refuse every request
// $HTTP_PROXY would carry, before NO_PROXY or a loopback host is read
// (golang.org/s/cgihttpproxy). glab, for GitLab, sends nothing at all but
// to the forge's host and port, a name under it included, as NO_PROXY
// reads a name: it carries its access token in a header Go copies onto a
// redirect to any host, so every other https address goes to
// unreachableProxy, as does a proxy $GLAB_PROXY names, which glab would
// put ahead of the rest. Any other kind, GitHub, keeps the environment's
// https proxy and NO_PROXY: gh signs no hop to another host, and GitHub
// keeps a job's log on another host it redirects to.
func heldToTheForge(repo forge.Repo) []string {
	plain := []string{"HTTP_PROXY=" + unreachableProxy, "http_proxy=" + unreachableProxy, "REQUEST_METHOD=GET"}

	if repo.Kind == forge.KindGitLab {
		return append(plain, onlyTo(repo.Host)...)
	}

	return plain
}

// onlyTo is the proxy environment that sends nothing but to host, at its
// https port: every https request elsewhere to unreachableProxy too.
func onlyTo(host string) []string {
	address := url.URL{Host: host}
	forgeAt := net.JoinHostPort(address.Hostname(), cmp.Or(address.Port(), "443"))

	return []string{
		"HTTPS_PROXY=" + unreachableProxy, "https_proxy=" + unreachableProxy, "GLAB_PROXY=",
		"NO_PROXY=" + forgeAt, "no_proxy=" + forgeAt,
	}
}

// runForgeCLI runs the forge's CLI as Run does, with every token variable
// empty: asked for its token, gh otherwise hands back one of theirs, for a
// host workflow keeps it from among them.
func (e Environment) runForgeCLI(ctx context.Context, name string, args ...string) ([]byte, error) {
	return e.runCommand(ctx, proc.Command{Name: name, Args: args, Env: withoutTokenVariables()})
}
