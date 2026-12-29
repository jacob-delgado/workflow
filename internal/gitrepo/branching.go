// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package gitrepo

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// CreateBranch creates a branch at start and switches to it, or at HEAD when
// start is empty.
//
// --no-track matters when start is a remote branch such as origin/main: without
// it git makes origin/main the new branch's upstream, so the branch reads as
// ahead of main rather than as never pushed.
func (r Repository) CreateBranch(ctx context.Context, name, start string) error {
	err := notAnOption(start)
	if err != nil {
		return fmt.Errorf("creating branch %s: %w", name, err)
	}

	args := []string{"-C", r.dir, "switch", "--create", name}
	if start != "" {
		args = append(args, "--no-track", start)
	}

	_, err = r.run(ctx, gitProgram, args...)
	if err != nil {
		return fmt.Errorf("creating branch %s: %w", name, err)
	}

	return nil
}

// LocalBranches lists the repository's local branches, most recently committed
// to first, so a switcher offers the ones most likely to be picked up again.
func (r Repository) LocalBranches(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, gitProgram, "-C", r.dir,
		"for-each-ref", "--format=%(refname:short)", "--sort=-committerdate", "refs/heads")
	if err != nil {
		return nil, readFailure(ctx, r.run, r.dir, "listing branches", err)
	}

	var branches []string

	for name := range strings.SplitSeq(text(out), "\n") {
		if name != "" && sanitize.Line(name) == name {
			branches = append(branches, name)
		}
	}

	return branches, nil
}

// RemoteBranches lists the branches that exist on the remotes, by name and most
// recently committed to first, so the base field can complete to one. The remote
// prefix is dropped ("origin/main" becomes "main") to match the name a base
// carries, a remote's symbolic HEAD pointer is left out (git abbreviates it to
// the bare remote name, "origin", which has no branch part), and a branch on
// more than one remote is listed once — Checkout takes the base remote's.
func (r Repository) RemoteBranches(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, gitProgram, "-C", r.dir,
		"for-each-ref", "--format=%(refname:short)", "--sort=-committerdate", "refs/remotes")
	if err != nil {
		return nil, readFailure(ctx, r.run, r.dir, "listing remote branches", err)
	}

	var branches []string

	seen := map[string]bool{}

	for ref := range strings.SplitSeq(text(out), "\n") {
		_, name, found := strings.Cut(ref, "/")
		if !found || name == "" || name == headRef {
			continue
		}

		if seen[name] || sanitize.Line(name) != name {
			continue
		}

		seen[name] = true
		branches = append(branches, name)
	}

	return branches, nil
}

// Checkout switches to a branch. It carries nothing across: the interface
// refuses a dirty tree before calling this, leaving stashing to the person.
//
// A name only the remotes hold is created here from the base remote's branch
// when more than one remote holds it — a fork's clone has upstream's branches
// and the fork's copies of them — which git would otherwise refuse as matching
// several remote-tracking branches.
//
// The name can come straight from the web request body, so "--" ends git's
// option parsing: a name beginning with a dash is then read as a ref, never as
// an option such as --orphan.
func (r Repository) Checkout(ctx context.Context, name string) error {
	_, err := r.run(ctx, gitProgram, "-C", r.dir, "-c", "checkout.defaultRemote="+r.BaseRemote(ctx),
		"switch", "--", name)
	if err != nil {
		return fmt.Errorf("switching to %s: %w", name, err)
	}

	return nil
}

// FinishBranch finishes a merged branch: switch to its base, fast-forward it
// from the base remote through pull, and delete the branch. It is for after the
// branch's pull request has merged, so the local repository catches up and the
// branch is cleaned away. A step that fails stops the rest, so a base that did
// not catch up keeps the branch.
//
// The pull is the caller's to run — PullCommand is the command — because it
// reaches the network, and so streams without the Runner's quick-read bound.
//
// The delete is a force delete (-D) on purpose: a squash or rebase merge leaves
// the branch's own commits unreachable from base, so the safe -d would refuse a
// branch the forge has already merged. Its caller is what makes this safe: it
// offers the finish only for a merged branch that is at the commit its pull
// request merged or whose upstream holds every commit on it (see
// Branch.UpstreamHoldsAll), and that has none made after that commit (see
// MadeAfter), so the commits -D discards are ones the forge or the upstream
// already holds, and a pull request has carried.
func (r Repository) FinishBranch(ctx context.Context, finishing Finishing, pull func() error) error {
	steps := finishing.steps()

	err := r.finishStep(ctx, steps.toBase)
	if err != nil {
		return err
	}

	err = pull()
	if err != nil {
		return fmt.Errorf("%s: %w", shownCommand(steps.pull), err)
	}

	return r.finishStep(ctx, steps.drop)
}

// finishSteps is the git arguments of each command a finish runs, in order.
type finishSteps struct {
	toBase, pull, drop []string
}

// steps are the commands that finish the branch onto its base: switch to the
// base, fast-forward it from the base remote, and force-delete the branch.
// Each puts "--" before its names, since the base comes from what a remote
// says its default branch is. The switch names the base remote too, so a base
// with no local branch is made from that remote's copy even where another
// remote — a fork — holds one of the same name.
func (f Finishing) steps() finishSteps {
	return finishSteps{
		toBase: []string{"-c", "checkout.defaultRemote=" + f.Remote, "switch", "--", f.Base},
		pull:   PullCommand("", f.Remote, f.Base).Args,
		drop:   []string{"branch", "-D", "--", f.Branch},
	}
}

// Commands are the commands FinishBranch runs to finish the branch, in order,
// written as a person would type them: what a preview shows before the force
// delete in them is confirmed.
func (f Finishing) Commands() []string {
	steps := f.steps()

	return []string{shownCommand(steps.toBase), shownCommand(steps.pull), shownCommand(steps.drop)}
}

// shownCommand is a git command as a person would type it into a POSIX
// shell, each argument quoted where the shell would read it as other than
// one plain word: git allows a branch name such as "fix;curl x|sh", which
// someone who pushed it chose, and the command is shown to be copied.
func shownCommand(args []string) string {
	words := make([]string, 0, len(args)+1)
	words = append(words, gitProgram)

	for _, arg := range args {
		words = append(words, shellWord(arg))
	}

	return strings.Join(words, " ")
}

// plainShellWord matches a word a POSIX shell reads as itself.
var plainShellWord = regexp.MustCompile(`^[A-Za-z0-9._/=:@%+,-]+$`)

// shellWord is arg as a POSIX shell reads it as itself: as it is where it
// is plain, and otherwise in single quotes, each quote in it closed,
// escaped and opened again.
func shellWord(arg string) string {
	if plainShellWord.MatchString(arg) {
		return arg
	}

	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// finishStep runs one of the git commands a finish runs itself, naming it in
// its failure.
func (r Repository) finishStep(ctx context.Context, step []string) error {
	_, err := r.run(ctx, gitProgram, append([]string{"-C", r.dir}, step...)...)
	if err != nil {
		return fmt.Errorf("%s: %w", shownCommand(step), err)
	}

	return nil
}

// WorktreeAdd creates branch name in a new worktree beside the repository and
// returns where it put it, so two tasks can be open at once — one checkout per
// worktree — where switching branches in place cannot. It starts the branch from
// start, or from HEAD when start is empty.
func (r Repository) WorktreeAdd(ctx context.Context, name, start string) (string, error) {
	err := notAnOption(start)
	if err != nil {
		return "", fmt.Errorf("creating a worktree for %s: %w", name, err)
	}

	path := worktreePath(r.dir, name)

	args := []string{"-C", r.dir, "worktree", "add"}
	if start != "" {
		// --no-track for the reason CreateBranch uses it: a branch off
		// origin/main should read as never pushed, not as ahead of it.
		args = append(args, "--no-track")
	}

	args = append(args, "-b", name, path)
	if start != "" {
		args = append(args, start)
	}

	_, err = r.run(ctx, gitProgram, args...)
	if err != nil {
		return "", fmt.Errorf("creating a worktree for %s: %w", name, err)
	}

	return path, nil
}

// worktreePath is where a worktree for a branch lives: a sibling of the
// repository named for the branch, out of its working tree but beside it.
func worktreePath(dir, name string) string {
	return dir + "-" + strings.ReplaceAll(name, "/", "-")
}
