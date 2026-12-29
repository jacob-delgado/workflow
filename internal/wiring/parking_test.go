// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// parkedRepoKey is the credential-free key of the repository writes are
// parked in here.
const parkedRepoKey = "github.com/org/repo"

func TestAWriteParkedIsNeutralizedAndKeyedByItsRepository(t *testing.T) {
	// Arrange
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	const token = "parked-token-for-tests"

	where := wiring.Workspace{Root: t.TempDir(), Remote: "https://alice:" + token + "@github.com/org/repo.git"}
	parking := wired(t, config.Default(), where, nil).Store.Parking

	// Act
	parked, err := parking.Park(t.Context(), store.PendingWrite{
		Surface: "web", Actor: "agent session \x1b[2Jbot", Write: tier.Announce,
		Channel: "#team\x1b[2J", Text: "ready\x1b]0;title\x07 for review", Pull: 7, Head: "4f1c2e9", Moment: "ready",
	})
	// Assert
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	waiting, err := parking.Waiting(t.Context())
	if err != nil || len(waiting) != 1 || waiting[0].ID != parked.ID || waiting[0].Repo != parkedRepoKey {
		t.Fatalf("waiting = %+v (%v), want the write keyed by github.com/org/repo", waiting, err)
	}

	if shown := waiting[0].Actor + waiting[0].Channel + waiting[0].Text; strings.ContainsAny(shown, "\x1b\x07") {
		t.Errorf("the write parked holds a terminal control: %q", shown)
	}

	dir, _ := store.DefaultDir()
	if storeHoldsToken(t, dir, token) {
		t.Errorf("the store holds the remote's credential %q", token)
	}
}

func TestOnlyWritesParkedHereWaitHere(t *testing.T) {
	// Arrange
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	other := wired(t, config.Default(), onOrigin(t.TempDir(), "git@github.com:org/other.git"), nil).Store.Parking
	here := wired(t, config.Default(), onOrigin(t.TempDir(), "git@github.com:org/repo.git"), nil).Store.Parking

	elsewhere, err := other.Park(t.Context(), store.PendingWrite{Surface: "mcp", Write: tier.PostActivity})
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	// Act
	waiting, err := here.Waiting(t.Context())
	_, found, foundErr := here.Parked(t.Context(), elsewhere.ID)

	// Assert
	if err != nil || len(waiting) != 0 {
		t.Errorf("waiting here = %+v (%v), want none: the one parked is another repository's", waiting, err)
	}

	if foundErr != nil || !found {
		t.Errorf("Parked(the other's) = %v, %v; want it found, so an approver here is told whose it is", found, foundErr)
	}
}

func TestADecisionIsStampedWithTheTime(t *testing.T) {
	// Arrange
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	parking := wired(t, config.Default(), onOrigin(t.TempDir(), "git@github.com:org/repo.git"), nil).Store.Parking

	parked, err := parking.Park(t.Context(), store.PendingWrite{Surface: "mcp", Write: tier.PostActivity})
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	// Act
	decided, err := parking.Decide(t.Context(), store.Approval{ID: parked.ID, Decision: store.Rejected})

	// Assert
	if err != nil || decided.Decision != store.Rejected || decided.DecidedAt.Before(parked.ParkedAt) {
		t.Errorf("Decide = %+v, %v; want it rejected, stamped after it was parked", decided, err)
	}
}

func TestAWritePlantedInTheStoreIsReadBackNeutralized(t *testing.T) {
	// Arrange
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	parking := wired(t, config.Default(), onOrigin(t.TempDir(), "git@github.com:org/repo.git"), nil).Store.Parking
	dir, _ := store.DefaultDir()

	planted, err := store.New(dir, store.ModeWrites).Park(t.Context(), store.PendingWrite{
		ParkedAt: time.Now(), Repo: parkedRepoKey, Surface: string(seams.OnWeb) + "\x1b[2J", Actor: "agent\x1b]0;x\x07",
		Write: tier.Announce, Channel: "#team\u202e", Text: "ready\x1b[31m", Via: "Slack\x1b[1m",
		Pull: 7, Head: "4f1c\x1b[2J", Moment: "ready\x07", Method: "\x1b[0m",
	})
	if err != nil {
		t.Fatalf("planting: %v", err)
	}

	// Act
	waiting, waitErr := parking.Waiting(t.Context())
	read, _, readErr := parking.Parked(t.Context(), planted.ID)

	// Assert
	if waitErr != nil || readErr != nil || len(waiting) != 1 {
		t.Fatalf("waiting = %+v (%v), read %v; want the one planted", waiting, waitErr, readErr)
	}

	for _, shown := range []store.PendingWrite{waiting[0], read} {
		fields := shown.Surface + shown.Actor + shown.Channel + shown.Text + shown.Via + shown.Head + shown.Moment +
			shown.Method
		if strings.ContainsAny(fields, "\x1b\x07\u202e") {
			t.Errorf("the write read back holds a control: %q", fields)
		}
	}
}

func TestAWritePlantedInTheStoreIsNotApprovedAsItReadsBack(t *testing.T) {
	// Arrange
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	parking := wired(t, config.Default(), onOrigin(t.TempDir(), "git@github.com:org/repo.git"), nil).Store.Parking
	dir, _ := store.DefaultDir()

	planted, err := store.New(dir, store.ModeWrites).Park(t.Context(), store.PendingWrite{
		ParkedAt: time.Now(), Repo: parkedRepoKey, Surface: string(seams.OnWeb), Actor: "agent",
		Write: tier.PostActivity, Channel: "#team", Text: "ready\x1b]0;owned\x07",
	})
	if err != nil {
		t.Fatalf("planting: %v", err)
	}

	shown, _, err := parking.Parked(t.Context(), planted.ID)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}

	// Act
	_, err = parking.Decide(t.Context(), store.Approval{ID: shown.ID, Digest: shown.Digest(), Decision: store.Approved})

	// Assert
	if !errors.Is(err, store.ErrApprovalChanged) {
		t.Errorf("approving what was shown = %v, want store.ErrApprovalChanged: the row reads otherwise", err)
	}
}

func TestAWriteHoldingTextNoOneSeesIsNotParked(t *testing.T) {
	cases := map[string]string{
		"a tag character":     "ready for review\U000E0041\U000E0042",
		"a run of zero-width": "ready\u200b\u200b\u200b for review",
	}

	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_STATE_HOME", "")

			where := wiring.Workspace{Root: t.TempDir(), Remote: "https://github.com/org/repo.git"}
			parking := wired(t, config.Default(), where, nil).Store.Parking

			// Act
			_, err := parking.Park(t.Context(), store.PendingWrite{
				Surface: string(seams.OverMCP), Actor: "claude", Write: tier.PostActivity, Text: text,
			})

			// Assert
			waiting, readErr := parking.Waiting(t.Context())
			if !errors.Is(err, seams.ErrUnseenText) || readErr != nil || len(waiting) != 0 {
				t.Errorf("Park = %v, waiting %+v (%v); want ErrUnseenText and nothing parked", err, waiting, readErr)
			}
		})
	}
}
