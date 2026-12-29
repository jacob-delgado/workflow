// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// The command line against the keychain of the machine the tests run on,
// reached only through clitest.RealKeychain: every test here is skipped
// unless WORKFLOW_REAL_KEYCHAIN is 1, which only CI's keychain jobs set, each
// on a keychain it throws away. A credential kept with `workflow secret set`
// or `workflow slack login` reaches the service it is for, a fake on this
// machine, and is found nowhere else: not in the world's home, its
// repository or the store under that home, nor in anything printed. These
// tests run one at a time: each holds keychain.Slack, one item for every
// test, unheld as it starts.

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// The paths the fakes answer on: Jira's, the forge's as GitHub Enterprise
// serves its API, and Slack's.
const (
	jiraMyself     = "/rest/api/2/myself"
	jiraSearch     = "/rest/api/2/search"
	forgeUser      = "/api/v3/user"
	forgePulls     = "/api/v3/repos/owner/repo/pulls"
	gitlabUser     = "/api/v4/user"
	realBranch     = "fix/PROJ-1-login"
	realHeaderName = "X-Gateway"
	realWebhook    = "team"
	forgeLoopback  = "127.0.0.1"
)

// canary is a secret no test could come by but the one that made it.
func canary(t *testing.T) string {
	t.Helper()

	return "canary-" + rand.Text()
}

// recorder is a service of the test's own on this machine, over https,
// that answers each path it knows with its body and any other with {}, and
// keeps every request it was sent whole: its address, headers and body.
type recorder struct {
	lock  sync.Mutex
	heard []string
	url   string
}

// newRecorder serves a recorder answering answers, by path, for the test's
// length.
func newRecorder(t *testing.T, answers map[string]string) *recorder {
	t.Helper()

	service := &recorder{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var sent strings.Builder

		_ = request.Write(&sent)

		service.lock.Lock()
		service.heard = append(service.heard, sent.String())
		service.lock.Unlock()

		body, known := answers[request.URL.Path]
		if !known {
			body = "{}"
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	service.url = server.URL

	return service
}

// sent is every request the recorder heard, whole, one after another.
func (r *recorder) sent() string {
	r.lock.Lock()
	defer r.lock.Unlock()

	return strings.Join(r.heard, "\n")
}

// requests is how many requests the recorder heard.
func (r *recorder) requests() int {
	r.lock.Lock()
	defer r.lock.Unlock()

	return len(r.heard)
}

// realJira is a Jira of the test's own, answering doctor and a search.
func realJira(t *testing.T) *recorder {
	t.Helper()

	return newRecorder(t, map[string]string{jiraMyself: clitest.JiraFixture, jiraSearch: clitest.SearchFixture("PROJ-1")})
}

// realForge is a GitHub Enterprise of the test's own, on this machine, the
// repository on realBranch whose origin it serves, and the home file's forge
// settings that name it, of the kind forgeKind names, which the test writes
// beside its own: the home file is the one file read.
func realForge(t *testing.T, forgeKind string) (*recorder, string, string) {
	t.Helper()

	forge := newRecorder(t, map[string]string{
		forgeUser:                  `{"login":"octo","name":"Octo Cat"}`,
		gitlabUser:                 `{"username":"octo","name":"Octo Cat"}`,
		forgePulls:                 clitest.OpenPull("Add login"),
		forgePulls + "/7":          `{"mergeable":true}`,
		forgePulls + "/7/reviews":  `[]`,
		"/api/v3/repos/owner/repo": `{"allow_merge_commit":true}`,
	})

	repo := clitest.PRRepo(t, realBranch)
	clitest.Git(t, repo, "remote", "add", "origin", forge.url+"/owner/repo.git")
	host := strings.TrimPrefix(forge.url, "https://")

	return forge, repo, `"kind": "` + forgeKind + `", "host": "` + host + `"`
}

// realPlace is a world in dir with a home of its own, on this machine's own
// keychain, touching the items named.
func realPlace(t *testing.T, dir string, touched ...keychain.Service) clitest.Place {
	t.Helper()

	return clitest.Place{Dir: dir, Home: clitest.Home(t), Keychain: clitest.RealKeychain(t, touched...)}
}

// keep keeps secret with `workflow secret set` and the arguments given,
// typed at its hidden prompt, failing the test where it is not kept.
func keep(t *testing.T, where clitest.Place, secret string, args ...string) {
	t.Helper()

	command := append([]string{"secret", "set"}, args...)

	printed, err := clitest.RunStreamsAt(t, where, clitest.Scripted(nil, []string{secret}), command...)
	if err != nil {
		t.Fatalf("secret set %s = %v (%+v)", strings.Join(args, " "), err, printed)
	}
}

// requireNowhere fails the test where any of secrets is in anything printed,
// or in a file under the world's home, which holds its store, or its
// repository, naming the file and never the secret.
func requireNowhere(t *testing.T, where clitest.Place, printed clitest.Streams, secrets ...string) {
	t.Helper()

	for number, secret := range secrets {
		if strings.Contains(printed.Stdout+printed.Stderr, secret) {
			t.Errorf("the output holds secret %d", number)
		}

		for _, holding := range filesHolding(t, secret, where.Home, where.Dir) {
			t.Errorf("%s holds secret %d", holding, number)
		}
	}
}

// filesHolding is every file under each of dirs that holds secret.
func filesHolding(t *testing.T, secret string, dirs ...string) []string {
	t.Helper()

	var holding []string

	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() {
				return err
			}

			contents, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("reading %s: %w", path, err)
			}

			if strings.Contains(string(contents), secret) && !slices.Contains(holding, path) {
				holding = append(holding, path)
			}

			return nil
		})
		if err != nil {
			t.Fatalf("reading what %s holds: %v", dir, err)
		}
	}

	return holding
}

// kept is what the item for service holds in the keychain where's runs reach.
func kept(t *testing.T, where clitest.Place, service keychain.Service) (string, error) {
	t.Helper()

	finding, err := keychain.Remembered(where.Keychain).Find(t.Context())
	if err != nil {
		return "", err
	}

	item, err := finding.Item(service)
	if err != nil {
		return "", err
	}

	return item.Read(t.Context())
}

func TestRealKeychainKeepsTokensSecretSetAndDoctorSendsEachToItsService(t *testing.T) {
	// Arrange
	jira, jiraToken, headerValue, forgeToken := realJira(t), canary(t), canary(t), canary(t)
	forge, repo, forgeSettings := realForge(t, "github")
	where := realPlace(t, repo, keychain.JiraToken(jira.url), keychain.JiraHeader(jira.url, realHeaderName),
		keychain.ForgeToken(forgeLoopback))
	clitest.WriteFile(t, where.Home, `{"forge": {`+forgeSettings+`}, "jira": {"base_url": "`+jira.url+
		`", "headers": {"`+realHeaderName+`": ""}}}`)
	keep(t, where, jiraToken, "jira")
	keep(t, where, headerValue, "jira-header", realHeaderName)
	keep(t, where, forgeToken, "forge", forgeLoopback)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert

	if !strings.Contains(jira.sent(), "Bearer "+jiraToken) || !strings.Contains(jira.sent(), headerValue) {
		t.Errorf("doctor --online = %v; Jira was not sent the token and the header kept (%+v)", err, printed)
	}

	if !strings.Contains(forge.sent(), forgeToken) {
		t.Errorf("doctor --online = %v; the forge was not sent the token kept (%+v)", err, printed)
	}

	requireNowhere(t, where, printed, jiraToken, headerValue, forgeToken)
}

func TestRealKeychainPostsToTheWebhookKeptForItsName(t *testing.T) {
	// Arrange
	hook, path, forgeToken := newRecorder(t, nil), canary(t), canary(t)
	forge, repo, forgeSettings := realForge(t, "github")
	address := hook.url + "/services/" + path
	where := realPlace(t, repo, keychain.Webhook(realWebhook), keychain.ForgeToken(forgeLoopback))
	clitest.WriteFile(t, where.Home, `{"forge": {`+forgeSettings+`}, "messaging": {"webhook": "`+realWebhook+`"}}`)
	keep(t, where, address, "webhook")
	keep(t, where, forgeToken, "forge", forgeLoopback)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "announce", "--yes")

	// Assert
	if err != nil || hook.requests() != 1 || !strings.Contains(hook.sent(), "/services/"+path) {
		t.Errorf("announce --yes = %v (%+v), posting %d times; want one post to the address kept",
			err, printed, hook.requests())
	}

	if !strings.Contains(forge.sent(), forgeToken) {
		t.Errorf("the forge was not sent the token kept:\n%s", forge.sent())
	}

	requireNowhere(t, where, printed, path, forgeToken)
}

// realSlack is a Slack of the test's own on this machine, which the
// commands are pointed at, giving a pair at oauth.v2.access as renewed says.
func realSlack(t *testing.T, renewed string) *recorder {
	t.Helper()

	slack := newRecorder(t, map[string]string{
		clitest.SlackAuthTest: `{"ok":true,"team":"Acme","user":"ana","team_id":"` + clitest.SlackWorkspace + `"}`,
		slackRefresh:          renewed,
	})
	clitest.SetVariable(t, credentials.SlackAPIVariable, slack.url)

	return slack
}

// installation is Slack's answer to a login's code it accepts, with access
// and refresh as authed_user's pair.
func installation(access, refresh string) string {
	return `{"ok":true,"authed_user":{"token_type":"user","access_token":"xoxe.xoxp-1-` + access +
		`","refresh_token":"xoxe-1-` + refresh + `","expires_in":43200}}`
}

func TestRealKeychainKeepsThePairASlackLoginIsGiven(t *testing.T) {
	// Arrange
	code, access, refresh := canary(t), canary(t), canary(t)
	slack := realSlack(t, installation(access, refresh))
	person := browserOpening(t, 0, approving(code))
	where := realPlace(t, t.TempDir())
	clitest.WriteFile(t, where.Home, `{"messaging": {"kind": "slack", "channel": "#dev"}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	held, readErr := kept(t, where, keychain.Slack)
	if err != nil || readErr != nil || !strings.Contains(held, refresh) || strings.Contains(held, "client_secret") {
		t.Fatalf("slack login = %v (%+v), the item read %v; want the pair Slack gave kept, and no client secret",
			err, printed, readErr)
	}

	if !strings.Contains(slack.sent(), code) {
		t.Errorf("Slack was not sent the code the browser came back with:\n%s", slack.sent())
	}

	requireNowhere(t, where, printed, code, access, refresh)
}

func TestRealKeychainSecretRemoveLeavesTheItemEmpty(t *testing.T) {
	// Arrange
	jira := realJira(t)
	where := realPlace(t, t.TempDir(), keychain.JiraToken(jira.url))
	clitest.WriteFile(t, where.Home, `{"jira": {"base_url": "`+jira.url+`"}}`)
	keep(t, where, canary(t), "jira")

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.Scripted([]string{"y"}, nil), "secret", "remove", "jira")

	// Assert
	_, readErr := kept(t, where, keychain.JiraToken(jira.url))
	if err != nil || !errors.Is(readErr, keychain.ErrNotStored) {
		t.Errorf("secret remove jira = %v (%+v), then the item read %v; want it empty", err, printed, readErr)
	}
}
