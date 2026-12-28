// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package loop_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/loop"
)

// errCheckRead is a read finding a check makes that failed.
var errCheckRead = errors.New("forge read failed")

// checkSeams find an open pull request whose CI lists a status, with no id,
// and the failed check 7.
func checkSeams() loop.CheckSeams {
	return loop.CheckSeams{
		Branch: func(context.Context) (gitrepo.Branch, error) {
			return gitrepo.Branch{Name: branchName, Head: "abc"}, nil
		},
		FindPullRequest: func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{Number: 42}, true, nil
		},
		CheckStatus: func(context.Context, forge.PullRequest, string) (forge.CI, error) {
			return forge.CI{Checks: []forge.Check{
				{Name: "status"}, {ID: "7", Name: "test", State: forge.CIFailed, LogAvailable: true},
			}}, nil
		},
	}
}

func TestTheCurrentCheckIsTheOneItsIDNames(t *testing.T) {
	t.Parallel()

	// Act
	check, err := loop.CurrentCheck(t.Context(), checkSeams(), "7")

	// Assert
	if err != nil || check.Name != "test" {
		t.Errorf("check = %+v, %v; want test", check, err)
	}
}

func TestACheckNoCurrentCheckHasIsNone(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*loop.CheckSeams) string{
		"unknown id": func(*loop.CheckSeams) string { return "8" },
		"empty id":   func(*loop.CheckSeams) string { return "" },
		"no pull request": func(seams *loop.CheckSeams) string {
			seams.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
				return forge.PullRequest{}, false, nil
			}

			return "7"
		},
		"no branch read": func(seams *loop.CheckSeams) string {
			seams.Branch = nil

			return "7"
		},
		"no forge": func(seams *loop.CheckSeams) string {
			seams.FindPullRequest = nil

			return "7"
		},
		"no CI read": func(seams *loop.CheckSeams) string {
			seams.CheckStatus = nil

			return "7"
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			seams := checkSeams()
			checkID := arrange(&seams)

			// Act
			_, err := loop.CurrentCheck(t.Context(), seams, checkID)

			// Assert
			if !errors.Is(err, loop.ErrNoSuchCheck) {
				t.Errorf("err = %v, want ErrNoSuchCheck", err)
			}
		})
	}
}

func TestACheckWhoseReadFailsSaysWhy(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*loop.CheckSeams){
		"branch": func(seams *loop.CheckSeams) {
			seams.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{}, errCheckRead }
		},
		"pull request": func(seams *loop.CheckSeams) {
			seams.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
				return forge.PullRequest{}, false, errCheckRead
			}
		},
		"CI": func(seams *loop.CheckSeams) {
			seams.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
				return forge.CI{}, errCheckRead
			}
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			seams := checkSeams()
			arrange(&seams)

			// Act
			_, err := loop.CurrentCheck(t.Context(), seams, "7")

			// Assert
			if !errors.Is(err, errCheckRead) {
				t.Errorf("err = %v, want the read's failure", err)
			}
		})
	}
}
