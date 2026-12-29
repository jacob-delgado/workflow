// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// Answers the page's first run sends.
const (
	setupPath      = "/api/config/setup"
	setupJira      = "https://jira.internal.example"
	setupToken     = "typed-in-the-page-5150"
	setupAnswering = `{"displayName":"Fred F. User","name":"fred"}`
)

// firstRun is a server with no configuration file, over a setup that writes
// into directories of the test's own and checks with a Jira answering with
// status, and a Confluence with confluenceStatus; stored is the last secret
// the keychain kept, and items each under its item; reached records each
// directory the server took up again.
type firstRun struct {
	where            setup.Where
	status           int
	confluenceStatus int
	keychain         bool
	stored           string
	items            map[keychain.Service]string
	reached          []string
	noted            []string
}

// newFirstRun is a first run over a Jira that answers with status, and a
// Confluence that knows any token.
func newFirstRun(t *testing.T, status int) *firstRun {
	t.Helper()

	return &firstRun{
		where: setup.Where{WorkDir: t.TempDir(), HomeDir: t.TempDir()}, status: status,
		confluenceStatus: http.StatusOK, items: map[keychain.Service]string{},
	}
}

// jira answers who the token is with the run's status.
func (r *firstRun) jira(request *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: r.status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(setupAnswering)), Request: request,
	}, nil
}

// deps wires the run's setup, the keychain where the run has one, and a way
// to take the file up.
func (r *firstRun) deps(t *testing.T) webserver.Deps {
	t.Helper()

	guide := setup.Guide{
		Where: r.where, Doer: jira.Doer(r.jira), Confluence: jira.Doer(r.confluence),
		Credentials: config.CredentialStoreFiles, Git: proc.Run,
	}
	if r.keychain {
		guide.Credentials = config.CredentialStoreMacOSKeychain
		guide.StoreSecret = func(_ context.Context, service keychain.Service, secret string) error {
			r.stored, r.items[service] = secret, secret

			return nil
		}
	}

	deps := webserver.Deps{
		Credentials:  guide.Credentials,
		Repositories: seams.Repositories{Here: seams.Place{Dir: r.where.WorkDir}, Home: r.where.HomeDir},
		Unexpected:   func(_ config.Config, err error) { r.noted = append(r.noted, err.Error()) },
		Settings: seams.Settings{
			Setup: seams.Setup{
				Offer:           guide.Offer,
				Check:           guide.Check,
				CheckConfluence: guide.CheckConfluence,
				Write:           guide.Write,
			},
		},
	}
	deps.Reach = func(_ context.Context, dir string) (webserver.World, error) {
		r.reached = append(r.reached, dir)

		cfg, err := config.Load(dir, r.where.HomeDir)
		next := deps
		next.Settings.Setup = seams.Setup{}

		return webserver.World{Deps: next, Config: cfg, Info: webserver.Info{Version: webtest.TestVersion}}, err
	}

	return deps
}

// handler is the run's server.
func (r *firstRun) handler(t *testing.T) http.Handler {
	t.Helper()

	return webtest.Serve(t, r.deps(t), config.Default())
}

// setupBody is a request to set up in the repository with the typed token,
// unchecked when keep says.
func setupBody(t *testing.T, keep bool) string {
	t.Helper()

	return setupBodyAt(t, api.SetupPlaceNameRepository, keep)
}

// setupBodyAt is setupBody for the file at place.
func setupBodyAt(t *testing.T, place api.SetupPlaceName, keep bool) string {
	t.Helper()

	body, err := json.Marshal(api.SetupRequest{
		Place: place, JiraBaseURL: setupJira, JiraToken: setupToken, ConfluenceBaseURL: "", ConfluenceToken: "",
		WebhookURL: "", KeepUnchecked: keep,
	})
	if err != nil {
		t.Fatalf("encoding the request: %v", err)
	}

	return string(body)
}

func TestSetupIsOfferedWhereNoFileApplies(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.keychain = true

	// Act
	offer := webtest.Decode[api.SetupOffer](t, webtest.Get(t, run.handler(t), setupPath))

	// Assert
	if !offer.Needed || len(offer.Places) != 2 || offer.Places[0].Place != api.SetupPlaceNameRepository ||
		offer.Places[1].Shown != "~/"+config.FileName || offer.CredentialStore != api.CredentialStoreKeychain {
		t.Errorf("offer = %+v, want setup needed, the repository first and home shown from home, "+
			"the keychain keeping the token", offer)
	}
}

func TestTheConfigurationIsNotFoundWhereNoFileApplies(t *testing.T) {
	t.Parallel()

	// Act
	recorder := webtest.Get(t, newFirstRun(t, http.StatusOK).handler(t), "/api/config")

	// Assert
	failure := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusNotFound || failure.Code != api.ProblemCodeNotFound {
		t.Errorf("status %d, problem %+v; want 404 not_found", recorder.Code, failure)
	}
}

func TestSetupWritesTheFileAndServesItWithoutTheToken(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.keychain = true

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBodyAt(t, api.SetupPlaceNameHome, false))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)
	if recorder.Code != http.StatusOK || result.JiraUser != "Fred F. User (fred)" || !result.Keychain ||
		!result.Reopened || result.Shown == "" {
		t.Fatalf("status %d, result %+v; want the file written, the user named and the server reopened",
			recorder.Code, result)
	}

	contents, err := os.ReadFile(result.Path)
	if err != nil || strings.Contains(string(contents), setupToken) || run.stored != setupToken {
		t.Errorf("wrote %q (%v), keychain %q; want the token in the keychain alone", contents, err, run.stored)
	}
}

func TestAfterASetupTheConfigurationIsServedMasked(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	handler := run.handler(t)
	webtest.Send(t, handler, http.MethodPost, setupPath, setupBody(t, false))

	// Act
	read := webtest.Get(t, handler, "/api/config")

	// Assert
	body := read.Body.String()
	if read.Code != http.StatusOK || !strings.Contains(body, setupJira) || strings.Contains(body, setupToken) {
		t.Errorf("after the setup GET /api/config = %d %s, want the file served, its token masked", read.Code, body)
	}
}

func TestSetupKeepsTheTokenInTheFileWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: result.Path})
	if err != nil || cfg.Jira.Token.Reveal() != setupToken || run.stored != "" {
		t.Errorf("wrote %+v (%v), keychain %q; want the token in the file alone", cfg.Jira, err, run.stored)
	}
}

func TestSetupNeverAnswersOrNotesTheToken(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()

			// Arrange
			run := newFirstRun(t, status)

			// Act
			recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBody(t, false))

			// Assert
			noted := strings.Join(run.noted, " ")
			if strings.Contains(recorder.Body.String(), setupToken) || strings.Contains(noted, setupToken) {
				t.Errorf("the answer %s or the notes %q carry the token", recorder.Body.String(), noted)
			}
		})
	}
}

func TestSetupRefusesATokenJiraDoesNotAccept(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusUnauthorized)

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	failure := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusUnprocessableEntity || failure.Code != api.ProblemCodeCheckFailed ||
		strings.Contains(failure.Detail, "jira.internal.example") {
		t.Errorf("status %d, problem %+v; want check_failed naming no host", recorder.Code, failure)
	}

	_, err := os.Stat(run.where.Path(setup.Repository))
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused check left a file: %v", err)
	}
}

func TestSetupKeepsATokenUncheckedWhenAsked(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusUnauthorized)

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBody(t, true))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)
	if recorder.Code != http.StatusOK || result.JiraUser != "" {
		t.Errorf("status %d, result %+v; want the file written unchecked", recorder.Code, result)
	}
}

func TestSetupIsRefusedWhereAFileApplies(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	cfg := config.Default()
	cfg.Path = run.where.Path(setup.Home)

	// Act
	recorder := webtest.Send(t, webtest.Serve(t, run.deps(t), cfg), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	failure := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusConflict || failure.Code != api.ProblemCodeConflict {
		t.Errorf("status %d, problem %+v; want 409", recorder.Code, failure)
	}
}

func TestSetupTakesTheFileUpWhereTheServerWorks(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)

	// Act
	webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	if len(run.reached) != 1 || run.reached[0] != run.where.WorkDir {
		t.Errorf("reached %q, want the server to take the file up in %s", run.reached, run.where.WorkDir)
	}
}

func TestSetupTakesUpAFileMadeSinceTheServerStarted(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	handler := run.handler(t)

	err := os.WriteFile(run.where.Path(setup.Repository), []byte(`{"jira":{"project":"BYHAND"}}`), config.FileMode)
	if err != nil {
		t.Fatalf("writing the file by hand: %v", err)
	}

	// Act
	recorder := webtest.Send(t, handler, http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	read := webtest.Get(t, handler, "/api/config")
	if recorder.Code != http.StatusConflict || read.Code != http.StatusOK ||
		!strings.Contains(read.Body.String(), "BYHAND") {
		t.Errorf("setup = %d, then GET /api/config = %d %s; want 409 and the file made by hand served",
			recorder.Code, read.Code, read.Body.String())
	}
}

func TestTwoSetupsAtOnceWriteOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	deps := run.deps(t)
	check := deps.Settings.Setup.Check

	var asked atomic.Int32

	deps.Settings.Setup.Check = func(ctx context.Context, settings config.Jira) (string, error) {
		asked.Add(1)
		time.Sleep(100 * time.Millisecond)

		return check(ctx, settings)
	}
	handler := webtest.Serve(t, deps, config.Default())

	// Act
	codes := make(chan int, 2)

	var both sync.WaitGroup
	for range 2 {
		both.Go(func() { codes <- webtest.Send(t, handler, http.MethodPost, setupPath, setupBody(t, false)).Code })
	}

	both.Wait()
	close(codes)

	// Assert
	answered := slices.Sorted(func(yield func(int) bool) {
		for code := range codes {
			yield(code)
		}
	})
	if !slices.Equal(answered, []int{http.StatusOK, http.StatusConflict}) || asked.Load() != 1 {
		t.Errorf("two setups at once answered %v, asking Jira %d times; want one written and one 409, Jira asked once",
			answered, asked.Load())
	}
}

func TestSetupWithJiraLeftOutAsksNoOne(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusUnauthorized)
	body := `{"place":"home","jira_base_url":"","jira_token":"","confluence_base_url":"","confluence_token":"",` +
		`"webhook_url":"","keep_unchecked":false}`

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, body)

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)
	if recorder.Code != http.StatusOK || result.JiraUser != "" || result.Path != run.where.Path(setup.Home) {
		t.Errorf("status %d, result %+v; want the home file written with no Jira", recorder.Code, result)
	}
}

func TestSetupNeverWritesOverAFileAtThePathChosen(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	path := run.where.Path(setup.Repository)

	err := os.WriteFile(path, []byte(`{}`), config.FileMode)
	if err != nil {
		t.Fatalf("writing the file already there: %v", err)
	}

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	kept, readErr := os.ReadFile(path)
	if recorder.Code != http.StatusConflict || readErr != nil || string(kept) != `{}` {
		t.Errorf("status %d, file %q (%v); want 409 and the file kept", recorder.Code, kept, readErr)
	}
}

func TestSetupKeepsTheTokenOfARepositoryFileInTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.keychain = true

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)

	written, err := os.ReadFile(result.Path)
	if recorder.Code != http.StatusOK || !result.Keychain || run.stored != setupToken || err != nil ||
		strings.Contains(string(written), setupToken) {
		t.Errorf("status %d, result %+v, file %q (%v); want the repository's file holding no token, "+
			"the keychain keeping it", recorder.Code, result, written, err)
	}
}

func TestSetupWithNoWayToTakeTheFileUpSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	deps := run.deps(t)
	deps.Reach = nil

	// Act
	recorder := webtest.Send(t, webtest.Serve(t, deps, config.Default()), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)
	if recorder.Code != http.StatusOK || result.Reopened {
		t.Errorf("status %d, result %+v; want the file written and not taken up", recorder.Code, result)
	}
}

func TestSetupThatCannotBeTakenUpIsNoted(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	deps := run.deps(t)
	deps.Reach = func(context.Context, string) (webserver.World, error) { return webserver.World{}, errSetupUnreachable }

	// Act
	recorder := webtest.Send(t, webtest.Serve(t, deps, config.Default()), http.MethodPost, setupPath, setupBody(t, false))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)
	if result.Reopened || len(run.noted) != 1 {
		t.Errorf("result %+v, noted %q; want it not taken up, and why noted", result, run.noted)
	}
}

// errSetupUnreachable is a directory the server could not wire again.
var errSetupUnreachable = errors.New("the directory could not be wired")

func TestSetupNamesTheCheckThatDidNotPass(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		status  int
		address string
		want    string
	}{
		"no Jira there":   {status: http.StatusNotFound, address: setupJira, want: "no Jira answers"},
		"something else":  {status: http.StatusTeapot, address: setupJira, want: "could not check the token"},
		"Jira is refused": {status: http.StatusForbidden, address: setupJira, want: "Jira did not accept"},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run := newFirstRun(t, each.status)
			body := strings.Replace(setupBody(t, false), setupJira, each.address, 1)

			// Act
			recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, body)

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if failure.Code != api.ProblemCodeCheckFailed || !strings.Contains(failure.Detail, each.want) {
				t.Errorf("problem %+v, want check_failed saying %q", failure, each.want)
			}
		})
	}
}

func TestSetupNeverKeepsAnAddressThatIsNotOne(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"not an address":          "jira.example.com",
		"a password inside it":    "https://fred:hunter2@jira.example.com",
		"http to another machine": "http://jira.example.com",
	}

	for name, address := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run := newFirstRun(t, http.StatusOK)
			body := strings.Replace(setupBody(t, true), setupJira, address, 1)

			// Act
			recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, body)

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			_, statErr := os.Stat(run.where.Path(setup.Repository))

			if recorder.Code != http.StatusUnprocessableEntity || failure.Code != api.ProblemCodeUnprocessable ||
				!strings.Contains(failure.Detail, "not an https address, or http to this machine,") ||
				strings.Contains(failure.Detail, "keep") || strings.Contains(failure.Detail, "hunter2") ||
				!errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("status %d, problem %+v, file %v; want 422 unprocessable naming the address, "+
					"offering no keeping, and nothing written", recorder.Code, failure, statErr)
			}
		})
	}
}

func TestSetupOffersNothingWhereItIsNotWired(t *testing.T) {
	t.Parallel()

	// Act
	offer := webtest.Decode[api.SetupOffer](t, webtest.Get(t, webtest.Serve(t, webserver.Deps{}, config.Default()),
		setupPath))

	// Assert
	if offer.Needed || len(offer.Places) != 0 {
		t.Errorf("offer = %+v, want nothing offered", offer)
	}
}

func TestSetupRefusesHomeWithoutAHomeDirectory(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.where.HomeDir = ""

	body, err := json.Marshal(api.SetupRequest{
		Place: api.SetupPlaceNameHome, JiraBaseURL: setupJira, JiraToken: setupToken,
	})
	if err != nil {
		t.Fatalf("encoding the request: %v", err)
	}

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath, string(body))

	// Assert
	failure := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusUnprocessableEntity || failure.Code != api.ProblemCodeUnprocessable {
		t.Errorf("status %d, problem %+v; want 422 unprocessable", recorder.Code, failure)
	}
}

func TestSetupWhoseWriteFailsSaysWhyByItsKind(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		failure  error
		wantCode int
		wantKind api.ProblemCode
	}{
		// Made between the look for one and the write, which never writes over it.
		"a file made meanwhile": {failure: setup.ErrExists, wantCode: http.StatusConflict, wantKind: api.ProblemCodeConflict},
		"a write that fails": {
			failure: webtest.ErrSeam, wantCode: http.StatusInternalServerError, wantKind: api.ProblemCodeInternal,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run := newFirstRun(t, http.StatusOK)
			deps := run.deps(t)
			deps.Settings.Setup.Write = func(context.Context, setup.Request) (setup.Written, error) {
				return setup.Written{}, tt.failure
			}

			// Act
			served := webtest.Serve(t, deps, config.Default())
			recorder := webtest.Send(t, served, http.MethodPost, setupPath, setupBody(t, false))

			// Assert
			if failure := webtest.Decode[api.Problem](t, recorder); recorder.Code != tt.wantCode || failure.Code != tt.wantKind {
				t.Errorf("status/code %d/%s, want %d/%s", recorder.Code, failure.Code, tt.wantCode, tt.wantKind)
			}
		})
	}
}
