// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/console"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// writesAnnotation keys, in a command's annotations, the writes it can make.
const writesAnnotation = "workflow.writes"

// writesSeparator joins the writes a command names in its annotation; no
// write's name holds it.
const writesSeparator = ","

// Makes is the annotations of a command that can make writes, each as
// internal/tier names it, or of one that makes none itself, given tier.NoWrite
// alone: a read, or a command that opens a surface whose writes name their
// own. A test of the tree holds every command that runs to naming them, and
// its reference page says how far they reach.
func Makes(writes ...tier.Write) map[string]string {
	names := make([]string, 0, len(writes))
	for _, write := range writes {
		names = append(names, string(write))
	}

	return map[string]string{writesAnnotation: strings.Join(names, writesSeparator)}
}

// WritesOf is the writes cmd names, in the order it named them, and whether
// it names any at all.
func WritesOf(cmd *cobra.Command) ([]tier.Write, bool) {
	joined, named := cmd.Annotations[writesAnnotation]
	if !named {
		return nil, false
	}

	var writes []tier.Write
	for name := range strings.SplitSeq(joined, writesSeparator) {
		writes = append(writes, tier.Write(name))
	}

	return writes, true
}

// ReachOf is the furthest tier among the writes cmd names: Credential for
// a command that names none, so one added without saying is taken at its
// worst.
func ReachOf(cmd *cobra.Command) tier.Tier {
	writes, named := WritesOf(cmd)
	if !named {
		return tier.Credential
	}

	reach := tier.Read
	for _, write := range writes {
		reach = max(reach, write.Tier())
	}

	return reach
}

// Recorder records, in the audit, a write a command made, once it returned:
// by the name internal/tier gives it, a credential-free identifier of what it
// was made to, and the error it returned, nil for one done. A command calls
// it only for a write it went ahead with, never one declined or under
// --dry-run.
type Recorder func(ctx context.Context, write tier.Write, subject string, err error)

// Recorder is the recorder of a command connected as c: each write recorded
// as the command line's, in the repository c works in, as Auditing records.
func (c Connection) Recorder(notes console.Notes) Recorder {
	audit := c.Auditing(notes)

	return func(ctx context.Context, write tier.Write, subject string, err error) {
		audit(ctx, seams.Written{
			Surface: seams.OnCommandLine, Actor: "", Write: write, Subject: subject, Outcome: seams.OutcomeOf(err),
		})
	}
}

// Auditing records a write made, on whichever surface the command serves,
// in the audit of the repository c works in. One the audit could not keep
// is warned of on notes, leaving the command's own result as it was: the
// write was made, and only its record is missing.
func (c Connection) Auditing(notes console.Notes) func(ctx context.Context, made seams.Written) {
	record := c.Deps.Store.RecordWrite

	return func(ctx context.Context, made seams.Written) {
		if record == nil {
			return
		}

		err := record(ctx, made)
		if err != nil {
			notes.Warn("The audit could not record " + string(made.Write) + ": " + err.Error())
		}
	}
}

// Posting is post, each post made through it recorded as write, to the
// channel it went to, once the post returned; nil when post is, for a
// command with nowhere to post.
func (r Recorder) Posting(
	write tier.Write, post func(ctx context.Context, channel, text string) error,
) func(ctx context.Context, channel, text string) error {
	if post == nil {
		return nil
	}

	return func(ctx context.Context, channel, text string) error {
		err := post(ctx, channel, text)
		r(ctx, write, channel, err)

		return err
	}
}
