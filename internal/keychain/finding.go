// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain

import (
	"context"
	"errors"
	"fmt"
)

// ErrNoKeychain reports a machine with no keychain workflow reaches, for the
// reason the error names.
var ErrNoKeychain = errors.New("no keychain here")

// ErrKeychainLocked reports a keychain that is there but did not answer as
// an unlocked one does, for the reason the error names: a credential is
// never read from anywhere else meanwhile.
var ErrKeychainLocked = errors.New("the keyring did not answer: unlock it, then try again")

// ErrNotAsked reports a Finding no probe has answered yet.
var ErrNotAsked = errors.New("no keychain has been looked for yet")

// Stage is where finding this machine's keychain stands.
type Stage int

const (
	// StageUnknown has not been probed, or its probe was cut short. It is
	// the zero stage.
	StageUnknown Stage = iota
	// StageProbing has a probe out.
	StageProbing
	// StageAvailable found a keychain that keeps, reads back and clears.
	StageAvailable
	// StageAbsent found no keychain: a credential is read from the files,
	// the environment and programs instead.
	StageAbsent
	// StageUnusable found a keychain that refused: a credential is read from
	// nowhere until a later probe finds it Available.
	StageUnusable
)

// Ask is a probe a Finding asked for, which Heard or CutShort answers: the
// round it was asked in. The zero Ask is asked in no round, and no Finding
// hears it.
type Ask struct {
	round int
}

// Finding is what is known of this machine's keychain: a value each event
// steps to the next, as armed.Hold is. The zero Finding is Unknown. Every
// probe is asked in a round of its own, and an answer of another round leaves
// the Finding as it was, so a probe that answers late, or one cut short after
// another was asked, changes nothing.
type Finding struct {
	stage   Stage
	round   int
	outcome Outcome
}

// Stage is where the Finding stands.
func (f Finding) Stage() Stage {
	return f.stage
}

// Outcome is what the last probe heard said: the zero Outcome until one is
// heard, and again once one is cut short.
func (f Finding) Outcome() Outcome {
	return f.outcome
}

// Asked is the Finding as a probe is asked of it, and the Ask to answer.
// Unknown, and Unusable, which is never taken as final, ask a probe in a new
// round. Any other stage is left as it is with the zero Ask: Probing, whose
// probe is out, and Available and Absent, which are definite. A map keyed by
// every Stage, not a chain of ifs, so exhaustive names a stage added later
// until it is placed here, as armed's afterPost is.
func (f Finding) Asked() (Finding, Ask) {
	return map[Stage]func(Finding) (Finding, Ask){
		StageUnknown:   Finding.probing,
		StageProbing:   Finding.unasked,
		StageAvailable: Finding.unasked,
		StageAbsent:    Finding.unasked,
		StageUnusable:  Finding.probing,
	}[f.stage](f)
}

// Doubted is the Finding as a credential read under it found nothing kept:
// a Secret Service's lookup in a locked collection says nothing as one that
// finds no item does, so the keyring is probed again, in a new round, before
// anyone is told to keep the credential. Any other Finding is left as it is
// with the zero Ask: one that found no keychain, or none yet, has nothing to
// doubt, and macOS's security tells a locked keychain apart itself. Maps
// keyed by every Stage and every Backend, for the reason Asked's is.
func (f Finding) Doubted() (Finding, Ask) {
	return map[Stage]func(Finding) (Finding, Ask){
		StageUnknown:   Finding.unasked,
		StageProbing:   Finding.unasked,
		StageAvailable: Finding.doubtedBackend,
		StageAbsent:    Finding.unasked,
		StageUnusable:  Finding.unasked,
	}[f.stage](f)
}

// Heard is the Finding as the probe asked as ask answers outcome: Available,
// Absent or Unusable. An answer to any other round, or to a Finding with no
// probe out, leaves it as it was.
func (f Finding) Heard(ask Ask, outcome Outcome) Finding {
	if !f.awaits(ask) {
		return f
	}

	f.stage, f.outcome = outcome.stage, outcome

	return f
}

// CutShort is the Finding as the probe asked as ask ends unanswered, its
// asker gone: Unknown again, nothing remembered. Any other round's leaves it
// as it was.
func (f Finding) CutShort(ask Ask) Finding {
	if !f.awaits(ask) {
		return f
	}

	f.stage, f.outcome = StageUnknown, Outcome{}

	return f
}

// Item is the item for service in the keychain the Finding found. Absent is
// ErrNoKeychain, Unusable ErrKeychainLocked, each naming why; any other
// stage, Unknown or Probing, has found nothing yet: ErrNotAsked. A map
// keyed by every Stage, for the reason Asked's is.
func (f Finding) Item(service Service) (Item, error) {
	return map[Stage]func(Finding, Service) (Item, error){
		StageUnknown:   Finding.notAskedItem,
		StageProbing:   Finding.notAskedItem,
		StageAvailable: Finding.availableItem,
		StageAbsent:    Finding.absentItem,
		StageUnusable:  Finding.unusableItem,
	}[f.stage](f, service)
}

// doubtedBackend is an Available Finding as Doubted steps it, by the backend
// it found.
func (f Finding) doubtedBackend() (Finding, Ask) {
	return map[Backend]func(Finding) (Finding, Ask){
		BackendSecurity:   Finding.unasked,
		BackendSecretTool: Finding.probing,
	}[f.outcome.backend](f)
}

// availableItem is the item for service in the keychain an Available
// Finding found.
func (f Finding) availableItem(service Service) (Item, error) {
	return f.outcome.item(service), nil
}

// absentItem is an Absent Finding's refusal of every item, saying why.
func (f Finding) absentItem(Service) (Item, error) {
	return Item{}, fmt.Errorf("%w: %s", ErrNoKeychain, f.outcome.absent)
}

// unusableItem is an Unusable Finding's refusal of every item, saying why.
func (f Finding) unusableItem(Service) (Item, error) {
	return Item{}, fmt.Errorf("%w (%s)", ErrKeychainLocked, f.outcome.unusable)
}

// notAskedItem is the refusal of every item by a Finding that has found
// nothing yet.
func (Finding) notAskedItem(Service) (Item, error) {
	return Item{}, ErrNotAsked
}

// probing is the Finding with a probe asked in a new round, and its Ask.
func (f Finding) probing() (Finding, Ask) {
	f.stage, f.round = StageProbing, f.round+1

	return f, Ask{round: f.round}
}

// unasked is the Finding left as it is, no probe asked: the zero Ask.
func (f Finding) unasked() (Finding, Ask) {
	return f, Ask{}
}

// awaits reports whether the Finding has the probe asked as ask out.
func (f Finding) awaits(ask Ask) bool {
	return f.stage == StageProbing && ask.round == f.round
}

// Memo is one Finding kept for the process, on one platform. It is held in a
// one-slot channel that is its lock: an ask takes it out, probes while it
// holds it where it must, and puts the next Finding back, so one probe runs
// at a time, and an asker whose context ends while another holds it stops
// waiting. Remembered makes one. The zero Memo, one a caller forgot to
// make, has no slot and remembers nothing: each ask settles the zero Finding
// on the zero Platform, which is Absent, as a forgotten Platform is.
type Memo struct {
	platform Platform
	slot     chan Finding
}

// Remembered is the Memo of platform's keychain, Unknown until first asked.
func Remembered(platform Platform) Memo {
	slot := make(chan Finding, 1)
	slot <- Finding{}

	return Memo{platform: platform, slot: slot}
}

// Offers is the backend a keychain is reached through on the Memo's system,
// whether or not one answers there, and true: macOS's security, Linux's
// secret-tool. On any other system, where Probe finds none, it is false. It
// asks nothing, so it holds before, and whatever, any probe answers.
func (m Memo) Offers() (Backend, bool) {
	return offeredOn(m.platform.GOOS)
}

// Find is the Finding remembered, probing first where none is definite:
// before the first ask, after one cut short, and while Unusable. Its error
// is ErrProbeCutShort alone, for an ask ctx ended before its probe answered,
// which leaves nothing remembered.
func (m Memo) Find(ctx context.Context) (Finding, error) {
	return m.step(ctx, Finding.Asked)
}

// Doubt is the Finding once Doubted: probed again under the Secret Service,
// as Find probes, and as it was anywhere else.
func (m Memo) Doubt(ctx context.Context) (Finding, error) {
	return m.step(ctx, Finding.Doubted)
}

// step takes the Finding out of its slot, settles it by ask, and puts what
// that leaves back.
func (m Memo) step(ctx context.Context, ask func(Finding) (Finding, Ask)) (Finding, error) {
	held, err := m.take(ctx)
	if err != nil {
		return Finding{}, err
	}

	next, err := m.settled(ctx, held, ask)
	m.put(next)

	if err != nil {
		return Finding{}, err
	}

	return next, nil
}

// take is the Finding held, once its slot is free, or ErrProbeCutShort where
// ctx ends first. The zero Memo holds the zero Finding at once.
func (m Memo) take(ctx context.Context) (Finding, error) {
	if m.slot == nil {
		return Finding{}, nil
	}

	select {
	case held := <-m.slot:
		return held, nil
	case <-ctx.Done():
		return Finding{}, fmt.Errorf("%w: %w", ErrProbeCutShort, context.Cause(ctx))
	}
}

// settled is held stepped by ask, and by the probe that asked for, if any: a
// probe cut short leaves it Unknown, with the probe's error.
func (m Memo) settled(ctx context.Context, held Finding, ask func(Finding) (Finding, Ask)) (Finding, error) {
	next, asked := ask(held)
	if asked == (Ask{}) {
		return next, nil
	}

	outcome, err := Probe(ctx, m.platform)
	if err != nil {
		return next.CutShort(asked), err
	}

	return next.Heard(asked, outcome), nil
}

// put is next back in the slot, for the next ask. The zero Memo keeps
// nothing.
func (m Memo) put(next Finding) {
	if m.slot != nil {
		m.slot <- next
	}
}
