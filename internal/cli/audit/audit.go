// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package audit is the record of what agents and the command line wrote,
// and the owner's say over what an agent asked for: workflow audit, the
// writes the command line, the web server and workflow mcp recorded in the
// store's audit, the newest first, each with how far it reached, read from
// the store's directory alone, never a configuration or a repository, so it
// lists every repository's writes; and workflow approvals, approve and
// reject, the writes an agent parked in the repository the command runs in,
// listed, and approved or rejected by the person at a terminal, never by a
// program.
package audit

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// errSinceNotAfter refuses a --since that reaches back no time at all.
var errSinceNotAfter = errors.New("--since reaches back no time; give a duration such as 24h or 168h")

// day is how far back the audit lists by default.
const day = 24 * time.Hour

// shownAt is how a write's moment is shown, in the zone the command runs in.
const shownAt = "2006-01-02 15:04:05"

// NewCmd builds `workflow audit`.
func NewCmd() *cobra.Command {
	var (
		since  time.Duration
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:         "audit",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "List the writes made from the command line, the web and MCP, newest first",
		Long: "List the writes the command line, workflow --web and workflow mcp made, as the\n" +
			"store's audit recorded each once it returned, the newest first: when, how it went\n" +
			"(done, failed, or refused before it ran), the write and its tier, the surface and\n" +
			"who asked there (an agent session by its name, an MCP client by the name it gave),\n" +
			"what it was made to, and the repository. The terminal interface's writes are\n" +
			"yours, and not recorded, nor is a write declined or made under --dry-run. It\n" +
			"lists the last day; --since reaches further back, up to the 90 days the audit\n" +
			"keeps. --json prints them as one JSON object.",
		Example: cmdkit.Examples(
			`workflow audit --since 168h   # the writes made over the last week`,
			`workflow audit --json | jq -r '.writes[] | select(.surface == "mcp") | .write'`,
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd, since, asJSON)
		},
	}

	cmd.Flags().DurationVar(&since, "since", day, "list the writes made over this long before now, such as 168h")
	cmdkit.AddJSONFlag(cmd, &asJSON, "print the writes as JSON")

	return cmd
}

// run lists the writes recorded over since before now, as prose or JSON.
func run(cmd *cobra.Command, since time.Duration, asJSON bool) error {
	if since <= 0 {
		return fmt.Errorf("%w: %w", cmdkit.ErrUsage, errSinceNotAfter)
	}

	dir, err := cmdkit.EnvironmentOf(cmd).Process.StateDir()
	if err != nil {
		return fmt.Errorf("finding the local data: %w", err)
	}

	now := time.Now()
	from := now.Add(-since)

	written, err := store.New(dir, store.ModeWrites).ReadOnly().WritesSince(cmd.Context(), from)
	if err != nil {
		return fmt.Errorf("reading the audit: %w", err)
	}

	out := cmdkit.OutputOf(cmd)
	if asJSON {
		return cmdkit.EncodeJSON(out.Artifact, reportOf(from, written))
	}

	if len(written) == 0 {
		out.Notes.Note("No writes recorded since " + from.Format(shownAt) + ".")

		return nil
	}

	for _, entry := range written {
		writeLine(out.Artifact, entry, now.Location())
	}

	return nil
}

// writeLine writes one write recorded on a line: when, in zone, how it
// went, the write and its tier, the surface and who asked there, what it was
// made to and the repository, two spaces apart, leaving out what is empty.
// Each was read back from disk, so it is neutralized before it reaches the
// terminal.
func writeLine(out io.Writer, entry store.AuditEntry, zone *time.Location) {
	surface := entry.Surface
	if entry.Actor != "" {
		surface += ", " + entry.Actor
	}

	fields := []string{
		entry.At.In(zone).Format(shownAt), fmt.Sprintf("%-7s", string(entry.Outcome)),
		entry.Write + " (" + tier.Write(entry.Write).Tier().String() + ")", surface, entry.Subject, entry.Repo,
	}

	shown := make([]string, 0, len(fields))

	for _, field := range fields {
		if field != "" {
			shown = append(shown, sanitize.Line(field))
		}
	}

	fmt.Fprintln(out, strings.Join(shown, "  "))
}

// report is what --json prints: the moment the list reaches back to, and
// each write recorded since, the newest first.
type report struct {
	Since  time.Time `json:"since"`
	Writes []written `json:"writes"`
}

// written is one write recorded, as --json prints it.
type written struct {
	At         time.Time `json:"at"`
	Repository string    `json:"repository"`
	Surface    string    `json:"surface"`
	Actor      string    `json:"actor"`
	Write      string    `json:"write"`
	Tier       string    `json:"tier"`
	Subject    string    `json:"subject"`
	Outcome    string    `json:"outcome"`
}

// reportOf is the writes recorded since from, as --json prints them, each
// read back from disk and so neutralized.
func reportOf(from time.Time, entries []store.AuditEntry) report {
	writes := make([]written, 0, len(entries))

	for _, entry := range entries {
		writes = append(writes, written{
			At: entry.At.UTC(), Repository: sanitize.Line(entry.Repo), Surface: sanitize.Line(entry.Surface),
			Actor: sanitize.Line(entry.Actor), Write: sanitize.Line(entry.Write),
			Tier: tier.Write(entry.Write).Tier().String(), Subject: sanitize.Line(entry.Subject),
			Outcome: string(entry.Outcome),
		})
	}

	return report{Since: from.UTC(), Writes: writes}
}
