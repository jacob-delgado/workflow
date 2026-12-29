// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// served is a session with a server Serve runs: the client's end, and the
// end of the server's run once its input has closed.
type served struct {
	client *mcp.ClientSession
	// toServer is the server's input, which closing ends.
	toServer *io.PipeWriter
	ended    chan error
}

// serve runs Serve over deps in the background, and connects a client to
// it, which the test's cleanup closes.
func serve(t *testing.T, deps mcpserver.Deps) served {
	t.Helper()

	session, _ := serveSignaled(t, deps)

	return session
}

// serveSignaled is serve with a signal to end Serve's context with.
func serveSignaled(t *testing.T, deps mcpserver.Deps) (served, context.CancelFunc) {
	t.Helper()

	return serveTo(t, deps, testName)
}

// serveTo is serveSignaled for a client that gives itself client as its
// name.
func serveTo(t *testing.T, deps mcpserver.Deps, client string) (served, context.CancelFunc) {
	t.Helper()

	ctx, signal := context.WithCancel(t.Context())
	t.Cleanup(signal)

	serverIn, toServer := io.Pipe()
	fromServer, serverOut := io.Pipe()
	ended := make(chan error, 1)

	go func() {
		ended <- mcpserver.Serve(ctx, serverIn, serverOut, deps)

		_ = serverOut.Close()
	}()

	connecting := mcp.NewClient(&mcp.Implementation{Name: client, Version: "0"}, nil)

	session, err := connecting.Connect(ctx, &mcp.IOTransport{Reader: fromServer, Writer: toServer}, nil)
	if err != nil {
		t.Fatalf("connecting to the server: %v", err)
	}

	t.Cleanup(func() { _ = session.Close() })

	return served{client: session, toServer: toServer, ended: ended}, signal
}

// testName names the client, and the build serving it.
const testName = "test"

// keyArg is the argument a tool asked about one issue takes, and afterArg
// the one a list's next page is asked by.
const (
	keyArg   = "key"
	afterArg = "after"
)

// The tools the tests call more than once, by name, the arguments they take,
// and the values the tests give them.
const (
	toolIssueList     = "issue_list"
	toolIssueRead     = "issue_read"
	toolStatusChanges = "issue_status_changes"
	toolPages         = "issue_pages"
	toolBranchStart   = "branch_start"
	toolComment       = "issue_comment"
	toolStatusChange  = "issue_status_change"
	toolAssign        = "issue_assign"
	toolWorklog       = "issue_worklog"
	textArg           = "text"
	statusArg         = "status"
	usernameArg       = "username"
	durationArg       = "duration"
	fetchArg          = "fetch"
	onIt              = "On it"
	statusDone        = "Done"
	mainBranch        = "main"
	startedBranch     = "feat/PROJ-7-redact-tokens"
	originRemote      = "origin"
	originMain        = "origin/main"
)

// readDeps are deps granting reads alone, over seams, with the default
// configuration.
func readDeps(jira seams.Jira) mcpserver.Deps {
	return mcpserver.Deps{Jira: jira, Config: config.Default(), Grant: tier.Read, Version: testName}
}

// call calls the tool named with args, failing the test on a protocol
// error; a tool's own failure comes back as a result marked an error.
func call(t *testing.T, session served, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()

	result, err := session.client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("calling %s: %v", name, err)
	}

	return result
}

// structured is result's structured content decoded into T.
func structured[T any](t *testing.T, result *mcp.CallToolResult) T {
	t.Helper()

	var answer T

	encoded, err := json.Marshal(result.StructuredContent)
	if err == nil {
		err = json.Unmarshal(encoded, &answer)
	}

	if err != nil {
		t.Fatalf("reading the answer %v: %v", result.StructuredContent, err)
	}

	return answer
}

// failure is the text of a result the tool failed with, or "" for one that
// did not fail.
func failure(result *mcp.CallToolResult) string {
	if !result.IsError || len(result.Content) == 0 {
		return ""
	}

	text, _ := result.Content[0].(*mcp.TextContent)
	if text == nil {
		return ""
	}

	return text.Text
}

// toolNames are the tools a session offers, by name, with their hints.
func toolNames(t *testing.T, session served) map[string]*mcp.ToolAnnotations {
	t.Helper()

	listed, err := session.client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("listing the tools: %v", err)
	}

	names := map[string]*mcp.ToolAnnotations{}
	for _, tool := range listed.Tools {
		names[tool.Name] = tool.Annotations
	}

	return names
}

// offeredTool is the tool named, as session lists it, failing the test when
// it is not offered.
func offeredTool(t *testing.T, session served, name string) *mcp.Tool {
	t.Helper()

	listed, err := session.client.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("listing the tools: %v", err)
	}

	for _, tool := range listed.Tools {
		if tool.Name == name {
			return tool
		}
	}

	t.Fatalf("%s is not offered", name)

	return nil
}
