// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package issues_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

func TestAConfirmedTransitionIsAudited(t *testing.T) {
	t.Parallel()

	// Arrange
	dir, _ := trackerDir(t, trackerAnswers{})
	home := clitest.Home(t)

	// Act
	_, err := clitest.RunStreamsAt(t, clitest.Place{Dir: dir, Home: home}, clitest.UnusedPrompt(t),
		"transition", trackedIssue, clitest.StatusInReview, "--yes")
	// Assert
	if err != nil {
		t.Fatalf("transition --yes: %v", err)
	}

	written := clitest.Audited(t, home)
	if len(written) != 1 || written[0].Write != "changeStatus" || written[0].Subject != trackedIssue ||
		written[0].Surface != "cli" || written[0].Outcome != store.AuditDone {
		t.Errorf("the audit holds %+v, want the move of %s recorded as done on the command line", written, trackedIssue)
	}
}

func TestAWriteThatFailedIsAuditedAsFailed(t *testing.T) {
	t.Parallel()

	// Arrange
	dir, _ := trackerDir(t, trackerAnswers{writeCode: http.StatusBadRequest})
	home := clitest.Home(t)

	// Act
	_, err := clitest.RunStreamsAt(t, clitest.Place{Dir: dir, Home: home}, clitest.UnusedPrompt(t),
		writeAssign, trackedIssue, "bo", "--yes")

	// Assert
	written := clitest.Audited(t, home)
	if err == nil || len(written) != 1 || written[0].Write != "assignIssue" || written[0].Outcome != store.AuditFailed {
		t.Errorf("assign = %v, the audit holds %+v; want the assignment recorded as failed", err, written)
	}
}

func TestADeclinedOrDryRunWriteIsNotAudited(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		answer string
		flag   string
	}{
		"declined":  {answer: "n", flag: "--quiet"},
		"a dry run": {answer: "", flag: "--dry-run"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir, _ := trackerDir(t, trackerAnswers{})
			home := clitest.Home(t)

			var questions []string

			// Act
			_, err := clitest.RunStreamsAt(t, clitest.Place{Dir: dir, Home: home}, clitest.Answering(tt.answer, &questions),
				"transition", trackedIssue, clitest.StatusInReview, tt.flag)

			// Assert
			if written := clitest.Audited(t, home); err != nil || len(written) != 0 {
				t.Errorf("transition %s = %v, the audit holds %+v; want nothing recorded", tt.flag, err, written)
			}
		})
	}
}

func TestEveryIssueWriteIsAuditedByItsName(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		args  []string
		write tier.Write
	}{
		writeWorklog: {args: []string{writeWorklog, trackedIssue, "2h", "--yes"}, write: tier.LogWork},
		writeAssign:  {args: []string{writeAssign, trackedIssue, "bo", "--yes"}, write: tier.AssignIssue},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir, _ := trackerDir(t, trackerAnswers{})
			home := clitest.Home(t)

			// Act
			_, err := clitest.RunStreamsAt(t, clitest.Place{Dir: dir, Home: home}, clitest.UnusedPrompt(t), tt.args...)

			// Assert
			written := clitest.Audited(t, home)
			if err != nil || len(written) != 1 || written[0].Write != tt.write || written[0].Subject != trackedIssue {
				t.Errorf("%s = %v, the audit holds %+v; want %s on %s", name, err, written, tt.write, trackedIssue)
			}
		})
	}
}

func TestAWriteTheAuditCannotKeepIsWarnedOfAndStillDone(t *testing.T) {
	t.Parallel()

	// Arrange
	dir, asked := trackerDir(t, trackerAnswers{})
	state := t.TempDir()

	// A file where the store's directory goes: no audit can be kept inside a
	// file, whoever asks.
	err := os.WriteFile(filepath.Join(state, "workflow"), []byte("a file"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	printed, err := clitest.RunStreamsAt(t, clitest.Place{Dir: dir, Home: clitest.Home(t), State: state},
		clitest.UnusedPrompt(t), "transition", trackedIssue, clitest.StatusInReview, "--yes")

	// Assert
	if err != nil || asked.Applied() != 1 || !strings.Contains(printed.Stderr, "The audit could not record changeStatus") {
		t.Errorf("transition = %v, applied %d, said %q; want the move made and the audit's failure warned of",
			err, asked.Applied(), printed.Stderr)
	}
}
