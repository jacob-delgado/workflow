// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/armed"
	"github.com/jacob-delgado/workflow/internal/codeowners"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
)

// draftNotArmed is why a draft just opened has no announcement armed.
const draftNotArmed = "a draft is not announced; announce it once it is ready"

// agentNotArmed is why a pull request an agent session opened has no
// announcement armed: an announcement is a broadcast, which no agent session
// makes, on its own or otherwise.
const agentNotArmed = "an agent session opened this pull request, and only its owner announces one: " +
	"announce it from the owner's page"

// armOnOpen arms the announcement of pull, just opened from branch, to post
// once its CI passes, as asking to announce when CI passes holds one, reads
// it at once under ctx, and answers the hold it armed as it stands, which
// another ask may have replaced meanwhile, or why it was not armed: a pull
// request an agent session opened, as ctx's caller says, is not announced,
// a draft is not, and one armed on its own never replaces another pull
// request's announcement that waits or is being posted. Nothing is
// armed, and nothing said, with messaging.auto_announce off in the
// configuration in effect, nothing to post with, or for a pull request
// announced already. Whom it tags is read as it posts, as workflow announce
// --yes proposes them: the linked owners of the changes against the base pull
// merges into and the groups that start checked.
func (s *server) armOnOpen(
	ctx context.Context, branch gitrepo.Branch, pull forge.PullRequest,
) (*api.QueuedAnnouncement, *string) {
	cfg := s.config()
	if !cfg.Messaging.AutoAnnounce || cfg.Messaging.Mode() == config.MessagingNone || s.deps.Messaging.Post == nil {
		return nil, nil
	}

	if _, isAgent := edge.CallerOf(ctx).Agent(); isAgent {
		return nil, new(agentNotArmed)
	}

	if pull.Draft {
		return nil, new(draftNotArmed)
	}

	composed := loop.Composed{
		Announcement: loop.ComposeAnnouncementOf(ctx, loop.AnnounceSeams{
			Author: s.authorSeam(), Issue: s.deps.Jira.Issue, BrowseURL: s.deps.Jira.BrowseURL,
		}, branch, pull, cfg.Messaging, cfg.Jira.Project, s.forgeKindNow()),
		Pull: pull, Branch: branch,
	}
	if _, claimed := s.claimOn(ctx, composed.Made()); claimed {
		return nil, nil
	}

	channel := loop.DefaultChannel(s.config().Messaging)

	started, heldIn, err := s.arm(announcePost{
		delivery: composed.Delivery(channel, composed.Announcement.Text(), messaging.Mentions{}),
		memory:   s.announceMemory(loop.AnnounceMemory{}), branch: branch.Name, automatic: true,
	})
	if err != nil {
		return nil, new(s.notArmed(err, started.Hold.Pull(), pull.Number))
	}

	s.advance(ctx, started.Next)

	shown := s.queuedOf(s.answerOf(heldIn))

	return &shown, nil
}

// notArmed says why the announcement of pull request opened was not armed:
// held's, armed before it, waits, or is being posted, as err says.
func (s *server) notArmed(err error, held, opened int) string {
	standing := " is still waiting"
	if errors.Is(err, armed.ErrBeingPosted) {
		standing = " is being posted"
	}

	return s.pullName(held) + "'s announcement" + standing + ", so " + s.pullName(opened) + "'s was not armed"
}

// unaskedMentions is whom an announcement armed with no preview to ask tags:
// the linked owners of the changes against base, the branch its pull request
// merges into, and the groups that start checked, read under ctx, or no one
// where the Slack directory cannot be read.
func (s *server) unaskedMentions(ctx context.Context, base string) messaging.Mentions {
	if !s.canReadDirectory(ctx, "") {
		return messaging.Mentions{}
	}

	workspace, err := loop.TagWorkspace(ctx, s.deps.Messaging.Workspace)
	if err != nil {
		return messaging.Mentions{}
	}

	owners := func(ctx context.Context) codeowners.Owners { return s.ownersAgainst(ctx, base) }
	tags, _ := s.proposedTags(ctx, messaging.MomentReady, workspace, owners)
	_, mentions := tags.Proposed()

	return mentions
}
