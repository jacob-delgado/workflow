// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/tui/layout"
	"github.com/jacob-delgado/workflow/internal/tui/send"
)

// setupTitle heads the first run's form.
const setupTitle = "Set up workflow"

// setupWidth is the columns the first run's dialog would like: room for a
// question's hint on a line or two, and for Jira's address.
const setupWidth = 76

// setupForm is the first run's form, a dialog of Huh forms: where the file
// goes, Jira's address and token; the check with Jira, and what to do if it
// did not pass; Confluence's address and token, checked as Jira's are; a
// messaging webhook; then a last look, the file written, and workflow
// reopened with it.
type setupForm struct {
	// opened is the round the form opened in, which each form it asks and
	// its write carry back, so they land in no form opened after.
	opened int
	offer  setup.Offer
	shown  []string
	stage  setupStage
	// form is the Huh form asking now, and first its first field, from which
	// esc leaves the form rather than going back a question in it.
	form  *huh.Form
	first huh.Field
	bound *setupAnswers
	// checking is the service whose token is checked now, or was last;
	// who and wikiWho are whom Jira's and Confluence's tokens authenticate
	// as, once their checks passed, and checkErr is why the last did not
	// pass.
	checking checkedService
	who      string
	wikiWho  string
	checkErr error
	// promptsErr is why the prompts asking the form now stopped, said until
	// another form asks or the last look opens; send is the file's write,
	// sent from the last look, whose refusal it holds there.
	promptsErr error
	send       send.State
}

var (
	_ sender[setupForm] = setupForm{}
	_ pasteable         = setupForm{}
	_ relaying          = setupForm{}
	_ floating          = setupForm{}
	_ waiting           = setupForm{}
)

// offersSetup reports a session with no configuration file that can set one
// up.
func (m Model) offersSetup() bool {
	return errors.Is(m.loadErr, config.ErrNotFound) && m.deps.Settings.Setup.Write != nil
}

// setupShown reports the no-file screen on view, where enter sets one up.
func (m Model) setupShown() bool {
	_, selected := m.issues.current()

	return m.offersSetup() && (m.issues.read.Err() != nil || !selected)
}

// openSetup opens the first run's form on its first question.
func (m Model) openSetup() (Model, tea.Cmd) {
	offer := m.deps.Settings.Setup.Offer()

	shown := make([]string, 0, len(offer.Places))
	for _, place := range offer.Places {
		shown = append(shown, shownDir(m.deps, place.Path))
	}

	m, opened := m.nextRound()
	form := setupForm{opened: opened, offer: offer, shown: shown, bound: &setupAnswers{}}

	return form.asking(m, stageJira, 0, form.jiraGroups(m.kit())...)
}

// wants is the dialog as wide as setupWidth, where the screen has room, and
// as tall as what it asks now at that width.
func (f setupForm) wants(kit renderKit, most layout.Size) layout.Size {
	width := min(setupWidth, most.Width+dialogFrameColumns)
	_, body := f.view(kit, width-dialogFrameColumns, most.Height)

	return layout.Size{Width: width, Height: lipgloss.Height(body) + dialogFrameRows}
}

// view draws the answers given so far, the form asking now, and how the
// check or the write is going.
func (f setupForm) view(kit renderKit, width, _ int) (string, string) {
	lines := []string{"No " + config.FileName + " applies here. Leave a question blank to skip it.", ""}
	if answered := f.answeredRows(kit); len(answered) > 0 {
		lines = append(append(lines, answered...), "")
	}

	lines = append(append(lines, f.asked(kit)...), f.outcome(kit, width)...)

	return setupTitle, wrap(strings.Join(lines, "\n"), width)
}

// answeredRows is a row for each answer a form before this one was given.
func (f setupForm) answeredRows(kit renderKit) []string {
	if f.stage == stageJira {
		return nil
	}

	answers := f.bound.answers()
	rows := append([]string{answeredRow(kit, "File", f.shown[f.bound.place])},
		serviceRows(kit, "Jira", answers.Jira.BaseURL, f.who)...)

	if f.answeredConfluence() {
		rows = append(rows, serviceRows(kit, "Confluence", answers.Confluence.BaseURL, f.wikiWho)...)
	}

	if f.stage != stageWrite {
		return rows
	}

	if !f.bound.jiraLeftOut() || !f.bound.confluenceLeftOut() {
		rows = append(rows, answeredRow(kit, "Token", f.tokenKept()))
	}

	return append(rows, answeredRow(kit, "Slack", orSkipped(webhookShown(answers.Webhook))))
}

// answeredConfluence reports Confluence's questions answered: its check
// under way or failed, or a question after it asked.
func (f setupForm) answeredConfluence() bool {
	checked := f.checking == checkingConfluence && (f.stage == stageChecking || f.stage == stageFailed)

	return checked || f.stage == stageRest || f.stage == stageWrite
}

// serviceRows are a service's answered address, and whom its token
// authenticates as, once its check passed.
func serviceRows(kit renderKit, label, address, who string) []string {
	rows := []string{answeredRow(kit, label, orSkipped(address))}
	if who != "" {
		rows = append(rows, answeredRow(kit, "", kit.marks.done+" authenticates as "+who))
	}

	return rows
}

// tokenKept says where the token will be kept: in the file where there is
// no keychain, and in the keychain everywhere else.
func (f setupForm) tokenKept() string {
	if f.offer.Credentials == config.CredentialStoreFiles {
		return "in the file"
	}

	return "in your keychain"
}

// webhookShown is a webhook as the form shows it: never its address, which
// is its credential.
func webhookShown(webhook config.Secret) string {
	if webhook == "" {
		return ""
	}

	return "a webhook"
}

// answeredRow is one answered question: its label, faint, as wide as the
// widest, Confluence's, and the answer.
func answeredRow(kit renderKit, label, value string) string {
	return kit.styles.label.Render(fmt.Sprintf("%-11s", label)) + value
}

// orSkipped is an answer, or that it was skipped.
func orSkipped(answer string) string {
	if answer == "" {
		return "(skipped)"
	}

	return answer
}

// asked is what the dialog asks now: the last look before the write, why
// the check did not pass above what to do about it, or the form asking.
// While the check runs it asks nothing.
func (f setupForm) asked(kit renderKit) []string {
	if f.stage == stageChecking {
		return nil
	}

	if f.stage == stageWrite {
		return []string{
			kit.styles.strong.Render("Write " + f.shown[f.bound.place] + "?"),
			kit.styles.label.Render("Then workflow reopens here with it."),
		}
	}

	if f.stage == stageFailed {
		return []string{kit.failureLine(f.checkErr), "", f.form.View()}
	}

	return []string{f.form.View()}
}

// outcome is how the check or the write is going, or why the prompts
// stopped.
func (f setupForm) outcome(kit renderKit, width int) []string {
	if f.stage == stageChecking {
		return []string{"", kit.turned + " checking the token with " + f.checking.String() + kit.marks.ellipsis}
	}

	if f.promptsErr != nil {
		return append([]string{""}, kit.pinnedProblem(f.promptsErr, width)...)
	}

	if outcome := kit.pinnedSend(f.send, "writing", width); outcome != nil {
		return append([]string{""}, outcome...)
	}

	return nil
}

// waits reports a token's check under way, whose mark turns as it waits.
func (f setupForm) waits() bool {
	return f.stage == stageChecking
}

// footer offers what the form asking now answers, or the last look's write.
func (f setupForm) footer(keys keyMap) []key.Binding {
	switch {
	case f.send.InFlight() || f.stage == stageChecking:
		return []key.Binding{keys.interrupt}
	case f.stage == stageWrite:
		return []key.Binding{relabel(keys.confirm, "write"), relabel(keys.closeOverlay, escBack)}
	}

	return append(formKeys(f.form), f.leave(keys))
}

// leave is esc: back to the question before, or cancel at the first.
func (f setupForm) leave(keys keyMap) key.Binding {
	if f.stage == stageJira && f.form.GetFocusedField() == f.first {
		return relabel(keys.closeOverlay, escCancel)
	}

	return relabel(keys.closeOverlay, escBack)
}

// asksNothing reports a dialog with no form asking: the check under way, or
// the last look, from which the write is sent.
func (f setupForm) asksNothing() bool {
	return f.stage == stageChecking || f.stage == stageWrite
}

// pasted types a paste into the field asked for now, as typing it would.
func (f setupForm) pasted(m Model, paste tea.PasteMsg) (Model, tea.Cmd) {
	if f.asksNothing() {
		return m, nil
	}

	return f.relay(m, paste)
}

// relay hands a message to the form asking now.
func (f setupForm) relay(m Model, msg tea.Msg) (Model, tea.Cmd) {
	return m, relayToForm(f.form, msg)
}

// resized fits the form asking now to the dialog at the screen's new size.
func (f setupForm) resized(m Model) (Model, tea.Cmd) {
	return m, fitForm(f.form, m.dialogColumns(setupWidth), m.detailRows())
}

// handleKey answers a key while the dialog has the keyboard: esc goes back,
// every other key is the form's, and on the last look enter writes and
// previous-field goes back to the question before, as esc does.
func (f setupForm) handleKey(m Model, msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch {
	case f.stage == stageChecking || f.send.InFlight():
		return m, nil
	case key.Matches(msg, m.keys.closeOverlay):
		return f.back(m)
	case f.stage != stageWrite:
		return f.relay(m, msg)
	case key.Matches(msg, m.keys.confirm):
		return f.write(m)
	case key.Matches(msg, m.keys.prevField):
		return f.back(m)
	}

	return m, nil
}

// which names the setup form.
func (setupForm) which() overlayKind { return overlaySetupForm }

// openedAs is the round the form opened in.
func (f setupForm) openedAs() int { return f.opened }

// sent is the file's write.
func (f setupForm) sent() send.State { return f.send }

// withSend is the form with the file's write as state.
func (f setupForm) withSend(state send.State) setupForm {
	f.send = state

	return f
}

// check asks service who the token typed for it is, off the update loop, its
// mark turning as it waits.
func (f setupForm) check(m Model, service checkedService) (Model, tea.Cmd) {
	f.stage, f.checkErr, f.checking = stageChecking, nil, service
	m.overlay = f
	ctx, seam, answers := m.session, m.deps.Settings.Setup, f.bound.answers()

	return m, func() tea.Msg {
		who, err := checkAnswered(ctx, seam, answers, service)

		return setupChecked{who: who, err: err}
	}
}

// checkAnswered asks service through seam, under ctx, who the token answered
// for it authenticates as.
func checkAnswered(
	ctx context.Context, seam seams.Setup, answers setup.Answers, service checkedService,
) (string, error) {
	if service == checkingConfluence {
		return seam.CheckConfluence(ctx, answers.Confluence)
	}

	return seam.Check(ctx, answers.Jira)
}

// withWho is the form knowing whom service's token authenticates as.
func (f setupForm) withWho(service checkedService, who string) setupForm {
	if service == checkingConfluence {
		f.wikiWho = who
	} else {
		f.who = who
	}

	return f
}

// setupChecked is whom the token authenticates as, or why the service did
// not say.
type setupChecked struct {
	who string
	err error
}

var _ applier = setupChecked{}

// apply moves the form on past the token, or to what to do about a check
// that did not pass.
func (msg setupChecked) apply(m Model) (Model, tea.Cmd) {
	form, open := m.overlay.(setupForm)
	if !open || form.stage != stageChecking {
		return m, nil
	}

	if msg.err != nil {
		form.checkErr = msg.err

		return form.asking(m, stageFailed, 0, form.failedGroups()...)
	}

	return form.withWho(form.checking, msg.who).past(m, form.checking)
}

// write writes the file, off the update loop, or under a dry run says it
// would have.
func (f setupForm) write(m Model) (Model, tea.Cmd) {
	if m.dryRun {
		return m.closeOverlay().noticed("dry run: would write " + f.shown[f.bound.place]), nil
	}

	f.send, _ = f.send.Sent()
	m.overlay = f
	ctx, write, opened := m.session, m.deps.Settings.Setup.Write, f.opened
	request := setup.Request{Place: f.offer.Places[f.bound.place].Place, Answers: f.bound.answers()}

	return m, func() tea.Msg {
		written, err := write(ctx, request)

		return setupWritten{opened: opened, written: written, err: err}
	}
}

// setupWritten is the file a first run wrote, or why it did not, for the form
// opened in round opened.
type setupWritten struct {
	opened  int
	written setup.Written
	err     error
}

var _ applier = setupWritten{}

// apply reopens workflow with the file written, or keeps the form that wrote
// open with why it was not. A late answer, its form no longer the one open,
// changes nothing; none arrives, since the form takes no key but ctrl+c,
// which quits, while its write is out.
func (msg setupWritten) apply(m Model) (Model, tea.Cmd) {
	m, _, done := answered[setupForm](m, msg.opened, msg.err)
	if !done {
		return m, nil
	}

	return m.reopenWith(reopening{path: msg.written.Path, firstRun: true, notIgnored: msg.written.NotIgnored})
}
