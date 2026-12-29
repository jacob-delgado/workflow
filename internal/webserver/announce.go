// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// GetAnnouncement composes the announcement for the checked-out branch's pull
// request without posting it, for a preview — to the channel asked, or the
// configured one — saying whether it can wait for the pull request's CI. It
// is a 409 when there is no pull request to announce, or the forge is merging
// it; a branch or a pull request that cannot be read is classified by fault.
func (s *server) GetAnnouncement(
	ctx context.Context, request api.GetAnnouncementRequestObject,
) (api.GetAnnouncementResponseObject, error) {
	composed, err := s.announcement(ctx)
	if refusal, refused := s.noMomentToAnnounce(err); refused {
		return api.GetAnnouncement409ApplicationProblemPlusJSONResponse(refusal), nil
	}

	if err != nil {
		return problem.Answer[api.GetAnnouncementdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	moment := composed.Announcement.Moment
	asked := orZero(request.Params.Channel)

	channel, err := loop.PostingChannel(s.config().Messaging, asked)
	if err != nil {
		return problem.Answer[api.GetAnnouncementdefaultApplicationProblemPlusJSONResponse](
			problem.New(api.ProblemCodeUnprocessable, err.Error())), nil
	}

	preview := announcementDTO(composed.Announcement.Text(), channel)
	preview.Tagging = s.tagging(ctx, moment, asked)

	ci, read := s.previewCI(ctx, composed.Pull)
	if read {
		preview.Ci = new(report.CIState(ci.State))
	}

	if canWaitForCI(moment, ci, read) {
		preview.CanWaitForCi = new(true)
	}

	return api.GetAnnouncement200JSONResponse(preview), nil
}

// Why an announcement is not posted as asked.
var (
	// errEditWithoutPreview is edited text with no word of the announcement
	// it was edited from, which could have changed since.
	errEditWithoutPreview = errors.New("an edited announcement needs the text it was edited from; preview it again")
	// errChangedSincePreview is an announcement composed now that reads
	// differently from the one previewed.
	errChangedSincePreview = errors.New("the announcement changed since it was previewed; preview it again")
)

// announcePost is an announcement ready to go: the delivery, which names the
// pull request it announces and the moment it marks, what posting it
// remembers, the branch it was composed on, and whether it was armed as its
// pull request opened rather than asked for.
type announcePost struct {
	delivery  loop.Delivery
	memory    loop.AnnounceMemory
	branch    string
	automatic bool
}

// Announce posts the composed announcement to the configured service — to the
// requested channel, or the configured one when none is given — or holds it
// until the pull request's CI passes when asked to. It is a 409 when there is
// no pull request to announce, or the forge is merging it, and when the
// request carries the text a preview showed and the announcement composed now
// reads differently, so what is posted is only ever what was shown, or an
// edit of it. Given mentions, it tags the linked user owners and the groups
// named, each one the announcement offers, on a line after the text — and is
// a 409 too when the linked owners are not the ones the preview showed. A
// read that fails while composing it, and a post that fails, are classified
// by fault, whose details never carry the error's own text, which can name
// the forge or the webhook.
func (s *server) Announce(ctx context.Context, request api.AnnounceRequestObject) (api.AnnounceResponseObject, error) {
	if s.deps.Messaging.Post == nil {
		return announceUnprocessable("announcing is not available"), nil
	}

	post, refusal := s.postFor(ctx, *request.Body)
	if refusal != nil {
		return refusal, nil
	}

	whenCIPasses := orZero(request.Body.When) == api.AnnounceRequestWhenCiPasses

	// An agent's is parked before anything is held or posted, with when it
	// was asked for, so it is never armed to post with no one approving.
	if _, asking := agentAsking(ctx); asking {
		return parkedAs(s.park(ctx, parkedAnnouncement(post.delivery, whenCIPasses)),
			func(parked api.Problem) api.AnnounceResponseObject {
				return api.Announce403ApplicationProblemPlusJSONResponse(parked)
			},
			func(failed api.Problem) api.AnnounceResponseObject {
				return problem.Answer[api.AnnouncedefaultApplicationProblemPlusJSONResponse](failed)
			}), nil
	}

	if whenCIPasses {
		return s.announceWhenGreen(ctx, post), nil
	}

	return s.announceNow(ctx, post), nil
}

// postFor is the announcement the request asks to post — composed now, in the
// text it was edited to, if it was — or the answer refusing it. Slack is
// asked under ctx.
func (s *server) postFor(ctx context.Context, body api.AnnounceRequest) (announcePost, api.AnnounceResponseObject) {
	channel, err := loop.PostingChannel(s.config().Messaging, body.Channel)
	if err != nil {
		return announcePost{}, announceUnprocessable(err.Error())
	}

	composed, err := s.announcement(ctx)
	if refusal, refused := s.noMomentToAnnounce(err); refused {
		return announcePost{}, api.Announce409ApplicationProblemPlusJSONResponse(refusal)
	}

	if err != nil {
		return announcePost{}, s.announceFault(err)
	}

	announcement := composed.Announcement

	text, err := postedText(body, announcement)
	if errors.Is(err, errChangedSincePreview) {
		return announcePost{}, api.Announce409ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeConflict, err.Error()))
	}

	if err != nil {
		return announcePost{}, announceUnprocessable(err.Error())
	}

	if held, claimed := s.claimOn(ctx, composed.Made()); claimed {
		return announcePost{}, api.Announce409ApplicationProblemPlusJSONResponse(
			s.claimedBefore(composed.Pull.Number, held))
	}

	mentions, memory, refusal := s.postMentions(ctx, body.Mentions, announcement.Moment)
	if refusal != nil {
		return announcePost{}, refusal
	}

	return announcePost{
		delivery: composed.Delivery(channel, text, mentions), memory: s.announceMemory(memory),
		branch: composed.Branch.Name,
	}, nil
}

// postedText is the text a post sends: the edit, when the request carries
// one, of an announcement that reads now as the preview it began from did, and
// the announcement composed now otherwise.
func postedText(body api.AnnounceRequest, announcement messaging.Announcement) (string, error) {
	switch {
	case body.EditedText != nil && body.Text == nil:
		return "", errEditWithoutPreview
	case changedSincePreview(body.Text, announcement):
		return "", errChangedSincePreview
	case body.EditedText == nil:
		return announcement.Text(), nil
	case strings.TrimSpace(*body.EditedText) == "":
		return "", loop.ErrEmptyAnnouncement
	default:
		return *body.EditedText, nil
	}
}

// postMentions is whom a post tags and what it remembers of the choice, or
// the answer refusing mentions that are not the ones previewed or offered.
func (s *server) postMentions(
	ctx context.Context, asked *api.AnnounceMentions, moment messaging.Moment,
) (messaging.Mentions, loop.AnnounceMemory, api.AnnounceResponseObject) {
	mentions, memory, err := s.mentions(ctx, asked, moment)
	if errors.Is(err, errTagsChanged) {
		return messaging.Mentions{}, loop.AnnounceMemory{},
			api.Announce409ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeConflict, err.Error()))
	}

	if err != nil {
		return messaging.Mentions{}, loop.AnnounceMemory{}, announceUnprocessable(err.Error())
	}

	return mentions, memory, nil
}

// announceNow posts the announcement at once, under ctx, claimed in the
// store before it goes. A held one of the same pull request and moment waits
// on until the post has gone, and is then settled as announced, so the
// channel never reads it twice; a post that fails leaves it waiting. It is a
// 409 while the held one is being posted, and when the announcement was
// claimed meanwhile; one posted that the store could not confirm is answered
// as posted, with the warning. A frame read while it posts reads it under way.
func (s *server) announceNow(ctx context.Context, post announcePost) api.AnnounceResponseObject {
	if s.heldBeingPosted() {
		return api.Announce409ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeConflict, errHeldAnnouncing.Error()))
	}

	var warning string

	ended := s.posts.begin(post.delivery.Made())
	defer ended()

	kind, err := loop.Deliver(ctx, s.deliverSeams(), post.memory, post.delivery)
	if !kind.Went() {
		return s.notPostedNow(post.delivery, kind, err)
	}

	if kind == loop.DeliveredUnconfirmed {
		// Why the store could not goes to the log alone: its error can name
		// the file.
		s.unexpected(err)

		warning = loop.UnconfirmedWarning
	}

	s.supersede(post.delivery.Made())

	posted := announcementDTO(post.delivery.Text, post.delivery.Channel)
	posted.Warning = report.Optional(warning)

	return api.Announce200JSONResponse(posted)
}

// postsNow is each announcement this server is posting now, one entry per
// post under way, so two posts of one announcement asked for at once never
// end each other's. A frame reads an announcement posted now as under way,
// though the store's claim, taken before the post, already reads it begun.
// Its zero value is ready to use.
type postsNow struct {
	mu    sync.Mutex
	going []loop.Announced
}

// begin counts made as posted now, and answers what ends that post, called
// once as it ends: it takes out one entry of made, however many others of
// made are under way.
func (p *postsNow) begin(made loop.Announced) func() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.going = append(p.going, made)

	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()

		at := slices.Index(p.going, made)
		p.going = slices.Delete(p.going, at, at+1)
	}
}

// posting reports whether made is being posted now.
func (p *postsNow) posting(made loop.Announced) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.Contains(p.going, made)
}

// notPostedNow answers a post of delivery asked for now that went as kind,
// err saying why it did not go, or may have: claimed already, a check
// failed, or a post the service did not say it took, each in words of its
// own, and any other through fault.
func (s *server) notPostedNow(delivery loop.Delivery, kind loop.Delivered, err error) api.AnnounceResponseObject {
	if kind == loop.DeliveredElsewhere {
		already, _ := errors.AsType[loop.AnnouncedAlreadyError](err)

		return api.Announce409ApplicationProblemPlusJSONResponse(
			s.claimedBefore(delivery.Pull.Number, already.Held))
	}

	if kind == loop.DeliveredCIFailed {
		return api.Announce409ApplicationProblemPlusJSONResponse(s.ciFailed(delivery))
	}

	told := s.fault(err)
	if kind == loop.DeliveredUncertain {
		told.Detail = postUncertain
	}

	return problem.Answer[api.AnnouncedefaultApplicationProblemPlusJSONResponse](told)
}

// postUncertain is what is said of a post the service did not say it took:
// it may have gone out, so it is not posted again here.
const postUncertain = "the messaging service did not say whether it took the post, so it may have gone out; " +
	"workflow announce asks before posting it again"

// ciFailed refuses to post delivery now, since a check failed on its pull
// request, saying the way on: a pull request ready for review can wait for a
// run that passes; a merge, the other moment, has no CI to wait for, so its
// failed checks are re-run.
func (s *server) ciFailed(delivery loop.Delivery) api.Problem {
	failed := "a check failed on " + s.pullName(delivery.Pull.Number)
	if delivery.Moment == messaging.MomentReady {
		return problem.New(api.ProblemCodeCiFailed, failed+
			", so nothing was announced; announce it when CI passes to wait for a fix")
	}

	return problem.New(api.ProblemCodeCiFailed, failed+
		", so its merge was not announced; re-run the failed checks on the forge, then announce it once they pass")
}

// announcement is the announcement for the checked-out branch's pull request,
// composed from the pull request, the branch's issue, and the configured
// template, with the pull request it announces and the branch it read. It
// fails with loop.ErrNoPullRequest when there is no pull request to announce,
// loop.ErrPullMerging while the forge merges it, and with the read's own
// error when the branch or the pull request cannot be read. The tracker is
// asked under ctx.
func (s *server) announcement(ctx context.Context) (loop.Composed, error) {
	cfg := s.config()

	return loop.ComposeAnnouncement(ctx, loop.AnnounceSeams{
		Branch:    s.deps.Git.Branch,
		FindPull:  s.deps.Forge.FindPullRequest,
		Author:    s.authorSeam(),
		Issue:     s.deps.Jira.Issue,
		BrowseURL: s.deps.Jira.BrowseURL,
	}, cfg.Messaging, cfg.Jira.Project, s.forgeKindNow())
}

// authorSeam is the author read the announcement composes with: the one the
// messaging panel shows, so a preview and its post name the same author even
// when the forge cannot say by the time of the post. It is nil, as the loop
// takes for no author, when no forge is configured.
func (s *server) authorSeam() func(context.Context) (string, error) {
	if s.deps.Forge.Author == nil {
		return nil
	}

	return s.cachedAuthor
}

// changedSincePreview reports whether a preview's text was given and the
// announcement composed now reads differently from it.
func changedSincePreview(previewed *string, announcement messaging.Announcement) bool {
	return previewed != nil && *previewed != announcement.Text()
}

// announcementDTO maps an announcement's text and its channel onto the wire.
func announcementDTO(text, channel string) api.Announcement {
	return api.Announcement{Text: text, Channel: channel}
}

// announceFault answers an announcement that failed, in reading what it
// announces or in posting it, through fault.
func (s *server) announceFault(err error) api.AnnounceResponseObject {
	return problem.Answer[api.AnnouncedefaultApplicationProblemPlusJSONResponse](s.fault(err))
}

// announceUnprocessable is the 422 response for an announcement the server will
// not post.
func announceUnprocessable(message string) api.Announce422ApplicationProblemPlusJSONResponse {
	return api.Announce422ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeUnprocessable, message))
}

// nothingToAnnounce refuses an announcement with no pull request to announce,
// named in the forge's own noun.
func (s *server) nothingToAnnounce() api.Problem {
	return problem.New(api.ProblemCodeConflict, "there is no "+s.noun()+" to announce")
}

// noMomentToAnnounce is the conflict refusing an announcement err says there
// is no moment for — no pull request, or one the forge is merging — and
// whether err is one.
func (s *server) noMomentToAnnounce(err error) (api.Problem, bool) {
	switch {
	case errors.Is(err, loop.ErrNoPullRequest):
		return s.nothingToAnnounce(), true
	case errors.Is(err, loop.ErrPullMerging):
		return problem.New(api.ProblemCodeConflict, "the "+s.noun()+" is merging; announce it once it has merged"), true
	default:
		return api.Problem{}, false
	}
}

// announceMemory is the store's claims a post made here goes through, with
// groups' record of the groups it tagged: claimed before it goes, confirmed
// once it has, given up when it surely did not.
func (s *server) announceMemory(groups loop.AnnounceMemory) loop.AnnounceMemory {
	store := s.deps.Store

	return loop.AnnounceMemory{
		Recorded: store.Announced, Claim: store.ClaimAnnounce, Confirm: store.ConfirmAnnounce,
		Release: store.ReleaseAnnounce, Reclaim: nil, RecordGroups: groups.RecordGroups,
	}
}

// announcedRecords is every announcement the store holds a claim on, read
// fresh under a context that goes on when ctx ends and ends when the server
// stops, or none without a store or under a dry run, and the read's error.
func (s *server) announcedRecords(ctx context.Context) ([]loop.AnnounceRecord, error) {
	if s.deps.Store.Announced == nil || s.info.DryRun {
		return nil, nil
	}

	shared, release := s.worlds.outliving(ctx)
	defer release()

	return s.deps.Store.Announced(shared)
}

// claimOn is the record of the claim the store holds on made, from any
// surface, as read under ctx, and whether it holds one. A store that cannot
// be read says none: the claim the post takes is what keeps it from going
// twice.
func (s *server) claimOn(ctx context.Context, made loop.Announced) (loop.AnnounceRecord, bool) {
	records, err := s.announcedRecords(ctx)
	if err != nil {
		s.unexpected(err)

		return loop.AnnounceRecord{}, false
	}

	return loop.RecordOf(records, made)
}

// reviewAnnounced is how the pull request the forge read stands, announced
// at the moment it is at now, by the rule the terminal and the command line
// read it by: posted, its post confirmed; unconfirmed, a post begun and never
// confirmed; or none, as for one closed without merging, which the loop does
// not follow, so the review and the announce stage agree. A store that cannot
// be read, read under ctx, is unknown: the claim a post takes decides.
func (s *server) reviewAnnounced(ctx context.Context, read forgeRead) api.ReviewAnnounced {
	records, err := s.announcedRecords(ctx)
	if err != nil {
		s.unexpected(err)

		return api.ReviewAnnouncedUnknown
	}

	return map[loop.Standing]api.ReviewAnnounced{
		loop.StandingNone:        api.ReviewAnnouncedNone,
		loop.StandingPosted:      api.ReviewAnnouncedPosted,
		loop.StandingUnconfirmed: api.ReviewAnnouncedUnconfirmed,
	}[loop.StandingOf(records, read.pull, read.found)]
}

// claimedBefore refuses to announce pull at a moment a claim, held as its
// record, holds already: announced, or a post of it that began at the claim's
// time and was never confirmed, which may have gone out, so only workflow
// announce posts it again, having asked.
func (s *server) claimedBefore(pull int, held loop.AnnounceRecord) api.Problem {
	if held.Posted {
		return problem.New(api.ProblemCodeConflict,
			s.pullName(pull)+" was already announced at this moment, here or from a terminal")
	}

	return problem.New(api.ProblemCodeAnnouncedUnconfirmed, "a post of "+s.pullName(pull)+" began at "+
		held.ClaimedAt.UTC().Format(claimTime)+" and was not confirmed, so it may have gone out; "+
		"workflow announce asks before posting it again")
}

// claimTime is how a claim's time is written: to the minute, in UTC.
const claimTime = "2006-01-02 15:04 UTC"

// pullName names a pull request by its number, in the forge's own sigil.
func (s *server) pullName(number int) string {
	return s.forgeKindNow().Sigil() + strconv.Itoa(number)
}
