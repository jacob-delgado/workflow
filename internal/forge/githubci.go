// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// githubCommitStatus is one status reported through the older statuses API.
type githubCommitStatus struct {
	State     string `json:"state"`
	Context   string `json:"context"`
	TargetURL string `json:"target_url"`
}

// githubCombined is a page of a commit's combined status: its statuses, and how
// many there are in all.
type githubCombined struct {
	TotalCount int                  `json:"total_count"`
	Statuses   []githubCommitStatus `json:"statuses"`
}

// githubCheckRun is one check run: what GitHub Actions and most apps report.
type githubCheckRun struct {
	ID         int64  `json:"id"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Name       string `json:"name"`
	HTMLURL    string `json:"html_url"`
	Output     struct {
		Title string `json:"title"`
	} `json:"output"`
	App struct {
		Slug string `json:"slug"`
	} `json:"app"`
}

// githubActions is the app GitHub's own Actions reports its runs as, whose
// jobs' logs the API serves.
const githubActions = "github-actions"

// check is the run as a check: a failed one with its title as why, and every
// one with its id, and whether Actions keeps its log.
func (run githubCheckRun) check() Check {
	check := Check{
		Name: sanitize.Line(run.Name), State: runState(run.Status, run.Conclusion), URL: run.HTMLURL,
		LogAvailable: run.App.Slug == githubActions && run.ID != 0,
	}

	if run.ID != 0 {
		check.ID = strconv.FormatInt(run.ID, 10)
	}

	if check.State == CIFailed {
		check.Reason = sanitize.Line(run.Output.Title)
	}

	return check
}

// githubRuns is a page of a commit's check runs, and how many there are in all.
type githubRuns struct {
	TotalCount int              `json:"total_count"`
	Runs       []githubCheckRun `json:"check_runs"`
}

// githubStatus reads both of GitHub's CI reports for a commit. A repository can
// use either or both, and neither alone is the whole picture. Both are paged, so
// a failing status or run past the first page is not missed and reported as a
// pass; a listing too long to read in full is reported as still running rather
// than as passed.
func githubStatus(ctx context.Context, client Client, repo Repo, _ PullRequest, head string) (CI, error) {
	commit := githubRepoPath(repo) + "/commits/" + url.PathEscape(head)

	var tally ciTally

	statuses, statusesCut, err := githubPages(ctx, client, repo, commit+"/status",
		func(page githubCombined) ([]githubCommitStatus, int) { return page.Statuses, page.TotalCount })
	if err != nil {
		return CI{}, err
	}

	// The combined status's own "state" is deliberately ignored: with no
	// statuses at all it says "pending", which would wait forever for CI that
	// is never coming. Only the statuses themselves count.
	for _, status := range statuses {
		tally.add(Check{Name: sanitize.Line(status.Context), State: statusState(status.State), URL: status.TargetURL})
	}

	runs, runsCut, err := githubPages(ctx, client, repo, commit+"/check-runs",
		func(page githubRuns) ([]githubCheckRun, int) { return page.Runs, page.TotalCount })
	if err != nil {
		return CI{}, err
	}

	for _, run := range runs {
		tally.add(run.check())
	}

	if statusesCut || runsCut {
		tally.cut()
	}

	return tally.ci(), nil
}

// githubRun is one workflow run: its id and how it concluded, so a failed one
// can be re-run.
type githubRun struct {
	ID         int64  `json:"id"`
	Conclusion string `json:"conclusion"`
}

// githubRunList is a page of a commit's workflow runs, and how many there are
// in all.
type githubRunList struct {
	TotalCount int         `json:"total_count"`
	Runs       []githubRun `json:"workflow_runs"`
}

// githubRerun re-runs the failed jobs of every failed workflow run on the head
// commit, and reports whether any run was re-run. A failure that is a status
// reported by something other than Actions has no run to re-run, so nothing is,
// which is why the caller is told rather than left to assume one started. A
// commit with more runs than are read is refused with ErrTooManyRuns before
// any is re-run, rather than re-running only the failed ones among those read.
func githubRerun(ctx context.Context, client Client, repo Repo, _ PullRequest, head string) (bool, error) {
	runs, err := githubWorkflowRuns(ctx, client, repo, head)
	if err != nil {
		return false, err
	}

	reran := false

	for _, run := range runs {
		if !runFailed(run.Conclusion) {
			continue
		}

		rerun := fmt.Sprintf("%s/actions/runs/%d/rerun-failed-jobs", githubRepoPath(repo), run.ID)

		err = send(ctx, client, http.MethodPost, rerun, nil)
		if err != nil {
			return reran, err
		}

		reran = true
	}

	return reran, nil
}

// githubWorkflowRuns reads every workflow run on a commit, and refuses one
// with more than are read, with ErrTooManyRuns.
func githubWorkflowRuns(ctx context.Context, client Client, repo Repo, head string) ([]githubRun, error) {
	path := githubRepoPath(repo) + "/actions/runs?"
	query := url.Values{"head_sha": {head}}

	runs, truncated, err := readPages(func(page int) ([]githubRun, pageCount, error) {
		list, err := repoCall[githubRunList](ctx, client, repo, http.MethodGet, path+pageQuery(query, page), nil)

		return list.Runs, countedAs(list.TotalCount), err
	})
	if err == nil && truncated {
		return nil, ErrTooManyRuns
	}

	return runs, err
}

// runFailed reports a completed workflow run that did not pass, by the rule
// runState reads a check run by, so every run the Review pane calls failed — a
// timed-out or canceled one included, not only a plain "failure" — is re-run.
func runFailed(conclusion string) bool {
	return conclusion != "" && !passingConclusion(conclusion)
}

// githubPages reads a GitHub listing to its end, and reports whether there was
// more than it read. items takes a page apart into its items and total_count.
func githubPages[P, T any](
	ctx context.Context, client Client, repo Repo, path string, items func(P) ([]T, int),
) ([]T, bool, error) {
	return readPages(func(page int) ([]T, pageCount, error) {
		answer, err := repoCall[P](ctx, client, repo, http.MethodGet, path+"?"+pageQuery(nil, page), nil)
		found, total := items(answer)

		return found, countedAs(total), err
	})
}
