// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package tier says once how far each write reaches, for every surface that
// grants an agent less than everything: Read changes nothing, Local changes
// only this machine, Notify reaches the tracker or the forge, where others are
// told, Broadcast posts to a channel, Irreversible cannot be taken back, and
// Credential changes what workflow signs in with. A grant is a ceiling: a
// grant of Notify allows every write up to Notify and none above, and no
// grant reaches past Notify.
//
// A write is named here by the web API's operationId where it is one, by a
// name of its own where only the command line makes it, and only once a
// surface offers it to an agent; a write named nowhere reads as Credential,
// so a write added without a tier is refused rather than allowed.
package tier

import (
	"errors"
	"fmt"
)

// ErrUnknownTier refuses a tier named by no known name.
var ErrUnknownTier = errors.New("no tier goes by that name; use read, local or notify")

// Tier is how far a write reaches, each above the one before it.
type Tier int

const (
	// Read changes nothing.
	Read Tier = iota
	// Local changes only this machine: the repository, its branches.
	Local
	// Notify writes to the tracker or the forge, where others are told of it.
	Notify
	// Broadcast posts to a messaging channel.
	Broadcast
	// Irreversible cannot be taken back: a merge, a change discarded.
	Irreversible
	// Credential changes what workflow signs in with, or where it works.
	Credential
)

// names are the tiers' names, in the order they rise.
func names() []string {
	return []string{"read", "local", "notify", "broadcast", "irreversible", "credential"}
}

// String is the tier's name, or "unknown" for a number no tier has.
func (t Tier) String() string {
	if t < Read || t > Credential {
		return "unknown"
	}

	return names()[t]
}

// ReadOnly reports whether t changes nothing: Read alone.
func (t Tier) ReadOnly() bool {
	return t == Read
}

// Grantable reports whether an agent can be granted t: Notify and below.
func (t Tier) Grantable() bool {
	return t <= Notify
}

// Parse is the tier name names, or ErrUnknownTier.
func Parse(name string) (Tier, error) {
	for index, known := range names() {
		if known == name {
			return Tier(index), nil
		}
	}

	return Read, fmt.Errorf("%w: %q", ErrUnknownTier, name)
}

// Write names a write a surface offers an agent.
type Write string

// The writes an agent is offered, each by the web API's operationId, and
// NoWrite, which a read names.
const (
	// NoWrite is what a read makes: nothing, at Read. A read names it rather
	// than naming no write, so a tool that names none reads as Credential.
	NoWrite Write = "none"
	// CreateBranch starts work on an issue: a branch made and switched to.
	CreateBranch Write = "createBranch"
	// AddComment comments on an issue.
	AddComment Write = "addComment"
	// ChangeStatus changes an issue's status.
	ChangeStatus Write = "changeStatus"
	// AssignIssue sets an issue's assignee.
	AssignIssue Write = "assignIssue"
	// LogWork logs time spent on an issue.
	LogWork Write = "logWork"
	// OpenPullRequest pushes the branch and opens its pull request.
	OpenPullRequest Write = "openPullRequest"
)

// Writes is every write named here.
func Writes() []Write {
	return []Write{CreateBranch, AddComment, ChangeStatus, AssignIssue, LogWork, OpenPullRequest}
}

// Tier is how far w reaches: Read for NoWrite, and Credential for a write
// named nowhere here, a blank one among them, so one added without a tier is
// refused rather than allowed.
func (w Write) Tier() Tier {
	switch w {
	case NoWrite:
		return Read
	case CreateBranch:
		return Local
	case AddComment, ChangeStatus, AssignIssue, LogWork, OpenPullRequest:
		return Notify
	default:
		return Credential
	}
}

// Destructive reports whether w may replace what was there rather than only
// add to it: a status or an assignee replaced, or an issue moved on as its
// pull request opens. A write named nowhere here is, so one added without
// saying is taken at its worst; NoWrite is not.
func (w Write) Destructive() bool {
	switch w {
	case NoWrite, CreateBranch, AddComment, LogWork:
		return false
	case ChangeStatus, AssignIssue, OpenPullRequest:
		return true
	default:
		return true
	}
}
