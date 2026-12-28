// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tier_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/jacob-delgado/workflow/internal/tier"
)

// rising is every tier, the least a grant can reach first.
func rising() []tier.Tier {
	return []tier.Tier{tier.Read, tier.Local, tier.Notify, tier.Broadcast, tier.Irreversible, tier.Credential}
}

func TestTiersRiseFromReadToCredential(t *testing.T) {
	t.Parallel()

	// Act
	tiers := rising()

	// Assert
	if !slices.IsSorted(tiers) || slices.Compact(slices.Clone(tiers))[len(tiers)-1] != tier.Credential {
		t.Errorf("tiers = %v, want each above the one before it", tiers)
	}
}

func TestEachTierIsParsedFromItsOwnName(t *testing.T) {
	t.Parallel()

	for _, each := range rising() {
		t.Run(each.String(), func(t *testing.T) {
			t.Parallel()

			// Act
			parsed, err := tier.Parse(each.String())

			// Assert
			if err != nil || parsed != each {
				t.Errorf("Parse(%q) = %v, %v; want %v", each.String(), parsed, err, each)
			}
		})
	}
}

func TestATierOfNoKnownNameIsRefused(t *testing.T) {
	t.Parallel()

	// Act
	_, err := tier.Parse("everything")

	// Assert
	if !errors.Is(err, tier.ErrUnknownTier) {
		t.Errorf("err = %v, want ErrUnknownTier", err)
	}
}

func TestATierOutsideTheListHasNoName(t *testing.T) {
	t.Parallel()

	for _, outside := range []tier.Tier{tier.Read - 1, tier.Credential + 1} {
		t.Run(strconv.Itoa(int(outside)), func(t *testing.T) {
			t.Parallel()

			// Act
			name := outside.String()

			// Assert
			if name != "unknown" {
				t.Errorf("Tier(%d) = %q, want unknown", int(outside), name)
			}
		})
	}
}

func TestOnlyTheTiersUpToNotifyCanBeGranted(t *testing.T) {
	t.Parallel()

	for _, each := range rising() {
		t.Run(each.String(), func(t *testing.T) {
			t.Parallel()

			// Act
			grantable := each.Grantable()

			// Assert
			if want := each <= tier.Notify; grantable != want {
				t.Errorf("%v grantable = %v, want %v", each, grantable, want)
			}
		})
	}
}

func TestAnUnknownWriteIsCredential(t *testing.T) {
	t.Parallel()

	// Act
	got := tier.Write("rewriteHistory").Tier()

	// Assert
	if got != tier.Credential {
		t.Errorf("an unknown write's tier = %v, want credential", got)
	}
}

func TestEveryWriteIsNamedOnce(t *testing.T) {
	t.Parallel()

	// Act
	writes := tier.Writes()

	// Assert
	seen := map[tier.Write]bool{}
	for _, write := range writes {
		if seen[write] || write == "" {
			t.Errorf("write %q is named twice, or blank", write)
		}

		seen[write] = true
	}
}

func TestEveryWriteHasItsTier(t *testing.T) {
	t.Parallel()

	want := map[tier.Write]tier.Tier{
		tier.CreateBranch:    tier.Local,
		tier.AddComment:      tier.Notify,
		tier.ChangeStatus:    tier.Notify,
		tier.AssignIssue:     tier.Notify,
		tier.LogWork:         tier.Notify,
		tier.OpenPullRequest: tier.Notify,
	}

	for _, write := range tier.Writes() {
		t.Run(string(write), func(t *testing.T) {
			t.Parallel()

			// Act
			got := write.Tier()

			// Assert
			if tiered, listed := want[write]; !listed || got != tiered {
				t.Errorf("%s's tier = %v, want %v (listed here: %v)", write, got, tiered, listed)
			}
		})
	}
}
