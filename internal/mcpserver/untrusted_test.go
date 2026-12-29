// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// workflowsOwn are the string fields of each tool's answer that workflow
// writes itself, from nothing a service or another person chose: a state
// or a kind it maps a service's answer onto, a hash git wrote, a time it
// formats, the name of a source it read. A string field in an answer is
// either here or in the answer's untrusted list.
func workflowsOwn() map[string][]string {
	page := []string{"page.issues[].status_category", "page.issues[].tracker", "page.unavailable[]"}

	return map[string][]string{
		"branch_read":        {"branch.commits[].hash", "branch.head", "branch.issue_link_tracker", "branch.operation"},
		toolIssueList:        page,
		"jira_search":        page,
		toolConfluenceSearch: {"page.pages[].kind", "page.pages[].updated_at"},
		toolPageRead:         {"page.kind", "page.updated_at"},
		toolIssueRead:        {"issue.comments[].created", "issue.status_category", "issue.tracker"},
		toolStatusChanges: {
			"changes[].fields[].kind", "changes[].to_status_category",
		},
		toolOpen:           {"opened.follow_ups[].action", "opened.pull.mergeable", "opened.pull.state"},
		toolAnnounce:       {"id"},
		toolSummaryPost:    {"id"},
		toolMerge:          {"id"},
		toolApprovalStatus: {"expires_at", "decided_at", "note"},
		"review_queue": {
			"queue.facet_order[].kind", "queue.requests[].ci", "queue.requests[].facets[].kind",
			"queue.requests[].opened_at",
		},
		"review_read": {
			"review.announced", "review.ci.checks[].state", "review.ci.state", "review.ci_error.approval",
			"review.ci_error.code", "review.ci_error.fields[].key", "review.ci_error.title", "review.ci_error.type",
			"review.issue.origin", "review.issue.tracker", "review.pull.mergeable", "review.pull.state",
		},
		"summary": {
			"summary.post_length.service", "summary.post_length.unit", "summary.sources[].name",
			"summary.sources[].source", "summary.sources[].state", "summary.years[].months[].days[].date",
			"summary.years[].months[].name", "summary.years[].months[].days[].weekday",
			"summary.years[].months[].days[].hours[].label", "summary.years[].months[].days[].hours[].items[].at",
			"summary.years[].months[].days[].hours[].items[].source", "summary.years[].months[].days[].hours[].items[].verb",
		},
	}
}

// everyToolArgs are the arguments each tool is called with to answer.
func everyToolArgs() map[string]map[string]any {
	key := string(issueKey)

	return map[string]map[string]any{
		toolIssueList:        {},
		toolIssueRead:        {keyArg: key},
		toolStatusChanges:    {keyArg: key},
		toolPages:            {keyArg: key},
		"jira_search":        {"jql": projectQuery},
		"branch_read":        {},
		"review_read":        {},
		"check_log":          {"id": checkID},
		"review_queue":       {},
		"summary":            {},
		toolBranchStart:      {keyArg: key},
		toolComment:          {keyArg: key, textArg: onIt},
		toolStatusChange:     {keyArg: key, statusArg: "in progress"},
		toolAssign:           {keyArg: key, usernameArg: "bo"},
		toolWorklog:          {keyArg: key, durationArg: "2h"},
		toolOpen:             {},
		toolAnnounce:         {},
		toolSummaryPost:      {textArg: summaryMarkdown},
		toolMerge:            {methodArg: string(forge.MergeSquash)},
		toolApprovalStatus:   {"id": "PARKED0001"},
		toolConfluenceSearch: {cqlArg: pageQuery},
		toolPageRead:         {pageArg: "983041"},
	}
}

// answeringDeps grant notify, under --dry-run, over seams the tool named
// can answer from: the branch's pull request open but for the tool that
// opens one.
func answeringDeps(tool string) mcpserver.Deps {
	written := writingDeps(&writes{}).Jira
	deps := jiraDeps((&searched{}).seams())
	deps.Jira.LinkedPages = linkingSeams().LinkedPages
	deps.Jira.Comment, deps.Jira.Assign, deps.Jira.AddWorklog = written.Comment, written.Assign, written.AddWorklog
	deps.Git = openingGit(&writes{})
	deps.Git.Branches, deps.Git.CreateBranch = startingGit(&writes{}).Branches, startingGit(&writes{}).CreateBranch
	deps.Forge = reviewingForge(&[]string{})
	deps.Forge.Kind, deps.Forge.CreatePullRequest = forge.KindGitHub, openingForge(&writes{}).CreatePullRequest
	deps.Now, deps.Grant, deps.DryRun, deps.Projects = summaryDay, tier.Notify, true, []string{project}
	deps.Config.Confluence.BaseURL, deps.Confluence = confluenceBase, (&wikiReads{}).seams()

	if tool == toolOpen {
		deps.Forge.FindPullRequest = openingForge(&writes{}).FindPullRequest
	}

	return parkingAnswers(tool, deps)
}

// parkingAnswers is deps with messaging set up over a webhook, the branch's
// pull request mergeable for the merge, and one write parked for the status
// to read.
func parkingAnswers(tool string, deps mcpserver.Deps) mcpserver.Deps {
	deps.Config.Messaging.WebhookURL = "https://hooks.slack.com/services/T0/B0/x"
	if tool == toolMerge {
		deps.Forge = mergeableForge(&[]forge.PullRequest{})
	}

	deps.Parking.Parked = func(_ context.Context, id string) (store.PendingWrite, bool, error) {
		return store.PendingWrite{ID: id, Write: tier.Announce, Decision: store.Waiting}, true, nil
	}

	return deps
}

func TestEveryStringAnAnswerCarriesIsUntrustedOrWorkflowsOwn(t *testing.T) {
	t.Parallel()

	for name, args := range everyToolArgs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			session := serve(t, answeringDeps(name))

			// Act
			result := call(t, session, name, args)

			// Assert
			answer := structured[struct {
				Untrusted []string `json:"untrusted"`
			}](t, result)
			if failure(result) != "" {
				t.Fatalf("%s failed: %s", name, failure(result))
			}

			marked := slices.Concat(answer.Untrusted, workflowsOwn()[name])
			for _, field := range stringFields(t, outputSchema(t, session, name)) {
				if !slices.Contains(marked, field) {
					t.Errorf("%s's answer carries %s, neither in its untrusted list nor workflow's own", name, field)
				}
			}
		})
	}
}

func TestEveryToolOfferedIsCheckedForWhatItMarks(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, answeringDeps(""))

	// Act
	offered := toolNames(t, session)

	// Assert
	for name := range offered {
		if _, checked := everyToolArgs()[name]; !checked {
			t.Errorf("%s is offered but not called here; add it to everyToolArgs", name)
		}
	}
}

// outputSchema is the schema the tool named answers in, as it is listed.
func outputSchema(t *testing.T, session served, name string) any {
	t.Helper()

	listed, err := session.client.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("listing the tools: %v", err)
	}

	for _, tool := range listed.Tools {
		if tool.Name == name {
			return tool.OutputSchema
		}
	}

	t.Fatalf("%s is not offered", name)

	return nil
}

// stringFields are the paths of the free strings schema holds, as an
// untrusted list names them: an object's fields by dots, an array's items
// by []. A string an enum or a date format fixes is no free string.
func stringFields(t *testing.T, schema any) []string {
	t.Helper()

	encoded, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("encoding the schema: %v", err)
	}

	var tree map[string]any

	err = json.Unmarshal(encoded, &tree)
	if err != nil {
		t.Fatalf("decoding the schema: %v", err)
	}

	var fields []string

	walkSchema(tree, "", &fields)
	sort.Strings(fields)

	return fields
}

// walkSchema adds to fields the path of every free string under node, at
// path.
func walkSchema(node map[string]any, path string, fields *[]string) {
	if properties, ok := node["properties"].(map[string]any); ok {
		for name, child := range properties {
			if name == "untrusted" {
				continue
			}

			if each, ok := child.(map[string]any); ok {
				walkSchema(each, joined(path, name), fields)
			}
		}
	}

	if items, ok := node["items"].(map[string]any); ok {
		walkSchema(items, path+"[]", fields)
	}

	if freeString(node) {
		*fields = append(*fields, path)
	}
}

// joined is name under path.
func joined(path, name string) string {
	if path == "" {
		return name
	}

	return path + "." + name
}

// freeString reports a schema of a string that neither an enum nor a date
// format fixes.
func freeString(node map[string]any) bool {
	kinds := []any{node["type"]}
	if many, ok := node["type"].([]any); ok {
		kinds = many
	}

	_, enum := node["enum"]
	format, _ := node["format"].(string)

	return slices.Contains(kinds, any("string")) && !enum && format != "date" && format != "date-time"
}
