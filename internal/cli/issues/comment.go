// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package issues

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// ErrCommentBlank refuses a comment with no text: standard input held nothing
// but white space.
var ErrCommentBlank = errors.New("a comment needs text on standard input")

// commentSeams are what `workflow comment` reads and does, so a test can
// answer without a tracker.
type commentSeams struct {
	Comment func(ctx context.Context, issueKey jira.Key, text string) (jira.Comment, error)
	// Markup is what a comment on an issue is written in, which decides what
	// it is stored as.
	Markup  func(issueKey jira.Key) loop.CommentMarkup
	Confirm func(question string) (bool, error)
	Record  cmdkit.Recorder
}

// NewCommentCmd builds `workflow comment <issue>`.
func NewCommentCmd(prompt cmdkit.Prompt) *cobra.Command {
	var opts cmdkit.WriteOptions

	cmd := &cobra.Command{
		Use:         "comment <issue>",
		Annotations: cmdkit.Makes(tier.AddComment),
		Short:       "Comment on an issue, in Jira or on the forge, with the text on standard input",
		Long: "Comment on an issue with the text read from standard input to its end — as\n" +
			"`git commit -F -` reads a message — so a script never quotes it; at a terminal,\n" +
			"end the text with Ctrl+D. A Jira issue's comment is written in Markdown and\n" +
			"posted as Jira's markup when jira.markdown_comments is on, as the interface\n" +
			"posts one; a forge issue's is Markdown. The comment, as it will be stored, is\n" +
			"printed and confirmed before it is posted.",
		Example: cmdkit.Examples(
			`git log -1 --format=%B | workflow comment PROJ-7 --yes   # the text on stdin, never quoted`,
		),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cmdkit.CompleteAssignedIssues,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCommentCommand(cmd, prompt, args[0], opts)
		},
	}

	opts.AddFlags(cmd, cmdkit.ConfirmationHelp)

	return cmd
}

// runCommentCommand wires the real tracker to the comment flow.
func runCommentCommand(cmd *cobra.Command, prompt cmdkit.Prompt, issueKey string, opts cmdkit.WriteOptions) error {
	text, err := readInput(prompt.Input)
	if err != nil {
		return err
	}

	conn, err := cmdkit.Connect(cmd)
	if err != nil {
		return err
	}
	defer conn.CloseLog()

	seams := commentSeams{
		Comment: conn.Deps.Jira.Comment,
		Markup:  func(issueKey jira.Key) loop.CommentMarkup { return loop.CommentMarkupOf(conn.Config.Jira, issueKey) },
		Confirm: func(question string) (bool, error) { return cmdkit.Confirm(prompt, question) },
		Record:  conn.Recorder(cmdkit.NotesOf(cmd)),
	}

	return runComment(cmd.Context(), cmdkit.OutputOf(cmd), seams, jira.Key(issueKey), text, opts)
}

// readInput is the text on input, to its end, without the white space a
// shell's echo or a heredoc leaves after it. Text that is only white space is
// refused before anything is asked.
func readInput(input io.Reader) (string, error) {
	if input == nil {
		return "", ErrCommentBlank
	}

	read, err := io.ReadAll(input)
	if err != nil {
		return "", fmt.Errorf("reading the comment: %w", err)
	}

	text := strings.TrimRight(string(read), " \t\r\n")
	if strings.TrimSpace(text) == "" {
		return "", ErrCommentBlank
	}

	return text, nil
}

// runComment previews the comment as its tracker will store it, and posts it
// once confirmed.
func runComment(
	ctx context.Context, out cmdkit.Output, seams commentSeams, issueKey jira.Key, text string, opts cmdkit.WriteOptions,
) error {
	stored := seams.Markup(issueKey).Stored(text)
	key := string(issueKey)

	return issueWrite{
		preview: "Comment on " + key + ":\n" + stored,
		say: cmdkit.WritePrompt{
			Question: "Post this comment on " + key + "?",
			DryRun:   "dry run: would comment on " + key,
			Declined: "Not posted.",
		},
		write: func(ctx context.Context) (string, error) {
			_, err := seams.Comment(ctx, issueKey, stored)
			if err != nil {
				return "", fmt.Errorf("commenting on %s: %w", key, err)
			}

			return "Commented on " + key + ".", nil
		},
		made: tier.AddComment, issue: issueKey,
	}.run(ctx, out, opts, issueAsking{confirm: seams.Confirm, record: seams.Record})
}
