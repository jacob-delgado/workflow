// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/cli/audit"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// repoKey is the repository the writes here were made in.
const repoKey = "github.com/org/repo"

// made is a write made at, on surface, by actor, as write to subject, going
// as outcome.
func made(
	at time.Time, surface, actor string, write tier.Write, subject string, outcome store.AuditOutcome,
) store.AuditEntry {
	return store.AuditEntry{
		At: at, Repo: repoKey, Surface: surface, Actor: actor, Write: write, Subject: subject, Outcome: outcome,
	}
}

// recordedUnder records each of entries in the store a run with home as its
// home keeps.
func recordedUnder(t *testing.T, home string, entries ...store.AuditEntry) {
	t.Helper()

	dir, err := clitest.StoreDir(home)
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		err := store.New(dir, store.ModeWrites).RecordWrite(t.Context(), entry)
		if err != nil {
			t.Fatalf("recording %+v: %v", entry, err)
		}
	}
}

// auditIn runs workflow audit with args under home.
func auditIn(t *testing.T, home string, args ...string) (clitest.Streams, error) {
	t.Helper()

	return clitest.RunStreamsAt(t, clitest.Place{Dir: t.TempDir(), Home: home}, clitest.UnusedPrompt(t),
		append([]string{"audit"}, args...)...)
}

func TestAuditPrintsTheLastDayNewestFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	home, now := t.TempDir(), time.Now()
	recordedUnder(t, home,
		made(now.Add(-48*time.Hour), "cli", "", "assignIssue", "PROJ-1", store.AuditDone),
		made(now.Add(-2*time.Hour), "mcp", "claude-code", "addComment", "PROJ-7", store.AuditRefused),
		made(now.Add(-time.Hour), "web", "agent session bot", "push", "/api/push", store.AuditFailed),
	)

	// Act
	printed, err := auditIn(t, home)

	// Assert
	wantExit(t, err, 0)

	lines := strings.Split(strings.TrimRight(printed.Stdout, "\n"), "\n")
	if len(lines) != 2 ||
		!strings.Contains(lines[0], "push (notify)") || !strings.Contains(lines[0], "failed") ||
		!strings.Contains(lines[0], "web, agent session bot") || !strings.Contains(lines[0], "/api/push") ||
		!strings.Contains(lines[1], "addComment (notify)") || !strings.Contains(lines[1], "mcp, claude-code") ||
		!strings.Contains(lines[1], repoKey) {
		t.Errorf("audit printed:\n%s\nwant the push, then the comment, and nothing from two days ago", printed.Stdout)
	}
}

func TestAuditSinceReachesFurtherBack(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.Home(t)
	recordedUnder(t, home, made(time.Now().Add(-48*time.Hour), "cli", "", "assignIssue", "PROJ-1", store.AuditDone))

	// Act
	printed, err := auditIn(t, home, "--since", "72h")

	// Assert
	wantExit(t, err, 0)

	if !strings.Contains(printed.Stdout, "assignIssue (notify)") || !strings.Contains(printed.Stdout, "cli") {
		t.Errorf("audit --since 72h printed:\n%s\nwant the assignment two days ago", printed.Stdout)
	}
}

// jsonWrite is one write as --json prints it.
type jsonWrite struct {
	At         time.Time `json:"at"`
	Repository string    `json:"repository"`
	Surface    string    `json:"surface"`
	Actor      string    `json:"actor"`
	Write      string    `json:"write"`
	Tier       string    `json:"tier"`
	Subject    string    `json:"subject"`
	Outcome    string    `json:"outcome"`
}

func TestAuditJSONShape(t *testing.T) {
	t.Parallel()

	// Arrange
	home, madeAt := t.TempDir(), time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	recordedUnder(t, home, made(madeAt, "mcp", "claude-code", "addComment", "PROJ-7", store.AuditRefused))

	// Act
	printed, err := auditIn(t, home, "--json")

	// Assert
	wantExit(t, err, 0)

	var shape struct {
		Since  time.Time   `json:"since"`
		Writes []jsonWrite `json:"writes"`
	}

	decoder := json.NewDecoder(strings.NewReader(printed.Stdout))
	decoder.DisallowUnknownFields()

	want := jsonWrite{
		At: madeAt, Repository: repoKey, Surface: "mcp", Actor: "claude-code", Write: "addComment", Tier: "notify",
		Subject: "PROJ-7", Outcome: "refused",
	}

	err = decoder.Decode(&shape)
	if err != nil || len(shape.Writes) != 1 || shape.Writes[0] != want || shape.Since.After(madeAt) {
		t.Errorf("audit --json printed %s (%v), want the one write in the audit's shape, %+v", printed.Stdout, err, want)
	}
}

func TestAuditWithNothingRecordedSaysSo(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := auditIn(t, t.TempDir())

	// Assert
	wantExit(t, err, 0)

	if printed.Stdout != "" || !strings.Contains(printed.Stderr, "No writes recorded since ") {
		t.Errorf("audit printed %q, said %q; want nothing on stdout, and that nothing was recorded",
			printed.Stdout, printed.Stderr)
	}
}

func TestAuditSanitizesWhatItReadsBack(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.Home(t)
	recordedUnder(t, home, made(time.Now(), "web", "agent session \x1b[2Jbot", "addComment", "PROJ\x1b]8;;x\x07-7",
		store.AuditDone))

	// Act
	printed, err := auditIn(t, home)

	// Assert
	wantExit(t, err, 0)

	if strings.ContainsAny(printed.Stdout, "\x1b\x07") {
		t.Errorf("audit printed a terminal control:\n%q", printed.Stdout)
	}
}

func TestAuditRefusesASinceThatIsNoDuration(t *testing.T) {
	t.Parallel()

	// Act
	_, err := auditIn(t, t.TempDir(), "--since", "yesterday")

	// Assert
	wantExit(t, err, 2)
}

func TestAuditRefusesASinceThatReachesBackNoTime(t *testing.T) {
	t.Parallel()

	// Act
	_, err := auditIn(t, t.TempDir(), "--since", "0s")

	// Assert
	wantExit(t, err, 2)

	if err == nil || !strings.Contains(err.Error(), "--since reaches back no time") {
		t.Errorf("audit --since 0s = %v, want the duration refused", err)
	}
}

func TestAuditWithNowhereToKeepTheStoreSaysWhy(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := clitest.RunStreamsAt(t, clitest.Place{Dir: t.TempDir(), Home: ""}, clitest.UnusedPrompt(t), "audit")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "finding the local data") || printed.Stdout != "" {
		t.Errorf("audit with no home = %v, printed %q; want the store's directory said not to be found", err, printed.Stdout)
	}
}

func TestAuditSaysWhyTheAuditCouldNotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.Home(t)

	dir, err := clitest.StoreDir(home)
	if err != nil {
		t.Fatal(err)
	}

	err = os.MkdirAll(dir, 0o700)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "audit.db"), []byte("not a database, but long enough to say so"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	// Act
	_, err = auditIn(t, home)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "reading the audit") {
		t.Errorf("audit over a file that is no database = %v, want the read's failure said", err)
	}
}

func TestAuditMakesNoWrite(t *testing.T) {
	t.Parallel()

	// Act & Assert
	if reach := cmdkit.ReachOf(audit.NewCmd()); reach != tier.Read {
		t.Errorf("audit reaches %s, want read: it only lists what was recorded", reach)
	}
}

func TestAuditLeavesOutWhatWasNotRecorded(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.Home(t)
	recordedUnder(t, home, made(time.Now().Add(-time.Hour), "cli", "", "push", "", store.AuditDone))

	// Act
	printed, err := auditIn(t, home)

	// Assert
	if err != nil || !strings.Contains(printed.Stdout, "push (notify)  cli  "+repoKey) {
		t.Errorf("audit = %v, printed %q; want the write with no subject shown without a gap for one",
			err, printed.Stdout)
	}
}
