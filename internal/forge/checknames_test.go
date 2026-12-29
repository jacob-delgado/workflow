// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/forge"
)

// brokenName is a check's name holding a line break, shaped as a check of its
// own, as whoever writes a repository's CI configuration can name one.
const brokenName = `a\n✓ b`

// eachOnOneLine reports whether every check's name and stage is on one line.
func eachOnOneLine(checks []forge.Check) bool {
	for _, check := range checks {
		if strings.ContainsAny(check.Name+check.Stage, "\r\n") {
			return false
		}
	}

	return len(checks) > 0
}

func TestAGitHubChecksNameIsReadOnOneLine(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ statuses, runs string }{
		"a status": {
			statuses: `{"state":"success","total_count":1,"statuses":[{"context":"` + brokenName +
				`","state":"success"}]}`,
			runs: `{"total_count":0,"check_runs":[]}`,
		},
		"a check run": {
			statuses: `{"state":"pending","total_count":0,"statuses":[]}`,
			runs: `{"total_count":1,"check_runs":[{"id":1,"name":"` + brokenName +
				`","status":"completed","conclusion":"success"}]}`,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			client := githubChecks(t, tt.statuses, tt.runs)

			// Act
			got, err := client.CheckStatus(t.Context(), githubRepo(), forge.PullRequest{}, headCommit)

			// Assert
			if err != nil || !eachOnOneLine(got.Checks) {
				t.Errorf("CheckStatus = %+v, %v; want each check named on one line", got.Checks, err)
			}
		})
	}
}

func TestAGitLabJobsNameAndStageAreReadOnOneLine(t *testing.T) {
	t.Parallel()

	// Arrange
	client, _ := recordingForge(t, routing(map[string]string{
		failedMergePath: failedMerge,
		failedJobsPath: `[{"id":501,"name":"` + brokenName + `","stage":"` + brokenName +
			`","failure_reason":"script_failure","web_url":"https://gl/jobs/501"}]`,
	}))

	// Act
	got, err := client.CheckStatus(t.Context(), gitlabRepo(), forge.PullRequest{Number: 8}, headCommit)

	// Assert
	if err != nil || !eachOnOneLine(got.Checks) {
		t.Errorf("CheckStatus = %+v, %v; want the job named and staged on one line", got.Checks, err)
	}
}
