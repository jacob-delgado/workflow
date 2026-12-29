// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"bufio"
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// audited keeps every write a session recorded.
type audited struct {
	lock    sync.Mutex
	written []seams.Written
}

// record keeps made.
func (a *audited) record(_ context.Context, made seams.Written) {
	a.lock.Lock()
	defer a.lock.Unlock()

	a.written = append(a.written, made)
}

// recorded is every write kept so far.
func (a *audited) recorded() []seams.Written {
	a.lock.Lock()
	defer a.lock.Unlock()

	return slices.Clone(a.written)
}

// auditedDeps are deps granting notify, commenting as Jira would, each write
// recorded in log.
func auditedDeps(log *audited) mcpserver.Deps {
	deps := grantedDeps(tier.Notify)
	deps.Jira.Comment = func(_ context.Context, _ jira.Key, text string) (jira.Comment, error) {
		return jira.Comment{Body: text}, nil
	}
	deps.Record = log.record

	return deps
}

func TestAToolsWriteIsAuditedOnceItReturns(t *testing.T) {
	t.Parallel()

	// Arrange
	var log audited

	session := serve(t, auditedDeps(&log))

	// Act
	result := call(t, session, toolComment, map[string]any{keyArg: string(issueKey), textArg: onIt})

	// Assert
	want := []seams.Written{{
		Surface: seams.OverMCP, Actor: testName, Write: tier.AddComment, Subject: string(issueKey), Outcome: seams.WriteDone,
	}}
	if result.IsError || !slices.Equal(log.recorded(), want) {
		t.Errorf("the comment failed %q and recorded %+v; want it recorded as %+v", failure(result), log.recorded(), want)
	}
}

func TestAWriteAToolRefusedIsAuditedAsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	var log audited

	session := serve(t, auditedDeps(&log))

	// Act
	result := call(t, session, toolComment, map[string]any{keyArg: string(issueKey), textArg: "  "})

	// Assert
	recorded := log.recorded()
	if !result.IsError || len(recorded) != 1 || recorded[0].Outcome != seams.WriteRefused {
		t.Errorf("the blank comment answered %q and recorded %+v; want it refused, and recorded so",
			failure(result), recorded)
	}
}

func TestAWriteThatFailedOverMCPIsAuditedAsFailed(t *testing.T) {
	t.Parallel()

	// Arrange
	var log audited

	deps := auditedDeps(&log)
	deps.Jira.Comment = func(context.Context, jira.Key, string) (jira.Comment, error) {
		return jira.Comment{}, jira.ErrUnauthorized
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolComment, map[string]any{keyArg: string(issueKey), textArg: onIt})

	// Assert
	recorded := log.recorded()
	if !result.IsError || len(recorded) != 1 || recorded[0].Outcome != seams.WriteFailed {
		t.Errorf("the comment answered %q and recorded %+v; want it failed, and recorded so", failure(result), recorded)
	}
}

func TestADryRunOrAReadOverMCPIsNotAudited(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		dryRun bool
		tool   string
		args   map[string]any
	}{
		"a dry run's write": {dryRun: true, tool: toolComment, args: map[string]any{keyArg: string(issueKey), textArg: onIt}},
		"a read":            {tool: toolIssueRead, args: map[string]any{keyArg: string(issueKey)}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var log audited

			deps := auditedDeps(&log)
			deps.DryRun = tt.dryRun
			session := serve(t, deps)

			// Act
			result := call(t, session, tt.tool, tt.args)

			// Assert
			if result.IsError || len(log.recorded()) != 0 {
				t.Errorf("%s answered %q and recorded %+v; want nothing recorded", tt.tool, failure(result), log.recorded())
			}
		})
	}
}

func TestAClientsNameIsTakenAtMostSixtyFourCharactersLong(t *testing.T) {
	t.Parallel()

	// Arrange
	var log audited

	session, _ := serveTo(t, auditedDeps(&log), strings.Repeat("owner", 40))

	// Act
	call(t, session, toolComment, map[string]any{keyArg: string(issueKey), textArg: onIt})

	// Assert
	recorded := log.recorded()
	if len(recorded) != 1 || recorded[0].Actor != strings.Repeat("owner", 12)+"owne" {
		t.Errorf("recorded %+v, want the client's name cut to its first 64 characters", recorded)
	}
}

func TestAClientThatGivesNoNameIsAuditedAsNoOne(t *testing.T) {
	t.Parallel()

	// Arrange
	var log audited

	serverIn, toServer := io.Pipe()
	fromServer, serverOut := io.Pipe()
	ended := make(chan error, 1)

	go func() {
		ended <- mcpserver.Serve(t.Context(), serverIn, serverOut, auditedDeps(&log))

		_ = serverOut.Close()
	}()

	answers := bufio.NewScanner(fromServer)
	ask := func(message string) {
		_, err := io.WriteString(toServer, message+"\n")
		if err != nil {
			t.Fatalf("writing %s: %v", message, err)
		}
	}

	// Act
	ask(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{}}}`)
	answers.Scan()
	ask(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	ask(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"` + toolComment +
		`","arguments":{"` + keyArg + `":"` + string(issueKey) + `","` + textArg + `":"` + onIt + `"}}}`)
	answers.Scan()

	_ = toServer.Close()

	<-ended

	// Assert
	if recorded := log.recorded(); len(recorded) != 1 || recorded[0].Actor != "" {
		t.Errorf("recorded %+v, want the comment recorded once, by no one named", recorded)
	}
}
