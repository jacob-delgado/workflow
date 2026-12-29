// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/slackauth"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// webhookSecret is the secret path of a Slack webhook, embedded in a post error
// so a test can prove the response never carries it back to the client.
const webhookSecret = "T00000000/B00000000/SECRETSECRETSECRETSECRET"

// postAnnounce posts an announce request of fields against handler, encoded
// as JSON so a channel or a text that needs escaping reaches the server intact.
func postAnnounce(t *testing.T, handler http.Handler, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("encoding the announce request: %v", err)
	}

	return webtest.Send(t, handler, http.MethodPost, "/api/announce", string(body))
}

// doAnnounce posts an announcement to channel against a server over deps and cfg.
func doAnnounce(t *testing.T, deps webserver.Deps, cfg config.Config, channel string) *httptest.ResponseRecorder {
	t.Helper()

	return postAnnounce(t, webtest.Serve(t, deps, cfg), map[string]string{channelField: channel})
}

// announcePreviewed posts the announcement to channel against handler, carrying
// the text its preview showed.
func announcePreviewed(t *testing.T, handler http.Handler, channel, previewed string) *httptest.ResponseRecorder {
	t.Helper()

	return postAnnounce(t, handler, map[string]string{"channel": channel, "text": previewed})
}

// previewAnnouncement is the announcement's text as GET /api/announcement shows
// it from handler.
func previewAnnouncement(t *testing.T, handler http.Handler) string {
	t.Helper()

	recorder := webtest.Get(t, handler, "/api/announcement")
	if recorder.Code != http.StatusOK {
		t.Fatalf("preview status = %d, want 200", recorder.Code)
	}

	return webtest.Decode[api.Announcement](t, recorder).Text
}

func TestAnnounceRefusesAnAnnouncementThatChangedSinceItsPreview(t *testing.T) {
	t.Parallel()

	// Arrange
	// The pull request is open when the page previews the announcement and has
	// merged by the time it posts, so the announcement composed now is not the
	// one shown.
	state := forge.StateOpen
	posts := 0

	deps := webtest.FilledDeps()
	findPull := deps.Forge.FindPullRequest
	deps.Forge.FindPullRequest = func(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
		pull, found, err := findPull(ctx, branch)
		pull.State = state

		return pull, found, err
	}
	deps.Messaging.Post = func(context.Context, string, string) error {
		posts++

		return nil
	}

	handler := webtest.Serve(t, deps, config.Default())
	previewed := previewAnnouncement(t, handler)
	state = forge.StateMerged

	// Act
	recorder := announcePreviewed(t, handler, "#dev", previewed)

	// Assert
	failure := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusConflict || !strings.Contains(failure.Detail, "changed since it was previewed") {
		t.Errorf("status/detail = %d/%q, want 409 saying it changed since it was previewed", recorder.Code, failure.Detail)
	}

	if posts != 0 {
		t.Errorf("posted %d times, want nothing sent", posts)
	}
}

func TestAnnouncePostsTheTextItsPreviewShowed(t *testing.T) {
	t.Parallel()

	// Arrange
	var posted string

	deps := webtest.FilledDeps()
	deps.Messaging.Post = func(_ context.Context, _, text string) error {
		posted = text

		return nil
	}

	handler := webtest.Serve(t, deps, config.Default())
	previewed := previewAnnouncement(t, handler)

	// Act
	recorder := announcePreviewed(t, handler, "#dev", previewed)

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for an announcement unchanged since its preview", recorder.Code)
	}

	if posted != previewed {
		t.Errorf("posted %q, want the previewed %q", posted, previewed)
	}
}

func TestAnnouncePostsThePreviewWhenTheAuthorReadFailsAfterIt(t *testing.T) {
	t.Parallel()

	// Arrange
	// The forge says who the author is for the preview and cannot say by the
	// time of the post, so only the author kept from the preview can match it.
	var posted string

	asked := 0
	deps := webtest.FilledDeps()
	deps.Forge.Author = func(context.Context) (string, error) {
		asked++
		if asked > 1 {
			return "", webtest.ErrSeam
		}

		return webtest.TestAuthor, nil
	}
	deps.Messaging.Post = func(_ context.Context, _, text string) error {
		posted = text

		return nil
	}

	handler := webtest.Serve(t, deps, config.Default())
	previewed := previewAnnouncement(t, handler)

	// Act
	recorder := announcePreviewed(t, handler, "#dev", previewed)

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for the announcement its preview showed", recorder.Code)
	}

	if posted != previewed || !strings.Contains(posted, webtest.TestAuthor) {
		t.Errorf("posted %q, want the previewed %q, naming %s", posted, previewed, webtest.TestAuthor)
	}
}

func TestGetAnnouncementComposesThePreview(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := config.Default()
	cfg.Messaging.Channel = webtest.TestChannel

	// Act
	// webtest.FilledDeps has a pull request, an author, and the branch's issue.
	recorder := webtest.Get(t, webtest.Serve(t, webtest.FilledDeps(), cfg), "/api/announcement")

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	preview := webtest.Decode[api.Announcement](t, recorder)
	if !strings.Contains(preview.Text, "redact") || !strings.Contains(preview.Text, "PROJ-412") {
		t.Errorf("preview = %q, want the pull request title and the issue key", preview.Text)
	}

	if preview.Channel != webtest.TestChannel {
		t.Errorf("preview channel = %q, want the configured %s", preview.Channel, webtest.TestChannel)
	}
}

func TestGetAnnouncementUsesTheForgeNounAndIssueLink(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := webtest.FilledDeps()
	deps.Jira.BrowseURL = func(key jira.Key) string { return "https://jira.example.com/browse/" + string(key) }
	info := webserver.Info{Version: webtest.TestVersion, ForgeKind: forge.KindGitLab}

	// Act
	recorder := webtest.Get(t, webtest.ServeWith(t, deps, config.Default(), info), "/api/announcement")

	// Assert
	text := webtest.Decode[api.Announcement](t, recorder).Text
	if !strings.Contains(text, "merge request") || !strings.Contains(text, "browse/PROJ-412") {
		t.Errorf("preview = %q, want the merge-request noun and a link to the issue", text)
	}
}

func TestGetAnnouncementUsesThePullRequestNounForGitHub(t *testing.T) {
	t.Parallel()

	// Arrange
	info := webserver.Info{Version: webtest.TestVersion, ForgeKind: forge.KindGitHub}

	// Act
	recorder := webtest.Get(t, webtest.ServeWith(t, webtest.FilledDeps(), config.Default(), info), "/api/announcement")

	// Assert
	text := webtest.Decode[api.Announcement](t, recorder).Text
	if !strings.Contains(text, "pull request") || strings.Contains(text, "merge request") {
		t.Errorf("preview = %q, want the pull-request noun for a GitHub remote", text)
	}
}

func TestGetAnnouncementMarksAMergedPull(t *testing.T) {
	t.Parallel()

	// Arrange
	// The branch's pull request has merged, so the announcement marks the merge.
	deps := webtest.FilledDeps()
	deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
		return forge.PullRequest{Number: 42, URL: "https://x/42", Title: "redact", State: forge.StateMerged}, true, nil
	}

	// Act
	recorder := webtest.Get(t, webtest.Serve(t, deps, config.Default()), "/api/announcement")

	// Assert
	if text := webtest.Decode[api.Announcement](t, recorder).Text; !strings.Contains(text, "merged a pull request") {
		t.Errorf("preview = %q, want a merge announcement", text)
	}
}

func TestGetAnnouncementComposesTheSameWhateverCISays(t *testing.T) {
	t.Parallel()

	cases := map[string]func(context.Context, forge.PullRequest, string) (forge.CI, error){
		"a failed check": func(context.Context, forge.PullRequest, string) (forge.CI, error) {
			return forge.CI{State: forge.CIFailed}, nil
		},
		"CI cannot be read": func(context.Context, forge.PullRequest, string) (forge.CI, error) {
			return forge.CI{}, webtest.ErrSeam
		},
	}

	for name, check := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := webtest.FilledDeps()
			deps.Forge.CheckStatus = check

			// Act
			recorder := webtest.Get(t, webtest.Serve(t, deps, config.Default()), "/api/announcement")

			// Assert
			if text := webtest.Decode[api.Announcement](t, recorder).Text; !strings.Contains(text, "opened a pull request") {
				t.Errorf("preview = %q, want the ready announcement whatever its CI says", text)
			}
		})
	}
}

func TestAnnouncePostsToTheChosenChannel(t *testing.T) {
	t.Parallel()

	// Arrange
	var (
		toChannel string
		posted    string
	)

	deps := webtest.FilledDeps()
	deps.Messaging.Post = func(_ context.Context, channel, text string) error {
		toChannel = channel
		posted = text

		return nil
	}

	// Act
	recorder := doAnnounce(t, deps, config.Default(), "#releases")

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	if toChannel != "#releases" {
		t.Errorf("posted to %q, want #releases", toChannel)
	}

	if !strings.Contains(posted, "redact") {
		t.Errorf("posted %q, want the announcement text", posted)
	}

	if channel := webtest.Decode[api.Announcement](t, recorder).Channel; channel != "#releases" {
		t.Errorf("response channel = %q, want the chosen #releases", channel)
	}
}

func TestAnnounceFallsBackToTheConfiguredChannel(t *testing.T) {
	t.Parallel()

	// Arrange
	var toChannel string

	deps := webtest.FilledDeps()
	deps.Messaging.Post = func(_ context.Context, channel, _ string) error {
		toChannel = channel

		return nil
	}

	cfg := config.Default()
	cfg.Messaging.Channel = webtest.TestChannel

	// Act
	// An empty channel in the request falls back to the configured one.
	recorder := doAnnounce(t, deps, cfg, "")

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	if toChannel != webtest.TestChannel {
		t.Errorf("posted to %q, want the configured %s", toChannel, webtest.TestChannel)
	}
}

func TestAnnouncingToAChannelAWebhookCannotPostToIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	posted := 0

	deps := webtest.FilledDeps()
	deps.Messaging.Post = func(context.Context, string, string) error {
		posted++

		return nil
	}

	// Act
	recorder := doAnnounce(t, deps, teamsWebhook(), "#releases")

	// Assert
	failure := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(failure.Detail, "Slack user token") ||
		posted != 0 {
		t.Errorf("POST = %d %+v after %d posts; want 422 naming the user token and nothing posted",
			recorder.Code, failure, posted)
	}
}

func TestAPreviewForAChannelAWebhookCannotPostToIsRefused(t *testing.T) {
	t.Parallel()

	// Act
	recorder := webtest.Get(t, webtest.Serve(t, webtest.FilledDeps(), teamsWebhook()),
		"/api/announcement?channel=%23releases")

	// Assert
	if failure := webtest.Decode[api.Problem](t, recorder); recorder.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(failure.Detail, "Slack user token") {
		t.Errorf("GET = %d %+v, want 422 naming the user token", recorder.Code, failure)
	}
}

func TestAnnounceNeverForwardsTheWebhook(t *testing.T) {
	t.Parallel()

	// Every failure the messaging client can answer a post with, carrying the
	// webhook the way a client's error can; the answer says what to do, in words
	// that tell the failures apart, and never names the webhook.
	unprocessable, unreachable := http.StatusUnprocessableEntity, http.StatusBadGateway
	cases := map[string]struct {
		cause      error
		wantStatus int
		want       string
	}{
		"nothing set up": {
			messaging.ErrNoCredential, unprocessable,
			"run workflow slack login to post to Slack with your user token, or keep a webhook with " +
				"`workflow secret set webhook`",
		},
		"a webhook not on https": {messaging.ErrInsecureWebhook, unprocessable, "not an https address"},
		"the service refused":    {messaging.ErrRejected, unprocessable, "or that the webhook URL is current"},
		"the message refused": {
			messaging.PostRefusedError{Reason: "you are not in #dev; join it"},
			unprocessable,
			"the message was refused: you are not in #dev; join it",
		},
		"an undocumented answer": {messaging.ErrUnexpectedStatus, unreachable, "answered with a status it does not document"},
		"no answer":              {messaging.ErrUnreachable, unreachable, "check the network, then try again"},
		"asked to wait":          {httpx.ErrRateLimited, http.StatusServiceUnavailable, webtest.WaitAndTryAgain},
		"a redirect refused":     {httpx.ErrRedirected, unreachable, "check its configured address"},
		"an answer too large":    {httpx.ErrAnswerTooLarge, unreachable, "more than workflow reads"},
		"an answer too slow":     {httpx.ErrTimedOut, unreachable, "took too long to answer"},
		"a failure of no kind":   {webtest.ErrSeam, http.StatusInternalServerError, webtest.TryAgain},
		"a token store that would not take a write": {
			slackauth.ErrKeepRefused, http.StatusInternalServerError, "would not take a write, so nothing was spent",
		},
		"a token store whose file does not parse": {
			fmt.Errorf("%w (in the configuration file): %w", slackauth.ErrKeepRefused, config.ErrInvalid),
			unprocessable, "the configuration file on disk is not valid; workflow doctor says what is wrong with it",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := webtest.FilledDeps()
			deps.Messaging.Post = func(context.Context, string, string) error {
				return fmt.Errorf("posting to https://hooks.slack.com/services/%s: %w", webhookSecret, tt.cause)
			}

			// Act
			recorder := doAnnounce(t, deps, config.Default(), "#dev")

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if recorder.Code != tt.wantStatus || !strings.Contains(failure.Detail, tt.want) {
				t.Errorf("status/detail = %d/%q, want %d saying %q", recorder.Code, failure.Detail, tt.wantStatus, tt.want)
			}

			body := recorder.Body.String()
			if strings.Contains(body, "hooks.slack.com") || strings.Contains(body, webhookSecret) {
				t.Errorf("body = %q, leaks the webhook", body)
			}
		})
	}
}

func TestAnnounceIsUnavailableWithoutASlackSeam(t *testing.T) {
	t.Parallel()

	// Arrange
	// webtest.FilledDeps leaves Post nil.
	deps := webtest.FilledDeps()

	// Act
	recorder := doAnnounce(t, deps, config.Default(), "#dev")

	// Assert
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 when announcing is not available", recorder.Code)
	}
}

func TestGetAnnouncementIsAConflictWithoutAPullRequest(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := webtest.FilledDeps()
	deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
		return forge.PullRequest{}, false, nil
	}

	// Act
	recorder := webtest.Get(t, webtest.Serve(t, deps, config.Default()), "/api/announcement")

	// Assert
	if recorder.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409 when there is no pull request to preview", recorder.Code)
	}
}

func TestAnnouncingIsAConflictWithoutAPullRequest(t *testing.T) {
	t.Parallel()

	// There is nothing to announce without a pull request, whether the forge
	// finds none or there is no forge to ask.
	cases := map[string]func(webserver.Deps) webserver.Deps{
		"no pull request found": func(deps webserver.Deps) webserver.Deps {
			deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
				return forge.PullRequest{}, false, nil
			}

			return deps
		},
		webtest.NoForgeSeam: func(deps webserver.Deps) webserver.Deps {
			deps.Forge.FindPullRequest = nil

			return deps
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := mutate(webtest.FilledDeps())
			deps.Messaging.Post = func(context.Context, string, string) error { return nil }

			// Act
			recorder := doAnnounce(t, deps, config.Default(), "#dev")

			// Assert
			if recorder.Code != http.StatusConflict {
				t.Errorf("status = %d, want 409 when there is no pull request", recorder.Code)
			}
		})
	}
}
