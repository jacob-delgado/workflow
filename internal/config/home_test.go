// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// homeFile is a home file the tests read and save: a complete Jira, a Slack
// webhook, a list of views and the ASCII marks.
const homeFile = `{
  "jira": {"base_url": "https://jira.example.com", "token": "jira-token-home-1234", "project": "PROJ",
    "views": [{"name": "Mine", "jql": "assignee = currentUser()"}, {"name": "Team", "jql": "project = PROJ"}]},
  "messaging": {"webhook_url": "https://hooks.slack.example/home", "channel": "#dev"},
  "ui": {"ascii": true}
}`

// ossProject is a Jira project the tests set over homeFile's.
const ossProject = "OSS"

// slackUserHome is a home file posting with a Slack user token.
const slackUserHome = `{"messaging": {"client_id": "1.2",
  "refresh_token": "xoxe-1-home", "access_token": "xoxe.xoxp-home", "expires_at": "2026-01-01T00:00:00Z"}}`

// jiraTokenCommand and jiraTokenVariable are a token_command and a token_env
// the home file sets.
const (
	jiraTokenCommand  = "pass show jira"
	jiraTokenVariable = "JIRA_TOKEN"
)

// taskProgramKey is the key of the program run as Taskwarrior.
const taskProgramKey = "taskwarrior.program"

// readHomeHolding writes contents as the home file and reads it back, as an
// editor is seeded.
func readHomeHolding(t *testing.T, contents string) (string, config.File, config.Revision) {
	t.Helper()

	path := write(t, t.TempDir(), contents)

	file, revision, err := config.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the home file: %v", err)
	}

	return path, file, revision
}
