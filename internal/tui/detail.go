// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/tui/latest"
)

// detailDelay is how long the selection must rest on an issue before it is read
// in full, so holding j down does not send Jira a request per row.
const detailDelay = 150 * time.Millisecond

// day and month are the spans past which an age is given in days, then as a
// date.
const (
	day   = 24 * time.Hour
	month = 30 * day
)

// defaultCommentsShown is how many of an issue's most recent comments are drawn
// when ui.comments_shown is not set.
const defaultCommentsShown = 5

// issueDetail is the issue read in full, as its latest read found it, and how
// far the Issues pane's detail is scrolled — which another issue starts at the
// top.
type issueDetail struct {
	key    jira.Key
	read   latest.Read[jira.IssueDetail]
	scroll int
	// wrapped is the long text of the read shown, wrapped for the width it
	// was last drawn at.
	wrapped *wrappedText
}

// shows reports that issueKey is the issue read, with a read of it out or
// one that did not fail: one that failed is read again when the selection
// comes back to it.
func (d issueDetail) shows(issueKey jira.Key) bool {
	return d.key == issueKey && (d.read.Out() || d.read.Stage() != latest.StageFailed)
}

// detailLoaded carries an issue read in full, as the read begun in round
// found it.
type detailLoaded struct {
	round  latest.Round
	detail jira.IssueDetail
	err    error
}

var _ applier = detailLoaded{}

// apply records the issue, unless the selection has moved on from it or a later
// read has started — a load and then a reload after a comment, say — whose
// answer is the one to show, whichever of the two arrives last. A reload that
// failed keeps the issue shown, beside its failure.
func (msg detailLoaded) apply(m Model) (Model, tea.Cmd) {
	read, taken := m.detail.read.Answered(msg.round, msg.detail, msg.err)
	if taken {
		m.detail.read = read
	}

	if taken && msg.err == nil {
		m.detail.wrapped = &wrappedText{width: 0, description: "", bodies: nil}
	}

	return m, nil
}

// detailDue is the selection having rested on an issue long enough to read it.
type detailDue struct {
	key jira.Key
}

var _ applier = detailDue{}

// apply reads the issue, if the selection is still on it.
func (msg detailDue) apply(m Model) (Model, tea.Cmd) {
	selected, ok := m.issues.current()
	if !ok || selected.Key != msg.key {
		return m, nil
	}

	return m.loadDetail()
}

// loadDetail reads the selected issue in full, unless it already is, for a
// move of the selection or a key that acts on it: another issue starts
// unread, and an issue whose read failed is read again.
func (m Model) loadDetail() (Model, tea.Cmd) {
	selected, ok := m.issues.current()
	if !ok || m.detail.shows(selected.Key) {
		return m, nil
	}

	return m.readSelected(selected.Key)
}

// followDetail reads the selected issue in full when an answer moved the
// selection onto another issue. An issue whose read failed stays as it is
// until a move or r reads it again, so an issue Jira refuses is not asked
// for on every answer that leaves the selection on it.
func (m Model) followDetail() (Model, tea.Cmd) {
	selected, ok := m.issues.current()
	if !ok || m.detail.key == selected.Key {
		return m, nil
	}

	return m.readSelected(selected.Key)
}

// readSelected reads the selected issue, issueKey, in full: another issue
// than the one read starts unread, in a cleared round.
func (m Model) readSelected(issueKey jira.Key) (Model, tea.Cmd) {
	if m.deps.Jira.Issue == nil {
		return m, nil
	}

	if m.detail.key != issueKey {
		m.detail = issueDetail{key: issueKey, read: m.detail.read.Cleared(), scroll: 0, wrapped: nil}
	}

	return m.readDetail()
}

// reloadDetail reads an issue in full again, when it is the one shown — after a
// comment or a change of status. What is shown stays until the answer arrives.
func (m Model) reloadDetail(issueKey jira.Key) (Model, tea.Cmd) {
	if m.deps.Jira.Issue == nil || m.detail.key != issueKey {
		return m, nil
	}

	return m.readDetail()
}

// readDetail begins a read of the issue shown, superseding any still out, so
// that only the latest read's answer is shown. Every read goes through here.
func (m Model) readDetail() (Model, tea.Cmd) {
	read, round := m.detail.read.Begin()
	m.detail.read = read
	ctx, issue, issueKey := m.session, m.deps.Jira.Issue, m.detail.key

	return m, func() tea.Msg {
		detail, err := issue(ctx, issueKey)

		return detailLoaded{round: round, detail: detail, err: err}
	}
}

// resumeIssue selects the issue the checked-out branch is for, when the list
// has it and nobody has chosen an issue yet: coming back to work in progress
// starts where it was left.
func (m Model) resumeIssue() Model {
	branchKey, named := m.branch.issue(m.cfg.Jira.Project)
	if m.issues.moved || !named {
		return m
	}

	if _, listed := m.issues.find(branchKey); listed {
		m.issues = m.issues.selectKey(branchKey)
	}

	return m
}

// selectedURL is the selected issue's browse URL, or empty when there is no issue
// selected or no way to build one.
func (l issueList) selectedURL(deps Deps) string {
	selected, ok := l.current()
	if !ok || deps.Jira.BrowseURL == nil {
		return ""
	}

	return deps.Jira.BrowseURL(selected.Key)
}

// moveIssue moves the selection, reads the newly selected issue once the
// selection rests, and pulls the next page when it reaches the end of a
// truncated list.
func (m Model) moveIssue(step int) (Model, tea.Cmd) {
	m.issues = m.issues.move(step)
	m.issues.moved = true

	m, page := m.pageIfAtEnd()

	return m, tea.Batch(page, m.soonDetail())
}

// soonDetail reads the selected issue after detailDelay, unless it is already
// shown or being read.
func (m Model) soonDetail() tea.Cmd {
	selected, ok := m.issues.current()
	if !ok || m.detail.shows(selected.Key) {
		return nil
	}

	return m.deps.after(detailDelay, func(time.Time) tea.Msg { return detailDue{key: selected.Key} })
}

// pickIssue selects the issue on a clicked line of the list wherever it is
// drawn: in the rail, or in the collapsed detail when no issue is read there,
// and pulls the next page when it is the last of a truncated list.
func (m Model) pickIssue(line, rows int, inRail bool) (Model, tea.Cmd) {
	if !inRail && (!m.shape().Collapsed() || m.issues.viewing) {
		return m, nil
	}

	index, ok := m.issues.rowAt(line, rows)
	if !ok {
		return m, nil
	}

	m.issues.selected, m.issues.moved, m.issues.viewing = index, true, false
	m, page := m.pageIfAtEnd()

	return m, tea.Batch(page, m.soonDetail())
}

// issueDetailView describes the selected issue in full, or explains why there
// is nothing to describe — keeping the configuration summary on screen through a
// failure. A failed search of the list says why above either.
func (m Model) issueDetailView(width int) string {
	var failure string

	err := m.issues.read.Err()
	if err != nil {
		failure = m.kit().failureBlock(err, width) + "\n\n"
	}

	selected, ok := m.issues.current()
	if !ok {
		return failure + m.configStatus().block(width)
	}

	return failure + m.selectedIssueView(selected, width)
}

// selectedIssueView describes the selected issue: what the list knows of it,
// its tasks, and what its full read found.
func (m Model) selectedIssueView(selected jira.Issue, width int) string {
	lines := []string{
		m.styles.strong.Render(shownKey(selected.Key)) + " " + selected.Summary, issueFacts(m.kit(), selected),
	}

	if capped := m.issues.capped(); capped != "" {
		lines = append(lines, m.styles.label.Render(capped))
	}

	// A blank row sets the Tasks block apart from who reported the issue, unless
	// the full read, still loading or failed, opens with one of its own. The
	// full read's lines come wrapped already, its long text once per width.
	tasks, full := m.issueTasksBlock(selected.Key, width), m.detail.lines(m.readView(), selected.Key, width)
	if len(tasks) > 0 && full[0] != "" {
		tasks = append(tasks, "")
	}

	return strings.Join(slices.Concat(strings.Split(wrap(strings.Join(slices.Concat(lines, tasks), "\n"), width), "\n"),
		full), "\n")
}

// issueFacts is an issue's type, priority and status on one line, leaving out any
// the instance does not use.
func issueFacts(kit renderKit, issue jira.Issue) string {
	var parts []string

	for _, part := range []string{issue.Type, issue.Priority, issue.Status} {
		if part != "" {
			parts = append(parts, part)
		}
	}

	return kit.styles.label.Render(strings.Join(parts, kit.marks.separator))
}

// lines is the part of an issue only a full read has: the reporter, the
// description, and the most recent comments; beneath them, why the latest
// read failed, if it did.
func (d issueDetail) lines(view readView, issueKey jira.Key, width int) []string {
	kit := view.kit
	reading := func() []string {
		return []string{"", kit.styles.label.Render("reading the description and comments" + kit.marks.ellipsis)}
	}

	if d.key != issueKey {
		return reading()
	}

	detail, _ := d.read.Value()
	shown := func() []string { return fullLines(view, detail, d.wrapped.at(detail, width), width) }
	failed := func() []string {
		retry := "press " + view.keys.refresh.Help().Key + " to try again"

		return []string{"", kit.failureBlock(d.read.Err(), width), wrap(retry, width)}
	}

	return drawRead(d.read, drawnRead[[]string]{
		reading: reading, shown: shown, failed: failed,
		failedOver: func() []string { return append(shown(), failed()...) },
	})
}

// fullLines is what a full read of an issue found, each line wrapped to width:
// the reporter, the description, and the most recent comments, whose long
// text comes wrapped from long.
func fullLines(view readView, detail jira.IssueDetail, long *wrappedText, width int) []string {
	kit := view.kit
	lines := []string{kit.styles.label.Render("reported by " + detail.Reporter)}
	lines = append(lines, issuePeopleAndTags(kit.styles, detail)...)
	lines = append(lines, "")

	description := long.description
	if strings.TrimSpace(detail.Description) == "" {
		description = kit.styles.label.Render("no description")
	}

	lines = append(wrapEach(lines, width), description)
	lines = append(lines, wrapEach(issueRelations(kit, detail), width)...)

	return append(lines, view.comments(detail, long.bodies, width)...)
}

// wrapEach is each of lines wrapped to width.
func wrapEach(lines []string, width int) []string {
	for index, line := range lines {
		lines[index] = wrap(line, width)
	}

	return lines
}

// wrappedText is the long text of an issue read, its description and its
// comments' bodies, wrapped for the width it was last drawn at. Wrapping a
// description that runs to megabytes on every frame would stall the
// interface, so it is wrapped once per width instead; a new read of the
// issue starts it afresh. It is held by pointer so the frame that first
// draws at a width keeps what it wrapped for the frames after it.
type wrappedText struct {
	width       int
	description string
	bodies      []string
}

// at is detail's long text wrapped for width: as it was, when it was wrapped
// for width before, and wrapped anew otherwise.
func (w *wrappedText) at(detail jira.IssueDetail, width int) *wrappedText {
	if w.width == width {
		return w
	}

	w.width, w.description = width, wrap(detail.Description, width)
	w.bodies = make([]string, len(detail.Comments))

	for index, comment := range detail.Comments {
		w.bodies[index] = wrap(sanitize.Text(comment.Body), width)
	}

	return w
}

// readView is what an issue's detail draws with beside its own read: the
// glyphs and styles, the keys it names, the clock its comments are aged by,
// and how many of the latest comments it shows.
type readView struct {
	kit           renderKit
	keys          keyMap
	now           time.Time
	commentsShown int
}

// readView is the issue detail's view of the rest of the interface.
func (m Model) readView() readView {
	return readView{
		kit: m.kit(), keys: m.keys, now: m.deps.now(),
		commentsShown: cmp.Or(m.cfg.UI.CommentsShown, defaultCommentsShown),
	}
}

// issuePeopleAndTags is the assignee and the issue's tags — labels, components,
// fix versions, and its parent — each line drawn only when the issue has it.
func issuePeopleAndTags(sty styles, detail jira.IssueDetail) []string {
	var lines []string

	if detail.Assignee != "" {
		lines = append(lines, sty.label.Render("assigned to "+detail.Assignee))
	}

	lines = tagLine(sty, lines, "labels", detail.Labels)
	lines = tagLine(sty, lines, "components", detail.Components)
	lines = tagLine(sty, lines, "fix versions", detail.FixVersions)

	if detail.Parent.Key != "" {
		lines = append(lines, sty.label.Render("parent "+detail.Parent.Key+" "+detail.Parent.Summary))
	}

	return lines
}

// tagLine adds a labeled, comma-joined line for a list of tags, or nothing when
// the list is empty.
func tagLine(sty styles, lines []string, name string, values []string) []string {
	if len(values) == 0 {
		return lines
	}

	return append(lines, sty.label.Render(name+" "+strings.Join(values, ", ")))
}

// issueRelations is the issue's subtasks and its links to other issues, each
// block drawn only when there is one.
func issueRelations(kit renderKit, detail jira.IssueDetail) []string {
	var lines []string

	if len(detail.Subtasks) > 0 {
		lines = append(lines, "", kit.styles.strong.Render("Subtasks"))
		for _, sub := range detail.Subtasks {
			lines = append(lines, kit.styles.label.Render("  "+sub.Key+" "+sub.Summary+kit.marks.separator+sub.Status))
		}
	}

	if len(detail.IssueLinks) > 0 {
		lines = append(lines, "", kit.styles.strong.Render("Links"))
		for _, link := range detail.IssueLinks {
			lines = append(lines, kit.styles.label.Render("  "+link.Relation+" "+link.Issue.Key+" "+
				link.Issue.Summary+kit.marks.separator+link.Issue.Status))
		}
	}

	return lines
}

// issuesBehavior is the Issues pane's behavior.
func issuesBehavior() behavior {
	// The rail is the list, its rows marked by how their issues' tasks stand.
	rail := func(m Model, rows int) string {
		return m.issues.render(m.kit(), rows, m.tasks.issueMarks(m.kit(), m.deps.now()))
	}

	return behavior{
		rail: rail, detail: Model.issueDetailView,
		// With the rail gone the list and the selected issue take turns: the
		// issue once it is being read, or when there is no list to pick from.
		narrow: func(m Model, rows int) string {
			if _, ok := m.issues.current(); !ok || m.issues.viewing {
				return m.issueDetailView(m.detailWidth())
			}

			return rail(m, rows)
		},
		keys:   func(m Model) []key.Binding { return liveKeys(m.issuesOffers()) },
		handle: Model.handleIssuesKey, pick: Model.pickIssue, move: Model.moveIssue,
		// refresh reads the list again, and the issue shown in full whether or not
		// it changed, so r retries a detail load that failed. An issue the selection has
		// only just reached is left to the read its rest will start.
		refresh: func(m Model) (Model, tea.Cmd) {
			m, list := m.relistingIssues()

			selected, ok := m.issues.current()
			if !ok {
				return m, list
			}

			m, detail := m.reloadDetail(selected.Key)

			return m, tea.Batch(list, detail)
		},
		loading: func(m Model) bool { return m.issues.read.Refreshing() || m.issues.paging },
		scroll:  func(m *Model) *int { return &m.detail.scroll },
		answers: []string{
			"change-status", "comment", "assign", "log-work", "start-work", "track-issue", actionOpenLink,
			actionCopyLink, "search-issues", "filter-issues", "switch-view", "load-more", actionRefresh,
		},
	}
}
