// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
)

// agentWindow is how far back doctor counts the writes agents made.
const agentWindow = 24 * time.Hour

// agentFacts is what agents wrote, as the store keeps it: how many writes an
// agent session or workflow mcp made over the last day, in every repository,
// as the audit recorded them, and how many writes an agent parked wait for
// approval now, in every repository too, which workflow approvals lists where
// each was parked; or why the audit could not be read, when it could not,
// so none is not said of what could not be counted.
type agentFacts struct {
	AgentWrites      int    `json:"agent_writes"`
	ApprovalsWaiting int    `json:"approvals_waiting"`
	AgentsUnread     string `json:"agents_unread,omitempty"`
}

// agentFactsIn reads what agents wrote in the store in dir, up to now,
// without making or changing a file: a store not on disk counts none, as it
// holds none, and one that cannot be read says why.
func agentFactsIn(ctx context.Context, dir string, now time.Time) agentFacts {
	kept := store.New(dir, store.ModeWrites).ReadOnly()

	written, writesErr := kept.WritesSince(ctx, now.Add(-agentWindow))
	waiting, waitingErr := kept.PendingWrites(ctx, now)

	unread := cmp.Or(writesErr, waitingErr)
	if unread != nil {
		return agentFacts{AgentWrites: 0, ApprovalsWaiting: 0, AgentsUnread: unread.Error()}
	}

	facts := agentFacts{AgentWrites: 0, ApprovalsWaiting: len(waiting), AgentsUnread: ""}

	for _, entry := range written {
		if byAnAgent(entry) {
			facts.AgentWrites++
		}
	}

	return facts
}

// byAnAgent reports whether entry was written by an agent: over MCP, or on
// the web by an agent session, which the audit names as anyone but the
// owner.
func byAnAgent(entry store.AuditEntry) bool {
	switch seams.Surface(entry.Surface) {
	case seams.OverMCP:
		return true
	case seams.OnWeb:
		return entry.Actor != ownerActor
	case seams.OnCommandLine:
		return false
	default:
		return false
	}
}

// ownerActor is who the web records the owner's writes as.
const ownerActor = "owner"

// reportStore writes the store's row and, where it keeps something, what
// agents wrote there.
func reportStore(out io.Writer, facts storeFacts) {
	field(out, "Store", facts.label())

	if facts.Dir != "" {
		field(out, "Agents", facts.agentsLabel())
	}
}

// agentsLabel is the Agents row in the prose report.
func (facts agentFacts) agentsLabel() string {
	if facts.AgentsUnread != "" {
		return "the audit could not be read: " + facts.AgentsUnread
	}

	waiting := fmt.Sprintf("%d waiting for approval (workflow approvals)", facts.ApprovalsWaiting)
	if facts.ApprovalsWaiting == 0 {
		waiting = "none waiting for approval"
	}

	if facts.AgentWrites == 0 {
		return "no writes over the last day, " + waiting
	}

	return fmt.Sprintf("%d writes over the last day, %s", facts.AgentWrites, waiting)
}
