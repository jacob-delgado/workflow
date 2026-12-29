// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// errWrite is a write the tracker or git refused.
var errWrite = errors.New("refused by the server at jira.internal.example")

// wrote is what a write tool answered.
type wrote struct {
	Done bool   `json:"done"`
	Said string `json:"said"`
}

// writes records every write a session made, by name.
type writes struct {
	made []string
}

// record notes a write.
func (w *writes) record(made string) { w.made = append(w.made, made) }

// writingDeps are deps granting notify over a tracker that offers PROJ-7 the
// move to In Progress, and a repository on main off origin/main, recording
// every write into made.
func writingDeps(made *writes) mcpserver.Deps {
	tracker := trackerSeams()
	tracker.Comment = func(_ context.Context, key jira.Key, text string) (jira.Comment, error) {
		made.record("comment " + string(key) + ": " + text)

		return jira.Comment{Body: text}, nil
	}
	tracker.Transition = func(_ context.Context, key jira.Key, to jira.Transition, _ []jira.FieldValue) error {
		made.record("move " + string(key) + " by " + to.ID)

		return nil
	}
	tracker.Assign = func(_ context.Context, key jira.Key, username string) error {
		made.record("assign " + string(key) + " to " + username)

		return nil
	}
	tracker.AddWorklog = func(_ context.Context, key jira.Key, spent, _ string) (jira.Worklog, error) {
		made.record("log " + spent + " on " + string(key))

		return jira.Worklog{TimeSpent: "2 hours"}, nil
	}

	return mcpserver.Deps{
		Jira: tracker, Git: startingGit(made), Config: config.Default(), Grant: tier.Notify, Version: testName,
		Projects: []string{project},
	}
}

// startingGit is a repository on main, off origin/main, recording each
// fetch and branch made into made.
func startingGit(made *writes) seams.Git {
	return seams.Git{
		Branch: func(context.Context) (gitrepo.Branch, error) {
			return gitrepo.Branch{Name: mainBranch, Base: originMain, BaseRemote: originRemote}, nil
		},
		Branches: func(context.Context) ([]string, error) { return []string{mainBranch}, nil },
		CreateBranch: func(_ context.Context, name, start string) error {
			made.record("branch " + name + " from " + start)

			return nil
		},
		Fetch: func(context.Context) error {
			made.record(fetchArg)

			return nil
		},
	}
}

// writeCall is a write tool called with its arguments.
type writeCall struct {
	tool string
	args map[string]any
}

// everyWrite is each write tool, called with what it needs.
func everyWrite() map[string]writeCall {
	key := string(issueKey)

	return map[string]writeCall{
		toolBranchStart:  {toolBranchStart, map[string]any{keyArg: key}},
		toolComment:      {toolComment, map[string]any{keyArg: key, textArg: onIt}},
		toolStatusChange: {toolStatusChange, map[string]any{keyArg: key, statusArg: "in progress"}},
		toolAssign:       {toolAssign, map[string]any{keyArg: key, usernameArg: "bo"}},
		toolWorklog:      {toolWorklog, map[string]any{keyArg: key, durationArg: "2h"}},
	}
}

func TestEachWriteIsMadeAndSaysWhatItDid(t *testing.T) {
	t.Parallel()

	want := map[string]string{
		toolBranchStart:  "branch feat/PROJ-7-redact-tokens from origin/main",
		toolComment:      "comment PROJ-7: On it",
		toolStatusChange: "move PROJ-7 by 21",
		toolAssign:       "assign PROJ-7 to bo",
		toolWorklog:      "log 2h on PROJ-7",
	}

	for name, asked := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			made := &writes{}
			session := serve(t, writingDeps(made))

			// Act
			result := call(t, session, asked.tool, asked.args)

			// Assert
			answer := structured[wrote](t, result)
			if !answer.Done || answer.Said == "" || !slices.Equal(made.made, []string{want[name]}) {
				t.Errorf("%s = %+v (failure %q), made %v; want %q made", name, answer, failure(result), made.made, want[name])
			}
		})
	}
}

func TestEachWriteUnderDryRunMakesNothing(t *testing.T) {
	t.Parallel()

	for name, asked := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			made := &writes{}
			deps := writingDeps(made)
			deps.DryRun = true
			session := serve(t, deps)

			// Act
			result := call(t, session, asked.tool, asked.args)

			// Assert
			answer := structured[wrote](t, result)
			if answer.Done || !strings.HasPrefix(answer.Said, "dry run: would ") || len(made.made) != 0 {
				t.Errorf("%s under --dry-run = %+v (failure %q), made %v; want it said alone",
					name, answer, failure(result), made.made)
			}
		})
	}
}

func TestEachWriteWithNothingToWriteToIsRefused(t *testing.T) {
	t.Parallel()

	for name, asked := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := mcpserver.Deps{Config: config.Default(), Grant: tier.Notify, Version: testName}
			session := serve(t, deps)

			// Act
			result := call(t, session, asked.tool, asked.args)

			// Assert
			if !strings.HasPrefix(failure(result), "refused: ") {
				t.Errorf("%s with no tracker or repository failed %q, want it refused", name, failure(result))
			}
		})
	}
}

func TestEachWriteTheServiceRefusesFailsNamingNoHost(t *testing.T) {
	t.Parallel()

	refusing := func(deps *mcpserver.Deps) {
		deps.Jira.Comment = func(context.Context, jira.Key, string) (jira.Comment, error) { return jira.Comment{}, errWrite }
		deps.Jira.Transition = func(context.Context, jira.Key, jira.Transition, []jira.FieldValue) error { return errWrite }
		deps.Jira.Assign = func(context.Context, jira.Key, string) error { return errWrite }
		deps.Jira.AddWorklog = func(context.Context, jira.Key, string, string) (jira.Worklog, error) {
			return jira.Worklog{}, errWrite
		}
		deps.Git.CreateBranch = func(context.Context, string, string) error { return errWrite }
	}

	for name, asked := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := writingDeps(&writes{})
			refusing(&deps)
			session := serve(t, deps)

			// Act
			result := call(t, session, asked.tool, asked.args)

			// Assert
			if told := failure(result); told == "" || strings.Contains(told, "jira.internal.example") {
				t.Errorf("%s failed %q, want a failure that names no host", name, told)
			}
		})
	}
}

func TestEachWriteOfABlankValueIsRefused(t *testing.T) {
	t.Parallel()

	key := string(issueKey)
	cases := map[string]writeCall{
		"comment":   {toolComment, map[string]any{keyArg: key, textArg: "  "}},
		statusArg:   {toolStatusChange, map[string]any{keyArg: key, statusArg: " "}},
		"assignee":  {toolAssign, map[string]any{keyArg: key, usernameArg: ""}},
		durationArg: {toolWorklog, map[string]any{keyArg: key, durationArg: " "}},
	}

	for name, asked := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			made := &writes{}
			session := serve(t, writingDeps(made))

			// Act
			result := call(t, session, asked.tool, asked.args)

			// Assert
			if !strings.Contains(failure(result), "blank") || len(made.made) != 0 {
				t.Errorf("a blank %s failed %q, made %v; want it refused unmade", name, failure(result), made.made)
			}
		})
	}
}
