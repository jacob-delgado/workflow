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

	"github.com/jacob-delgado/workflow/internal/config"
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
			edge.Grant{Name: agentName, Tier: tier.Notify, Life: agentLife})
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
