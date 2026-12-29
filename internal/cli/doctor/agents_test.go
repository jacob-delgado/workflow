// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/seams"
	auditstore "github.com/jacob-delgado/workflow/internal/store"
)

// mcpClient is the name the MCP client here gives itself.
const mcpClient = "claude-code"

// agentsAt is a run whose store, under its state directory, holds over the
// last day two writes agents made, on the web and over MCP, one the command
// line made, one recorded on a surface no build names, one an agent made two
// days ago, and one write parked.
func agentsAt(t *testing.T) clitest.Place {
	t.Helper()

	state := t.TempDir()
	kept := auditstore.New(filepath.Join(state, "workflow"), auditstore.ModeWrites)
	now := time.Now()

	for _, made := range []auditstore.AuditEntry{
		{At: now.Add(-time.Hour), Surface: string(seams.OnWeb), Actor: "agent session claude", Write: "addComment"},
		{At: now.Add(-2 * time.Hour), Surface: string(seams.OverMCP), Actor: mcpClient, Write: "changeStatus"},
		{At: now.Add(-3 * time.Hour), Surface: string(seams.OnWeb), Actor: "owner", Write: "push"},
		{At: now.Add(-4 * time.Hour), Surface: string(seams.OnCommandLine), Write: "assignIssue"},
		{At: now.Add(-5 * time.Hour), Surface: "elsewhere", Actor: "someone", Write: "addComment"},
		{At: now.Add(-48 * time.Hour), Surface: string(seams.OverMCP), Actor: mcpClient, Write: "logWork"},
	} {
		made.Repo, made.Outcome = "github.com/owner/repo", auditstore.AuditDone

		err := kept.RecordWrite(t.Context(), made)
		if err != nil {
			t.Fatalf("recording %+v: %v", made, err)
		}
	}

	_, err := kept.Park(t.Context(), auditstore.PendingWrite{
		ParkedAt: now, Repo: "github.com/owner/repo", Surface: string(seams.OverMCP), Actor: mcpClient, Write: "postActivity",
	})
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	return clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), State: state}
}

func TestDoctorCountsTheWritesAgentsMadeAndThoseWaiting(t *testing.T) {
	t.Parallel()

	// Arrange
	where := agentsAt(t)

	// Act
	got := doctorStore(t, where)

	// Assert
	if got.AgentWrites != 2 || got.ApprovalsWaiting != 1 {
		t.Errorf("doctor --json store = %+v, want 2 writes agents made over the last day and 1 waiting", got)
	}
}

func TestDoctorSaysWhatAgentsWroteBesideTheStore(t *testing.T) {
	t.Parallel()

	// Arrange
	where := agentsAt(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor")

	// Assert
	row := fieldValue(printed.Stdout, "Agents")
	if !strings.Contains(row, "2 writes over the last day") || !strings.Contains(row, "1 waiting for approval") {
		t.Errorf("doctor's Agents row = %q, want the writes agents made over the last day and those waiting:\n%s",
			row, printed.Stdout)
	}
}

func TestDoctorSaysNothingOfAgentsWhereNoneWrote(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), State: t.TempDir()}

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor")

	// Assert
	if row := fieldValue(printed.Stdout, "Agents"); row != "no writes over the last day, none waiting for approval" {
		t.Errorf("doctor's Agents row = %q, want it to say no agent wrote and nothing waits:\n%s", row, printed.Stdout)
	}
}

// unreadableAuditAt is a run whose store's audit.db, under its state
// directory, is not a database.
func unreadableAuditAt(t *testing.T) clitest.Place {
	t.Helper()

	state := t.TempDir()
	dir := filepath.Join(state, "workflow")

	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "audit.db"), []byte("not a database, but long enough to say so"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	return clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), State: state}
}

func TestDoctorSaysWhyWhatAgentsWroteCouldNotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	where := unreadableAuditAt(t)

	// Act
	got := doctorStore(t, where)

	// Assert
	if !strings.Contains(got.AgentsUnread, "not a database") {
		t.Errorf("doctor --json store = %+v, want agents_unread saying why the audit could not be read", got)
	}
}

func TestDoctorsAgentsRowSaysTheAuditCouldNotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	where := unreadableAuditAt(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor")

	// Assert
	if row := fieldValue(printed.Stdout, "Agents"); !strings.HasPrefix(row, "the audit could not be read") {
		t.Errorf("doctor's Agents row = %q, want it to say the audit could not be read, not that none wrote", row)
	}
}
