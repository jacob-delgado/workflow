// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/gittest"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/tui"
)

// Answers a first run types.
const (
	firstRunJira    = "https://jira.example.com"
	firstRunToken   = "first-run-token-4242"
	firstRunWebhook = "https://hooks.slack.com/services/T0/B0/firstrun"
)

// Questions a first run asks.
const (
	askedToken    = "Your Jira personal access token"
	askedWebhook  = "A Slack incoming webhook URL"
	authenticated = "authenticates as Fred F. User (fred)"
)

// firstRun is a session with no configuration file and no issues, over a
// setup that writes where the test chose and checks the token with a Jira
// that answers with status, keeping a token in a fake keychain.
type firstRun struct {
	where  setup.Where
	kept   map[keychain.Service]string
	status int
	// confluenceStatus is what Confluence answers a check of its token with.
	confluenceStatus int
	// noKeychain, when set, is a machine with no keychain, whose file keeps
	// the token.
	noKeychain bool
	// held, when set, keeps the check with Jira from answering once armed.
	held *hold
	// checked is the Authorization each check with Jira sent, in order, and
	// confluenceChecked each check with Confluence.
	checked           []string
	confluenceChecked []string
	checkedMu         sync.Mutex
}

// jira is a Jira that answers who the token is with the run's status.
func (r *firstRun) jira(request *http.Request) (*http.Response, error) {
	r.checkedMu.Lock()
	r.checked = append(r.checked, request.Header.Get("Authorization"))
	r.checkedMu.Unlock()

	return &http.Response{
		StatusCode: r.status, Header: http.Header{"Content-Type": {"application/json"}},
		Body:    io.NopCloser(strings.NewReader(`{"displayName":"Fred F. User","name":"fred"}`)),
		Request: request,
	}, nil
}

// keep is the fake keychain.
func (r *firstRun) keep(_ context.Context, service keychain.Service, secret string) error {
	r.kept[service] = secret

	return nil
}

// stored is the Jira token the fake keychain keeps for the first run's Jira.
func (r *firstRun) stored() string {
	return r.kept[keychain.JiraToken(firstRunJira)]
}

// newFirstRun is a first run over a Jira that answers with status.
func newFirstRun(t *testing.T, status int) *firstRun {
	t.Helper()

	return &firstRun{
		where: setup.Where{WorkDir: t.TempDir(), HomeDir: t.TempDir()}, kept: map[keychain.Service]string{},
		status: status, confluenceStatus: http.StatusOK,
	}
}

// deps is the session's world, with the setup the run guides.
func (r *firstRun) deps(t *testing.T) tui.Deps {
	t.Helper()

	working := reposWorld()
	working.issues = nil
	deps := working.deps()

	guide := setup.Guide{
		Where: r.where, Doer: jira.Doer(r.jira), Confluence: jira.Doer(r.confluence),
		Credentials: config.CredentialStoreMacOSKeychain, StoreSecret: r.keep, Git: proc.Run,
	}
	if r.noKeychain {
		guide.Credentials, guide.StoreSecret = config.CredentialStoreFiles, nil
	}

	deps.Settings.Setup = seams.Setup{
		Offer: guide.Offer,
		Check: func(ctx context.Context, settings config.Jira) (string, error) {
			if r.held != nil {
				r.held.wait()
			}

			return guide.Check(ctx, settings)
		},
		CheckConfluence: guide.CheckConfluence,
		Write:           guide.Write,
	}

	return deps
}

// model is the session, sized and loaded, and dry run when asked.
func (r *firstRun) model(t *testing.T, dryRun bool) tui.Model {
	t.Helper()

	model := tui.New(config.Default(), config.ErrNotFound, r.deps(t))
	if dryRun {
		model = model.WithDryRun()
	}

	model = sized(t, model, 120, 40)

	return drain(t, model, model.Init())
}

// keyed is the session, sized and loaded, with a ui.keys map.
func (r *firstRun) keyed(t *testing.T, keys map[string]string) tui.Model {
	t.Helper()

	cfg := config.Default()
	cfg.UI.Keys = keys
	model := sized(t, tui.New(cfg, config.ErrNotFound, r.deps(t)), 120, 40)

	return drain(t, model, model.Init())
}

// jiraTyped is the keys that type Jira's address and token, up to the check.
func jiraTyped() []string {
	return []string{pasted(firstRunJira), keyEnter, pasted(firstRunToken), keyEnter}
}

// toTheToken is the keys that open the form, keep the repository, and type
// Jira's address and token, up to the check.
func toTheToken() []string {
	return append([]string{keyEnter, keyEnter}, jiraTyped()...)
}

// toTheTokenAtHome is toTheToken with the home directory chosen for the file.
func toTheTokenAtHome() []string {
	return append([]string{keyEnter, downAction, keyEnter}, jiraTyped()...)
}

// webhookTyped is the keys that type the webhook, up to the last look before
// the write.
func webhookTyped() []string {
	return []string{pasted(firstRunWebhook), keyEnter}
}

// throughEveryQuestion is toTheToken, then Confluence left out and the
// webhook, up to the last look before the write.
func throughEveryQuestion() []string {
	return append(append(toTheToken(), keyEnter), webhookTyped()...)
}

// throughEveryQuestionAtHome is toTheTokenAtHome, then Confluence left out
// and the webhook, up to the last look before the write.
func throughEveryQuestionAtHome() []string {
	return append(append(toTheTokenAtHome(), keyEnter), webhookTyped()...)
}

func TestTheNoFileScreenOffersToSetOneUpHere(t *testing.T) {
	t.Parallel()

	// Act
	view := newFirstRun(t, http.StatusOK).model(t, false).View().Content

	// Assert
	requireScreen(t, view, config.NoConfigHeadline, "enter sets one up here.",
		"Or create one with `workflow config init`.")

	if footer := footerLine(view); !strings.Contains(footer, "enter set up") {
		t.Errorf("the footer = %q, want it to offer enter to set up", footer)
	}
}

func TestSetUpChecksTheTokenAndNeverShowsIt(t *testing.T) {
	t.Parallel()

	// Act
	asked := typing(t, newFirstRun(t, http.StatusOK).model(t, false), toTheTokenAtHome()...)

	// Assert
	view := asked.View().Content
	requireScreen(t, view, authenticated, askedConfluence)
	refuseScreen(t, view, firstRunToken)
}

func TestSetUpWritesTheFileWithTheTokenInTheKeychainAndReopens(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	answered := typing(t, run.model(t, false), throughEveryQuestionAtHome()...)

	// Act
	written, cmd := pressed(t, answered, keyEnter)
	written = drain(t, written, cmd)

	// Assert
	if written.Destination().Dir() != apiCmd {
		t.Fatalf("the write ended for %q, want workflow reopened in %s", written.Destination().Dir(), apiCmd)
	}

	contents, err := os.ReadFile(run.where.Path(setup.Home))
	if err != nil || strings.Contains(string(contents), firstRunToken) || run.stored() != firstRunToken {
		t.Errorf("wrote %q (%v), keychain %q; want the token in the keychain alone", contents, err, run.stored())
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: run.where.Path(setup.Home)})
	if err != nil || cfg.Jira.BaseURL != firstRunJira || cfg.Messaging.WebhookURL != "" ||
		cfg.Messaging.Webhook != "slack" || run.kept["workflow-webhook slack"] != firstRunWebhook {
		t.Errorf("wrote %+v (%v), want Jira's address and the webhook named, its URL in the keychain", cfg, err)
	}
}

func TestSetUpKeepsTheTokenInTheFileWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.noKeychain = true
	answered := typing(t, run.model(t, false), throughEveryQuestionAtHome()...)

	// Act
	written, cmd := pressed(t, answered, keyEnter)
	drain(t, written, cmd)

	// Assert
	cfg, _, err := config.LoadLayersAt(config.Files{Home: run.where.Path(setup.Home)})
	if err != nil || cfg.Jira.Token.Reveal() != firstRunToken || len(run.kept) != 0 {
		t.Errorf("wrote %+v (%v), keychain %q; want the token in the file alone", cfg.Redacted().Jira, err, run.kept)
	}
}

func TestSetUpInARepositoryKeepsTheTokenInTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	answered := typing(t, run.model(t, false), append(toTheToken(), keyEnter, keyEnter)...)

	// Act
	written, cmd := pressed(t, answered, keyEnter)
	written = drain(t, written, cmd)

	// Assert
	cfg, _, err := config.LoadLayersAt(config.Files{Repo: run.where.Path(setup.Repository)})
	if err != nil || cfg.Jira.Token != "" || run.stored() != firstRunToken || written.Destination().Dir() != apiCmd {
		t.Errorf("wrote %+v (%v), keychain kept the token %t, reopened in %q; want the repository's file holding "+
			"no token, the keychain keeping it, and workflow reopened", cfg.Redacted().Jira, err,
			run.stored() == firstRunToken, written.Destination().Dir())
	}
}

func TestSetUpArrivesOnTheIssuesPaneSayingSo(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	answered := typing(t, run.model(t, false), throughEveryQuestion()...)
	written, cmd := pressed(t, answered, keyEnter)
	written = drain(t, written, cmd)
	reopened := sized(t, tui.New(completeConfig(), nil, reposWorld().deps()), 120, 40)

	// Act
	arrived := reopened.Arrived(written.Destination())

	// Assert
	requireScreen(t, arrived.View().Content, "set up with", "Issues")
	refuseScreen(t, arrived.View().Content, "Where should the file go?")
}

func TestSetUpAsksWhatToDoWhenJiraRefusesTheToken(t *testing.T) {
	t.Parallel()

	// Act
	asked := typing(t, newFirstRun(t, http.StatusUnauthorized).model(t, false), toTheToken()...)

	// Assert
	requireScreen(t, asked.View().Content, "The Jira check did not pass", "Jira did not accept the token",
		"Type the token again", "Keep them anyway", "Leave Jira out")
}

func TestSetUpLeavingJiraOutWritesNoJira(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusUnauthorized)

	keys := append(toTheToken(), "down", "down", keyEnter, keyEnter)
	answered := typing(t, run.model(t, false), keys...)

	// Act
	written, cmd := pressed(t, answered, keyEnter)
	drain(t, written, cmd)

	// Assert
	cfg, _, err := config.LoadLayersAt(config.Files{Home: run.where.Path(setup.Repository)})
	if err != nil || cfg.Jira.BaseURL != "" || cfg.Jira.Token != "" {
		t.Errorf("wrote Jira %+v (%v), want Jira left out", cfg.Jira, err)
	}
}

func TestSetUpGoesToTheHomeDirectoryWhenChosen(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	answered := typing(t, run.model(t, false), keyEnter, "down", keyEnter, keyEnter, keyEnter, keyEnter)

	// Act
	written, cmd := pressed(t, answered, keyEnter)
	drain(t, written, cmd)

	// Assert
	_, err := os.Stat(run.where.Path(setup.Home))
	if err != nil {
		t.Errorf("nothing written to the home directory: %v", err)
	}
}

func TestSetUpEscGoesBackAQuestion(t *testing.T) {
	t.Parallel()

	// Arrange
	atURL := typing(t, newFirstRun(t, http.StatusOK).model(t, false), keyEnter, keyEnter)

	// Act
	back := typing(t, atURL, keyEsc)

	// Assert
	requireScreen(t, back.View().Content, "Where should the file go?")
}

func TestSetUpUnderDryRunWritesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	answered := typing(t, run.model(t, true), keyEnter, keyEnter, keyEnter, keyEnter, keyEnter)

	// Act
	held := typing(t, answered, keyEnter)

	// Assert
	_, err := os.Stat(run.where.Path(setup.Repository))
	if !os.IsNotExist(err) || held.Destination().Dir() != "" {
		t.Errorf("a dry run wrote the file (%v) or reopened (%q)", err, held.Destination().Dir())
	}

	requireScreen(t, held.View().Content, "dry run: would write")
}

func TestSetUpUnderDryRunAsksForConfluenceAfterTheCheck(t *testing.T) {
	t.Parallel()

	// Act
	asked := typing(t, newFirstRun(t, http.StatusOK).model(t, true), toTheTokenAtHome()...)

	// Assert
	requireScreen(t, asked.View().Content, authenticated, askedConfluence)
}

func TestSettingsWithNoFileOpensTheSetUp(t *testing.T) {
	t.Parallel()

	// Act
	opened := typing(t, newFirstRun(t, http.StatusOK).model(t, false), reposKey, "S")

	// Assert
	requireScreen(t, opened.View().Content, "Set up workflow", "Where should the file go?")
}

func TestSetUpInARepositorySaysToIgnoreTheFile(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)

	gittest.Run(t, run.where.WorkDir, "init", "--quiet")

	answered := typing(t, run.model(t, false), throughEveryQuestion()...)
	written, cmd := pressed(t, answered, keyEnter)
	written = drain(t, written, cmd)
	reopened := sized(t, tui.New(completeConfig(), nil, reposWorld().deps()), 120, 40)

	// Act
	arrived := reopened.Arrived(written.Destination())

	// Assert
	requireScreen(t, arrived.View().Content, "set up; add it to .gitignore")
}

func TestSetUpsLastLookSaysTheFileKeepsTheTokenWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.noKeychain = true

	// Act
	asked := typing(t, run.model(t, false), throughEveryQuestionAtHome()...)

	// Assert
	requireScreen(t, asked.View().Content, "Token      in the file")
}

func TestSetUpsLastLookNamesEveryAnswerButTheCredentials(t *testing.T) {
	t.Parallel()

	// Act
	asked := typing(t, newFirstRun(t, http.StatusOK).model(t, false), throughEveryQuestionAtHome()...)

	// Assert
	view := asked.View().Content
	requireScreen(t, view, "Write ", "Jira       "+firstRunJira, "Confluence (skipped)", "Token      in your keychain",
		"Slack      a webhook")
	refuseScreen(t, view, firstRunToken, firstRunWebhook)

	if footer := footerLine(view); !strings.Contains(footer, "enter write") || !strings.Contains(footer, "esc back") {
		t.Errorf("the footer = %q, want write and back", footer)
	}
}

func TestSetUpSaysTheCheckRunsWhileJiraIsAsked(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.held = newHold(t)
	keys := toTheToken()
	typed := typing(t, run.model(t, false), keys[:len(keys)-1]...)
	run.held.armed.Store(true)

	// Act
	asking := holding(t, run.held, typed, keyEnter)

	// Assert
	run.held.requireReached(t)
	requireScreen(t, asking.View().Content, "checking the token with Jira")
}

func TestSetUpTypesAPasteIntoTheField(t *testing.T) {
	t.Parallel()

	// Arrange
	atURL := typing(t, newFirstRun(t, http.StatusOK).model(t, false), keyEnter, keyEnter)

	// Act
	updated, _ := atURL.Update(tea.PasteMsg{Content: firstRunJira})

	// Assert
	requireScreen(t, concrete(t, updated).View().Content, "> "+firstRunJira)
}

func TestSetUpTypesTheTokenAgainWhenAsked(t *testing.T) {
	t.Parallel()

	// Act
	again := typing(t, newFirstRun(t, http.StatusUnauthorized).model(t, false), append(toTheToken(), keyEnter)...)

	// Assert
	requireScreen(t, again.View().Content, askedToken)
}

func TestSetUpChecksOnlyTheTokenTypedAgain(t *testing.T) {
	t.Parallel()

	// Arrange
	const retyped = "retyped-token-1717"

	run := newFirstRun(t, http.StatusUnauthorized)
	refused := typing(t, run.model(t, false), toTheToken()...)

	// Act
	typing(t, refused, keyEnter, pasted(retyped), keyEnter)

	// Assert
	run.checkedMu.Lock()
	defer run.checkedMu.Unlock()

	if len(run.checked) != 2 {
		t.Fatalf("Jira was asked %d times, want once for each token typed", len(run.checked))
	}

	if run.checked[1] != "Bearer "+retyped {
		t.Errorf("the second check sent %d characters of token, want only the %d typed again",
			len(strings.TrimPrefix(run.checked[1], "Bearer ")), len(retyped))
	}
}

func TestSetUpKeepsAFailedCheckWhenAsked(t *testing.T) {
	t.Parallel()

	// Act
	kept := typing(t, newFirstRun(t, http.StatusUnauthorized).model(t, false),
		append(toTheTokenAtHome(), "down", keyEnter)...)

	// Assert
	requireScreen(t, kept.View().Content, askedConfluence)
}

func TestSetUpEscWalksBackThroughTheQuestions(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		keys []string
		want string
	}{
		"from the write":           {keys: throughEveryQuestion(), want: askedWebhook},
		"from the webhook":         {keys: append(toTheToken(), keyEnter), want: askedConfluence},
		"from Confluence":          {keys: toTheToken(), want: askedToken},
		"from Confluence at home":  {keys: toTheTokenAtHome(), want: askedToken},
		"from a check":             {keys: toTheToken(), want: askedToken},
		"with Jira left out":       {keys: []string{keyEnter, keyEnter, keyEnter}, want: "Jira's address"},
		"from the token":           {keys: []string{keyEnter, keyEnter, "a", keyEnter}, want: "Jira's address"},
		"cancels at the first one": {keys: []string{keyEnter}, want: "enter sets one up here."},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			status := http.StatusOK
			if name == "from a check" {
				status = http.StatusUnauthorized
			}

			asked := typing(t, newFirstRun(t, status).model(t, false), each.keys...)

			// Act
			back := typing(t, asked, keyEsc)

			// Assert
			requireScreen(t, back.View().Content, each.want)
		})
	}
}

func TestSetUpSaysWhyAWriteWasRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	answered := typing(t, run.model(t, false), throughEveryQuestion()...)

	err := os.WriteFile(run.where.Path(setup.Repository), []byte(`{}`), config.FileMode)
	if err != nil {
		t.Fatalf("writing a file meanwhile: %v", err)
	}

	// Act
	refused, cmd := pressed(t, answered, keyEnter)
	refused = drain(t, refused, cmd)

	// Assert
	requireScreen(t, refused.View().Content, "already exists")
}

func TestTheNoFileScreenNamesConfigInitWhereSetUpIsNotWired(t *testing.T) {
	t.Parallel()

	// Arrange
	working := reposWorld()
	working.issues = nil
	model := sized(t, tui.New(config.Default(), config.ErrNotFound, working.deps()), 120, 40)

	// Act
	view := drain(t, model, model.Init()).View().Content

	// Assert
	requireScreen(t, view, config.InitStep)
	refuseScreen(t, view, "sets one up here")
}

func TestSetUpWithoutAHomeDirectoryOffersTheRepositoryAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.where.HomeDir = ""

	// Act
	asked := typing(t, run.model(t, false), keyEnter)

	// Assert
	view := asked.View().Content
	requireScreen(t, view, "Where should the file go?", "this repository")

	if rows := strings.Count(view, "your home directory"); rows != 1 {
		t.Errorf("the screen names your home directory %d times, want only in the hint:\n%s", rows, view)
	}
}

func TestSetUpNeverOffersToKeepAnAddressThatIsNotOne(t *testing.T) {
	t.Parallel()

	// Arrange
	keys := []string{
		keyEnter, keyEnter, pasted("https://fred:hunter2@jira.example.com"), keyEnter, pasted(firstRunToken), keyEnter,
	}

	// Act
	asked := typing(t, newFirstRun(t, http.StatusOK).model(t, false), keys...)

	// Assert
	view := asked.View().Content
	requireScreen(t, view, "The Jira check did not pass", "Type the address again", "Leave Jira out")
	refuseScreen(t, view, "Keep them anyway")
}

func TestSetUpTypesTheAddressAgainWhenItIsNotOne(t *testing.T) {
	t.Parallel()

	// Arrange
	keys := []string{
		keyEnter, keyEnter, pasted("jira.example.com"), keyEnter, pasted(firstRunToken), keyEnter, keyEnter,
	}

	// Act
	again := typing(t, newFirstRun(t, http.StatusOK).model(t, false), keys...)

	// Assert
	requireScreen(t, again.View().Content, "Jira's address, such as")
}

func TestSetupOffersNoChoiceOfWhereTheTokenGoes(t *testing.T) {
	t.Parallel()

	// Act
	asked := typing(t, newFirstRun(t, http.StatusOK).model(t, false), append(toTheToken(), keyEnter)...)

	// Assert
	view := asked.View().Content
	requireScreen(t, view, askedWebhook)
	refuseScreen(t, view, "Where should the token be kept?", "In the file")
}
