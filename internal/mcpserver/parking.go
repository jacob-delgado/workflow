// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

var (
	// errNothingParks is a write that would park where the store keeps
	// nothing for it to wait in.
	errNothingParks = fmt.Errorf("%w: an announcement, a post or a merge is only the person's to make, "+
		"and the store keeps nothing here for one to wait for their approval in", errRefused)
	// errNoMessaging is a post asked for where no messaging is set up.
	errNoMessaging = fmt.Errorf("%w: no messaging is set up to post to; run workflow doctor", errRefused)
	// errBlankSummary is a Summary post asked for with no text.
	errBlankSummary = fmt.Errorf("%w: the Summary to post is blank; read it with summary first", errRefused)
	// errNoOpenPull is a merge asked for where the branch has no open pull
	// request.
	errNoOpenPull = fmt.Errorf("%w: the checked-out branch has no open pull request to merge", errRefused)
	// errNotPermitted is a merge by a method the repository does not permit.
	errNotPermitted = fmt.Errorf("%w: the repository does not permit that merge method", errRefused)
	// errNotMergeable is a merge asked for of a pull request that cannot
	// merge yet.
	errNotMergeable = fmt.Errorf("%w: the pull request cannot be merged yet: it must be open, ready for review, "+
		"free of conflicts, approved with no changes asked for, and its CI passed or reporting no check", errRefused)
	// errNoSuchApproval is the status asked of a write no one parked.
	errNoSuchApproval = fmt.Errorf("%w: %w", errRefused, store.ErrNoPendingWrite)
)

// parkedField names the field a parked write's whole text is in, which
// quotes what others wrote: an issue's summary, a pull request's title.
const parkedField = "text"

// parkedAnswer is a write parked for the person to approve, or under
// --dry-run what would be: its id, what it is, and the whole text a post
// would send.
type parkedAnswer struct {
	Parked    bool     `json:"parked"`
	ID        string   `json:"id,omitempty"`
	Said      string   `json:"said"`
	Text      string   `json:"text,omitempty"`
	Untrusted []string `json:"untrusted"`
}

// announceInput is what announcement_post is asked.
type announceInput struct {
	Channel string `json:"channel,omitempty" jsonschema:"the channel, with a Slack user token alone; else messaging's own"`
}

// summaryPostInput is what summary_post is asked.
type summaryPostInput struct {
	Text    string `json:"text"              jsonschema:"the Summary's Markdown, as summary answered it or edited"`
	Channel string `json:"channel,omitempty" jsonschema:"the channel, with a Slack user token alone; else messaging's own"`
}

// mergeInput is what pull_request_merge is asked.
type mergeInput struct {
	Method string `json:"method" jsonschema:"merge, squash or rebase: a method the repository permits"`
}

// approvalInput is what approval_status is asked.
type approvalInput struct {
	ID string `json:"id" jsonschema:"the id a parking tool answered"`
}

// approvalAnswer is how a parked write stands: waiting, approved, rejected
// or expired, until when it waits, and, once approved, what approved does
// not say.
type approvalAnswer struct {
	ID        string     `json:"id"`
	Write     string     `json:"write"`
	Decision  string     `json:"decision"`
	ExpiresAt time.Time  `json:"expires_at"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	Note      string     `json:"note,omitempty"`
	Untrusted []string   `json:"untrusted"`
}

// approvedIsNotRan is what an approved write's answer adds: the store keeps
// the person's decision, and the run that followed tells only the person.
const approvedIsNotRan = "approved means the person approved the write; whether it then ran, or failed, " +
	"is not recorded: confirm it with review_read or branch_read"

// waitsForThePerson is what every parking tool's description says.
const waitsForThePerson = " Nothing is sent: the write is parked for the person to approve, for an hour, " +
	"in workflow's web page or with workflow approve at a terminal, and runs then exactly as parked. " +
	"approval_status says what became of it."

// offerParking adds the tools that park an announcement, a Summary post and
// a merge for the person, and the one that says how a parked write stands.
func (t tools) offerParking(server *mcp.Server) {
	offer(server, t, toolSpec{
		name: "announcement_post", write: tier.ParkWrite,
		about: "Ask to post the announcement of the checked-out branch's pull request, as workflow announce " +
			"composes it." + waitsForThePerson,
	}, t.announcementPost)
	offer(server, t, toolSpec{
		name: "summary_post", write: tier.ParkWrite,
		about: "Ask to post a Summary's Markdown to the team, as workflow summary --post does." + waitsForThePerson,
	}, t.summaryPost)
	offer(server, t, toolSpec{
		name: "pull_request_merge", write: tier.ParkWrite,
		about: "Ask to merge the checked-out branch's pull request by a permitted method, only at the commit " +
			"it is at now." + waitsForThePerson,
	}, t.pullRequestMerge)
	offer(server, t, toolSpec{
		name: "approval_status", write: tier.NoWrite,
		about: "Say how a write a parking tool parked stands: waiting, approved, rejected, or expired once " +
			"it waited past its hour. Approved is the person's decision, not the run's outcome, which is not " +
			"recorded: confirm an approved write landed with review_read or branch_read.",
	}, t.approvalStatus)
}

// announcementPost parks the announcement of the checked-out branch's pull
// request, composed as workflow announce composes it, to the channel asked.
func (t tools) announcementPost(ctx context.Context, input announceInput) (parkedAnswer, error) {
	if t.deps.Config.Messaging.Mode() == config.MessagingNone {
		return parkedAnswer{}, errNoMessaging
	}

	cfg := t.deps.Config

	channel, err := loop.PostingChannel(cfg.Messaging, input.Channel)
	if err != nil {
		return parkedAnswer{}, refused(err)
	}

	composed, err := loop.ComposeAnnouncement(ctx, loop.AnnounceSeams{
		Branch: t.deps.Git.Branch, FindPull: t.deps.Forge.FindPullRequest, Author: t.deps.Forge.Author,
		Issue: t.deps.Jira.Issue, BrowseURL: t.deps.Jira.BrowseURL,
	}, cfg.Messaging, cfg.Jira.Project, t.deps.Forge.Kind)
	if err != nil {
		return parkedAnswer{}, announceRefusal(err)
	}

	return t.parked(ctx, "the announcement of #"+strconv.Itoa(composed.Pull.Number), store.PendingWrite{
		Write: tier.Announce, Channel: channel,
		Text: composed.Announcement.Text(), Pull: composed.Pull.Number, Head: composed.Pull.HeadCommit,
		Moment: approval.MomentName(composed.Announcement.Moment),
	})
}

// announceRefusal is err, why no announcement could be composed: a refusal
// in workflow's words where there is no pull request to announce, or one
// merging, and the read's own failure otherwise.
func announceRefusal(err error) error {
	if errors.Is(err, loop.ErrNoPullRequest) || errors.Is(err, loop.ErrPullMerging) {
		return refused(err)
	}

	return err
}

// summaryPost parks the Summary's Markdown asked, once it is one the
// messaging service takes, to the channel asked.
func (t tools) summaryPost(ctx context.Context, input summaryPostInput) (parkedAnswer, error) {
	settings := t.deps.Config.Messaging
	if settings.Mode() == config.MessagingNone {
		return parkedAnswer{}, errNoMessaging
	}

	channel, err := loop.PostingChannel(settings, input.Channel)
	if err != nil {
		return parkedAnswer{}, refused(err)
	}

	// The Summary is checked as a post would check it, sending nothing.
	err = loop.PostSummary(ctx, func(context.Context, string, string) error { return nil },
		settings.Kind, channel, input.Text)
	if errors.Is(err, loop.ErrEmptySummary) {
		return parkedAnswer{}, errBlankSummary
	}

	if err != nil {
		return parkedAnswer{}, refused(err)
	}

	return t.parked(ctx, "the Summary", store.PendingWrite{
		Write: tier.PostActivity, Channel: channel, Text: input.Text,
	})
}

// pullRequestMerge parks the merge of the checked-out branch's pull request
// by the method asked, at the commit it is at now, once it can merge by a
// method the repository permits.
func (t tools) pullRequestMerge(ctx context.Context, input mergeInput) (parkedAnswer, error) {
	pull, err := t.mergeablePull(ctx, forge.MergeMethod(input.Method))
	if err != nil {
		return parkedAnswer{}, err
	}

	return t.parked(ctx, fmt.Sprintf("the merge of #%d by %s", pull.Number, input.Method), store.PendingWrite{
		Write: tier.MergePullRequest, Pull: pull.Number, Head: pull.HeadCommit, Method: input.Method,
	})
}

// mergeablePull is the checked-out branch's pull request, refused unless it
// is open, the repository permits method, and it can merge now.
func (t tools) mergeablePull(ctx context.Context, method forge.MergeMethod) (forge.PullRequest, error) {
	pull, err := t.branchPull(ctx)
	if err != nil {
		return forge.PullRequest{}, err
	}

	err = t.permits(ctx, method)
	if err != nil {
		return forge.PullRequest{}, err
	}

	checks, err := t.deps.Forge.CheckStatus(ctx, pull, pull.HeadCommit)
	if err != nil {
		return forge.PullRequest{}, fmt.Errorf("reading the pull request's CI: %w", err)
	}

	if !loop.CanMerge(pull, checks) {
		return forge.PullRequest{}, errNotMergeable
	}

	return pull, nil
}

// branchPull is the checked-out branch's open pull request.
func (t tools) branchPull(ctx context.Context) (forge.PullRequest, error) {
	if t.deps.Git.Branch == nil {
		return forge.PullRequest{}, errNoRepository
	}

	if t.deps.Forge.FindPullRequest == nil || t.deps.Forge.CheckStatus == nil || t.deps.Forge.MergeMethods == nil {
		return forge.PullRequest{}, errNoForge
	}

	branch, err := t.deps.Git.Branch(ctx)
	if err != nil {
		return forge.PullRequest{}, fmt.Errorf("reading the branch: %w", err)
	}

	pull, found, err := t.deps.Forge.FindPullRequest(ctx, branch.Name)
	if err != nil {
		return forge.PullRequest{}, fmt.Errorf("finding the pull request: %w", err)
	}

	if !found || !pull.IsOpen() {
		return forge.PullRequest{}, errNoOpenPull
	}

	return pull, nil
}

// permits refuses method where the repository does not permit it.
func (t tools) permits(ctx context.Context, method forge.MergeMethod) error {
	methods, err := t.deps.Forge.MergeMethods(ctx)
	if err != nil {
		return fmt.Errorf("reading the merge methods: %w", err)
	}

	if !slices.Contains(methods, method) {
		return errNotPermitted
	}

	return nil
}

// parked parks write, which said names, for the person, as asked over MCP by
// the client the call came from, a post with the way messaging posts now,
// which it is approved only by, and answers it: under --dry-run, what would
// be parked, parking nothing; where the store keeps nothing, a refusal.
func (t tools) parked(ctx context.Context, said string, write store.PendingWrite) (parkedAnswer, error) {
	if t.deps.DryRun {
		return parkedAnswer{
			Said: "dry run: would park " + said + " for the person to approve", Text: write.Text,
			Untrusted: []string{saidField, parkedField},
		}, nil
	}

	if t.deps.Parking.Park == nil {
		return parkedAnswer{}, errNothingParks
	}

	write.Surface, write.Actor = string(seams.OverMCP), clientIn(ctx)
	if write.Write != tier.MergePullRequest {
		write.Via = approval.Via(t.deps.Config.Messaging)
	}

	kept, err := t.deps.Parking.Park(ctx, write)
	if errors.Is(err, store.ErrNothingParks) {
		return parkedAnswer{}, errNothingParks
	}

	if errors.Is(err, seams.ErrUnseenText) {
		return parkedAnswer{}, refused(err)
	}

	if err != nil {
		return parkedAnswer{}, fmt.Errorf("parking the write: %w", err)
	}

	return parkedAnswer{
		Parked: true, ID: kept.ID, Text: kept.Text, Untrusted: []string{saidField, parkedField},
		Said: fmt.Sprintf("parked %s for the person to approve, as %s, until %s; nothing was sent",
			said, kept.ID, kept.Expires().UTC().Format(time.RFC3339)),
	}, nil
}

// approvalStatus is how the write parked by the id asked stands, expired
// once it waited past its hour undecided; one parked in another repository
// is none here, as the web answers it.
func (t tools) approvalStatus(ctx context.Context, input approvalInput) (approvalAnswer, error) {
	if t.deps.Parking.Parked == nil {
		return approvalAnswer{}, errNothingParks
	}

	parked, found, err := t.deps.Parking.Parked(ctx, input.ID)
	if err != nil {
		return approvalAnswer{}, fmt.Errorf("reading the write parked: %w", err)
	}

	if !found || parked.Repo != t.deps.Parking.Repo {
		return approvalAnswer{}, errNoSuchApproval
	}

	answer := approvalAnswer{
		ID: parked.ID, Write: string(parked.Write), Decision: string(parked.StandsAt(t.deps.Now())),
		ExpiresAt: parked.Expires().UTC(),
		DecidedAt: nil, Untrusted: []string{"id", "write", "decision"},
	}

	if !parked.DecidedAt.IsZero() {
		decided := parked.DecidedAt.UTC()
		answer.DecidedAt = &decided
	}

	if parked.Decision == store.Approved {
		answer.Note = approvedIsNotRan
	}

	return answer, nil
}
