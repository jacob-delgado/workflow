// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/mcp"
)

func TestMCPEndsWithStatusZeroWhenStdinCloses(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := converse(t, []string{initialize, initialized})

	// Assert
	wantExit(t, err, 0)

	if read := messages(t, printed.Stdout); len(read) != 1 || read[0].ID != 1 {
		t.Errorf("stdout = %q, want the answer to initialize alone", printed.Stdout)
	}
}

func TestMCPInputThatIsNotJSONRPCEndsWithStatusOne(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := converse(t, []string{initialize, initialized, "this is no message"})

	// Assert
	wantExit(t, err, 1)

	if read := messages(t, printed.Stdout); len(read) != 1 || printed.Stderr == "" {
		t.Errorf("stdout = %q, stderr = %q; want the answer to initialize alone, and why it ended on stderr",
			printed.Stdout, printed.Stderr)
	}
}

func TestMCPWritesNothingButProtocolToStdout(t *testing.T) {
	t.Parallel()

	// Arrange
	unknownView := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"issue_list",` +
		`"arguments":{"view":"Nowhere"}}}`

	// Act
	printed, err := converse(t, []string{initialize, initialized, listTools, unknownView}, "--verbose")

	// Assert
	wantExit(t, err, 0)

	if read := messages(t, printed.Stdout); len(read) != 3 {
		t.Errorf("stdout held %d messages, want the answers to 1, 2 and 3:\n%s", len(read), printed.Stdout)
	}
}

func TestMCPOffersOnlyReadToolsByDefault(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := converse(t, []string{initialize, initialized, listTools})

	// Assert
	wantExit(t, err, 0)

	var listed struct {
		Tools []struct {
			Name        string `json:"name"`
			Annotations struct {
				ReadOnlyHint bool `json:"readOnlyHint"` //nolint:tagliatelle // the protocol's own name
			} `json:"annotations"`
		} `json:"tools"`
	}

	_ = json.Unmarshal(answerTo(messages(t, printed.Stdout), 2), &listed)

	if len(listed.Tools) == 0 {
		t.Errorf("tools/list offered none: %s", printed.Stdout)
	}

	for _, tool := range listed.Tools {
		if !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is offered by default, and is no read", tool.Name)
		}
	}
}

func TestMCPRefusesATierNoAgentIsGranted(t *testing.T) {
	t.Parallel()

	for _, grant := range []string{"broadcast", "irreversible", "credential", "everything"} {
		t.Run(grant, func(t *testing.T) {
			t.Parallel()

			// Act
			printed, err := converse(t, []string{initialize}, "--tier", grant)

			// Assert
			wantExit(t, err, 2)

			if printed.Stdout != "" {
				t.Errorf("stdout = %q, want nothing served", printed.Stdout)
			}
		})
	}
}

func TestMCPWithAConfigurationThatDoesNotParseExits3(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.GithubRepo(t, "feat/PROJ-7-redact")
	clitest.WriteFile(t, clitest.Home(t), "{")

	// Act
	printed, err := converseIn(t, repo, []string{initialize})

	// Assert
	wantExit(t, err, 3)

	if printed.Stdout != "" {
		t.Errorf("stdout = %q, want nothing served", printed.Stdout)
	}
}

func TestTheTierOfferedByDefaultIsRead(t *testing.T) {
	t.Parallel()

	// Act
	flag := mcp.NewCmd().Flags().Lookup("tier")

	// Assert
	if flag == nil || flag.DefValue != "read" {
		t.Errorf("--tier = %+v, want a flag that defaults to read", flag)
	}
}

func TestMCPAtLocalOffersStartingWorkAndNoWriteOthersAreToldOf(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := converse(t, []string{initialize, initialized, listTools}, "--tier", "local")

	// Assert
	wantExit(t, err, 0)

	listed := string(answerTo(messages(t, printed.Stdout), 2))
	if !strings.Contains(listed, `"branch_start"`) || strings.Contains(listed, `"issue_comment"`) {
		t.Errorf("tools/list at local = %s, want branch_start and no issue_comment", listed)
	}
}
