// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiki

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// defaultHits is the page size a search asks for unless told, within
// confluence.FewestHits and confluence.MostHits.
const defaultHits = 25

// searchOptions are `workflow confluence search`'s flags.
type searchOptions struct {
	limit  int
	asJSON bool
}

// newSearchCmd builds `workflow confluence search`.
func newSearchCmd() *cobra.Command {
	opts := searchOptions{limit: defaultHits, asJSON: false}

	cmd := &cobra.Command{
		Use:         "search <cql>",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Search Confluence by CQL",
		Long: "List what a CQL query finds in Confluence, one a line: its id, its space's key\n" +
			"and its title. Only the first page is read, at most --limit; a note on stderr\n" +
			"says when Confluence has more, and --json carries the cursor of the page after\n" +
			"as next. --json prints the API's ConfluenceSearchPage.",
		Example: cmdkit.Examples(
			`workflow confluence search 'space = DOCS and text ~ "deploy"'`,
			`workflow confluence search 'type = page and title ~ "runbook"' --json | jq -r '.pages[].id'`,
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSearchCommand(cmd, args[0], opts)
		},
	}

	cmd.Flags().IntVar(&opts.limit, "limit", defaultHits,
		fmt.Sprintf("the most to list, %d to %d", confluence.FewestHits, confluence.MostHits))
	cmdkit.AddJSONFlag(cmd, &opts.asJSON, "print the page of results as JSON")

	return cmd
}

// runSearchCommand checks what was given, then wires the real Confluence to
// the search.
func runSearchCommand(cmd *cobra.Command, cql string, opts searchOptions) error {
	if opts.limit < confluence.FewestHits || opts.limit > confluence.MostHits {
		return fmt.Errorf(`%w: %d for "--limit": give %d to %d`, cmdkit.ErrUsage, opts.limit,
			confluence.FewestHits, confluence.MostHits)
	}

	conn, err := cmdkit.Connect(cmd)
	if err != nil {
		return err
	}
	defer conn.CloseLog()

	return runSearch(cmd.Context(), cmdkit.OutputOf(cmd), conn.Confluence, cql, opts)
}

// runSearch lists the first page of what cql finds, as JSON or a hit a
// line.
func runSearch(ctx context.Context, out cmdkit.Output, wiki seams.Confluence, cql string, opts searchOptions) error {
	results, err := wiki.Search(ctx, cql, confluence.Cursor{}, opts.limit)
	if err != nil {
		return fmt.Errorf("searching Confluence: %w", asUsage(err, usageErrors()...))
	}

	if opts.asJSON {
		return cmdkit.EncodeJSON(out.Artifact, report.ConfluenceResults(results, wiki.Address))
	}

	for _, hit := range results.Hits {
		fmt.Fprintf(out.Artifact, "%s\t%s\t%s\n", sanitize.Line(string(hit.ID)), sanitize.Line(string(hit.Space)),
			sanitize.Line(hit.Title))
	}

	switch {
	case len(results.Hits) == 0:
		out.Notes.Note("No pages match.")
	case results.More:
		out.Notes.Note(fmt.Sprintf("Listed the first %d; Confluence has more.", len(results.Hits)))
	}

	return nil
}
