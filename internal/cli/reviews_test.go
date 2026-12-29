// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/forge"
)

// reviewsForgeConfig points the forge at its CLI, so the reviews listing reads
// through the fake gh rather than a live GitHub.
const reviewsForgeConfig = `{"forge":{"cli":true,"kind":"github","host":"github.com"}}`

// reviewItem is one pull request as GitHub's search endpoint sends it: opened at
// created, by author, in repository (empty for one the search does not name).
func reviewItem(number int, author, repository string, created time.Time) string {
	repositoryURL := ""
	if repository != "" {
		repositoryURL = "https://api.github.com/repos/" + repository
	}

	return `{"number":` + strconv.Itoa(number) + `,"html_url":"https://github.com/ex/repo/pull/` +
		strconv.Itoa(number) + `","title":"fix: token","draft":false,"created_at":"` +
		created.UTC().Format(time.RFC3339) + `","user":{"login":"` + author +
		`"},"repository_url":"` + repositoryURL + `"}`
}

// reviewSearch wraps items as the search endpoint's {"items":[...]} answer.
func reviewSearch(items ...string) string {
	return `{"items":[` + strings.Join(items, ",") + `]}`
}

// reviewsRepo is a repository whose remote points at GitHub, so the reviews
// command has a forge to resolve, with the fake gh answering the search.
func reviewsRepo(t *testing.T) string {
	t.Helper()

	repo := clitest.GithubRepo(t, "work")
	clitest.WriteFile(t, clitest.Home(t), reviewsForgeConfig)

	return repo
}

func TestReviewsWithoutAForgeReportsSo(t *testing.T) {
	t.Parallel()

	// Act
	// No repository, so no remote names a forge.
	_, err := clitest.Run(t, t.TempDir(), "reviews")

	// Assert
	if !errors.Is(err, forge.ErrNotARemote) {
		t.Errorf("reviews without a forge to ask = %v, want it to say there is no remote", err)
	}

	wantExit(t, err, 3)
}

func TestReviewsOnAHostThatNamesNoForgeReportsSo(t *testing.T) {
	t.Parallel()

	// Arrange
	// The hostname says neither GitHub nor GitLab, and no forge.kind says which.
	repo := clitest.RepoWithRemote(t, clitest.OnPremisesRemote)

	// Act
	_, err := clitest.Run(t, repo, "reviews")

	// Assert
	if !errors.Is(err, forge.ErrUnknownForge) {
		t.Errorf("reviews on a host that names no forge = %v, want it to say it cannot tell the forge", err)
	}

	wantExit(t, err, 3)
}

func TestReviewsShowsTheAuthorRepositoryCIAndAge(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeGh(t, clitest.GhResponses{Search: reviewSearch(
		reviewItem(7, "ben", "grp/proj", time.Now().Add(-50*time.Hour)),
	)})
	repo := reviewsRepo(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "reviews")
	if err != nil {
		t.Fatalf("reviews: %v (%+v)", err, printed)
	}

	// Assert
	// The fake forge reports no check on the request's pull request, so its CI
	// reads as none.
	wants := []string{"fix: token", "(grp/proj)", "by ben", "CI none", "2d", "https://github.com/ex/repo/pull/7"}
	for _, want := range wants {
		if !strings.Contains(printed.Stdout, want) {
			t.Errorf("the review line on stdout is missing %q:\n%s", want, printed.Stdout)
		}
	}

	if printed.Stderr != "" {
		t.Errorf("reviews said something beside its lines:\n%s", printed.Stderr)
	}
}

func TestReviewsWarnsWhenTheForgeHoldsMoreThanItListed(t *testing.T) {
	t.Parallel()

	// Arrange
	// The search counts more than it answered, as past the thousand it serves.
	clitest.FakeGh(t, clitest.GhResponses{
		Search: `{"total_count":5000,"items":[` + reviewItem(7, "ben", "grp/proj", time.Now()) + `]}`,
	})
	repo := reviewsRepo(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "reviews")
	if err != nil {
		t.Fatalf("reviews: %v (%+v)", err, printed)
	}

	// Assert
	const warned = "These are the first 1; the forge holds more pull requests waiting on your review."
	if !strings.Contains(printed.Stderr, warned) || !strings.Contains(printed.Stdout, "fix: token") {
		t.Errorf("a queue the forge holds more of was not said on stderr beside its line:\nstdout:\n%s\nstderr:\n%s",
			printed.Stdout, printed.Stderr)
	}
}

func TestReviewsOmitsAnUnknownRepository(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeGh(t, clitest.GhResponses{Search: reviewSearch(
		reviewItem(5, "ana", "", time.Now().Add(-time.Hour)),
	)})
	repo := reviewsRepo(t)

	// Act
	output, err := clitest.Run(t, repo, "reviews")
	if err != nil {
		t.Fatalf("reviews: %v (%s)", err, output)
	}

	// Assert
	if strings.Contains(output, "()") || !strings.Contains(output, "by ana") {
		t.Errorf("a review with no repository did not render cleanly:\n%s", output)
	}
}

func TestReviewsWithNothingWaitingSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	// The default search answers with no items.
	clitest.FakeGh(t, clitest.GhResponses{})
	repo := reviewsRepo(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "reviews")
	if err != nil {
		t.Fatalf("reviews: %v (%+v)", err, printed)
	}

	// Assert
	// An empty queue has no lines to read; saying so is commentary, so a script
	// counting the lines on stdout counts none.
	if !strings.Contains(printed.Stderr, "No pull requests are waiting on your review.") || printed.Stdout != "" {
		t.Errorf("an empty queue was not reported on stderr alone:\nstdout:\n%s\nstderr:\n%s",
			printed.Stdout, printed.Stderr)
	}
}

func TestReviewsReportsAForgeFailure(t *testing.T) {
	t.Parallel()

	// Arrange
	// An unreadable search body makes the forge client fail to decode the answer.
	clitest.FakeGh(t, clitest.GhResponses{Search: "{"})
	repo := reviewsRepo(t)

	// Act
	_, err := clitest.Run(t, repo, "reviews")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "review requests") {
		t.Errorf("reviews returned %v, want the read failure", err)
	}
}

func TestReviewsAsJSONReportsEachOldestFirstWithWhenItWasOpened(t *testing.T) {
	t.Parallel()

	// Arrange
	now := time.Now().UTC().Truncate(time.Second)
	opened := map[int]time.Time{
		30: now.Add(-30 * time.Minute), 10: now.Add(-74 * time.Hour), 20: now.Add(-5 * time.Hour),
	}
	clitest.FakeGh(t, clitest.GhResponses{Search: reviewSearch(
		reviewItem(30, "ana", "ex/repo", opened[30]),
		reviewItem(10, "ben", "ex/repo", opened[10]),
		reviewItem(20, "cass", "ex/repo", opened[20]),
	)})
	repo := reviewsRepo(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "reviews", "--json")
	if err != nil {
		t.Fatalf("reviews --json: %v (%+v)", err, printed)
	}

	// Assert
	var requests []api.ReviewRequest

	decoder := json.NewDecoder(strings.NewReader(printed.Stdout))
	decoder.DisallowUnknownFields()

	err = decoder.Decode(&requests)
	if err != nil || printed.Stderr != "" {
		t.Fatalf("stdout is not GET /api/reviews's requests alone: %v\nstdout:\n%s\nstderr:\n%s",
			err, printed.Stdout, printed.Stderr)
	}

	if len(requests) != 3 || requests[0].Number != 10 || requests[0].Ci != api.CIStateNone {
		t.Fatalf("reviews JSON = %+v, want three reviews oldest-first with CI none", requests)
	}

	for _, request := range requests {
		if !request.OpenedAt.Equal(opened[request.Number]) {
			t.Errorf("review #%d opened_at = %s, want %s", request.Number, request.OpenedAt, opened[request.Number])
		}
	}
}

// The pull requests the sort cases list, as their lines name them.
const (
	firstPull  = "pull/1"
	secondPull = "pull/2"
	thirdPull  = "pull/3"
)

func TestReviewsSortsAsAsked(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		sort string
		want []string
	}{
		"oldest first, the default": {sort: "", want: []string{secondPull, thirdPull, firstPull}},
		"newest first":              {sort: "newest", want: []string{firstPull, thirdPull, secondPull}},
		"by repository":             {sort: "repo", want: []string{thirdPull, secondPull, firstPull}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			now := time.Now()
			clitest.FakeGh(t, clitest.GhResponses{Search: reviewSearch(
				reviewItem(1, "ana", "acme/web", now.Add(-1*time.Hour)),
				reviewItem(2, "ben", "acme/web", now.Add(-50*time.Hour)),
				reviewItem(3, "cy", "acme/api", now.Add(-10*time.Hour)),
			)})
			repo := reviewsRepo(t)

			args := []string{"reviews"}
			if tt.sort != "" {
				args = append(args, "--sort", tt.sort)
			}

			// Act
			printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), args...)

			// Assert
			lines := strings.Split(strings.TrimSpace(printed.Stdout), "\n")
			if err != nil || len(lines) != len(tt.want) {
				t.Fatalf("reviews = %v, printed:\n%s", err, printed.Stdout)
			}

			for index, want := range tt.want {
				if !strings.Contains(lines[index], want) {
					t.Errorf("line %d = %q, want %s there", index, lines[index], want)
				}
			}
		})
	}
}

func TestReviewsRefusesASortItDoesNotKnow(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeGh(t, clitest.GhResponses{Search: reviewSearch()})
	repo := reviewsRepo(t)

	// Act
	_, err := clitest.Run(t, repo, "reviews", "--sort", "loudest")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "oldest, newest or repo") {
		t.Errorf("reviews --sort loudest = %v, want it refused naming the sorts", err)
	}

	wantExit(t, err, 2)
}
