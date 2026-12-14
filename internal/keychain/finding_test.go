// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
)

// heard is what a probe of platform answers.
func heard(t *testing.T, platform keychain.Platform) keychain.Outcome {
	t.Helper()

	outcome, err := keychain.Probe(t.Context(), platform)
	if err != nil {
		t.Fatalf("Probe = %v", err)
	}

	return outcome
}

// macOSKeychain is what a probe of macOS answers: its keychain, through
// security.
func macOSKeychain(t *testing.T) keychain.Outcome {
	t.Helper()

	return heard(t, onMacOS(neverRun(t), loggedInAs(loginName), ""))
}

// lockedKeyring is what a probe of a Linux whose keyring is locked answers.
func lockedKeyring(t *testing.T) keychain.Outcome {
	t.Helper()

	service := newSecretService()
	service.storeRefusal = lockedRefusal

	return heard(t, onLinux(service.run))
}

// noKeychain is what a probe of a system with none answers.
func noKeychain(t *testing.T) keychain.Outcome {
	t.Helper()

	return heard(t, keychain.Platform{})
}

// secretServiceKeyring is what a probe of a Linux whose Secret Service
// answers answers.
func secretServiceKeyring(t *testing.T) keychain.Outcome {
	t.Helper()

	return heard(t, onLinux(newSecretService().run))
}

// The stages a table of Findings names its cases by.
const (
	unknownCase   = "unknown"
	unusableCase  = "unusable"
	availableCase = "available"
	absentCase    = "absent"
	probingCase   = "probing"
)

// findingOf is a Finding whose probe heard outcome.
func findingOf(outcome keychain.Outcome) keychain.Finding {
	probing, ask := keychain.Finding{}.Asked()

	return probing.Heard(ask, outcome)
}

// probingFinding is a Finding with a probe out.
func probingFinding(*testing.T) keychain.Finding {
	probing, _ := keychain.Finding{}.Asked()

	return probing
}

// unknownFinding is the Finding no probe has answered.
func unknownFinding(*testing.T) keychain.Finding {
	return keychain.Finding{}
}

// macOSFinding is a Finding that heard macOS's keychain.
func macOSFinding(t *testing.T) keychain.Finding {
	t.Helper()

	return findingOf(macOSKeychain(t))
}

// lockedFinding is a Finding that heard a locked keyring.
func lockedFinding(t *testing.T) keychain.Finding {
	t.Helper()

	return findingOf(lockedKeyring(t))
}

// absentFinding is a Finding that heard no keychain.
func absentFinding(t *testing.T) keychain.Finding {
	t.Helper()

	return findingOf(noKeychain(t))
}

// secretServiceFinding is a Finding that heard the Secret Service.
func secretServiceFinding(t *testing.T) keychain.Finding {
	t.Helper()

	return findingOf(secretServiceKeyring(t))
}

func TestTheZeroFindingIsUnknown(t *testing.T) {
	t.Parallel()

	// Act
	stage := keychain.Finding{}.Stage()

	// Assert
	if stage != keychain.StageUnknown {
		t.Errorf("the zero Finding is at %d, want Unknown", stage)
	}
}

func TestOnlyAnUnknownOrUnusableFindingAsksAProbe(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		finding func(t *testing.T) keychain.Finding
		asks    bool
	}{
		unknownCase:   {finding: unknownFinding, asks: true},
		unusableCase:  {finding: lockedFinding, asks: true},
		probingCase:   {finding: probingFinding, asks: false},
		availableCase: {finding: macOSFinding, asks: false},
		absentCase:    {finding: absentFinding, asks: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			finding := tt.finding(t)

			// Act
			next, ask := finding.Asked()

			// Assert
			asked := ask != keychain.Ask{}
			if asked != tt.asks || asked && next.Stage() != keychain.StageProbing || !asked && !same(next, finding) {
				t.Errorf("Asked() from %d = %d, asking %t; want asking %t, probing only then", finding.Stage(),
					next.Stage(), asked, tt.asks)
			}
		})
	}
}

func TestAFindingTakesTheStageItsProbeHeard(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		outcome func(t *testing.T) keychain.Outcome
		stage   keychain.Stage
	}{
		availableCase: {outcome: macOSKeychain, stage: keychain.StageAvailable},
		absentCase:    {outcome: noKeychain, stage: keychain.StageAbsent},
		unusableCase:  {outcome: lockedKeyring, stage: keychain.StageUnusable},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			probing, ask := keychain.Finding{}.Asked()
			outcome := tt.outcome(t)

			// Act
			finding := probing.Heard(ask, outcome)

			// Assert
			if finding.Stage() != tt.stage || !sameOutcome(finding.Outcome(), outcome) {
				t.Errorf("Heard = %d holding %+v, want %d holding %+v", finding.Stage(), finding.Outcome(), tt.stage, outcome)
			}
		})
	}
}

// A probe cut short, then asked again, may still answer late: its answer is
// of a round gone, and the probe out now is the one heard.
func TestAStaleRoundIsNotHeard(t *testing.T) {
	t.Parallel()

	// Arrange
	first, stale := keychain.Finding{}.Asked()
	second, current := first.CutShort(stale).Asked()

	// Act
	late := second.Heard(stale, macOSKeychain(t))

	// Assert
	if !same(late, second) || late.Stage() != keychain.StageProbing {
		t.Errorf("a stale answer left the Finding at %d, want it as it was, probing", late.Stage())
	}

	if heard := late.Heard(current, macOSKeychain(t)); heard.Stage() != keychain.StageAvailable {
		t.Errorf("the current round's answer left the Finding at %d, want it heard", heard.Stage())
	}
}

// An answer, or a probe cut short, reaches a Finding only while its probe is
// out: one already heard stays as it was heard.
func TestAFindingWithNoProbeOutHearsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	probing, ask := keychain.Finding{}.Asked()
	finding := probing.Heard(ask, macOSKeychain(t))

	// Act
	again := finding.Heard(ask, noKeychain(t)).CutShort(ask)

	// Assert
	if !same(again, finding) || again.Stage() != keychain.StageAvailable {
		t.Errorf("a Finding heard already is at %d after another answer, want it as it was heard", again.Stage())
	}
}

func TestACutShortProbeIsUnknownAgain(t *testing.T) {
	t.Parallel()

	// Arrange
	probing, ask := keychain.Finding{}.Asked()

	// Act
	finding := probing.CutShort(ask)

	// Assert
	if finding.Stage() != keychain.StageUnknown || !sameOutcome(finding.Outcome(), keychain.Outcome{}) {
		t.Errorf("CutShort = %d holding %+v, want Unknown, holding nothing", finding.Stage(), finding.Outcome())
	}
}

func TestAStaleCutShortChangesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	first, stale := keychain.Finding{}.Asked()
	second, _ := first.CutShort(stale).Asked()

	// Act
	finding := second.CutShort(stale)

	// Assert
	if !same(finding, second) {
		t.Errorf("a stale CutShort left the Finding at %d, want it as it was", finding.Stage())
	}
}

func TestDoubtedAsksOnlyOfTheSecretService(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		finding func(t *testing.T) keychain.Finding
		asks    bool
	}{
		"the Secret Service": {finding: secretServiceFinding, asks: true},
		"macOS's keychain":   {finding: macOSFinding, asks: false},
		unknownCase:          {finding: unknownFinding, asks: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			finding := tt.finding(t)

			// Act
			next, ask := finding.Doubted()

			// Assert
			asked := ask != keychain.Ask{}
			if asked != tt.asks || asked && next.Stage() != keychain.StageProbing || !asked && !same(next, finding) {
				t.Errorf("Doubted() from %d = %d, asking %t; want asking %t", finding.Stage(), next.Stage(), asked, tt.asks)
			}
		})
	}
}

func TestAFindingGivesAnItemOnlyWhereAKeychainAnswered(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		finding func(t *testing.T) keychain.Finding
		want    error
	}{
		availableCase: {finding: macOSFinding},
		absentCase:    {finding: absentFinding, want: keychain.ErrNoKeychain},
		unusableCase:  {finding: lockedFinding, want: keychain.ErrKeychainLocked},
		unknownCase:   {finding: unknownFinding, want: keychain.ErrNotAsked},
		probingCase:   {finding: probingFinding, want: keychain.ErrNotAsked},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			finding := tt.finding(t)

			// Act
			_, err := finding.Item(keychain.Slack)

			// Assert
			if !errors.Is(err, tt.want) || (tt.want == nil) != (err == nil) {
				t.Errorf("Item = %v, want %v", err, tt.want)
			}
		})
	}
}

// What an Unusable or Absent Finding refuses an item with says why.
func TestARefusedItemSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	finding := lockedFinding(t)

	// Act
	_, err := finding.Item(keychain.Slack)

	// Assert
	if !errors.Is(err, keychain.ErrKeychainLocked) || !strings.Contains(err.Error(), keychain.UnusableLocked.String()) {
		t.Errorf("Item = %v, want ErrKeychainLocked saying %q", err, keychain.UnusableLocked)
	}
}

// same reports whether two Findings stand alike: at one stage, having heard
// alike. A Finding holds the platform its keychain is reached on, whose
// functions Go cannot compare.
func same(a, b keychain.Finding) bool {
	return a.Stage() == b.Stage() && sameOutcome(a.Outcome(), b.Outcome())
}

// sameOutcome reports whether two outcomes say the same.
func sameOutcome(a, b keychain.Outcome) bool {
	return a.Stage() == b.Stage() && a.Backend() == b.Backend() && a.Absent() == b.Absent() &&
		a.Unusable() == b.Unusable()
}
