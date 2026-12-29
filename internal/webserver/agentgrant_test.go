// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// agentLife is how long the agent sessions here last, and agentName what
// they are called.
const (
	agentLife = time.Hour
	agentName = "agent"
)

// agentWorld is the server's world over deps, its stream pushing once a
// minute.
func agentWorld(deps webserver.Deps) webserver.World {
	return webserver.World{
		Deps: deps, Config: config.Default(),
		Info: webserver.Info{Version: webtest.TestVersion, StreamInterval: time.Minute},
	}
}

func TestAnAgentsStreamEndsWhenItsSessionExpires(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		handler, _ := webtest.ServeAgent(t, agentWorld(webtest.FilledDeps()),
			edge.Grant{Name: agentName, Tier: tier.Read, Life: agentLife})
		stream := webtest.OpenStream(t, handler, "/api/events")

		// Act
		time.Sleep(agentLife)
		synctest.Wait()

		// Assert
		select {
		case <-stream.Done:
		default:
			t.Error("the agent's event stream is still open once its session has expired")
		}
	})
}

func TestAnAgentsStreamEndsWhenItsSessionIsRevoked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		handler, sessions := webtest.ServeAgent(t, agentWorld(webtest.FilledDeps()),
			edge.Grant{Name: agentName, Tier: tier.Read, Life: agentLife})
		stream := webtest.OpenStream(t, handler, "/api/events")

		synctest.Wait()

		// Act
		err := sessions.Revoke(sessions.Agents()[0].ID)

		synctest.Wait()

		// Assert
		if err != nil {
			t.Fatalf("revoking: %v", err)
		}

		select {
		case <-stream.Done:
		default:
			t.Error("the agent's event stream is still open once its session was revoked")
		}
	})
}

func TestAnAgentsWriteGoesOnPastItsExpiry(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		held := webtest.NewHeld()
		deps := webtest.FilledDeps()
		deps.Jira.Comment = func(ctx context.Context, _ jira.Key, text string) (jira.Comment, error) {
			err := held.Wait(ctx)

			return jira.Comment{Body: text}, err
		}
		handler, _ := webtest.ServeAgent(t, agentWorld(deps),
			edge.Grant{Name: agentName, Tier: tier.Notify, Bounds: projectBounds(), Life: agentLife})
		answered := commentAsked(t, handler)

		<-held.Entered

		// Act
		time.Sleep(agentLife)
		close(held.Release)

		// Assert
		err := held.EndedWith(t)
		if err != nil {
			t.Errorf("the comment's context ended with its session: %v", err)
		}

		if recorder := <-answered; recorder.Code != http.StatusOK {
			t.Errorf("the comment answered %d: %s", recorder.Code, recorder.Body.String())
		}
	})
}

// commentAsked posts a comment on PROJ-1 through handler on a goroutine of
// its own, as the HTTP server serves each request, and hands back its
// answer once there is one.
func commentAsked(t *testing.T, handler http.Handler) <-chan *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/issues/PROJ-1/comment",
		strings.NewReader(`{"text":"hi"}`))
	request.Host = webtest.LoopbackHost
	request.Header.Set("Content-Type", "application/json")

	answered := make(chan *httptest.ResponseRecorder, 1)

	go func() {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		answered <- recorder
	}()

	return answered
}

// otherProject is a project the fixtures' issues are not of.
const otherProject = "ABC"

// projectBounds give the fixtures' project, PROJ, alone.
func projectBounds() tier.Bounds {
	return tier.Bounds{Projects: []string{webtest.TestProject}, ForgeIssues: false}
}

// boundedGrant is an agent session at notify given only the project ABC,
// not the fixtures' PROJ.
func boundedGrant() edge.Grant {
	bounds := tier.Bounds{Projects: []string{otherProject}, ForgeIssues: false}

	return edge.Grant{Name: agentName, Tier: tier.Notify, Bounds: bounds, Life: agentLife}
}

func TestAnAgentsWriteToAnIssueOutsideItsProjectsIsRefused(t *testing.T) {
	t.Parallel()

	issue := "/api/issues/" + webtest.TestKey
	writes := map[string]struct{ method, path, body string }{
		"a link":       {method: http.MethodPost, path: issue + "/link", body: ""},
		"a transition": {method: http.MethodPost, path: issue + "/transition", body: ""},
		"a comment":    {method: http.MethodPost, path: issue + "/comment", body: `{"text":"hi"}`},
		"a status change": {
			method: http.MethodPost, path: issue + "/transitions", body: `{"transition_id":"31","fields":[]}`,
		},
		"an assignment": {method: http.MethodPut, path: issue + "/assignee", body: `{"assignee":"ana.lopez"}`},
		"a worklog":     {method: http.MethodPost, path: issue + "/worklog", body: `{"time_spent":"1h"}`},
		"an open for a branch naming it": {
			method: http.MethodPost, path: pullAt, body: openRequestBody,
		},
	}

	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps, asked := issueWritesCounted()
			handler, _ := webtest.ServeAgent(t, agentWorld(deps), boundedGrant())

			// Act
			recorder := webtest.Send(t, handler, write.method, write.path, write.body)

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if recorder.Code != http.StatusForbidden || failure.Code != api.ProblemCodeNotGranted {
				t.Errorf("answer = %d %+v, want 403 not_granted", recorder.Code, failure)
			}

			if *asked != 0 {
				t.Errorf("the tracker or forge was asked to write %d times, want none", *asked)
			}
		})
	}
}

func TestAnAgentsCommentLandsOnlyWhereItsBoundsAdmit(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		bounds tier.Bounds
		key    string
		want   int
	}{
		"an issue of its project":           {bounds: projectBounds(), key: webtest.TestKey, want: http.StatusOK},
		"an issue of another project":       {bounds: boundedGrant().Bounds, key: "OTHER-1", want: http.StatusForbidden},
		"a forge issue, not given":          {bounds: boundedGrant().Bounds, key: "42", want: http.StatusForbidden},
		"a forge issue, given forge issues": {bounds: tier.Bounds{ForgeIssues: true}, key: "42", want: http.StatusOK},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps, asked := issueWritesCounted()
			handler, _ := webtest.ServeAgent(t, agentWorld(deps),
				edge.Grant{Name: agentName, Tier: tier.Notify, Bounds: tt.bounds, Life: agentLife})

			// Act
			recorder := webtest.Send(t, handler, http.MethodPost, "/api/issues/"+tt.key+"/comment", `{"text":"hi"}`)

			// Assert
			if recorder.Code != tt.want || (*asked == 0) != (tt.want != http.StatusOK) {
				t.Errorf("answer = %d after %d writes asked, want %d", recorder.Code, *asked, tt.want)
			}
		})
	}
}

func TestAnAgentOpensAPullRequestWhereItsBranchIsWithinItsBounds(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		branch string
		bounds tier.Bounds
	}{
		"a branch naming an issue of its project": {
			branch: webtest.TestBranchName, bounds: projectBounds(),
		},
		"a branch naming no issue": {branch: "tidy-readme", bounds: tier.Bounds{Projects: []string{otherProject}}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps, asked := issueWritesCounted()
			branch := deps.Git.Branch
			deps.Git.Branch = func(ctx context.Context) (gitrepo.Branch, error) {
				read, err := branch(ctx)
				read.Name = tt.branch

				return read, err
			}
			handler, _ := webtest.ServeAgent(t, agentWorld(deps),
				edge.Grant{Name: agentName, Tier: tier.Notify, Bounds: tt.bounds, Life: agentLife})

			// Act
			recorder := webtest.Send(t, handler, http.MethodPost, pullAt, openRequestBody)

			// Assert
			if recorder.Code != http.StatusOK || *asked != 1 {
				t.Errorf("answer = %d after %d writes asked, want 200 and one open: %s",
					recorder.Code, *asked, recorder.Body.String())
			}
		})
	}
}

func TestTheOwnersWriteReachesAnyIssue(t *testing.T) {
	t.Parallel()

	// Arrange
	deps, asked := issueWritesCounted()

	// Act
	recorder := webtest.Send(t, webtest.Serve(t, deps, config.Default()), http.MethodPost,
		"/api/issues/OTHER-1/comment", `{"text":"hi"}`)

	// Assert
	if recorder.Code != http.StatusOK || *asked != 1 {
		t.Errorf("answer = %d after %d writes asked, want 200 and one comment", recorder.Code, *asked)
	}
}

// issueWritesCounted is deps that can open a pull request, whose writes to
// an issue, and whose open, each succeed and count in the number it hands
// back.
func issueWritesCounted() (webserver.Deps, *int) {
	asked := new(int)
	deps := openableDeps()
	open := deps.Forge.CreatePullRequest
	deps.Jira.Comment = func(_ context.Context, _ jira.Key, text string) (jira.Comment, error) {
		*asked++

		return jira.Comment{Body: text}, nil
	}
	deps.Jira.LinkPullRequest = func(context.Context, jira.Key, string, string) error {
		*asked++

		return nil
	}
	deps.Jira.Transitions = func(context.Context, jira.Key) ([]jira.Transition, error) {
		return []jira.Transition{{ID: "31", Name: "Review", ToStatus: "In Review"}}, nil
	}
	deps.Jira.Transition = func(context.Context, jira.Key, jira.Transition, []jira.FieldValue) error {
		*asked++

		return nil
	}
	deps.Jira.Assign = func(context.Context, jira.Key, string) error {
		*asked++

		return nil
	}
	deps.Jira.AddWorklog = func(context.Context, jira.Key, string, string) (jira.Worklog, error) {
		*asked++

		return jira.Worklog{}, nil
	}
	deps.Forge.CreatePullRequest = func(ctx context.Context, pull forge.NewPullRequest) (forge.Created, error) {
		*asked++

		return open(ctx, pull)
	}

	return deps, asked
}

func TestAnAgentSessionMayNotChangeWhomAnAnnouncementTags(t *testing.T) {
	t.Parallel()

	writes := map[string]struct{ method, path, body string }{
		"a person linked":    {method: http.MethodPut, path: peoplePath, body: `{"owner":"cass","not_on_slack":true}`},
		"a person forgotten": {method: http.MethodDelete, path: peoplePath + "?owner=cass", body: ""},
		"the groups set":     {method: http.MethodPut, path: repoGroupsPath, body: `{"ids":[]}`},
	}

	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			handler, _ := webtest.ServeAgent(t, agentWorld(webtest.FilledDeps()),
				edge.Grant{Name: agentName, Tier: tier.Notify, Bounds: projectBounds(), Life: agentLife})

			// Act
			recorder := webtest.Send(t, handler, write.method, write.path, write.body)

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if recorder.Code != http.StatusForbidden || failure.Code != api.ProblemCodeNotGranted ||
				!strings.Contains(failure.Detail, "only the owner") {
				t.Errorf("answer = %d %+v, want 403 not_granted saying only the owner makes it", recorder.Code, failure)
			}
		})
	}
}
