// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// neverRun is a runner a test fails at once it is asked to run anything.
func neverRun(t *testing.T) keychain.Runner {
	t.Helper()

	return func(context.Context, proc.Command, []byte) ([]byte, error) {
		t.Error("the probe ran a program, want none run")

		return nil, nil
	}
}

func TestProbeOnMacOSIsAlwaysTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	platform := onMacOS(neverRun(t), loggedInAs(loginName), "")

	// Act
	outcome, err := keychain.Probe(t.Context(), platform)

	// Assert
	if err != nil || outcome.Stage() != keychain.StageAvailable || outcome.Backend() != keychain.BackendSecurity {
		t.Errorf("Probe = %+v, %v; want the keychain, reached through security", outcome, err)
	}
}

func TestProbeOnLinuxWithoutSecretToolIsAbsent(t *testing.T) {
	t.Parallel()

	cases := map[string]func(string) bool{
		"no secret-tool":        func(string) bool { return false },
		"no way to look for it": nil,
	}

	for name, exists := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			platform := onLinux(neverRun(t))
			platform.Exists = exists

			// Act
			outcome, err := keychain.Probe(t.Context(), platform)

			// Assert
			if err != nil || outcome.Stage() != keychain.StageAbsent || outcome.Absent() != keychain.AbsentNoSecretTool {
				t.Errorf("Probe = %+v, %v; want no keychain, for want of secret-tool", outcome, err)
			}
		})
	}
}

func TestProbeOnAnotherSystemIsNotOffered(t *testing.T) {
	t.Parallel()

	cases := map[string]keychain.Platform{
		"another system":    {GOOS: "freebsd", Run: neverRun(t)},
		"the zero platform": {},
	}

	for name, platform := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			outcome, err := keychain.Probe(t.Context(), platform)

			// Assert
			if err != nil || outcome.Stage() != keychain.StageAbsent || outcome.Absent() != keychain.AbsentNotOffered {
				t.Errorf("Probe = %+v, %v; want no keychain offered", outcome, err)
			}
		})
	}
}

func TestProbeOnLinuxWhoseProbeAnswersIsTheSecretService(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()

	// Act
	outcome, err := keychain.Probe(t.Context(), onLinux(service.run))

	// Assert
	if err != nil || outcome.Stage() != keychain.StageAvailable || outcome.Backend() != keychain.BackendSecretTool {
		t.Fatalf("Probe = %+v, %v; want the Secret Service", outcome, err)
	}

	inOneItem(t, service)
}

// inOneItem fails t unless service was asked for a store, a lookup and a
// clear, leaving no item, each of workflow-probe's item of one nonce, by
// secret-tool's own path, in the C locale.
func inOneItem(t *testing.T, service *secretService) {
	t.Helper()

	runs := service.ran()

	steps := make([]string, 0, len(runs))
	for _, run := range runs {
		steps = append(steps, run.program.Args[0])
	}

	if !slices.Equal(steps, []string{storeStep, lookupStep, clearStep}) || service.holds() != 0 {
		t.Fatalf("the probe ran %q and left %d items, want a store, a lookup and a clear, leaving none",
			steps, service.holds())
	}

	nonce := wordAfter(runs[0].program.Args, "nonce")
	for _, run := range runs {
		if wordAfter(run.program.Args, "service") != "workflow-probe" || wordAfter(run.program.Args, "nonce") != nonce ||
			nonce == "" || run.program.Path != secretToolPath || !slices.Contains(run.program.Env, "LC_ALL=C") {
			t.Errorf("the probe ran %q at %q under %q, want %s on workflow-probe's item of nonce %q, in the C locale",
				run.program.Args, run.program.Path, run.program.Env, secretToolPath, nonce)
		}
	}
}

// secret-tool replaces an item with the same attributes, so two probes at
// once, in one process or two, would read each other's value back but for a
// nonce of each one's own.
func TestProbeUsesAnItemOfItsOwn(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	bothStored := make(chan struct{})

	var stores atomic.Int32

	service.stored = func() {
		if stores.Add(1) == 2 {
			close(bothStored)
		}
	}
	answering := func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
		if program.Args[0] == lookupStep {
			<-bothStored
		}

		return service.run(ctx, program, input)
	}

	var (
		group    sync.WaitGroup
		outcomes [2]keychain.Outcome
	)

	// Act
	for at := range outcomes {
		group.Go(func() {
			outcomes[at], _ = keychain.Probe(t.Context(), onLinux(answering))
		})
	}

	group.Wait()

	// Assert
	for at, outcome := range outcomes {
		if outcome.Stage() != keychain.StageAvailable {
			t.Errorf("probe %d = %+v, want each probe to read back its own item", at, outcome)
		}
	}

	if service.holds() != 0 {
		t.Errorf("the probes left %d items, want each to clear its own", service.holds())
	}
}

func TestProbeOutcomes(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		answer   func(*secretService)
		stage    keychain.Stage
		absent   keychain.AbsentReason
		unusable keychain.UnusableReason
	}{
		"no session bus": {
			answer: func(s *secretService) { s.storeRefusal = "secret-tool: Cannot autolaunch D-Bus without X11 $DISPLAY" },
			stage:  keychain.StageAbsent, absent: keychain.AbsentNoSessionBus,
		},
		"no Secret Service": {
			answer: func(s *secretService) {
				s.storeRefusal = "secret-tool: The name org.freedesktop.secrets was not provided by any .service files"
			},
			stage: keychain.StageAbsent, absent: keychain.AbsentNoSecretService,
		},
		"no default collection": {
			answer: func(s *secretService) {
				s.storeRefusal = "secret-tool: Object does not exist at path /org/freedesktop/secrets/aliases/default"
			},
			stage: keychain.StageAbsent, absent: keychain.AbsentNoDefaultCollection,
		},
		"a locked collection": {
			answer: func(s *secretService) {
				s.storeRefusal = lockedRefusal
			},
			stage: keychain.StageUnusable, unusable: keychain.UnusableLocked,
		},
		"another store refusal": {
			answer: func(s *secretService) { s.storeRefusal = "secret-tool: something else went wrong" },
			stage:  keychain.StageUnusable, unusable: keychain.UnusableStoreRefused,
		},
		"a lookup answering another value": {
			answer: func(s *secretService) { s.lookupAnswer = "another value" },
			stage:  keychain.StageUnusable, unusable: keychain.UnusableReadBackDiffers,
		},
		"a lookup failing": {
			answer: func(s *secretService) { s.lookupRefusal = "secret-tool: no reply" },
			stage:  keychain.StageUnusable, unusable: keychain.UnusableReadBackDiffers,
		},
		"a clear failing": {
			answer: func(s *secretService) { s.clearRefusal = "secret-tool: no reply" },
			stage:  keychain.StageUnusable, unusable: keychain.UnusableClearRefused,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			service := newSecretService()
			tt.answer(service)

			// Act
			outcome, err := keychain.Probe(t.Context(), onLinux(service.run))

			// Assert
			if err != nil || outcome.Stage() != tt.stage || outcome.Absent() != tt.absent ||
				outcome.Unusable() != tt.unusable {
				t.Errorf("Probe = %+v, %v; want stage %d, absent for %d, unusable for %d",
					outcome, err, tt.stage, tt.absent, tt.unusable)
			}
		})
	}
}

// waitingOnItsContext is a secret-tool that never answers: each run waits
// until its context ends, and reports why, as proc.Capture does.
func waitingOnItsContext(ctx context.Context, program proc.Command, _ []byte) ([]byte, error) {
	<-ctx.Done()

	return nil, fmt.Errorf("%s: %w", program.Name, context.Cause(ctx))
}

// A store into a locked collection asks a desktop's user to unlock it, and
// one nobody answers holds the probe until its bound: unusable, never no
// keychain, so no credential is read from a file meanwhile.
func TestProbeTimedOutIsUnusable(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		began := time.Now()

		// Act
		outcome, err := keychain.Probe(t.Context(), onLinux(waitingOnItsContext))

		// Assert
		if err != nil || outcome.Stage() != keychain.StageUnusable ||
			outcome.Unusable() != keychain.UnusableProbeTimedOut || time.Since(began) != keychain.ProbeTimeout {
			t.Errorf("Probe = %+v, %v after %s; want unusable, timed out after %s",
				outcome, err, time.Since(began), keychain.ProbeTimeout)
		}
	})
}

// A probe whose read back does not answer before its bound, or before its
// asker leaves, has kept an item in the user's keyring already: it is
// cleared all the same, so no probe leaves one behind.
func TestAProbeCutShortAfterItsStoreLeavesNoItem(t *testing.T) {
	t.Parallel()

	cases := map[string]time.Duration{
		"its own bound passing": keychain.ProbeTimeout + time.Minute,
		"its asker leaving":     time.Second,
	}

	for name, asker := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				// Arrange
				service := newSecretService()

				ctx, cancel := context.WithTimeout(t.Context(), asker)
				defer cancel()

				// Act
				_, _ = keychain.Probe(ctx, onLinux(lookupNeverAnswers(service)))

				// Assert
				if service.holds() != 0 {
					t.Errorf("the keyring holds %d items after the probe, want its own cleared", service.holds())
				}
			})
		})
	}
}

// lookupNeverAnswers is service run as proc.Capture runs a program, so one
// under an ended context runs nothing, but whose every lookup waits until its
// context ends.
func lookupNeverAnswers(service *secretService) keychain.Runner {
	return func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
		if program.Args[0] == lookupStep {
			return waitingOnItsContext(ctx, program, input)
		}

		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}

		return service.run(ctx, program, input)
	}
}

func TestAProbeCutShortIsNoAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		// Act
		outcome, err := keychain.Probe(ctx, onLinux(waitingOnItsContext))

		// Assert
		if !errors.Is(err, keychain.ErrProbeCutShort) || outcome.Stage() != keychain.StageUnknown {
			t.Errorf("Probe = %+v, %v; want ErrProbeCutShort and no answer", outcome, err)
		}
	})
}

func TestEachReasonHasWordsOfItsOwn(t *testing.T) {
	t.Parallel()

	// Arrange
	reasons := []string{
		keychain.AbsentNotOffered.String(), keychain.AbsentNoSecretTool.String(),
		keychain.AbsentNoSessionBus.String(), keychain.AbsentNoSecretService.String(),
		keychain.AbsentNoDefaultCollection.String(), keychain.UnusableLocked.String(),
		keychain.UnusableStoreRefused.String(), keychain.UnusableReadBackDiffers.String(),
		keychain.UnusableClearRefused.String(), keychain.UnusableProbeTimedOut.String(),
	}

	// Act
	distinct := slices.Compact(slices.Sorted(slices.Values(reasons)))

	// Assert
	if len(distinct) != len(reasons) || slices.Contains(reasons, "") {
		t.Errorf("the reasons' words are %q, want each one's own", reasons)
	}
}
