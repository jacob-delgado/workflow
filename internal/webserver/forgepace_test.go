// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// otherBranchName is a branch checked out after webtest.TestBranchName.
const otherBranchName = "fix/PROJ-2"

// forgeCounts is how many times a server asked the forge, by seam.
type forgeCounts struct {
	finds  int
	checks int
}

// counted is deps with its forge seams counting each read into counts.
func counted(deps webserver.Deps, counts *forgeCounts) webserver.Deps {
	find, check := deps.Forge.FindPullRequest, deps.Forge.CheckStatus
	deps.Forge.FindPullRequest = func(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
		counts.finds++

		return find(ctx, branch)
	}
	deps.Forge.CheckStatus = func(ctx context.Context, pull forge.PullRequest, head string) (forge.CI, error) {
		counts.checks++

		return check(ctx, pull, head)
	}

	return deps
}

// branchesInTurn is a Branch seam that answers with each branch in turn, one a
// read, and stays on the last.
func branchesInTurn(branches ...gitrepo.Branch) func(context.Context) (gitrepo.Branch, error) {
	reads := 0

	return func(context.Context) (gitrepo.Branch, error) {
		branch := branches[min(reads, len(branches)-1)]
		reads++

		return branch, nil
	}
}

func TestStreamAsksTheForgeAtMostOncePerCIInterval(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		ciInterval string
		step       time.Duration
		wantReads  int
	}{
		"frames within the default twenty seconds":  {step: 5 * time.Second, wantReads: 1},
		"the default twenty seconds between frames": {step: 20 * time.Second, wantReads: webtest.StreamedFrames},
		"a configured minute, half of it between frames": {
			ciInterval: "1m", step: 30 * time.Second, wantReads: 2,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var counts forgeCounts

			cfg := config.Default()
			cfg.Timing.CIInterval = tt.ciInterval

			// Act
			pushed := webtest.Snapshots(t, webtest.StreamPaced(t, counted(webtest.FilledDeps(), &counts), cfg, tt.step))

			// Assert
			if counts.finds != tt.wantReads || counts.checks != tt.wantReads {
				t.Errorf("asked the forge for the pull %d times and its CI %d times across %d frames, want %d each",
					counts.finds, counts.checks, len(pushed), tt.wantReads)
			}

			for i, snap := range pushed {
				if !snap.Review.Found || snap.Review.Ci == nil {
					t.Errorf("frame %d review = %+v, want the pull and its CI the forge last gave", i, snap.Review)
				}
			}
		})
	}
}

func TestTheServersCIIntervalPacesTheForgeOverTheConfigurations(t *testing.T) {
	t.Parallel()

	// Arrange
	var counts forgeCounts

	cfg := config.Default()
	cfg.Timing.CIInterval = "1m"
	info := webserver.Info{CIInterval: 2 * time.Second}

	// Act
	webtest.StreamPacedWith(t, counted(webtest.FilledDeps(), &counts), cfg, info, 5*time.Second)

	// Assert
	if counts.finds != webtest.StreamedFrames {
		t.Errorf("asked the forge for the pull %d times, want %d: once a frame, two seconds the server's pace",
			counts.finds, webtest.StreamedFrames)
	}
}

func TestStreamsShareOneForgeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	// Two pages open on one server a moment apart: the second is served what
	// the first page's frame read.
	var counts forgeCounts

	deps := counted(webtest.FilledDeps(), &counts)
	deps.Clock = webtest.PaceStart
	handler := webtest.Serve(t, deps, config.Default())
	webtest.StreamOnce(t, handler, "/api/events")

	// Act
	snap := webtest.FirstSnapshot(t, webtest.StreamOnce(t, handler, "/api/events").Body.String())

	// Assert
	if !snap.Review.Found || snap.Review.Ci == nil {
		t.Errorf("second page's review = %+v, want the pull and its CI the first page's frame read", snap.Review)
	}

	if counts.finds != 1 || counts.checks != 1 {
		t.Errorf("asked the forge for the pull %d times and its CI %d times for two pages, want once each",
			counts.finds, counts.checks)
	}
}

func TestStreamAsksTheForgeAgainForAnotherBranchOrHead(t *testing.T) {
	t.Parallel()

	cases := map[string][]gitrepo.Branch{
		"a new head on the branch": {
			{Name: webtest.TestBranchName, Head: "abc1"},
			{Name: webtest.TestBranchName, Head: "abc2"},
			{Name: webtest.TestBranchName, Head: "abc3"},
		},
		"another branch checked out": {
			{Name: webtest.TestBranchName, Head: webtest.TestCommitHash},
			{Name: otherBranchName, Head: webtest.TestCommitHash},
			{Name: "fix/PROJ-3", Head: webtest.TestCommitHash},
		},
	}

	for name, branches := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			// No time passes between frames: only what the forge was asked
			// about has changed.
			var counts forgeCounts

			deps := counted(webtest.FilledDeps(), &counts)
			deps.Git.Branch = branchesInTurn(branches...)

			// Act
			pushed := webtest.Snapshots(t, webtest.StreamPaced(t, deps, config.Default(), 0))

			// Assert
			if counts.finds != len(branches) || counts.checks != len(branches) {
				t.Errorf("asked the forge for the pull %d times and its CI %d times across %d frames, want %d each",
					counts.finds, counts.checks, len(pushed), len(branches))
			}
		})
	}
}

func TestStreamKeepsTheLastForgeAnswerWhenARefreshFails(t *testing.T) {
	t.Parallel()

	// Arrange
	// The interval passes between every two frames, so each asks again; only
	// the first ask is answered.
	asked := 0
	deps := webtest.FilledDeps()
	find := deps.Forge.FindPullRequest
	deps.Forge.FindPullRequest = func(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
		asked++
		if asked > 1 {
			return forge.PullRequest{}, false, webtest.ErrSeam
		}

		return find(ctx, branch)
	}

	// Act
	pushed := webtest.Snapshots(t, webtest.StreamPaced(t, deps, config.Default(), 20*time.Second))

	// Assert
	if asked != webtest.StreamedFrames {
		t.Fatalf("asked the forge for the pull %d times across %d frames, want once a frame", asked, len(pushed))
	}

	for frame, snap := range pushed {
		if !snap.Review.Found || snap.Review.Pull == nil || snap.Review.Pull.Number != 42 || snap.Review.Ci == nil {
			t.Errorf("frame %d review = %+v, want #42 and its CI kept from the last answer", frame, snap.Review)
		}

		// The answer kept is the last one held, beside why it was not renewed.
		if failed := snap.Problems != nil && snap.Problems.Review != nil; failed != (frame > 0) {
			t.Errorf("frame %d problems = %+v, want a review problem exactly when the read failed", frame, snap.Problems)
		}
	}
}

func TestStreamKeepsTheLastCIWhenItsReadFails(t *testing.T) {
	t.Parallel()

	// Arrange
	// The interval passes between every two frames, so each asks again; the
	// pull is found every time, and its CI only the first.
	checked := 0
	deps := webtest.FilledDeps()
	check := deps.Forge.CheckStatus
	deps.Forge.CheckStatus = func(ctx context.Context, pull forge.PullRequest, head string) (forge.CI, error) {
		checked++
		if checked > 1 {
			return forge.CI{}, webtest.ErrSeam
		}

		return check(ctx, pull, head)
	}

	// Act
	pushed := webtest.Snapshots(t, webtest.StreamPaced(t, deps, config.Default(), 20*time.Second))

	// Assert
	if checked != webtest.StreamedFrames {
		t.Fatalf("asked the forge for CI %d times across %d frames, want once a frame", checked, len(pushed))
	}

	for frame, snap := range pushed {
		review := snap.Review
		if review.Pull == nil || review.Pull.Number != 42 || review.Ci == nil || review.Ci.State != api.CIStatePassed {
			t.Errorf("frame %d review = %+v, want #42 and the CI that passed, kept from the last answer", frame, review)
		}

		if failed := review.CiError != nil; failed != (frame > 0) {
			t.Errorf("frame %d ci_error = %+v, want one exactly when the CI read failed", frame, review.CiError)
		}
	}
}

func TestStreamDropsTheLastCIForAPullItWasNotReadFor(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		firstFound bool
		later      forge.PullRequest
	}{
		"the pull merged since, with no CI to ask about": {
			firstFound: true, later: forge.PullRequest{Number: 42, State: forge.StateMerged},
		},
		"another pull found for the branch": {
			firstFound: true, later: forge.PullRequest{Number: 43},
		},
		"a pull found where none was": {later: forge.PullRequest{Number: 42}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			// The first frame reads the forge whole; each later one, a frame
			// an interval on, finds later, whose CI cannot be read.
			finds := 0
			deps := webtest.FilledDeps()
			find, check := deps.Forge.FindPullRequest, deps.Forge.CheckStatus
			deps.Forge.FindPullRequest = func(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
				finds++
				if finds > 1 {
					return tt.later, true, nil
				}

				pull, _, err := find(ctx, branch)

				return pull, tt.firstFound, err
			}
			deps.Forge.CheckStatus = func(ctx context.Context, pull forge.PullRequest, head string) (forge.CI, error) {
				if finds > 1 {
					return forge.CI{}, webtest.ErrSeam
				}

				return check(ctx, pull, head)
			}

			// Act
			pushed := webtest.Snapshots(t, webtest.StreamPaced(t, deps, config.Default(), 20*time.Second))

			// Assert
			last := pushed[len(pushed)-1].Review
			if last.Pull == nil || last.Pull.Number != tt.later.Number || last.Ci != nil {
				t.Errorf("last frame's review = %+v, want #%d with no CI rather than one held for another",
					last, tt.later.Number)
			}
		})
	}
}

func TestStreamDropsTheLastCIForANewHead(t *testing.T) {
	t.Parallel()

	// Arrange
	// The same pull is found at each head, but only the first head's CI can
	// be read: what CI said of that commit says nothing of the next.
	checks := 0
	deps := webtest.FilledDeps()
	deps.Git.Branch = branchesInTurn(gitrepo.Branch{Name: webtest.TestBranchName, Head: "abc1"},
		gitrepo.Branch{Name: webtest.TestBranchName, Head: "abc2"})
	check := deps.Forge.CheckStatus
	deps.Forge.CheckStatus = func(ctx context.Context, pull forge.PullRequest, head string) (forge.CI, error) {
		checks++
		if checks > 1 {
			return forge.CI{}, webtest.ErrSeam
		}

		return check(ctx, pull, head)
	}

	// Act
	pushed := webtest.Snapshots(t, webtest.StreamPaced(t, deps, config.Default(), 0))

	// Assert
	if last := pushed[len(pushed)-1].Review; last.Pull == nil || last.Ci != nil {
		t.Errorf("last frame's review = %+v, want #42 with no CI rather than the first head's", last)
	}
}

func TestStreamWaitsOutTheIntervalAfterAFailedForgeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	asked := 0
	deps := webtest.FilledDeps()
	deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
		asked++

		return forge.PullRequest{}, false, webtest.ErrSeam
	}

	// Act
	pushed := webtest.Snapshots(t, webtest.StreamPaced(t, deps, config.Default(), 5*time.Second))

	// Assert
	if asked != 1 {
		t.Errorf("asked a failing forge %d times across %d frames within one interval, want once", asked, len(pushed))
	}

	// The failure is said for as long as it is served, not on its first frame
	// alone, so the empty review never reads as no pull request.
	for i, snap := range pushed {
		if snap.Problems == nil || snap.Problems.Review == nil || snap.Review.Found {
			t.Errorf("frame %d = review %+v, problems %+v, want no pull beside the forge's problem",
				i, snap.Review, snap.Problems)
		}
	}
}

func TestStreamDropsTheLastForgeAnswerForAnotherBranch(t *testing.T) {
	t.Parallel()

	// Arrange
	// The first branch's pull is found; the forge cannot answer for the next.
	first := gitrepo.Branch{Name: webtest.TestBranchName, Head: webtest.TestCommitHash}
	deps := webtest.FilledDeps()
	deps.Git.Branch = branchesInTurn(first, gitrepo.Branch{Name: otherBranchName, Head: webtest.TestCommitHash})
	find := deps.Forge.FindPullRequest
	deps.Forge.FindPullRequest = func(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
		if branch != first.Name {
			return forge.PullRequest{}, false, webtest.ErrSeam
		}

		return find(ctx, branch)
	}

	// Act
	pushed := webtest.Snapshots(t, webtest.StreamPaced(t, deps, config.Default(), 0))

	// Assert
	if last := pushed[len(pushed)-1]; last.Review.Found {
		t.Errorf("last frame's review = %+v on %q, want none rather than %q's pull", last.Review, last.Branch.Name,
			first.Name)
	}
}

func TestAFrameAfterAPullIsOpenedHereShowsItBeforeTheForgeListsIt(t *testing.T) {
	t.Parallel()

	// Arrange
	// The forge's list never finds the pull request the page opens, as one
	// whose list lags behind its opens does; the frame after the open, on a
	// stream of its own within the interval, shows the pull the open made.
	deps := openableDeps()
	deps.Clock = webtest.PaceStart

	handler := webtest.Serve(t, deps, config.Default())
	webtest.StreamOnce(t, handler, "/api/events")

	openAnswer := webtest.Send(t, handler, http.MethodPost, "/api/pull-request", openRequestBody)
	if openAnswer.Code != http.StatusOK {
		t.Fatalf("opening the pull request: status = %d (%s), want 200", openAnswer.Code, openAnswer.Body.String())
	}

	// Act
	snap := webtest.FirstSnapshot(t, webtest.StreamOnce(t, handler, "/api/events").Body.String())

	// Assert
	if !snap.Review.Found || snap.Review.Pull == nil || snap.Review.Pull.Number != 7 {
		t.Errorf("review after the open = %+v, want #7, the pull just opened, though the forge lists none", snap.Review)
	}
}
