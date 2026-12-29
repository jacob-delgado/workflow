// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"io"
	stdlog "log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// auditLog keeps every write the server recorded, as the store would.
type auditLog struct {
	lock    sync.Mutex
	written []seams.Written
}

// recording is deps recording each write in log.
func (l *auditLog) recording(deps webserver.Deps) webserver.Deps {
	deps.Store.RecordWrite = func(_ context.Context, made seams.Written) error {
		l.lock.Lock()
		defer l.lock.Unlock()

		l.written = append(l.written, made)

		return nil
	}

	return deps
}

// recorded is every write recorded so far.
func (l *auditLog) recorded() []seams.Written {
	l.lock.Lock()
	defer l.lock.Unlock()

	return slices.Clone(l.written)
}

func TestAnAgentSessionsWriteIsAuditedAsItsOwn(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	var comments []commentCall

	handler, _ := webtest.ServeAgent(t, agentWorld(log.recording(commentingDeps(&comments))),
		edge.Grant{Name: agentName, Tier: tier.Notify, Bounds: projectBounds(), Life: agentLife})

	// Act
	answer := webtest.Send(t, handler, http.MethodPost, commentPath, `{"text":"hi"}`)

	// Assert
	want := []seams.Written{{
		Surface: seams.OnWeb, Actor: "agent session " + agentName, Write: tier.AddComment, Subject: commentPath,
		Outcome: seams.WriteDone,
	}}
	if answer.Code != http.StatusOK || !slices.Equal(log.recorded(), want) {
		t.Errorf("the comment answered %d and recorded %+v; want it recorded as %+v", answer.Code, log.recorded(), want)
	}
}

func TestAnOwnersWriteThatFailedIsAuditedAsFailed(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	deps := webtest.FilledDeps()
	deps.Jira.Comment = func(context.Context, jira.Key, string) (jira.Comment, error) {
		return jira.Comment{}, webtest.ErrSeam
	}
	handler := webtest.Serve(t, log.recording(deps), config.Default())

	// Act
	answer := webtest.Send(t, handler, http.MethodPost, commentPath, `{"text":"hi"}`)

	// Assert
	recorded := log.recorded()
	if answer.Code < http.StatusInternalServerError || len(recorded) != 1 ||
		recorded[0].Actor != "owner" || recorded[0].Outcome != seams.WriteFailed {
		t.Errorf("the comment answered %d and recorded %+v; want one write, the owner's, failed", answer.Code, recorded)
	}
}

func TestAWriteTheServerRefusedIsAuditedAsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	handler := webtest.Serve(t, log.recording(webtest.FilledDeps()), config.Default())
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, commentPath,
		strings.NewReader(`{"text":"hi"}`))
	request.Host = webtest.LoopbackHost
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(webserver.HereHeader, "/somewhere/else")

	answer := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(answer, request)

	// Assert
	recorded := log.recorded()
	if answer.Code != http.StatusConflict || len(recorded) != 1 || recorded[0].Outcome != seams.WriteRefused {
		t.Errorf("the comment answered %d and recorded %+v; want one write, refused", answer.Code, recorded)
	}
}

func TestAReadIsNotAudited(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	handler := webtest.Serve(t, log.recording(webtest.FilledDeps()), config.Default())

	// Act
	answer := webtest.Get(t, handler, "/api/issues/PROJ-1")

	// Assert
	if answer.Code != http.StatusOK || len(log.recorded()) != 0 {
		t.Errorf("the read answered %d and recorded %+v; want nothing recorded", answer.Code, log.recorded())
	}
}

func TestAWriteTheAuditCannotKeepIsHeardOfAndStillAnswered(t *testing.T) {
	t.Parallel()

	// Arrange
	var comments []commentCall

	deps, heard := webtest.Hearing(commentingDeps(&comments))
	deps.Store.RecordWrite = func(context.Context, seams.Written) error { return webtest.ErrSeam }
	handler := webtest.Serve(t, deps, config.Default())

	// Act
	answer := webtest.Send(t, handler, http.MethodPost, commentPath, `{"text":"hi"}`)

	// Assert
	if answer.Code != http.StatusOK || len(*heard) != 1 {
		t.Errorf("the comment answered %d and the server heard %v; want it answered and the audit's failure heard",
			answer.Code, *heard)
	}
}

func TestAnAgentSessionsWriteTheBoundaryRefusedIsAuditedAsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	handler, _ := webtest.ServeAgent(t, agentWorld(log.recording(webtest.FilledDeps())),
		edge.Grant{Name: agentName, Tier: tier.Notify, Life: agentLife})

	// Act
	answer := webtest.Send(t, handler, http.MethodDelete, "/api/local-data?scope=cache", "")

	// Assert
	want := []seams.Written{{
		Surface: seams.OnWeb, Actor: "agent session " + agentName, Write: tier.RemoveLocalData,
		Subject: "/api/local-data", Outcome: seams.WriteRefused,
	}}
	if answer.Code != http.StatusForbidden || !slices.Equal(log.recorded(), want) {
		t.Errorf("the removal answered %d and recorded %+v; want it refused and recorded as %+v",
			answer.Code, log.recorded(), want)
	}
}

func TestAnOwnersWriteTheContractRefusedIsAuditedAsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	handler := webtest.Serve(t, log.recording(webtest.FilledDeps()), config.Default())

	// Act
	answer := webtest.Send(t, handler, http.MethodPost, commentPath, `{"text":7}`)

	// Assert
	recorded := log.recorded()
	if answer.Code != http.StatusBadRequest || len(recorded) != 1 || recorded[0].Actor != "owner" ||
		recorded[0].Write != tier.AddComment || recorded[0].Outcome != seams.WriteRefused {
		t.Errorf("the comment answered %d and recorded %+v; want one write, the owner's comment, refused",
			answer.Code, recorded)
	}
}

func TestAWriteThatPresentedNoSessionIsNotAudited(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	handler := webtest.Serve(t, log.recording(webtest.FilledDeps()), config.Default())
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, commentPath,
		strings.NewReader(`{"text":"hi"}`))
	request.Host = webtest.LoopbackHost
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer not-a-session")

	answer := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(answer, request)

	// Assert
	if answer.Code != http.StatusUnauthorized || len(log.recorded()) != 0 {
		t.Errorf("the comment answered %d and recorded %+v; want it unauthorized and nothing recorded",
			answer.Code, log.recorded())
	}
}

func TestAWriteWhoseHandlerNeverAnsweredIsAuditedAsFailed(t *testing.T) {
	t.Parallel()

	// Arrange
	var log auditLog

	deps := webtest.FilledDeps()
	deps.Jira.Comment = func(context.Context, jira.Key, string) (jira.Comment, error) {
		panic("the tracker's client broke")
	}
	server := httptest.NewUnstartedServer(webtest.Serve(t, log.recording(deps), config.Default()))
	server.Config.ErrorLog = stdlog.New(io.Discard, "", 0)
	server.Start()
	t.Cleanup(server.Close)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+commentPath,
		strings.NewReader(`{"text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Content-Type", "application/json")

	// Act
	answer, err := server.Client().Do(request)
	if err == nil {
		_ = answer.Body.Close()
	}

	// Assert
	recorded := log.recorded()
	if err == nil || len(recorded) != 1 || recorded[0].Outcome != seams.WriteFailed {
		t.Errorf("the comment answered %v and recorded %+v; want no answer and one write, failed", err, recorded)
	}
}
