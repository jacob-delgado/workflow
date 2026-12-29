// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package loop_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
)

// The branch, its issue and the tracker these tests compose from.
const (
	branchName    = "fix/PROJ-7-redact-the-token"
	keylessBranch = "chore/cleanup"
	project       = "PROJ"
	issueKey      = "PROJ-7"
	subject       = "fix: redact the token"
	summary       = "Redact the token"
	browseURL     = "https://jira.example.com/browse/PROJ-7"
	headCommit    = "abc1234"
)

// errSeam is what a failing seam answers.
var errSeam = errors.New("the seam failed")

// openable is a branch with a commit and an upstream base, which a pull request
// can be opened for.
func openable(name string) gitrepo.Branch {
	return gitrepo.Branch{
		Name: name, Base: originMain, Head: headCommit,
		Commits: []gitrepo.Commit{{Hash: headCommit, Subject: subject}},
	}
}

// pullSeams answer as a repository on an openable branch with no pull request,
// no template, and an issue the tracker can read and link.
func pullSeams() loop.PullSeams {
	return loop.PullSeams{
		Branch:    func(context.Context) (gitrepo.Branch, error) { return openable(branchName), nil },
		FindPull:  func(context.Context, string) (forge.PullRequest, bool, error) { return forge.PullRequest{}, false, nil },
		Templates: func() []forge.Template { return nil },
		Issue: func(context.Context, jira.Key) (jira.IssueDetail, error) {
			return jira.IssueDetail{Issue: jira.Issue{Key: issueKey, Summary: summary}}, nil
		},
		BrowseURL: func(key jira.Key) string { return "https://jira.example.com/browse/" + string(key) },
	}
}

// options compose for the tracker's project, titling from the oldest commit.
func options() loop.PullOptions {
	return loop.PullOptions{Project: project, TitleSource: convention.TitleFromCommit}
}

func TestComposePullRefusesAnOpenPull(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := pullSeams()
	seams.FindPull = func(context.Context, string) (forge.PullRequest, bool, error) {
		return forge.PullRequest{Number: 9, URL: "https://github.com/o/r/pull/9"}, true, nil
	}

	// Act
	_, _, err := loop.ComposePull(t.Context(), seams, options())

	// Assert
	var open loop.PullAlreadyOpenError
	if !errors.Is(err, loop.ErrPullAlreadyOpen) || !errors.As(err, &open) || open.Pull.Number != 9 {
		t.Errorf("ComposePull returned %v, want ErrPullAlreadyOpen carrying pull 9", err)
	}

	// The pull request rides on the error, not in its text: a web detail shows the
	// text, and a self-managed forge's link would name its host there.
	if err == nil || err.Error() != loop.ErrPullAlreadyOpen.Error() {
		t.Errorf("the refusal reads %v, want only %q", err, loop.ErrPullAlreadyOpen)
	}
}

func TestComposePullRefusesWhileTheForgeMergesThePull(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := pullSeams()
	seams.FindPull = func(context.Context, string) (forge.PullRequest, bool, error) {
		return forge.PullRequest{Number: 9, State: forge.StateMerging}, true, nil
	}

	// Act
	_, _, err := loop.ComposePull(t.Context(), seams, options())

	// Assert
	if !errors.Is(err, loop.ErrPullAlreadyOpen) {
		t.Errorf("ComposePull returned %v, want ErrPullAlreadyOpen while pull 9 merges", err)
	}
}

func TestComposePullRefusesWhatCannotBeOpened(t *testing.T) {
	t.Parallel()

	cases := map[string]func(loop.PullSeams) loop.PullSeams{
		"no way to read the branch": func(seams loop.PullSeams) loop.PullSeams {
			seams.Branch = nil

			return seams
		},
		"no way to ask the forge": func(seams loop.PullSeams) loop.PullSeams {
			seams.FindPull = nil

			return seams
		},
		"a detached tree": func(seams loop.PullSeams) loop.PullSeams {
			seams.Branch = func(context.Context) (gitrepo.Branch, error) { return openable(""), nil }

			return seams
		},
		"a branch with no commits": func(seams loop.PullSeams) loop.PullSeams {
			seams.Branch = func(context.Context) (gitrepo.Branch, error) {
				return gitrepo.Branch{Name: branchName, Base: "origin/main"}, nil
			}

			return seams
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			seams := mutate(pullSeams())

			// Act
			_, _, err := loop.ComposePull(t.Context(), seams, options())

			// Assert
			if !errors.Is(err, loop.ErrNothingToOpen) {
				t.Errorf("ComposePull returned %v, want ErrNothingToOpen", err)
			}
		})
	}
}

func TestComposePullReportsAnUnreadableBranch(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := pullSeams()
	seams.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{}, errSeam }

	// Act
	_, _, err := loop.ComposePull(t.Context(), seams, options())

	// Assert
	if !errors.Is(err, errSeam) || errors.Is(err, loop.ErrNothingToOpen) || !strings.Contains(err.Error(), "branch") {
		t.Errorf("ComposePull returned %v, want the branch read's own failure", err)
	}
}

func TestComposePullComposesPastWhatDoesNotBlock(t *testing.T) {
	t.Parallel()

	// Only an open pull request stands in the way: a merged or closed one leaves
	// the branch free for a fresh one, and a forge that cannot answer leaves the
	// open to report the forge's own error.
	cases := map[string]func(context.Context, string) (forge.PullRequest, bool, error){
		"no pull request": func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{}, false, nil
		},
		"a merged pull request": func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{Number: 3, State: forge.StateMerged}, true, nil
		},
		"a closed pull request": func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{Number: 3, State: forge.StateClosed}, true, nil
		},
		"a forge that cannot be read": func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{}, false, errSeam
		},
	}

	for name, find := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			seams := pullSeams()
			seams.FindPull = find

			// Act
			request, branch, err := loop.ComposePull(t.Context(), seams, options())

			// Assert
			if err != nil || request.Head.Branch != branchName || branch.Name != branchName {
				t.Errorf("ComposePull = %+v, %q, %v; want a draft for %q", request, branch.Name, err, branchName)
			}
		})
	}
}

func TestComposePullDraftsFromTheBranchAndItsIssue(t *testing.T) {
	t.Parallel()

	// Act
	request, _, err := loop.ComposePull(t.Context(), pullSeams(), options())
	// Assert
	if err != nil {
		t.Fatalf("ComposePull returned %v, want nil", err)
	}

	if request.Title != subject || request.Head.Branch != branchName || request.Base != targetBase || request.Draft {
		t.Errorf("draft = %+v, want the commit's title, the branch into main, not a draft", request)
	}

	if !strings.Contains(request.Body, "- "+subject) || !strings.Contains(request.Body, "["+issueKey+"]("+browseURL+")") {
		t.Errorf("body = %q, want the commits listed and the issue linked", request.Body)
	}
}

func TestComposePullTitlesFromTheIssueWhenConfigured(t *testing.T) {
	t.Parallel()

	// Arrange
	opts := options()
	opts.TitleSource = convention.TitleFromIssue

	// Act
	request, _, err := loop.ComposePull(t.Context(), pullSeams(), opts)

	// Assert
	if err != nil || request.Title != issueKey+": "+summary {
		t.Errorf("title = %q (%v), want the issue's %q", request.Title, err, issueKey+": "+summary)
	}
}

func TestComposePullBodyTakesTheFirstTemplate(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := pullSeams()
	seams.Templates = func() []forge.Template {
		return []forge.Template{{Name: "default", Body: "## Why\n"}, {Name: otherTemplate, Body: "## Other\n"}}
	}

	// Act
	request, _, err := loop.ComposePull(t.Context(), seams, options())

	// Assert
	if err != nil || !strings.HasPrefix(request.Body, "## Why") || strings.Contains(request.Body, "## Commits") {
		t.Errorf("body = %q (%v), want the first template in place of the commit list", request.Body, err)
	}
}

// otherTemplate is a repository's second pull request template.
const otherTemplate = "other"

func TestComposePullStartsFromTheTemplateChosen(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := pullSeams()
	seams.Templates = func() []forge.Template {
		return []forge.Template{{Name: "default", Body: "## Why\n"}, {Name: otherTemplate, Body: "## Other\n"}}
	}
	opts := options()
	opts.Template = otherTemplate

	// Act
	request, _, err := loop.ComposePull(t.Context(), seams, opts)

	// Assert
	if err != nil || !strings.HasPrefix(request.Body, "## Other") {
		t.Errorf("body = %q (%v), want the template chosen", request.Body, err)
	}
}

func TestComposePullRefusesATemplateTheRepositoryLacks(t *testing.T) {
	t.Parallel()

	// Arrange
	opts := options()
	opts.Template = "missing"

	// Act
	_, _, err := loop.ComposePull(t.Context(), pullSeams(), opts)

	// Assert
	if !errors.Is(err, loop.ErrNoSuchTemplate) {
		t.Errorf("ComposePull = %v, want ErrNoSuchTemplate", err)
	}
}

func TestComposePullListsTheCommitsWithoutATemplate(t *testing.T) {
	t.Parallel()

	cases := map[string]func() []forge.Template{
		"no way to read templates": nil,
		"a repository with none":   func() []forge.Template { return []forge.Template{} },
	}

	for name, templates := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			seams := pullSeams()
			seams.Templates = templates

			// Act
			request, _, err := loop.ComposePull(t.Context(), seams, options())

			// Assert
			if err != nil || !strings.HasPrefix(request.Body, "## Commits") {
				t.Errorf("body = %q (%v), want the commit list", request.Body, err)
			}
		})
	}
}

func TestComposePullReadsWithoutWhatTheTrackerCannotSay(t *testing.T) {
	t.Parallel()

	// The issue's summary and link are extras: without them the draft still
	// composes, titled from the commit and naming the key unlinked.
	cases := map[string]func(loop.PullSeams) loop.PullSeams{
		"no way to read the issue": func(seams loop.PullSeams) loop.PullSeams {
			seams.Issue, seams.BrowseURL = nil, nil

			return seams
		},
		"an issue read that fails": func(seams loop.PullSeams) loop.PullSeams {
			seams.Issue = func(context.Context, jira.Key) (jira.IssueDetail, error) { return jira.IssueDetail{}, errSeam }
			seams.BrowseURL = nil

			return seams
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			seams := mutate(pullSeams())
			opts := options()
			opts.TitleSource = convention.TitleFromIssue

			// Act
			request, _, err := loop.ComposePull(t.Context(), seams, opts)

			// Assert
			if err != nil || request.Title != subject || !strings.Contains(request.Body, "Jira: "+issueKey+"\n") {
				t.Errorf("draft = %+v (%v), want the commit's title and the key unlinked", request, err)
			}
		})
	}
}

func TestComposePullAsksTheTrackerNothingForAKeylessBranch(t *testing.T) {
	t.Parallel()

	// Arrange
	asked := false

	seams := pullSeams()
	seams.Branch = func(context.Context) (gitrepo.Branch, error) { return openable(keylessBranch), nil }
	seams.Issue = func(context.Context, jira.Key) (jira.IssueDetail, error) {
		asked = true

		return jira.IssueDetail{}, nil
	}
	seams.BrowseURL = func(jira.Key) string {
		asked = true

		return ""
	}

	// Act
	request, _, err := loop.ComposePull(t.Context(), seams, options())

	// Assert
	if err != nil || asked || strings.Contains(request.Body, "Jira:") {
		t.Errorf("draft = %+v (%v), asked = %t; want no issue looked up or named", request, err, asked)
	}
}

func TestJiraIssueIsOnlyAKeyWithItsProject(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		branch  string
		project string
		want    jira.Key
		named   bool
	}{
		"a key of the configured project":    {branch: branchName, project: project, want: issueKey, named: true},
		"a key with no project configured":   {branch: "fix/ABC-9-thing", want: "ABC-9", named: true},
		"a forge issue number":               {branch: "fix/42-typo"},
		"a forge issue number and a project": {branch: "fix/42-typo", project: project},
		"main, which names no issue":         {branch: "main", project: project},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			key, named := loop.JiraIssue(openable(tt.branch), tt.project)

			// Assert
			if key != tt.want || named != tt.named {
				t.Errorf("JiraIssue(%q, %q) = %q, %t; want %q, %t", tt.branch, tt.project, key, named, tt.want, tt.named)
			}
		})
	}
}

func TestSubjectsListsEachCommitOldestFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	commits := []gitrepo.Commit{{Subject: "first"}, {Subject: "second"}}

	// Act
	got := loop.Subjects(commits)

	// Assert
	if strings.Join(got, "|") != "first|second" {
		t.Errorf("Subjects = %q, want first then second", got)
	}
}

// chosenBase is a base a surface chose in place of the branch's own.
const chosenBase = "release"

// A base a surface chose drafts from the commits past it, not past the base
// the branch was read to have left, and asks that base's code owners.
func TestComposePullDraftsFromTheCommitsPastTheBaseChosen(t *testing.T) {
	t.Parallel()

	// Arrange
	const releaseSubject = "fix: only past release"

	var owned, onto string

	seams := pullSeams()
	seams.BranchOnto = func(_ context.Context, base string) (gitrepo.Branch, error) {
		onto = base
		branch := openable(branchName)
		branch.Base, branch.Commits = "origin/"+base, []gitrepo.Commit{{Hash: headCommit, Subject: releaseSubject}}

		return branch, nil
	}
	seams.Owners = ownerSeams()
	seams.Owners.ChangedPaths = func(_ context.Context, base string) ([]string, error) {
		owned = base

		return nil, nil
	}

	opts := options()
	opts.Base = chosenBase

	// Act
	draft, _, err := loop.ComposePull(t.Context(), seams, opts)

	// Assert
	if err != nil || draft.Base != chosenBase || draft.Title != releaseSubject ||
		onto != chosenBase || owned != chosenBase {
		t.Errorf("ComposePull = %+v, %v read onto %q, owners of %q; want release's own commit and owners",
			draft, err, onto, owned)
	}
}

func TestComposePullSaysWhenTheBaseChosenIsNoBranch(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := pullSeams()
	seams.BranchOnto = func(context.Context, string) (gitrepo.Branch, error) {
		return gitrepo.Branch{}, gitrepo.ErrNoSuchBase
	}

	opts := options()
	opts.Base = "nonesuch"

	// Act
	_, _, err := loop.ComposePull(t.Context(), seams, opts)

	// Assert
	if !errors.Is(err, gitrepo.ErrNoSuchBase) {
		t.Errorf("ComposePull = %v, want %v", err, gitrepo.ErrNoSuchBase)
	}
}

func TestComposePullHasNothingToOpenOntoABaseItCannotRead(t *testing.T) {
	t.Parallel()

	// Arrange
	opts := options()
	opts.Base = chosenBase

	// Act
	_, _, err := loop.ComposePull(t.Context(), pullSeams(), opts)

	// Assert
	if !errors.Is(err, loop.ErrNothingToOpen) {
		t.Errorf("ComposePull with no way to read onto a base = %v, want %v", err, loop.ErrNothingToOpen)
	}
}

// A base chosen by its full name is the base the pull request merges into,
// slashes and all, though the branch read onto it names it as git does.
func TestComposePullKeepsTheWholeNameOfALocalBaseChosen(t *testing.T) {
	t.Parallel()

	// Arrange
	const slashed = "release/1.0"

	var owned string

	seams := pullSeams()
	seams.BranchOnto = func(_ context.Context, base string) (gitrepo.Branch, error) {
		branch := openable(branchName)
		branch.Base = base

		return branch, nil
	}
	seams.Owners = ownerSeams()
	seams.Owners.ChangedPaths = func(_ context.Context, base string) ([]string, error) {
		owned = base

		return nil, nil
	}

	opts := options()
	opts.Base = slashed

	// Act
	draft, _, err := loop.ComposePull(t.Context(), seams, opts)

	// Assert
	if err != nil || draft.Base != slashed || owned != slashed {
		t.Errorf("ComposePull = %+v, %v, owners of %q; want %s kept whole", draft, err, owned, slashed)
	}
}

// The base itself, ahead of the remote's copy, is never opened from: its
// push would land the commits on the base with no review before the forge
// refused a pull request into itself.
func TestComposePullRefusesTheBaseItself(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := pullSeams()
	seams.Branch = func(context.Context) (gitrepo.Branch, error) {
		branch := openable("main")
		branch.Upstream, branch.PushRemote, branch.Ahead = originMain, baseRemote, 1

		return branch, nil
	}

	// Act
	_, _, err := loop.ComposePull(t.Context(), seams, options())

	// Assert
	if !errors.Is(err, loop.ErrOnBase) || !errors.Is(err, loop.ErrNothingToOpen) {
		t.Errorf("ComposePull on main ahead of origin/main = %v, want ErrOnBase, a kind of ErrNothingToOpen", err)
	}
}

// A base chosen does not make the remote's default branch one to open from,
// nor a branch named as the base chosen.
func TestComposePullRefusesTheBaseWhateverBaseIsChosen(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ checkedOut, chosen string }{
		"the default branch onto another": {checkedOut: "main", chosen: chosenBase},
		"the branch chosen as its base":   {checkedOut: chosenBase, chosen: chosenBase},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			seams := pullSeams()
			seams.Branch = func(context.Context) (gitrepo.Branch, error) { return openable(each.checkedOut), nil }
			seams.BranchOnto = func(_ context.Context, base string) (gitrepo.Branch, error) {
				branch := openable(each.checkedOut)
				branch.Base = base

				return branch, nil
			}

			opts := options()
			opts.Base = each.chosen

			// Act
			_, _, err := loop.ComposePull(t.Context(), seams, opts)

			// Assert
			if !errors.Is(err, loop.ErrOnBase) {
				t.Errorf("ComposePull from %s onto %s = %v, want ErrOnBase", each.checkedOut, each.chosen, err)
			}
		})
	}
}
