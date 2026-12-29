// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/jacob-delgado/workflow/internal/codeowners"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/tui/latest"
	"github.com/jacob-delgado/workflow/internal/tui/send"
)

// peopleTitle titles the People and groups overlay.
const peopleTitle = "People and groups"

// peopleTab is which half of People and groups is shown.
type peopleTab int

const (
	// tabPeople is whom each forge owner is on Slack.
	tabPeople peopleTab = iota
	// tabGroups is which user groups the repository tags.
	tabGroups
)

// other is the tab the next-field key shows from t.
func (t peopleTab) other() peopleTab {
	return map[peopleTab]peopleTab{tabPeople: tabGroups, tabGroups: tabPeople}[t]
}

// person is a forge owner as People and groups lists them: whether they are a
// team (org/team, a GitLab group), which links to a user group rather than a
// person; and their stage, with what was decided once they are decided. Built
// only by notAskedYet and decidedAs, so an owner not asked about yet holds no
// decision.
type person struct {
	owner string
	team  bool
	stage personStage
	link  loop.OwnerLink
}

// personStage is how far an owner People lists has got.
type personStage int

const (
	// personNotAsked is one of this branch's owners nobody has decided yet,
	// or a bare name decided as a person that the forge now knows as a team.
	personNotAsked personStage = iota
	// personDecided is an owner whose decision is kept.
	personDecided
)

// notAskedYet is owner, a team or a person, not asked about yet.
func notAskedYet(owner string, team bool) person {
	return person{owner: owner, team: team, stage: personNotAsked, link: loop.OwnerLink{}}
}

// decidedAs is the owner link decided, as it was decided.
func decidedAs(link loop.OwnerLink) person {
	return person{owner: link.Owner(), team: link.Team(), stage: personDecided, link: link}
}

// peopleOverlay manages what the announcements tag: whom each forge owner is
// on Slack, and which user groups this repository tags. Its writes are saved
// at once, one at a time, and a refusal stays pinned under its title until
// the next one.
type peopleOverlay struct {
	tab peopleTab
	// listed is everyone the read begun last found, and people what the
	// tab lists of them, the cursor on one.
	listed latest.Read[[]person]
	people pickList[person]
	// channel is the channel a post goes to by default, whose members a
	// person is linked to.
	channel string
	members directory
	groups  directory
	// chosen is the repository's groups, each change saved at once, and
	// choices every group that can be chosen: Slack's, then any of the
	// repository's Slack no longer lists. Until the repository's are read,
	// and while they cannot be, nothing is changed, since a save replaces
	// the whole list.
	chosen      []loop.SlackTarget
	repoReading bool
	repoErr     error
	choices     pickList[loop.SlackTarget]
	// send is the write out, or the refusal of the last one.
	send send.State
	// opened is the round this one opened in, so a read or save started
	// for it lands in it alone.
	opened int
}

var _ linksOwners = peopleOverlay{}

var (
	_ sender[peopleOverlay] = peopleOverlay{}
	_ linksOwners           = peopleOverlay{}
	_ steppable             = peopleOverlay{}
)

// managesPeople reports a store that keeps the associations, and can change
// them, as a dry run's cannot, and a Slack user token that can read the
// directory they are made from: the directory's seams may be bound where
// messaging posts some other way, and then only refuse.
func managesPeople(cfg config.Config, deps Deps) bool {
	return cfg.Messaging.Mode() == config.MessagingUser && deps.Store.OwnerLinks != nil &&
		deps.Store.LinkOwner != nil && deps.Messaging.ChannelMembers != nil
}

// openPeople opens People and groups and starts reading everything it shows.
func (m Model) openPeople() (Model, tea.Cmd) {
	var readPeople, readMembers, readGroups tea.Cmd

	m, opened := m.nextRound()
	people := peopleOverlay{repoReading: true, channel: defaultChannel(m.cfg), opened: opened}
	people, readPeople = people.readingPeople(m)
	people.members, readMembers = people.members.readingMembers(m.session, m.deps, people.channel, opened)
	people.groups, readGroups = people.groups.readingGroups(m.session, m.deps, opened)
	m.overlay = people

	return m, tea.Batch(readPeople, readRepoGroups(m.session, m.deps, opened), readMembers, readGroups)
}

// readingPeople is the overlay reading everyone it lists again, superseding
// any read of them still on its way, and the command that reads them.
func (p peopleOverlay) readingPeople(m Model) (peopleOverlay, tea.Cmd) {
	var round latest.Round

	p.listed, round = p.listed.Begin()

	return p, m.branch.readPeople(m.session, m.deps, p.opened, round)
}

// readPeople reads who was decided on this forge host, and the owners of this
// branch's changes, who may not have been asked about yet, for the overlay
// opened as opened, in round. The Slack workspace is read under ctx.
func (s branchState) readPeople(ctx context.Context, deps Deps, opened int, round latest.Round) tea.Cmd {
	owners := taggedOwnerSeams(deps)
	links, base, readWorkspace := deps.Store.OwnerLinks, s.checkedOut().BaseName(), deps.Messaging.Workspace

	return func() tea.Msg {
		var decided []loop.OwnerLink

		linksErr := inWorkspace(ctx, readWorkspace, func(workspace string) error {
			var err error

			decided, err = links(ctx, workspace)

			return err
		})
		found, ownersErr := loop.OwnersOf(ctx, owners, base)

		return peopleListed{
			opened: opened, round: round, people: peopleFrom(decided, found), err: errors.Join(linksErr, ownersErr),
		}
	}
}

// peopleFrom is everyone decided, then each owner of the changes not decided.
// A bare name decided as a person that the forge now knows as a group is
// listed as a team not asked about yet, so it can be linked to a user group.
func peopleFrom(decided []loop.OwnerLink, owners codeowners.Owners) []person {
	ownerTeam := func(owner string) bool {
		return slices.ContainsFunc(owners.Teams, func(team string) bool { return loop.SameOwner(team, owner) })
	}

	people := make([]person, 0, len(decided))
	for _, link := range decided {
		if link.Team() || !ownerTeam(link.Owner()) {
			people = append(people, decidedAs(link))

			continue
		}

		people = append(people, notAskedYet(link.Owner(), true))
	}

	for _, owner := range slices.Concat(owners.Users, owners.Teams) {
		if !slices.ContainsFunc(decided, func(link loop.OwnerLink) bool { return loop.SameOwner(link.Owner(), owner) }) {
			people = append(people, notAskedYet(owner, ownerTeam(owner)))
		}
	}

	return people
}

// peopleListed is everyone People lists, as the read begun in round found
// them, and why some could not be read.
type peopleListed struct {
	opened int
	round  latest.Round
	people []person
	err    error
}

var _ applier = peopleListed{}

// apply lists them, unless a later read of them has begun since: begun after
// a save, it would list them as they were before the next. A read that
// failed keeps everyone listed beside its failure.
func (msg peopleListed) apply(m Model) (Model, tea.Cmd) {
	open, isOpen := answerFor[peopleOverlay](m, msg.opened)
	if !isOpen {
		return m, nil
	}

	listed, taken := open.listed.Answered(msg.round, msg.people, msg.err)
	if !taken {
		return m, nil
	}

	open.listed = listed

	return m.withAnswered(open.relisted()), nil
}

// relisted lists everyone held, the selection held on the owner it was on,
// or, where they are no longer listed, on the one after.
func (p peopleOverlay) relisted() peopleOverlay {
	people, _ := p.listed.Value()

	selected := p.people.selected
	if was, listed := p.people.chosen(); listed {
		if index := slices.IndexFunc(people, func(row person) bool { return row.owner == was.owner }); index >= 0 {
			selected = index
		}
	}

	p.people = pickList[person]{items: people, selected: selected}.moved(0)

	return p
}

// view draws the refusal pinned under the title, the tabs, and the tab shown.
func (p peopleOverlay) view(kit renderKit, width, rows int) (string, string) {
	lines := kit.pinnedSend(p.send, "saving", width)
	lines = append(lines, p.tabs(kit), "")

	body := map[peopleTab]func(renderKit, int, int) []string{tabPeople: p.peopleLines, tabGroups: p.groupLines}[p.tab]

	return peopleTitle, strings.Join(append(lines, body(kit, width, rows-len(lines))...), "\n")
}

// tabs names both tabs, the one shown marked.
func (p peopleOverlay) tabs(kit renderKit) string {
	names := map[peopleTab]string{tabPeople: "People", tabGroups: "Groups"}
	shown := names[p.tab]
	names[p.tab] = kit.marks.chosenOpen + shown + kit.marks.chosenClose

	return names[tabPeople] + "  " + names[tabGroups]
}

// peopleLines is the People tab: reading until the first read answers, then
// everyone listed, beneath why the latest read failed when it did.
func (p peopleOverlay) peopleLines(kit renderKit, width, rows int) []string {
	reading := func() []string { return []string{kit.marks.inFlight + " reading who was decided" + kit.marks.ellipsis} }
	failure := func() []string { return strings.Split(kit.failureBlock(p.listed.Err(), width), "\n") }

	return drawRead(p.listed, drawnRead[[]string]{
		reading: reading,
		shown:   func() []string { return p.listLines(kit, rows) },
		failed:  failure,
		// The list takes the rows the failure leaves, however many it wraps to.
		failedOver: func() []string {
			lines := failure()

			return append(lines, p.listLines(kit, rows-len(lines))...)
		},
	})
}

// listLines are everyone listed, or that there is nobody to list.
func (p peopleOverlay) listLines(kit renderKit, rows int) []string {
	if len(p.people.items) == 0 {
		return []string{"nobody decided yet, and no code owner of this branch's changes to ask about"}
	}

	return p.people.rows(kit.marks, rows, func(row person) string { return personRow(kit, row) })
}

// personRow is an owner and what is known of them on Slack, by their stage.
func personRow(kit renderKit, row person) string {
	states := map[personStage]func() string{
		personNotAsked: func() string { return "? not asked yet" },
		personDecided:  func() string { return decisionWords(kit, row.link) },
	}

	return fmt.Sprintf("%-*s ", ownerColumn, row.owner) + states[row.stage]()
}

// decisionWords is what was decided for an owner: whom they are on Slack, or
// that they are not on it.
func decisionWords(kit renderKit, link loop.OwnerLink) string {
	if target, onSlack := link.OnSlack(); onSlack {
		return strings.TrimSpace(kit.marks.arrow) + " " + slackName(target, link.Team())
	}

	return kit.marks.unknown + " not on Slack"
}

// footer offers the shown tab's keys, nothing while a write is out, and on
// People, after a read of everyone failed, to try again, not to decide.
func (p peopleOverlay) footer(keys keyMap) []key.Binding {
	if p.send.InFlight() {
		return []key.Binding{keys.interrupt}
	}

	if p.tab == tabGroups {
		var bindings []key.Binding
		if p.groupsEditable() {
			bindings = append(bindings, relabel(keys.toggleOption, "tag"))
		}

		return append(bindings,
			relabel(keys.refresh, "refresh directory"), relabel(keys.nextField, "people"), keys.closeOverlay)
	}

	if p.listed.Stage() == latest.StageFailed {
		return []key.Binding{relabel(keys.refresh, "try again"), relabel(keys.nextField, "groups"), keys.closeOverlay}
	}

	return []key.Binding{
		relabel(keys.confirm, "change"), keys.notOnSlack, keys.forgetOwner,
		relabel(keys.nextField, "groups"), keys.closeOverlay,
	}
}

// decidable reports everyone listed as the latest read found them, so a
// decision about one names an owner as they are now: none after a read
// failed, since who is listed and what was decided may have changed since.
func (p peopleOverlay) decidable() bool {
	return p.listed.Stage() == latest.StageShown
}

// handleKey answers the keys every tab shares, then the shown tab's own.
func (p peopleOverlay) handleKey(m Model, msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if p.send.InFlight() {
		return m, nil
	}

	if listed, answered := m.listKey(p, msg); answered {
		return listed, nil
	}

	switch {
	case key.Matches(msg, m.keys.nextField):
		p.tab = p.tab.other()
	case p.tab == tabGroups:
		return p.handleGroupKey(m, msg)
	default:
		return p.handlePersonKey(m, msg)
	}

	m.overlay = p

	return m, nil
}

// which names People and groups.
func (peopleOverlay) which() overlayKind { return overlayPeople }

// step moves the shown tab's cursor by delta.
func (p peopleOverlay) step(m Model, delta int) Model {
	if p.tab == tabGroups {
		p.choices = p.choices.moved(delta)
	} else {
		p.people = p.people.moved(delta)
	}

	m.overlay = p

	return m
}

// handlePersonKey changes, marks or forgets the selected owner, or, after a
// read of everyone failed, reads them again.
func (p peopleOverlay) handlePersonKey(m Model, msg tea.KeyPressMsg) (Model, tea.Cmd) {
	selected, ok := p.people.chosen()

	switch {
	case p.listed.Stage() == latest.StageFailed && key.Matches(msg, m.keys.refresh):
		p, reread := p.readingPeople(m)
		m.overlay = p

		return m, reread
	case !ok || !p.decidable():
		return m, nil
	case key.Matches(msg, m.keys.confirm):
		m.overlay = newOwnerPicker(m, selected.owner, selected.team, p)

		return m, nil
	case key.Matches(msg, m.keys.notOnSlack):
		return p.sendingLink(m, decided(selected.owner, selected.team, nil))
	case key.Matches(msg, m.keys.forgetOwner):
		return p.askToForget(m, selected.owner), nil
	default:
		return m, nil
	}
}

// askToForget holds forgetting owner for a last look, over People and groups,
// which esc goes back to: what is forgotten was decided once and is asked again
// rather than seen again.
func (p peopleOverlay) askToForget(m Model, owner string) Model {
	ctx, forget, opened, readWorkspace := m.session, m.deps.Store.ForgetOwner, p.opened, m.deps.Messaging.Workspace

	m.overlay = lastLook{
		title: "Forget a person", verb: "forget", leave: escBack, back: p,
		body: "Forget " + owner + "?\n\nThe next ready-for-review announcement asks whom they are on Slack again.",
		proceed: func(m Model) (Model, tea.Cmd) {
			// The People the look went back to, as the reads that answered
			// under it left it. It is always found: handleKey puts this look
			// on top before proceed, and its back is this People, opened as
			// opened, which withAnswered keeps current.
			under, _ := answerFor[peopleOverlay](m, opened)

			return under.saving(m, func() tea.Msg {
				err := inWorkspace(ctx, readWorkspace, func(workspace string) error { return forget(ctx, workspace, owner) })

				return peopleSaved{opened: opened, err: err}
			})
		},
	}

	return m
}

// sendingLink saves link, a write of its own: no other write goes beside it.
func (p peopleOverlay) sendingLink(m Model, link loop.OwnerLink) (Model, tea.Cmd) {
	linking, save := m.savingLink(link, p.opened)

	return p.saving(linking, save)
}

// saving marks a write out and sends it. Only a key sends one, and none is
// taken while one is out, so it is always sent.
func (p peopleOverlay) saving(m Model, write tea.Cmd) (Model, tea.Cmd) {
	p.send, _ = p.send.Sent()
	m.overlay = p

	return m, write
}

// peopleSaved is a write from People and groups done, or why it was refused.
type peopleSaved struct {
	opened int
	err    error
}

var _ applier = peopleSaved{}

// apply pins a refusal, or reads the people again to show what changed.
func (msg peopleSaved) apply(m Model) (Model, tea.Cmd) {
	m, open, done := answered[peopleOverlay](m, msg.opened, msg.err)
	if !done {
		return m, nil
	}

	open, reread := open.readingPeople(m)

	return m.withAnswered(open), reread
}

// openedAs is the round People and groups opened in.
func (p peopleOverlay) openedAs() int {
	return p.opened
}

// sent is the write out, or the refusal of the last one.
func (p peopleOverlay) sent() send.State { return p.send }

// withSend is People and groups with state as its write.
func (p peopleOverlay) withSend(state send.State) peopleOverlay {
	p.send = state

	return p
}
