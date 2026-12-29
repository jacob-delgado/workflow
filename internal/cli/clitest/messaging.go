// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package clitest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/store"
)

// SlackWorkspace is the Slack workspace the fake Slack's token is for, which
// a test keeps its owners' links in.
const SlackWorkspace = "T0ACME"

// SlackAuthTest is the path of Slack's auth.test, which names the token's
// workspace and user.
const SlackAuthTest = "/auth.test"

// SlackPostMessage is the path of Slack's chat.postMessage, which a post is
// sent to.
const SlackPostMessage = "/chat.postMessage"

// SlackLoggedInConfig is a GitHub forge through its CLI, announcing to Slack with a user
// token good for an hour, whose credentials the file keeps, so no keychain is
// read and no refresh is due.
func SlackLoggedInConfig() string {
	return slackConfigExpiring(time.Now().Add(time.Hour))
}

// SlackDueConfig is SlackLoggedInConfig with a user token that has expired,
// so the next post, or doctor --online, refreshes it first.
func SlackDueConfig() string {
	return slackConfigExpiring(time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC))
}

// slackConfigExpiring is SlackLoggedInConfig with a user token expiring at.
func slackConfigExpiring(at time.Time) string {
	return `{"forge":{"cli":true,"kind":"github","host":"github.com"},` +
		`"messaging":{"client_id":"1234.5678",` +
		`"refresh_token":"xoxe-1-refresh","access_token":"xoxe.xoxp-1-held",` +
		`"expires_at":"` + at.UTC().Format(time.RFC3339) + `","channel":"#dev"}}`
}

// TaggingScopes are the scopes workflow slack login asks for, which the fake
// Slack's auth.test lists the token as granted.
const TaggingScopes = "chat:write,users:read,channels:read,groups:read,usergroups:read"

// SlackAnswer is what the fake Slack answers on one path.
type SlackAnswer struct {
	Status int
	Body   string
}

// SlackFake is a Slack Web API on this machine, which every Slack request of
// the test's commands is sent to; it keeps the text of every post, and the
// channel each was posted in.
type SlackFake struct {
	lock    sync.Mutex
	answers map[string]SlackAnswer
	// first answers the first request on a path in place of answers.
	first    map[string]SlackAnswer
	granted  string
	asked    map[string]int
	posted   []string
	channels []string
}

// FakeSlack serves Slack's answers for the token SlackLoggedInConfig keeps —
// ana and a bot in #dev, the api-reviewers group, workspace SlackWorkspace,
// granted TaggingScopes — with changed replacing any of them by path, and
// points the commands at it until the test ends.
func FakeSlack(t *testing.T, changed map[string]SlackAnswer) *SlackFake {
	t.Helper()

	identity := `{"ok":true,"team":"Acme","user":"ana","team_id":"` + SlackWorkspace + `"}`
	answers := map[string]SlackAnswer{
		SlackAuthTest:            {http.StatusOK, identity},
		"/users.conversations":   {http.StatusOK, `{"ok":true,"channels":[{"id":"C0DEV","name":"dev"}]}`},
		"/conversations.members": {http.StatusOK, `{"ok":true,"members":["U0ANA","U0BOT"]}`},
		"/users.list": {http.StatusOK, `{"ok":true,"members":[` +
			`{"id":"U0ANA","name":"ana","profile":{"display_name":"Ana Souza"}},` +
			`{"id":"U0BOT","name":"robot","is_bot":true,"profile":{}}]}`},
		"/usergroups.list": {http.StatusOK, `{"ok":true,"usergroups":[{"id":"S0API","handle":"api-reviewers"}]}`},
		SlackPostMessage:   {http.StatusOK, `{"ok":true}`},
	}
	maps.Copy(answers, changed)

	slack := &SlackFake{answers: answers, first: map[string]SlackAnswer{}, granted: TaggingScopes, asked: map[string]int{}}
	server := httptest.NewServer(http.HandlerFunc(slack.answer))
	t.Cleanup(server.Close)
	SetVariable(t, credentials.SlackAPIVariable, server.URL)

	return slack
}

// AnswerFirst makes the fake answer the first request on path with answer,
// and every later one as it did.
func (s *SlackFake) AnswerFirst(path string, answer SlackAnswer) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.first[path] = answer
}

// Grant makes auth.test list the token as granted scopes instead.
func (s *SlackFake) Grant(scopes string) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.granted = scopes
}

// Count is how many requests the fake answered at path.
func (s *SlackFake) Count(path string) int {
	s.lock.Lock()
	defer s.lock.Unlock()

	return s.asked[path]
}

// Post is the one post the fake was sent, failing the test unless there was
// exactly one.
func (s *SlackFake) Post(t *testing.T) string {
	t.Helper()

	s.lock.Lock()
	defer s.lock.Unlock()

	if len(s.posted) != 1 {
		t.Fatalf("Slack was sent %d posts (%q), want one", len(s.posted), s.posted)
	}

	return s.posted[0]
}

// Channel is the channel of the one post the fake was sent, failing the test
// unless there was exactly one.
func (s *SlackFake) Channel(t *testing.T) string {
	t.Helper()

	s.lock.Lock()
	defer s.lock.Unlock()

	if len(s.channels) != 1 {
		t.Fatalf("Slack was sent %d posts (in %q), want one", len(s.channels), s.channels)
	}

	return s.channels[0]
}

// answer keeps a post's text and channel and answers from the path's answer,
// or with Slack's unknown_method.
func (s *SlackFake) answer(writer http.ResponseWriter, request *http.Request) {
	s.lock.Lock()
	s.asked[request.URL.Path]++
	granted := s.granted
	answer, known := s.answers[request.URL.Path]

	if first, once := s.first[request.URL.Path]; once && s.asked[request.URL.Path] == 1 {
		answer, known = first, true
	}
	s.lock.Unlock()

	if request.URL.Path == SlackAuthTest {
		writer.Header().Set("X-Oauth-Scopes", granted)
	}

	if request.URL.Path == SlackPostMessage {
		var message struct {
			Channel string `json:"channel"`
			Text    string `json:"text"`
		}

		body, _ := io.ReadAll(request.Body)
		_ = json.Unmarshal(body, &message)

		s.lock.Lock()
		s.posted = append(s.posted, message.Text)
		s.channels = append(s.channels, message.Channel)
		s.lock.Unlock()
	}

	if !known {
		answer = SlackAnswer{http.StatusOK, `{"ok":false,"error":"unknown_method"}`}
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(answer.Status)
	_, _ = writer.Write([]byte(answer.Body))
}

// SlackClientID is the Slack app's client ID the login is given.
const SlackClientID = "1234.5678"

// fakePull is the number of the pull request the fake forges answer with.
const fakePull = 7

// AnnouncedEarlier is a home whose store remembers the fake forge's pull request
// 7 announced at moment, as an earlier session — of the interface or of
// announce — leaves it: keyed by the repository's host and path.
func AnnouncedEarlier(t *testing.T, moment messaging.Moment) string {
	t.Helper()

	home := t.TempDir()

	err := RecordAnnounced(t.Context(), home, moment)
	if err != nil {
		t.Fatalf("seeding the store: %v", err)
	}

	return home
}

// RecordAnnounced records, in the store under home, the fake forge's pull
// request 7 announced at moment: claimed, and its post confirmed.
func RecordAnnounced(ctx context.Context, home string, moment messaging.Moment) error {
	dir, err := StoreDir(home)
	if err != nil {
		return err
	}

	kept, announced := store.New(dir, store.ModeWrites), store.Announce{Pull: fakePull, Moment: int(moment)}

	claim, err := kept.ClaimAnnounce(ctx, fakeRepoKey, announced, time.Now())
	if err != nil {
		return fmt.Errorf("claiming the announcement: %w", err)
	}

	return kept.ConfirmAnnounce(ctx, fakeRepoKey, announced, claim.Generation, time.Now())
}

// StoreDir is the directory a run with home as its home, and no
// $XDG_STATE_HOME of the test's choosing, keeps its store in.
func StoreDir(home string) (string, error) {
	env := IsolatedEnvironment(Place{Home: home})

	dir, err := store.Dir(runtime.GOOS, home, func(name string) (string, bool) {
		value, ok := env[name]

		return value, ok
	})
	if err != nil {
		return "", fmt.Errorf("finding the store under %s: %w", home, err)
	}

	return dir, nil
}

// fakeRepoKey is the key the store keeps the fake forge's repository under:
// its host and path.
const fakeRepoKey = "github.com/owner/repo"

// CapturingWebhook is a local https webhook that accepts every post and keeps
// each body's text.
type CapturingWebhook struct {
	mu    sync.Mutex
	texts []string
	URL   string
}

// NewCapturingWebhook serves a capturing webhook for the test's length.
func NewCapturingWebhook(t *testing.T) *CapturingWebhook {
	t.Helper()

	hook := &CapturingWebhook{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body struct {
			Text string `json:"text"`
		}

		_ = json.NewDecoder(request.Body).Decode(&body)

		hook.mu.Lock()
		hook.texts = append(hook.texts, body.Text)
		hook.mu.Unlock()

		_, _ = writer.Write([]byte("ok"))
	}))
	t.Cleanup(server.Close)

	hook.URL = server.URL + "/services/x"

	return hook
}

// Posted is every text posted so far.
func (h *CapturingWebhook) Posted() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return append([]string(nil), h.texts...)
}

// Audited is every write the audit recorded in the store a run with home as
// its home keeps, the newest first, failing the test when it cannot be read.
func Audited(t *testing.T, home string) []store.AuditEntry {
	t.Helper()

	dir, err := StoreDir(home)
	if err != nil {
		t.Fatal(err)
	}

	written, err := store.New(dir, store.ModeWrites).ReadOnly().WritesSince(t.Context(), time.Time{})
	if err != nil {
		t.Fatalf("reading the audit: %v", err)
	}

	return written
}
