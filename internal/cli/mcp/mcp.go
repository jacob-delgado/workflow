// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package mcp is `workflow mcp`: workflow served to a coding agent over the
// Model Context Protocol, on standard input and output, until the input ends.
// The tools are internal/mcpserver's; this wires them to the directory the
// command runs in, and holds the session to the tier it was granted. It never
// imports the protocol's SDK, which only internal/mcpserver calls.
package mcp

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/buildinfo"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/tier"
)

var (
	// errNotGrantable is a --tier past notify, which no agent is granted.
	errNotGrantable = errors.New("an agent is never granted broadcast, irreversible or credential writes")
	// errNoSuchProject is a --project shaped like no Jira project's key.
	errNoSuchProject = errors.New("a Jira project's key is capital letters, digits and underscores, " +
		"a letter first, as PROJ")
)

// NewCmd builds `workflow mcp`.
func NewCmd() *cobra.Command {
	var (
		grant string
		named bounds
	)

	cmd := &cobra.Command{
		Use:         "mcp",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Serve workflow to a coding agent over the Model Context Protocol, on standard input and output",
		Long: "Serve workflow to a coding agent over the Model Context Protocol: the agent's\n" +
			"client starts it, writes its requests on standard input and reads the answers\n" +
			"on standard output, which carries the protocol and nothing else. It ends,\n" +
			"exit 0, once standard input ends and every write it began has landed.\n\n" +
			"Its tools read the issue tracker, the branch, its pull request and CI, the\n" +
			"review queue, the Summary and, where confluence.base_url is set, Confluence,\n" +
			"each in the shapes workflow --json prints. A write is offered only up to\n" +
			"--tier: read offers none, local adds starting work on an issue, and notify\n" +
			"adds the writes others are told of, a comment, a status change, an\n" +
			"assignee, logged work and opening the pull request. An announcement, a\n" +
			"Summary post and a merge are never made: from local up, their tools park\n" +
			"each for you, to approve or reject with workflow approve or reject, or on\n" +
			"the web page, and nothing parks where the store keeps nothing. Under\n" +
			"--dry-run each write says what it would do and does none.\n\n" +
			"A write reaches a Jira issue only of a project --project names, or of\n" +
			"jira.project where it names none, and a forge issue only with\n" +
			"--forge-issues, which on a public repository anyone reads, so an\n" +
			"instruction planted in what the agent reads cannot have it copy that\n" +
			"into an issue anywhere else. With Confluence set, such an instruction can\n" +
			"still have it copy a page only you may read into an issue of a project\n" +
			"--project allows, where people who cannot read the page will.",
		Example: cmdkit.Examples(
			`claude mcp add workflow -- workflow mcp                  # reads only, in Claude Code`,
			`claude mcp add workflow -- workflow mcp --tier notify    # and the writes others are told of`,
			`claude mcp add workflow -- workflow mcp --tier notify --project PROJ --project OPS`,
			`claude mcp add workflow -- workflow mcp --tier notify --forge-issues  # writes on the forge's issues`,
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return run(cmd, grant, named) },
	}

	cmd.Flags().StringVar(&grant, "tier", tier.Read.String(),
		"the highest tier of write to offer: read, local or notify")
	cmd.Flags().StringArrayVar(&named.projects, "project", nil,
		"a Jira project, by key, whose issues a write may reach; repeat for more (default jira.project)")
	cmd.Flags().BoolVar(&named.forgeIssues, "forge-issues", false,
		"let a write reach the forge's issues, which on a public repository anyone reads")

	return cmd
}

// bounds are where the flags let a write land: the Jira projects named, and
// whether the forge's issues.
type bounds struct {
	projects    []string
	forgeIssues bool
}

// run serves the tools the grant named reaches, wired to the directory cmd
// runs in, until standard input ends, their writes bound to where named lets
// them land, the configuration's project where it names none.
func run(cmd *cobra.Command, grantName string, named bounds) error {
	grant, err := granted(grantName)
	if err != nil {
		return err
	}

	err = projectKeys(named.projects)
	if err != nil {
		return err
	}

	conn, err := cmdkit.Connect(cmd)
	if err != nil {
		return err
	}
	defer conn.CloseLog()

	return mcpserver.Serve(cmd.Context(), cmdkit.InputOf(cmd), cmd.OutOrStdout(), mcpserver.Deps{
		Jira: conn.Deps.Jira, Git: conn.Deps.Git, Forge: conn.Deps.Forge, Confluence: conn.Confluence,
		Tasks:  conn.Deps.Tasks,
		Config: conn.Config, Now: time.Now, Grant: grant, DryRun: cmdkit.DryRunRequested(cmd),
		Version: buildinfo.Current(), Projects: writableProjects(named.projects, conn.Config.Jira.Project),
		ForgeIssues: named.forgeIssues, Record: conn.Auditing(cmdkit.NotesOf(cmd)), Parking: conn.Deps.Store.Parking,
		Announced: conn.Deps.Store.Announced,
	})
}

// projectKeys refuses, as a usage error, a --project shaped like no Jira
// project's key.
func projectKeys(named []string) error {
	for _, project := range named {
		if _, known := convention.RefOf(project + "-1"); !known {
			return fmt.Errorf("%w: --project %q: %w", cmdkit.ErrUsage, project, errNoSuchProject)
		}
	}

	return nil
}

// writableProjects are the projects a write may reach: those named, or the
// configuration's own where none is, and none where neither names one.
func writableProjects(named []string, configured string) []string {
	if len(named) > 0 || configured == "" {
		return named
	}

	return []string{configured}
}

// granted is the tier name names, refused as a usage error where it is no
// tier, or one no agent is granted.
func granted(name string) (tier.Tier, error) {
	grant, err := tier.Parse(name)
	if err != nil {
		return tier.Read, fmt.Errorf("%w: --tier: %w", cmdkit.ErrUsage, err)
	}

	if !grant.Grantable() {
		return tier.Read, fmt.Errorf("%w: --tier %s: %w; use read, local or notify", cmdkit.ErrUsage, name, errNotGrantable)
	}

	return grant, nil
}
