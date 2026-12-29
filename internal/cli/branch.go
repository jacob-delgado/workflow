// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// branchSeams are what `workflow branch` reads and does, so a test can answer
// without a repository or a tracker.
type branchSeams struct {
	Issue        func(context.Context, jira.Key) (jira.IssueDetail, error)
	Branches     func(ctx context.Context) ([]string, error)
	CreateBranch func(ctx context.Context, name, start string) error
	// CreateWorktree creates the branch in a new worktree beside the
	// repository instead, and says where; Fetch refreshes the base remote's
	// refs first.
	CreateWorktree func(ctx context.Context, name, start string) (string, error)
	Fetch          func(ctx context.Context) error
	Branch         func(ctx context.Context) (gitrepo.Branch, error)
	Naming         convention.BranchNaming
	Confirm        func(question string) (bool, error)
	Record         cmdkit.Recorder
}

// newBranchCmd builds `workflow branch <issue>`.
func newBranchCmd(prompt cmdkit.Prompt) *cobra.Command {
	var (
		opts  cmdkit.WriteOptions
		start loop.StartOptions
	)

	cmd := &cobra.Command{
		Use:         "branch <issue>",
		Annotations: cmdkit.Makes(tier.CreateBranch, tier.CreateWorktree),
		Short:       "Start work on an issue: create its branch, named by the convention, and switch to it",
		Long: "Start work on an issue: name its branch the way the interface does — from\n" +
			"the issue's type and summary — then create it off the current branch's base and\n" +
			"switch to it, which moves the working tree onto the new branch. A preview is\n" +
			"printed and confirmed before anything is created.\n\n" +
			"--fetch fetches the base remote first — upstream in a fork's clone, else\n" +
			"origin — so the branch starts from what it holds now; a fetch that fails\n" +
			"creates nothing. --worktree creates the branch in a new worktree beside the\n" +
			"repository instead, leaving this checkout where it is, and prints the\n" +
			"worktree's directory alone on the last line.",
		Example: cmdkit.Examples(
			`cd "$(workflow branch PROJ-7 --fetch --worktree --yes | tail -n 1)"   # start fresh, beside this checkout`,
		),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cmdkit.CompleteAssignedIssues,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBranchCommand(cmd, prompt, args[0], opts, start)
		},
	}

	opts.AddFlags(cmd, cmdkit.ConfirmationHelp)
	cmd.Flags().BoolVar(&start.Fetch, "fetch", false,
		"fetch the base remote first (upstream in a fork's clone, else origin), to start from what it holds now")
	cmd.Flags().BoolVar(&start.Worktree, "worktree", false,
		"create the branch in a new worktree beside the repository, and print its directory")

	return cmd
}

// runBranchCommand wires the real repository and tracker to the branch flow.
func runBranchCommand(
	cmd *cobra.Command, prompt cmdkit.Prompt, issueKey string, opts cmdkit.WriteOptions, start loop.StartOptions,
) error {
	conn, err := cmdkit.Connect(cmd)
	if err != nil {
		return err
	}
	defer conn.CloseLog()

	seams := branchSeams{
		Issue:          conn.Deps.Jira.Issue,
		Branches:       conn.Deps.Git.Branches,
		CreateBranch:   conn.Deps.Git.CreateBranch,
		CreateWorktree: conn.Deps.Git.CreateWorktree,
		Fetch:          conn.Deps.Git.Fetch,
		Branch:         conn.Deps.Git.Branch,
		Naming:         conn.Config.Branch.Naming(),
		Confirm:        func(question string) (bool, error) { return cmdkit.Confirm(prompt, question) },
		Record:         conn.Recorder(cmdkit.NotesOf(cmd)),
	}

	return runBranch(cmd.Context(), cmdkit.OutputOf(cmd), seams, issueKey, opts, start)
}

// runBranch names a branch for the issue, previews it, and creates it off the
// current branch's base once confirmed — after fetching the base remote, or
// in a new worktree, as start asks. A branch that already exists is refused
// rather than recreated.
func runBranch(
	ctx context.Context, out cmdkit.Output, seams branchSeams, issueKey string, opts cmdkit.WriteOptions,
	start loop.StartOptions,
) error {
	plan, err := loop.PlanStart(ctx, loop.StartSeams{
		Issue: seams.Issue, Branches: seams.Branches, Branch: seams.Branch, Naming: seams.Naming,
	}, jira.Key(issueKey), start)
	if err != nil {
		return err
	}

	fmt.Fprintln(out.Artifact, "Start work on "+plan.Key+": "+describeStart(plan))

	proceed, err := opts.Proceed(out.Notes, seams.Confirm, cmdkit.WritePrompt{
		Question: "Start work on " + plan.Key + ": " + startQuestion(plan),
		DryRun:   "dry run: would start work on " + plan.Key + ": " + describeStart(plan),
		Declined: "Not created.",
	})
	if err != nil || !proceed {
		return err
	}

	err = carryOutStart(ctx, out, seams, plan)
	seams.Record(ctx, startWrite(plan), plan.Name, err)

	return err
}

// startWrite is the write plan's start makes: a branch here, or one in a
// worktree of its own.
func startWrite(plan loop.StartPlan) tier.Write {
	if plan.Worktree {
		return tier.CreateWorktree
	}

	return tier.CreateBranch
}

// describeStart says what plan's start does. Creating a branch here
// also switches to it, carrying the working tree across, so every line before
// the write says so; a worktree leaves the checkout as it is.
func describeStart(plan loop.StartPlan) string {
	name := sanitize.Line(plan.Name)

	made := "create " + name + " from " + baseLabel(plan.Base) + " and switch to it"
	if plan.Worktree {
		made = "create " + name + " from " + baseLabel(plan.Base) + " in a new worktree beside the repository"
	}

	if plan.Fetch {
		return "fetch " + plan.Remote + ", then " + made
	}

	return made
}

// startQuestion asks for what describeStart says, in fewer words.
func startQuestion(plan loop.StartPlan) string {
	name := sanitize.Line(plan.Name)

	made := "create " + name + " and switch to it?"
	if plan.Worktree {
		made = "create " + name + " in a new worktree?"
	}

	if plan.Fetch {
		return "fetch " + plan.Remote + ", then " + made
	}

	return made
}

// carryOutStart fetches when plan asks, then creates the branch here or in a
// new worktree, whose directory it prints alone so a script can go there. A
// fetch that fails creates nothing, and says how to branch from what is here.
func carryOutStart(ctx context.Context, out cmdkit.Output, seams branchSeams, plan loop.StartPlan) error {
	var fetch func(context.Context) error
	if plan.Fetch {
		fetch = seams.Fetch
	}

	var dir string

	err := loop.FetchThen(ctx, fetch, func() error {
		var made error
		if plan.Worktree {
			dir, made = seams.CreateWorktree(ctx, plan.Name, plan.Base)
		} else {
			made = seams.CreateBranch(ctx, plan.Name, plan.Base)
		}

		return made
	})

	switch {
	case errors.Is(err, loop.ErrFetchFailed):
		return fmt.Errorf("%w; run without --fetch to branch from what you have", err)
	case err != nil:
		return fmt.Errorf("creating %s: %w", plan.Name, err)
	case plan.Worktree:
		out.Notes.Note("Created " + sanitize.Line(plan.Name) + " in a new worktree.")
		fmt.Fprintln(out.Artifact, dir)
	default:
		fmt.Fprintln(out.Artifact, "Created "+sanitize.Line(plan.Name))
	}

	return nil
}

// baseLabel names the base a branch starts from, or "HEAD" when there is none.
func baseLabel(base string) string {
	if base == "" {
		return "HEAD"
	}

	return base
}
