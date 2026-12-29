// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/activity"
	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// summaryInput is the period summary is asked for.
type summaryInput struct {
	From string `json:"from,omitempty" jsonschema:"the first day, YYYY-MM-DD; with to empty, that day alone"`
	To   string `json:"to,omitempty"   jsonschema:"the last day, YYYY-MM-DD; both empty is the previous working day"`
}

// summaryAnswer is what was done over a period.
type summaryAnswer struct {
	Summary   api.Activity `json:"summary"`
	Untrusted []string     `json:"untrusted"`
}

// offerSummary adds summary, saying where its post is asked for: by
// summary_post, where the grant reaches parking, and nowhere else.
func (t tools) offerSummary(server *mcp.Server) {
	about := "Say what was done over a period, the commits, tasks, issues and reviews, as workflow " +
		"summary --json does."
	if tier.ParkWrite.Tier() <= t.deps.Grant {
		about += " This tool posts nothing; summary_post asks the person to post it."
	} else {
		about += " Posting it is not offered at this tier."
	}

	offer(server, t, toolSpec{name: "summary", write: tier.NoWrite, about: about}, t.summary)
}

// summary reads every source for the period input names, the previous
// working day for none. A source that could not be read is named among the
// answer's sources rather than failing the rest.
func (t tools) summary(ctx context.Context, input summaryInput) (summaryAnswer, error) {
	now := t.deps.Now()
	today := activity.DateOf(now)

	period, err := activity.PeriodAsked(input.From, input.To, today)
	if err != nil {
		return summaryAnswer{}, fmt.Errorf("%w: the period could not be read: %w", errRefused, err)
	}

	start, end := period.Bounds(now.Location())
	reads := loop.ReadAll(ctx, loop.SummaryReads(loop.ActivitySeams{
		Commits: t.deps.Git.CommitsBetween, Touched: t.deps.Tasks.Touched,
		Jira: t.deps.Jira.Activity, BrowseURL: t.deps.Jira.BrowseURL,
		Forge: t.deps.Forge.Activity, ForgeKind: t.deps.Forge.Kind,
	}, start, end))
	summary := activity.Summary{Period: period, Reads: reads}

	return summaryAnswer{
		Summary: report.Activity(summary, today, now.Location(), report.FaultDetail),
		Untrusted: []string{
			"summary.text", "summary.sources[].detail", "summary.years[].months[].days[].hours[].items[].ref",
			"summary.years[].months[].days[].hours[].items[].title",
			"summary.years[].months[].days[].hours[].items[].repository",
			"summary.years[].months[].days[].hours[].items[].url",
		},
	}, nil
}
