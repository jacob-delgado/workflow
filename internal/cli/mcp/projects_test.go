// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcp_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// commentOn asks issue_comment to comment on key, as the message with id 3.
func commentOn(key string) string {
	return `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"issue_comment",` +
		`"arguments":{"key":"` + key + `","text":"On it"}}}`
}

// outsideTheProjects is what a write to an issue of a project not given
// is refused with, and configuredProject the project the configuration
// names where a case configures one.
const (
	outsideTheProjects = "--project or jira.project"
	configuredProject  = "PROJ"
	configuredIssue    = configuredProject + "-7"
)

func TestMCPBoundsWritesToTheProjectsGiven(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		configured string
		args       []string
		key        string
		refused    bool
	}{
		"the configured project's issue": {configured: configuredProject, key: configuredIssue},
		"another project's issue":        {configured: configuredProject, key: "OTHER-9", refused: true},
		"one named in place of the config": {
			configured: configuredProject, args: []string{"--project", "OPS"}, key: configuredIssue, refused: true,
		},
		"a project named":                {args: []string{"--project", "OPS"}, key: "OPS-2"},
		"no project named or configured": {key: configuredIssue, refused: true},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := clitest.GithubRepo(t, "feat/PROJ-7-redact")
			if each.configured != "" {
				clitest.WriteFile(t, clitest.Home(t), `{"jira":{"project":"`+each.configured+`"}}`)
			}

			args := append([]string{"--tier", "notify"}, each.args...)

			// Act
			printed, err := converseIn(t, repo, []string{initialize, initialized, commentOn(each.key)}, args...)

			// Assert
			wantExit(t, err, 0)

			answer := string(answerTo(messages(t, printed.Stdout), 3))
			if strings.Contains(answer, outsideTheProjects) != each.refused {
				t.Errorf("issue_comment on %s = %s; want it refused for its project: %v", each.key, answer, each.refused)
			}
		})
	}
}

// commentAnswer is the answer to commenting on key over a notify-tier
// conversation in repo, run under home.
func commentAnswer(t *testing.T, repo, home, key string) string {
	t.Helper()

	printed, err := converseAt(t, clitest.Place{Dir: repo, Home: home},
		[]string{initialize, initialized, commentOn(key)}, "--tier", "notify")
	wantExit(t, err, 0)

	return string(answerTo(messages(t, printed.Stdout), 3))
}

func TestARepositoryOwnFileBoundsNoAgentWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	// A cloned repository's own file names the project an agent may write
	// to; it is never read, so no project bounds the write and it is
	// refused.
	repo := clitest.GithubRepo(t, "feat/PROJ-7-redact")
	clitest.WriteFile(t, repo, `{"jira":{"project":"`+configuredProject+`"}}`)

	// Act
	answer := commentAnswer(t, repo, clitest.Home(t), configuredIssue)

	// Assert
	if !strings.Contains(answer, outsideTheProjects) {
		t.Errorf("issue_comment on %s = %s; want it refused, no project named at home", configuredIssue, answer)
	}
}

func TestTheHomeSectionsProjectBoundsAgentWrites(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.GithubRepo(t, "feat/PROJ-7-redact")
	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira":{"project":"OPS"},`+
		` "repositories": {"github.com/owner/repo": {"jira": {"project": "`+configuredProject+`"}}}}`)

	// Act
	answer := commentAnswer(t, repo, home, configuredIssue)

	// Assert
	if strings.Contains(answer, outsideTheProjects) {
		t.Errorf("issue_comment on %s = %s; want it let through, the section naming its project", configuredIssue,
			answer)
	}
}

func TestMCPRefusesAProjectShapedLikeNoKey(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := converse(t, []string{initialize}, "--tier", "notify", "--project", "proj")

	// Assert
	wantExit(t, err, 2)

	if printed.Stdout != "" {
		t.Errorf("stdout = %q, want nothing served", printed.Stdout)
	}
}

// outsideTheForgeIssues is what a write to a forge issue is refused with
// where forge issues were not given.
const outsideTheForgeIssues = "--forge-issues"

func TestMCPBoundsForgeIssueWritesToTheFlag(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		args    []string
		refused bool
	}{
		"forge issues given":     {args: []string{"--forge-issues"}},
		"forge issues not given": {refused: true},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := clitest.GithubRepo(t, "feat/PROJ-7-redact")

			args := append([]string{"--tier", "notify"}, each.args...)

			// Act
			printed, err := converseIn(t, repo, []string{initialize, initialized, commentOn("#1")}, args...)

			// Assert
			wantExit(t, err, 0)

			answer := string(answerTo(messages(t, printed.Stdout), 3))
			if strings.Contains(answer, outsideTheForgeIssues) != each.refused {
				t.Errorf("issue_comment on #1 = %s; want it refused for want of forge issues: %v", answer, each.refused)
			}
		})
	}
}
