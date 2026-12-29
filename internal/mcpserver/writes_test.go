// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// statusInProgress is the status the fake tracker offers PROJ-7 a move to.
const statusInProgress = "In Progress"

// writeTools are the writes offered at each grant, by the least grant that
// offers each.
func writeTools() map[string]tier.Tier {
	return map[string]tier.Tier{
		toolBranchStart: tier.Local, toolComment: tier.Notify, toolStatusChange: tier.Notify,
		toolAssign: tier.Notify, toolWorklog: tier.Notify,
		toolAnnounce: tier.Local, toolSummaryPost: tier.Local, toolMerge: tier.Local,
	}
}

// commented records each comment posted, by key and text, and the context
// each was posted under once the post returned.
type commented struct {
	lock  sync.Mutex
	texts []string
	ended []error
}

// comment records a comment, answering it as stored.
func (c *commented) comment(ctx context.Context, issueKey jira.Key, text string) (jira.Comment, error) {
	c.lock.Lock()
	defer c.lock.Unlock()

	c.texts = append(c.texts, string(issueKey)+": "+text)
	c.ended = append(c.ended, ctx.Err())

	return jira.Comment{Author: "Ana", Body: text}, nil
}

// posted is every comment recorded, and the end each one's context had.
func (c *commented) posted() ([]string, []error) {
	c.lock.Lock()
	defer c.lock.Unlock()

	return slices.Clone(c.texts), slices.Clone(c.ended)
}

func TestWriteToolsAreAbsentBelowTheirTier(t *testing.T) {
	t.Parallel()

	for _, grant := range []tier.Tier{tier.Read, tier.Local, tier.Notify} {
		t.Run(grant.String(), func(t *testing.T) {
			t.Parallel()

			// Act
			offered := toolNames(t, serve(t, grantedDeps(grant)))

			// Assert
			for name, least := range writeTools() {
				if _, found := offered[name]; found != (least <= grant) {
					t.Errorf("%s offered %v at %v, want it offered from %v up", name, found, grant, least)
				}
			}
		})
	}
}

func TestEveryWriteToolIsOfferedAtNotify(t *testing.T) {
	t.Parallel()

	// Act
	offered := toolNames(t, serve(t, grantedDeps(tier.Notify)))

	// Assert
	for _, name := range slices.Sorted(maps.Keys(writeTools())) {
		if _, found := offered[name]; !found {
			t.Errorf("%s is not offered at notify", name)
		}
	}
}

func TestCommentUnderDryRunPostsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	posts := &commented{}
	deps := grantedDeps(tier.Notify)
	deps.Jira.Comment, deps.DryRun = posts.comment, true
	session := serve(t, deps)

	// Act
	result := call(t, session, toolComment, map[string]any{keyArg: string(issueKey), textArg: onIt})

	// Assert
	answer := structured[struct {
		Done bool   `json:"done"`
		Said string `json:"said"`
	}](t, result)

	if texts, _ := posts.posted(); answer.Done || answer.Said == "" || len(texts) != 0 {
		t.Errorf("issue_comment under --dry-run = %+v (failure %q), posted %v; want it said, not posted",
			answer, failure(result), texts)
	}
}

func TestACanceledCallStopsItsRequest(t *testing.T) {
	t.Parallel()

	// Arrange
	began, ended := make(chan struct{}), make(chan error, 1)
	deps := grantedDeps(tier.Read)
	deps.Jira.Issue = func(ctx context.Context, _ jira.Key) (jira.IssueDetail, error) {
		close(began)
		<-ctx.Done()

		ended <- ctx.Err()

		return jira.IssueDetail{}, ctx.Err()
	}
	session := serve(t, deps)
	asking, cancel := context.WithCancel(t.Context())

	go func() {
		_, _ = session.client.CallTool(asking, &mcp.CallToolParams{
			Name: toolIssueRead, Arguments: map[string]any{keyArg: string(issueKey)},
		})
	}()

	waitFor(t, began, "the read to begin")

	// Act
	cancel()

	// Assert
	select {
	case err := <-ended:
		if err == nil {
			t.Error("the read ended with its context live, want it canceled")
		}
	case <-time.After(10 * time.Second):
		t.Error("the read went on after its call was canceled, want it stopped")
	}
}

func TestAWriteInFlightWhenStdinClosesStillLands(t *testing.T) {
	t.Parallel()

	// Arrange
	posts := &commented{}
	began, release := make(chan struct{}), make(chan struct{})
	deps := grantedDeps(tier.Notify)
	deps.Jira.Comment = func(ctx context.Context, issueKey jira.Key, text string) (jira.Comment, error) {
		close(began)
		<-release

		return posts.comment(ctx, issueKey, text)
	}
	session := serve(t, deps)

	go func() {
		_, _ = session.client.CallTool(t.Context(), &mcp.CallToolParams{
			Name: toolComment, Arguments: map[string]any{keyArg: string(issueKey), textArg: onIt},
		})
	}()

	waitFor(t, began, "the write to begin")

	// Act: the client's input to the server ends mid-write
	_ = session.toServer.Close()

	// Assert: the server is still waiting on the write
	select {
	case err := <-session.ended:
		t.Fatalf("Serve returned %v with a write in flight, want it to wait for the write", err)
	case <-time.After(200 * time.Millisecond):
	}

	// Act: the write lands
	close(release)

	// Assert: it landed under a live context, and Serve then returned
	select {
	case err := <-session.ended:
		if err != nil {
			t.Errorf("Serve = %v once the write landed, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("Serve went on once the write landed, want it to return")
	}

	if texts, ends := posts.posted(); len(texts) != 1 || ends[0] != nil {
		t.Errorf("posted %v with context ends %v, want the comment posted under a live context", texts, ends)
	}
}

func TestAWriteStillReadingWhenStdinClosesStillLands(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	began, release := make(chan struct{}), make(chan struct{})
	deps := writingDeps(made)
	offered := deps.Jira.Transitions
	deps.Jira.Transitions = func(ctx context.Context, issueKey jira.Key) ([]jira.Transition, error) {
		close(began)

		select {
		case <-release:
			return offered(ctx, issueKey)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	moved := deps.Jira.Transition
	deps.Jira.Transition = func(ctx context.Context, key jira.Key, to jira.Transition, fields []jira.FieldValue) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return moved(ctx, key, to, fields)
	}
	session := serve(t, deps)

	go func() {
		_, _ = session.client.CallTool(t.Context(), &mcp.CallToolParams{
			Name: toolStatusChange, Arguments: map[string]any{keyArg: string(issueKey), statusArg: statusInProgress},
		})
	}()

	waitFor(t, began, "the status change to read the moves offered")

	// Act: the client's input ends while the write is still reading
	_ = session.toServer.Close()

	// Assert: the server is still waiting on the write
	select {
	case err := <-session.ended:
		t.Fatalf("Serve returned %v with a write still reading, want it to wait for the write", err)
	case <-time.After(200 * time.Millisecond):
	}

	// Act: the read answers
	close(release)

	// Assert: the move was still made, and Serve then returned
	select {
	case err := <-session.ended:
		if err != nil {
			t.Errorf("Serve = %v once the write landed, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve went on once the write landed, want it to return")
	}

	if !slices.Equal(made.made, []string{"move PROJ-7 by 21"}) {
		t.Errorf("made %v, want the move made though the input ended as it was read", made.made)
	}
}

func TestASignalMidWriteNamesTheWriteCutShort(t *testing.T) {
	t.Parallel()

	// Arrange
	began, release := make(chan struct{}), make(chan struct{})
	defer close(release)

	deps := grantedDeps(tier.Notify)
	deps.Jira.Comment = func(ctx context.Context, _ jira.Key, _ string) (jira.Comment, error) {
		close(began)

		select {
		case <-release:
			return jira.Comment{}, nil
		case <-ctx.Done():
			return jira.Comment{}, ctx.Err()
		}
	}
	session, signal := serveSignaled(t, deps)

	go func() {
		_, _ = session.client.CallTool(t.Context(), &mcp.CallToolParams{
			Name: toolComment, Arguments: map[string]any{keyArg: string(issueKey), textArg: onIt},
		})
	}()

	waitFor(t, began, "the write to begin")

	// Act
	signal()

	// Assert
	select {
	case err := <-session.ended:
		if !errors.Is(err, context.Canceled) || !strings.Contains(fmt.Sprint(err), toolComment) {
			t.Errorf("Serve = %v, want it canceled, naming %s cut short", err, toolComment)
		}
	case <-time.After(10 * time.Second):
		t.Error("Serve went on after the signal, want it to stop")
	}
}

func TestEachWriteSaysWhetherItReplacesWhatWasThere(t *testing.T) {
	t.Parallel()

	// Arrange
	replaces := map[string]bool{
		toolBranchStart: false, toolComment: false, toolWorklog: false, toolStatusChange: true, toolAssign: true,
	}

	// Act
	offered := toolNames(t, serve(t, grantedDeps(tier.Notify)))

	// Assert
	for name, want := range replaces {
		if hints := offered[name]; hints == nil || hints.DestructiveHint == nil || *hints.DestructiveHint != want {
			t.Errorf("%s's hints = %+v, want destructive %v", name, hints, want)
		}
	}
}

// waitFor waits for ready to close, failing the test after ten seconds,
// saying what it waited for.
func waitFor(t *testing.T, ready <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatalf("waited ten seconds for %s", what)
	}
}

func TestIssueStatusChangeAsksForTheToStatusOfAChange(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, writingDeps(&writes{}))

	// Act
	schema := offeredTool(t, session, toolStatusChange).InputSchema

	// Assert
	var described struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}

	encoded, err := json.Marshal(schema)
	if err == nil {
		err = json.Unmarshal(encoded, &described)
	}

	about := described.Properties[statusArg].Description
	if err != nil || !strings.Contains(about, "to_status") || !strings.Contains(about, "not its name") {
		t.Errorf("%s's %s = %q (%v), want it named as a change's to_status, not its name", toolStatusChange,
			statusArg, about, err)
	}
}
