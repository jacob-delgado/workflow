// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/tui/quietinput"
)

// setupStage is where the first run's form is: a Huh form asking its
// questions, the check with Jira or Confluence, or the last look before the
// write.
type setupStage int

const (
	// stageJira asks where the file goes, Jira's address and its token.
	stageJira setupStage = iota
	// stageChecking asks Jira or Confluence who the token is, the dialog
	// asking nothing.
	stageChecking
	// stageFailed asks what to do about a check that did not pass.
	stageFailed
	// stageConfluence asks Confluence's address and its token.
	stageConfluence
	// stageRest asks for a webhook.
	stageRest
	// stageWrite is the last look before the file is written, from which
	// the write is sent.
	stageWrite
)

// Where Jira's form opens when it is asked again: on the address, its second
// group, or on the token, its third. Confluence's form, which asks no place
// first, opens a group sooner.
const (
	atAddress = iota + 1
	atToken
)

// checkedService is a service whose token the first run checks.
type checkedService int

// The services the first run checks a token with, in the order it asks.
const (
	checkingJira checkedService = iota
	checkingConfluence
)

// String names the service.
func (s checkedService) String() string {
	if s == checkingConfluence {
		return "Confluence"
	}

	return "Jira"
}

// failedChoice is a choice offered after a check that did not pass.
type failedChoice int

// The choices offered after a check that did not pass.
const (
	failedTypeAgain failedChoice = iota
	failedTypeAddress
	failedKeep
	failedLeaveOut
)

// label is the choice's row after service's check did not pass.
func (c failedChoice) label(service checkedService) string {
	return map[failedChoice]string{
		failedTypeAgain:   "Type the token again",
		failedTypeAddress: "Type the address again",
		failedKeep:        "Keep them anyway",
		failedLeaveOut:    "Leave " + service.String() + " out",
	}[c]
}

// setupAnswers is what the first run's forms are answered with, each bound
// to its Huh field. Every copy of the form shares it, as they share the Huh
// form that fills it in.
type setupAnswers struct {
	place       int
	address     string
	token       string
	failed      failedChoice
	wikiAddress string
	wikiToken   string
	webhook     string
}

// answers are the answers as the file takes them, without the spaces around
// what was typed.
func (a *setupAnswers) answers() setup.Answers {
	jira := config.Jira{BaseURL: strings.TrimSpace(a.address), Token: config.Secret(strings.TrimSpace(a.token))}
	wiki := config.Confluence{
		BaseURL: strings.TrimSpace(a.wikiAddress), Token: config.Secret(strings.TrimSpace(a.wikiToken)),
	}

	return setup.Answers{Jira: jira, Confluence: wiki, Webhook: config.Secret(strings.TrimSpace(a.webhook))}
}

// jiraLeftOut reports Jira's address left blank, which leaves Jira out.
func (a *setupAnswers) jiraLeftOut() bool {
	return strings.TrimSpace(a.address) == ""
}

// confluenceLeftOut reports Confluence's address left blank, which leaves
// Confluence out.
func (a *setupAnswers) confluenceLeftOut() bool {
	return strings.TrimSpace(a.wikiAddress) == ""
}

// leftOut reports service's address left blank.
func (a *setupAnswers) leftOut(service checkedService) bool {
	if service == checkingConfluence {
		return a.confluenceLeftOut()
	}

	return a.jiraLeftOut()
}

// forgetToken forgets the token typed for service, so it is typed again
// from blank.
func (a *setupAnswers) forgetToken(service checkedService) {
	if service == checkingConfluence {
		a.wikiToken = ""

		return
	}

	a.token = ""
}

// leaveOut forgets service's address and token.
func (a *setupAnswers) leaveOut(service checkedService) {
	a.forgetToken(service)

	if service == checkingConfluence {
		a.wikiAddress = ""

		return
	}

	a.address = ""
}

// jiraGroups ask where the file goes, then Jira's address, then its token,
// unless the address is left blank.
func (f setupForm) jiraGroups(kit renderKit) []*huh.Group {
	place := huh.NewSelect[int]().Title("Where should the file go?").
		Description("A repository's file applies across it; your home directory's, everywhere.").
		Options(f.placeOptions(kit)...).Value(&f.bound.place)
	address := quietinput.New("Jira's address, such as https://jira.example.com", "", &f.bound.address).
		Hinted("Blank leaves Jira out; the forge's issues are the tracker then.")
	token := quietinput.New("Your Jira personal access token", "", &f.bound.token).Secret().
		Hinted("Masked as it is typed. It is checked with Jira before it is kept.")

	return []*huh.Group{huh.NewGroup(place), huh.NewGroup(address), huh.NewGroup(token).WithHideFunc(f.bound.jiraLeftOut)}
}

// confluenceGroups ask Confluence's address, then its token, unless the
// address is left blank.
func (f setupForm) confluenceGroups() []*huh.Group {
	address := quietinput.New("Confluence's address, such as https://wiki.example.com", "", &f.bound.wikiAddress).
		Hinted("Blank leaves Confluence out; workflow reads no pages then.")
	token := quietinput.New("Your Confluence personal access token", "", &f.bound.wikiToken).Secret().
		Hinted("Masked as it is typed. It is checked with Confluence before it is kept.")

	return []*huh.Group{huh.NewGroup(address), huh.NewGroup(token).WithHideFunc(f.bound.confluenceLeftOut)}
}

// reasking asks service's questions again, opened at Jira's address or token
// group, or at Confluence's, a group sooner, its form asking no place first.
func (f setupForm) reasking(m Model, service checkedService, at int) (Model, tea.Cmd) {
	if service == checkingConfluence {
		return f.asking(m, stageConfluence, at-atAddress, f.confluenceGroups()...)
	}

	return f.asking(m, stageJira, at, f.jiraGroups(m.kit())...)
}

// past asks what follows service's questions: Confluence's after Jira's, and
// the webhook after Confluence's.
func (f setupForm) past(m Model, service checkedService) (Model, tea.Cmd) {
	if service == checkingJira {
		return f.asking(m, stageConfluence, 0, f.confluenceGroups()...)
	}

	return f.asking(m, stageRest, 0, f.restGroups()...)
}

// placeOptions are the places the file may go, each with what sees it.
func (f setupForm) placeOptions(kit renderKit) []huh.Option[int] {
	width := 0
	for _, shown := range f.shown {
		width = max(width, len(shown))
	}

	options := make([]huh.Option[int], 0, len(f.offer.Places))
	for index, place := range f.offer.Places {
		row := fmt.Sprintf("%-*s", width, f.shown[index]) + kit.styles.label.Render("  "+placeSeenBy(place.Place))
		options = append(options, huh.NewOption(row, index))
	}

	return options
}

// placeSeenBy is what sees a file put in place.
func placeSeenBy(place setup.Place) string {
	if place == setup.Home {
		return "your home directory"
	}

	return "this repository"
}

// failedGroups ask what to do about a check that did not pass: an address
// that is no address is typed again or left out, never kept.
func (f setupForm) failedGroups() []*huh.Group {
	choices := []failedChoice{failedTypeAgain, failedKeep, failedLeaveOut}
	if !setup.Keepable(f.checkErr) {
		choices = []failedChoice{failedTypeAddress, failedLeaveOut}
	}

	options := make([]huh.Option[failedChoice], 0, len(choices))
	for _, choice := range choices {
		options = append(options, huh.NewOption(choice.label(f.checking), choice))
	}

	f.bound.failed = choices[0]
	chosen := huh.NewSelect[failedChoice]().Title("The " + f.checking.String() + " check did not pass").
		Options(options...).Value(&f.bound.failed)

	return []*huh.Group{huh.NewGroup(chosen)}
}

// restGroups ask for a webhook. Where the token is kept is not asked: the
// keychain keeps it wherever there is one, and the file where there is none.
func (f setupForm) restGroups() []*huh.Group {
	webhook := quietinput.New("A Slack incoming webhook URL", "", &f.bound.webhook).Secret().
		Hinted("Masked as it is typed, and saved unchecked: a webhook cannot be checked without " +
			"posting. Blank posts with your Slack user token; run `workflow slack login` for it.")

	return []*huh.Group{huh.NewGroup(webhook)}
}

// asking is the form asking groups, at stage, opened on the group at, and
// the command that starts it: drawn in the dialog or, with accessible forms
// on, handed to the prompts.
func (f setupForm) asking(m Model, stage setupStage, at int, groups ...*huh.Group) (Model, tea.Cmd) {
	form, start := newHuhForm(m.kit(), huhKeys(m.keys, "apply"), m.dialogColumns(setupWidth), m.detailRows(), groups...)
	f.stage, f.form, f.first = stage, form, form.GetFocusedField()
	f.send, f.promptsErr = f.send.Cleared(), nil

	for range at {
		start = tea.Batch(start, form.NextGroup())
	}

	m.overlay = f

	opened := f.opened

	return m, m.startForm(form, start, func(err error) tea.Msg {
		return setupAnswered{opened: opened, form: form, err: err}
	})
}

// setupAnswered is a form of the first run's answered, or, asked as prompts,
// the error that stopped them, for the dialog opened in round opened.
type setupAnswered struct {
	opened int
	form   *huh.Form
	err    error
}

var _ applier = setupAnswered{}

// apply moves the first run on from the form answered, or says why its
// prompts stopped, above the form left to be answered in the dialog. A form
// whose dialog has closed since, or which another has replaced in it, moves
// nothing.
func (msg setupAnswered) apply(m Model) (Model, tea.Cmd) {
	form, open := answerFor[setupForm](m, msg.opened)
	if !open || form.form != msg.form {
		return m, nil
	}

	if msg.err != nil {
		answerInPlace(msg.form, setupAnswered{opened: msg.opened, form: msg.form})
		form.promptsErr = msg.err
		m.overlay = form

		return m, nil
	}

	return form.answered(m)
}

// answered moves on from the form just answered: Jira's and Confluence's
// each to its check, unless it was left out; the failed check's to what was
// chosen; and the rest's, the only other form, to the last look.
func (f setupForm) answered(m Model) (Model, tea.Cmd) {
	if f.stage == stageJira {
		return f.answeredService(m, checkingJira)
	}

	if f.stage == stageConfluence {
		return f.answeredService(m, checkingConfluence)
	}

	if f.stage == stageFailed {
		return f.afterFailedCheck(m)
	}

	f.stage, f.promptsErr = stageWrite, nil
	m.overlay = f

	return m, nil
}

// answeredService moves on from service's questions: past them, unless its
// address was given, to its check.
func (f setupForm) answeredService(m Model, service checkedService) (Model, tea.Cmd) {
	f = f.withWho(service, "")

	if f.bound.leftOut(service) {
		return f.past(m, service)
	}

	return f.check(m, service)
}

// afterFailedCheck types the token, from blank, or the address again, keeps
// the answers unchecked, or leaves the service out, as chosen.
func (f setupForm) afterFailedCheck(m Model) (Model, tea.Cmd) {
	if f.bound.failed == failedTypeAgain {
		f.bound.forgetToken(f.checking)

		return f.reasking(m, f.checking, atToken)
	}

	if f.bound.failed == failedTypeAddress {
		return f.reasking(m, f.checking, atAddress)
	}

	if f.bound.failed == failedLeaveOut {
		f.bound.leaveOut(f.checking)
	}

	return f.past(m, f.checking)
}

// back goes to the question before: a group back within a form, or to the
// form before it; and from the first question, it cancels the first run.
func (f setupForm) back(m Model) (Model, tea.Cmd) {
	switch {
	case f.stage == stageWrite:
		groups := f.restGroups()

		return f.asking(m, stageRest, len(groups)-1, groups...)
	case f.form.GetFocusedField() != f.first:
		return m, f.form.PrevGroup()
	case f.stage == stageJira:
		return m.closeOverlay(), nil
	case f.stage == stageFailed:
		return f.reasking(m, f.checking, atToken)
	case f.stage == stageConfluence:
		return f.backTo(m, checkingJira)
	}

	return f.backTo(m, checkingConfluence)
}

// backTo asks service's questions again from the last one answered: its
// token, or its address where it was left out.
func (f setupForm) backTo(m Model, service checkedService) (Model, tea.Cmd) {
	if f.bound.leftOut(service) {
		return f.reasking(m, service, atAddress)
	}

	return f.reasking(m, service, atToken)
}
