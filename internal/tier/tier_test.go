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

func TestATierOutsideTheListCannotBeGranted(t *testing.T) {
	t.Parallel()

	for _, outside := range []tier.Tier{tier.Read - 1, tier.Credential + 1} {
		t.Run(strconv.Itoa(int(outside)), func(t *testing.T) {
			t.Parallel()

			// Act
			grantable := outside.Grantable()

			// Assert
			if grantable {
				t.Errorf("Tier(%d) is grantable, want no number no tier has granted", int(outside))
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
		tier.NoWrite: tier.Read,

		tier.StartRun: tier.Local, tier.SetUpHooks: tier.Local, tier.StopRun: tier.Local,
		tier.Stage: tier.Local, tier.Unstage: tier.Local, tier.FinishBranch: tier.Local,
		tier.LinkBranchIssue: tier.Local, tier.UnlinkBranchIssue: tier.Local, tier.Checkout: tier.Local,
		tier.CreateBranch: tier.Local, tier.CreateWorktree: tier.Local,
		tier.CancelQueuedAnnouncement: tier.Local, tier.Commit: tier.Local, tier.AddTask: tier.Local,
		tier.TrackIssue: tier.Local, tier.UndoTasks: tier.Local, tier.StartTask: tier.Local,
		tier.StopTask: tier.Local, tier.CompleteTask: tier.Local, tier.AnnotateTask: tier.Local,
		tier.ModifyTask: tier.Local, tier.AddFavorite: tier.Local, tier.RemoveFavorite: tier.Local,
		tier.ParkWrite: tier.Local,

		tier.LinkPullRequest: tier.Notify, tier.TransitionIssue: tier.Notify, tier.AddComment: tier.Notify,
		tier.ChangeStatus: tier.Notify, tier.AssignIssue: tier.Notify, tier.LogWork: tier.Notify,
		tier.RerunChecks: tier.Notify, tier.Push: tier.Notify, tier.EditPullRequest: tier.Notify,
		tier.OpenPullRequest: tier.Notify, tier.SyncTasks: tier.Notify,

		tier.Announce: tier.Broadcast, tier.PostActivity: tier.Broadcast,
		tier.LinkPerson: tier.Broadcast, tier.ForgetPerson: tier.Broadcast, tier.SetRepoGroups: tier.Broadcast,

		tier.Discard: tier.Irreversible, tier.MergePullRequest: tier.Irreversible,
		tier.RemoveLocalData: tier.Irreversible,

		tier.UpdateConfig: tier.Credential, tier.SetUp: tier.Credential,
		tier.SwitchRepository: tier.Credential, tier.ChooseFolder: tier.Credential,
		tier.HandOverAgentSession: tier.Credential, tier.RevokeAgentSession: tier.Credential,
		tier.ApproveWrite: tier.Credential, tier.RejectWrite: tier.Credential,
		tier.SecretSet: tier.Credential, tier.SecretRemove: tier.Credential, tier.SlackLogin: tier.Credential,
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

func TestOnlyReadChangesNothing(t *testing.T) {
	t.Parallel()

	for _, each := range rising() {
		t.Run(each.String(), func(t *testing.T) {
			t.Parallel()

			// Act
			readOnly := each.ReadOnly()

			// Assert
			if want := each == tier.Read; readOnly != want {
				t.Errorf("%v read-only = %v, want %v", each, readOnly, want)
			}
		})
	}
}

func TestNoWriteReadsAndDestroysNothing(t *testing.T) {
	t.Parallel()

	// Act
	reach, destructive := tier.NoWrite.Tier(), tier.NoWrite.Destructive()

	// Assert
	if reach != tier.Read || destructive {
		t.Errorf("NoWrite = tier %v, destructive %v; want read, not destructive", reach, destructive)
	}
}

func TestABlankWriteIsCredential(t *testing.T) {
	t.Parallel()

	// Act
	reach := tier.Write("").Tier()

	// Assert
	if reach != tier.Credential {
		t.Errorf("a blank write's tier = %v, want credential: a tool that names no write is no read", reach)
	}
}

func TestEveryWriteThatReplacesWhatWasThereIsDestructive(t *testing.T) {
	t.Parallel()

	want := map[tier.Write]bool{
		tier.NoWrite: false, tier.LinkPullRequest: false, tier.AddComment: false, tier.LogWork: false,
		tier.Stage: false, tier.Unstage: false, tier.RerunChecks: false, tier.SetUp: false,
		tier.Checkout: false, tier.CreateBranch: false, tier.CreateWorktree: false, tier.Announce: false,
		tier.Push: false, tier.Commit: false, tier.AddTask: false, tier.TrackIssue: false,
		tier.SyncTasks: false, tier.StartTask: false, tier.StopTask: false, tier.AnnotateTask: false,
		tier.PostActivity: false, tier.AddFavorite: false, tier.ChooseFolder: false,
		tier.HandOverAgentSession: false, tier.ParkWrite: false,

		tier.TransitionIssue: true, tier.ChangeStatus: true, tier.AssignIssue: true,
		tier.StartRun: true, tier.SetUpHooks: true, tier.StopRun: true, tier.Discard: true,
		tier.MergePullRequest: true, tier.FinishBranch: true, tier.UpdateConfig: true,
		tier.RemoveLocalData: true, tier.LinkPerson: true, tier.ForgetPerson: true,
		tier.SetRepoGroups: true, tier.LinkBranchIssue: true, tier.UnlinkBranchIssue: true,
		tier.CancelQueuedAnnouncement: true, tier.EditPullRequest: true, tier.OpenPullRequest: true,
		tier.UndoTasks: true, tier.CompleteTask: true, tier.ModifyTask: true,
		tier.SwitchRepository: true, tier.RemoveFavorite: true, tier.RevokeAgentSession: true,
		tier.ApproveWrite: true, tier.RejectWrite: true, tier.SecretSet: true, tier.SecretRemove: true, tier.SlackLogin: true,
	}

	for _, write := range tier.Writes() {
		t.Run(string(write), func(t *testing.T) {
			t.Parallel()

			// Act
			destructive := write.Destructive()

			// Assert
			if replaces, listed := want[write]; !listed || destructive != replaces {
				t.Errorf("%s destructive = %v, want %v (listed here: %v)", write, destructive, replaces, listed)
			}
		})
	}
}

func TestAnUnknownWriteIsDestructive(t *testing.T) {
	t.Parallel()

	// Act
	destructive := tier.Write("rewriteHistory").Destructive()

	// Assert
	if !destructive {
		t.Error("an unknown write is not destructive, want it taken at its worst")
	}
}

func TestOnlyAnAnnouncementASummaryOrAMergeParks(t *testing.T) {
	t.Parallel()

	for _, write := range append(tier.Writes(), tier.NoWrite, tier.Write("rewriteHistory")) {
		t.Run(string(write), func(t *testing.T) {
			t.Parallel()

			// Arrange
			want := write == tier.Announce || write == tier.PostActivity || write == tier.MergePullRequest

			// Act & Assert
			if got := write.Parks(); got != want {
				t.Errorf("%s parks = %v, want %v", write, got, want)
			}
		})
	}
}
