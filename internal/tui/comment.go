// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/tui/send"
)

// errEmptyComment turns back a comment saved empty: guidance, not a failure.
var errEmptyComment = errors.New("nothing to post: the comment was empty")

// commentHelp is what the editor shows below a comment being written. Its last
// sentence names which markup the text is read as, which depends on whether the
// instance is configured to rewrite a Markdown comment before posting it.
const (
	commentHelpWiki = "Write the comment above this line. Save and quit to take it back to the\n" +
		"comment you are writing; it is shown to you before it is posted.\n" +
		"Jira's own markup works here."
	commentHelpMarkdown = "Write the comment above this line. Save and quit to take it back to the\n" +
		"comment you are writing; it is shown to you before it is posted.\n" +
		"Markdown works here; it is converted to Jira's markup when posted."
	commentHelpForge = "Write the comment above this line. Save and quit to take it back to the\n" +
		"comment you are writing; it is shown to you before it is posted.\n" +
		"Markdown works here; the forge renders it."
)

// commentHelp is the editor guidance for the markup a comment is written in.
func commentHelp(markup loop.CommentMarkup) string {
	switch markup {
	case loop.MarkupJiraMarkdown:
		return commentHelpMarkdown
	case loop.MarkupForgeMarkdown:
		return commentHelpForge
	case loop.MarkupWiki:
		return commentHelpWiki
	}

	return commentHelpWiki
}

// commentPreview is a comment about to be posted, shown for a last look:
// nothing outward facing is sent without one. It holds the composer it was
// opened from, so esc goes back to the draft as it was, and the comment is the
// composer's text: post sends what the tracker stores of it, and the preview
// shows that with any terminal control neutralized, as every text the screen
// draws is.
type commentPreview struct {
	composer commentComposer
	// opened is the round the preview opened in, which its post carries back.
	opened int
	send   send.State
}

var _ sender[commentPreview] = commentPreview{}

// stored is the comment as its tracker will store it: what the preview shows
// and what post sends, so the two differ only where the screen must not draw a
// control the text holds.
func (p commentPreview) stored() string {
	return p.composer.markup.Stored(p.composer.text.Value())
}

// view shows the comment as it will be stored, its outcome pinned under the
// title so a long refusal is seen rather than clipped below the fold.
func (p commentPreview) view(kit renderKit, width, _ int) (string, string) {
	lines := kit.pinnedSend(p.send, "posting", width)
	issue := p.composer.issue
	lines = append(lines, shownKey(issue.Key)+" "+issue.Summary, "", wrap(sanitize.Text(p.stored()), width))

	return "Comment on " + shownKey(issue.Key), strings.Join(lines, "\n")
}

// footer offers posting, or going back to the draft.
func (p commentPreview) footer(keys keyMap) []key.Binding {
	if p.send.InFlight() {
		return []key.Binding{keys.interrupt}
	}

	return []key.Binding{relabel(keys.confirm, "post"), relabel(keys.closeOverlay, escBack)}
}

// handleKey answers a key while the comment is previewed.
func (p commentPreview) handleKey(m Model, msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch {
	case p.send.InFlight():
		return m, nil
	case key.Matches(msg, m.keys.closeOverlay):
		m.overlay = p.composer

		return m, nil
	case key.Matches(msg, m.keys.confirm):
		return p.post(m)
	default:
		return m, nil
	}
}

// which names the comment preview.
func (commentPreview) which() overlayKind { return overlayCommentPreview }

// openedAs is the round the preview opened in, which its post carries back.
func (p commentPreview) openedAs() int { return p.opened }

// sent is the comment's post.
func (p commentPreview) sent() send.State { return p.send }

// withSend is the preview with its post as state.
func (p commentPreview) withSend(state send.State) commentPreview {
	p.send = state

	return p
}

// post sends the comment. handleKey takes no key while a post is out, so
// Sent always sends.
func (p commentPreview) post(m Model) (Model, tea.Cmd) {
	issueKey := p.composer.issue.Key
	if m.dryRun {
		m.commentDrafts = m.commentDrafts.keeping(issueKey, p.composer.text.Value())

		return m.closeOverlay().noticed("dry run: would comment on " + shownKey(issueKey)), nil
	}

	p.send, _ = p.send.Sent()
	m.overlay = p
	ctx, comment, text, opened := m.session, m.deps.Jira.Comment, p.stored(), p.opened

	return m, func() tea.Msg {
		_, err := comment(ctx, issueKey, text)

		return commentPosted{opened: opened, issueKey: issueKey, err: err}
	}
}

// commentPosted reports how posting a comment went, for the preview opened
// as opened.
type commentPosted struct {
	opened   int
	issueKey jira.Key
	err      error
}

var _ applier = commentPosted{}

// apply closes the preview once the comment is posted and reads the issue again
// to show it, or keeps the preview open with Jira's reason.
func (msg commentPosted) apply(m Model) (Model, tea.Cmd) {
	m, _, done := answered[commentPreview](m, msg.opened, msg.err)
	if !done {
		return m, nil
	}

	m.commentDrafts = m.commentDrafts.keeping(msg.issueKey, "")
	m = m.closeOverlay().noticed(m.marks.done + " commented on " + shownKey(msg.issueKey))

	return m.reloadDetail(msg.issueKey)
}

// comments draws the most recent comments, oldest of them first, each line
// wrapped to width: their bodies, as bodies holds each wrapped already.
func (v readView) comments(detail jira.IssueDetail, bodies []string, width int) []string {
	if detail.CommentTotal == 0 {
		return nil
	}

	first := max(0, len(detail.Comments)-v.commentsShown)
	heading := fmt.Sprintf("Comments %s of %s", strconv.Itoa(len(detail.Comments)-first),
		strconv.Itoa(detail.CommentTotal))
	lines := []string{"", wrap(v.kit.styles.strong.Render(heading), width)}

	for index, comment := range detail.Comments[first:] {
		said := sanitize.Line(comment.Author) + v.kit.marks.separator + age(v.now, comment.Created)
		lines = append(lines, "", wrap(v.kit.styles.label.Render(said), width), bodies[first+index])
	}

	return lines
}
