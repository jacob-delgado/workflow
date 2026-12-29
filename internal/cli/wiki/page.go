// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiki

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// newPageCmd builds `workflow confluence page`.
func newPageCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "page <page>",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Read a Confluence page as plain text",
		Long: "Print a Confluence page or blog post as plain text: its title, the link it is\n" +
			"opened at, a blank line, then its text. A page is named by its id, or by a link\n" +
			"to it on confluence.base_url's host: .../pages/viewpage.action?pageId=ID,\n" +
			".../spaces/KEY/pages/ID/... or .../display/KEY/Title. A link to any other host\n" +
			"is refused, and none is ever fetched. Text past 100000 characters, or past\n" +
			"markup that cannot be read, is cut, and a note on stderr says so. --json\n" +
			"prints the API's ConfluencePage.",
		Example: cmdkit.Examples(
			`workflow confluence page 123456`,
			`workflow confluence page 123456 --json | jq -r .text`,
			`workflow confluence page 'https://wiki.example.com/display/DOCS/Runbook'`,
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, err := cmdkit.Connect(cmd)
			if err != nil {
				return err
			}
			defer conn.CloseLog()

			return runPage(cmd.Context(), cmdkit.OutputOf(cmd), conn.Confluence, args[0], asJSON)
		},
	}

	cmdkit.AddJSONFlag(cmd, &asJSON, "print the page as JSON")

	return cmd
}

// runPage reads the page given names, as JSON or as its title, its link and
// its text.
func runPage(ctx context.Context, out cmdkit.Output, wiki seams.Confluence, given string, asJSON bool) error {
	ref, err := wiki.Reference(given)
	if err != nil {
		return fmt.Errorf("naming the page: %w", asUsage(err, usageErrors()...))
	}

	read, err := wiki.Page(ctx, ref)
	if err != nil {
		return fmt.Errorf("reading the page: %w", err)
	}

	page := report.ConfluencePage(read, wiki.Address)
	if read.Cut {
		out.Notes.Note("The page's text was cut; its last line says why.")
	}

	if asJSON {
		return cmdkit.EncodeJSON(out.Artifact, page)
	}

	fmt.Fprintf(out.Artifact, "%s\n%s\n\n%s\n", sanitize.Line(page.Title), sanitize.Line(page.URL), page.Text)

	return nil
}
