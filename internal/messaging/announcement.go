// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package messaging

import (
	"net/url"
	"strings"
	"unicode"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// Moment is the point in a change's life an announcement marks.
type Moment int

const (
	// MomentReady is the default: the change is open and ready for review.
	MomentReady Moment = iota
	// MomentMerged is that the change has merged.
	MomentMerged
)

// Announcement is the message telling a channel where a change stands.
type Announcement struct {
	Author           string
	PullRequestURL   string
	PullRequestTitle string
	IssueKey         string
	IssueSummary     string
	IssueURL         string
	// Noun is what the forge calls the change — "pull request" or "merge
	// request". Empty defaults to "pull request".
	Noun string
	// Moment is what the message marks: ready for review, or merged. The zero
	// value is ready for review.
	Moment Moment
	// Kind is the service the message is rendered for: it decides the link markup
	// — Slack's <url|text>, Markdown's [text](url), or a bare URL — and the
	// escaping. Empty renders for Slack.
	Kind config.MessagingKind
	// Template shapes the ready-for-review Slack message from named placeholders —
	// {author}, {noun}, {title}, {url}, {key}, {summary}, {issue_url} — for a team
	// with a house style. Empty, for any other moment, or for a non-Slack kind,
	// uses the built-in text.
	Template string
}

// markup renders a link and escapes text the way one messaging service reads
// it. Slack uses its own mrkdwn (<url|text>) and must escape &, < and >;
// Discord uses Markdown links and reads those characters literally; Teams uses
// Markdown links too, but reads a subset of HTML in a message's text, links
// and images among it, so it escapes & and < as HTML as well; a plain webhook
// shows a bare URL.
type markup struct {
	link   func(url, title string) string
	escape func(string) string
}

// markupFor is the markup for kind. An empty or unknown kind renders for Slack.
func markupFor(kind config.MessagingKind) markup {
	switch kind {
	case config.KindTeams:
		return markup{link: markdownLink(teamsEscape), escape: teamsEscape}
	case config.KindDiscord:
		return markup{link: markdownLink(sanitize.EscapeMarkdown), escape: sanitize.EscapeMarkdown}
	case config.KindWebhook:
		return markup{link: plainLink, escape: breakMentions}
	case config.KindSlack:
		return slackMarkup()
	default:
		return slackMarkup()
	}
}

// slackMarkup renders Slack mrkdwn: a <url|text> link with every value escaped
// so a hostile title cannot inject markup or ping the whole channel.
func slackMarkup() markup {
	return markup{
		link:   func(url, title string) string { return "<" + slackEscape(url) + "|" + slackEscape(title) + ">" },
		escape: slackEscape,
	}
}

// markdownLink renders a Markdown link, for Teams and Discord, with the title
// escaped by escape. Both halves come from the forge and are anyone's to
// write, so the title is escaped and the URL has its ")" percent-encoded,
// closing the two ways a value could otherwise end the link early and inject
// its own markup. A URL that is not http(s) — a scheme the forge should never
// return — is dropped to the escaped title alone rather than trusted as a
// link target.
func markdownLink(escape func(string) string) func(url, title string) string {
	return func(url, title string) string {
		if !isWebURL(url) {
			return escape(title)
		}

		return "[" + escape(title) + "](" + strings.ReplaceAll(url, ")", "%29") + ")"
	}
}

// teamsEscape writes text so Teams shows it as written: & and < as HTML
// entities first, so no tag opens, then Markdown's markup escaped, > among
// it. The entities hold none of Markdown's markup, so the second escape
// leaves them whole.
func teamsEscape(text string) string {
	return sanitize.EscapeMarkdown(htmlEscape(text))
}

// htmlEscape writes & and < as HTML entities, which is all it takes for HTML
// to open no tag and read no entity of the text's own; > alone opens nothing.
func htmlEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(text)
}

// plainLink renders the title, its mentions broken, followed by its bare URL,
// for a plain webhook that reads no markup but will usually auto-link a URL of
// its own accord.
func plainLink(url, title string) string {
	return breakMentions(title) + " " + url
}

// zeroWidthJoiner is the invisible character breakMentions puts inside a
// mention, which no service reads as part of one.
const zeroWidthJoiner = '\u200d'

// breakMentions is the plain webhook kind's escape. Such a webhook reads no
// markup, but the services one usually feeds — Mattermost, Rocket.Chat and
// their like — read @channel, @here, @all or a name at the start of a word as
// a mention, and some read Slack's <!channel> and <@id> too, so a value anyone
// can write could ping a whole channel. Each such @ is followed, and each <!
// or <@ split, by a zero-width joiner, which shows nothing but leaves no
// mention to read. An @ inside a word, as an address has, mentions no one
// and is kept as written. Underscores before an @ do not make it one inside
// a word, since Mattermost trims them from the front of a word, so _@channel
// is @channel to it: the @ is inside a word only where a letter or a digit
// comes before those underscores.
func breakMentions(text string) string {
	var broken strings.Builder

	previous := ' '
	insideWord := false

	for _, character := range text {
		sigil := character == '@' || character == '!'
		if sigil && previous == '<' {
			broken.WriteRune(zeroWidthJoiner)
		}

		broken.WriteRune(character)

		if character == '@' && !insideWord {
			broken.WriteRune(zeroWidthJoiner)
		}

		insideWord = letterOrDigit(character) || (character == '_' && insideWord)
		previous = character
	}

	return broken.String()
}

// letterOrDigit reports a letter or a digit, after which, and after any
// underscores following it, an @ is inside a word.
func letterOrDigit(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsDigit(character)
}

// isWebURL reports whether raw is an absolute http or https URL with a host —
// the only shape safe to place in a Markdown link target.
func isWebURL(raw string) bool {
	parsed, err := url.Parse(raw)

	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// Text is the announcement rendered for its kind. Every substituted value is
// escaped for the kind's markup — Slack mrkdwn, Markdown for Discord, and
// Markdown and HTML for Teams — and a plain webhook, which reads no markup,
// takes it as written but for its mentions, which are broken: a title is
// anyone's to write, and unescaped, "<!channel>" in one pings a whole Slack
// channel, "@channel" a whole Mattermost one, "<img>" loads an image in
// Teams, and a ">" ends a link early.
func (a Announcement) Text() string {
	renderer := markupFor(a.Kind)

	// The template is Slack mrkdwn, so it shapes a Slack announcement only.
	if a.Template != "" && a.Moment == MomentReady && (a.Kind == "" || a.Kind == config.KindSlack) {
		return a.rendered(renderer)
	}

	return a.defaultText(renderer)
}

// rendered fills the configured Slack template. Every value is escaped so a
// value anyone can write cannot break out of the template, while the template's
// own characters — the team's markup — pass through as written.
func (a Announcement) rendered(renderer markup) string {
	return strings.NewReplacer(
		"{author}", renderer.escape(a.Author),
		"{noun}", renderer.escape(a.noun()),
		"{title}", renderer.escape(a.PullRequestTitle),
		"{url}", renderer.escape(a.PullRequestURL),
		"{key}", renderer.escape(a.IssueKey),
		"{summary}", renderer.escape(a.IssueSummary),
		"{issue_url}", renderer.escape(a.IssueURL),
	).Replace(a.Template)
}

// defaultText is the built-in announcement: the moment's lead sentence, linked,
// and the issue it is for, linked where there is a link.
func (a Announcement) defaultText(renderer markup) string {
	lead := a.lead(renderer, renderer.link(a.PullRequestURL, a.PullRequestTitle))
	if a.IssueKey == "" {
		return lead
	}

	issue := renderer.escape(a.IssueKey)
	if a.IssueURL != "" {
		issue = renderer.link(a.IssueURL, a.IssueKey)
	}

	return lead + "\n" + issue + " " + renderer.escape(a.IssueSummary)
}

// lead is the moment's opening sentence: what happened to the change, linked.
func (a Announcement) lead(renderer markup, link string) string {
	switch a.Moment {
	case MomentMerged:
		if a.Author != "" {
			return renderer.escape(a.Author) + " merged a " + a.noun() + ": " + link
		}

		return "A " + a.noun() + " merged: " + link
	case MomentReady:
	}

	if a.Author != "" {
		return renderer.escape(a.Author) + " opened a " + a.noun() + ": " + link
	}

	return "A " + a.noun() + " is ready for review: " + link
}

// noun is what the forge calls the change, defaulting to "pull request".
func (a Announcement) noun() string {
	if a.Noun == "" {
		return "pull request"
	}

	return a.Noun
}

// slackEscape writes text so Slack shows it rather than reading it as markup:
// the three characters its formatting uses, and nothing else.
func slackEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}
