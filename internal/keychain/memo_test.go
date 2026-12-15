// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// stores is how many stores runs holds: one a probe.
func stores(runs []ran) int {
	count := 0

	for _, run := range runs {
		if run.program.Args[0] == storeStep {
			count++
		}
	}

	return count
}

func TestRememberedKeepsADefiniteAnswer(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	memo := keychain.Remembered(onLinux(service.run))

	_, err := memo.Find(t.Context())
	if err != nil {
		t.Fatalf("the first Find = %v", err)
	}

	// Act
	finding, err := memo.Find(t.Context())

	// Assert
	if err != nil || finding.Stage() != keychain.StageAvailable || stores(service.ran()) != 1 {
		t.Errorf("the second Find = %d, %v after %d probes; want the first one's answer, kept",
			finding.Stage(), err, stores(service.ran()))
	}
}

func TestConcurrentAsksProbeOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	memo := keychain.Remembered(onLinux(service.run))

	var (
		group     sync.WaitGroup
		available atomic.Int32
	)

	// Act
	for range 16 {
		group.Go(func() {
			finding, err := memo.Find(t.Context())
			if err == nil && finding.Stage() == keychain.StageAvailable {
				available.Add(1)
			}
		})
	}

	group.Wait()

	// Assert
	if available.Load() != 16 || stores(service.ran()) != 1 {
		t.Errorf("%d of 16 asks found the Secret Service after %d probes, want all of them after one",
			available.Load(), stores(service.ran()))
	}
}

// One asker leaving while its probe is out must not leave another, waiting
// its turn, with no answer: the probe is cut short for its asker alone, and
// the next asker probes again.
func TestACutShortAskerSpoilsNoOtherAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		service := newSecretService()

		var first atomic.Bool

		first.Store(true)

		answering := func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
			if first.CompareAndSwap(true, false) {
				return waitingOnItsContext(ctx, program, input)
			}

			return service.run(ctx, program, input)
		}
		memo := keychain.Remembered(onLinux(answering))
		leaving, leave := context.WithCancel(t.Context())

		var (
			leftWith, waitedWith error
			waited               keychain.Finding
		)

		left, done := make(chan struct{}), make(chan struct{})

		go func() {
			defer close(left)

			_, leftWith = memo.Find(leaving)
		}()

		synctest.Wait()

		go func() {
			defer close(done)

			waited, waitedWith = memo.Find(t.Context())
		}()

		synctest.Wait()

		// Act
		leave()
		<-left
		<-done

		// Assert
		if !errors.Is(leftWith, keychain.ErrProbeCutShort) {
			t.Errorf("the asker who left = %v, want ErrProbeCutShort", leftWith)
		}

		if waitedWith != nil || waited.Stage() != keychain.StageAvailable {
			t.Errorf("the asker who waited = %d, %v; want the Secret Service, found by a probe of its own",
				waited.Stage(), waitedWith)
		}
	})
}

func TestAnAskerWhoseContextEndsStopsWaiting(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		memo := keychain.Remembered(onLinux(waitingOnItsContext))
		holding, release := context.WithCancel(t.Context())

		defer release()

		go func() { _, _ = memo.Find(holding) }()

		synctest.Wait()

		waiting, stop := context.WithCancel(t.Context())
		stop()

		// Act
		_, err := memo.Find(waiting)

		// Assert
		if !errors.Is(err, keychain.ErrProbeCutShort) || !errors.Is(err, context.Canceled) {
			t.Errorf("Find = %v, want ErrProbeCutShort, as the asker's context ended", err)
		}
	})
}

func TestACutShortProbeIsNotRemembered(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	// As proc.Capture does, a run under an ended context runs nothing.
	answering := func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}

		return service.run(ctx, program, input)
	}
	memo := keychain.Remembered(onLinux(answering))
	ended, end := context.WithCancel(t.Context())
	end()

	_, err := memo.Find(ended)
	if !errors.Is(err, keychain.ErrProbeCutShort) {
		t.Fatalf("Find under an ended context = %v, want ErrProbeCutShort", err)
	}

	// Act
	finding, err := memo.Find(t.Context())

	// Assert
	if err != nil || finding.Stage() != keychain.StageAvailable {
		t.Errorf("the next Find = %d, %v; want the Secret Service, probed again", finding.Stage(), err)
	}
}

func TestUnusableIsProbedAgain(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	service.storeRefusal = lockedRefusal
	memo := keychain.Remembered(onLinux(service.run))

	// Act: ask while the keyring is locked
	locked, err := memo.Find(t.Context())

	// Assert: the keyring is there, but not to be used
	if err != nil || locked.Stage() != keychain.StageUnusable {
		t.Fatalf("Find under a locked keyring = %d, %v; want it unusable", locked.Stage(), err)
	}

	// Act: ask again once it is unlocked
	service.lock.Lock()
	service.storeRefusal = ""
	service.lock.Unlock()

	unlocked, err := memo.Find(t.Context())

	// Assert: it is probed again, and found
	if err != nil || unlocked.Stage() != keychain.StageAvailable || stores(service.ran()) != 2 {
		t.Errorf("Find once unlocked = %d, %v after %d probes; want the Secret Service, probed again",
			unlocked.Stage(), err, stores(service.ran()))
	}
}

// A lookup in a locked collection says nothing, as one that finds no item
// does, so a read that found nothing doubts the keyring and probes it again
// before anyone is told to keep the credential.
func TestDoubtedProbesAgainUnderTheSecretService(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	memo := keychain.Remembered(onLinux(service.run))

	_, err := memo.Find(t.Context())
	if err != nil {
		t.Fatalf("Find = %v", err)
	}

	service.lock.Lock()
	service.storeRefusal = lockedRefusal
	service.lock.Unlock()

	// Act
	finding, err := memo.Doubt(t.Context())

	// Assert
	if err != nil || finding.Stage() != keychain.StageUnusable || stores(service.ran()) != 2 {
		t.Errorf("Doubt = %d, %v after %d probes; want the keyring probed again and found locked",
			finding.Stage(), err, stores(service.ran()))
	}
}

// A Memo a caller forgot to make answers as a forgotten Platform does: no
// keychain, at once, rather than holding its asker until its context ends.
func TestTheZeroMemoReachesNoKeychain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()

		// Act
		finding, err := keychain.Memo{}.Find(ctx)

		// Assert
		if err != nil || finding.Stage() != keychain.StageAbsent ||
			finding.Outcome().Absent() != keychain.AbsentNotOffered {
			t.Errorf("Find = %d, %v; want no keychain, not offered", finding.Stage(), err)
		}
	})
}

// Offers is a fact of the system, not of a probe: it runs nothing, and holds
// on a Linux whose Secret Service never answers.
func TestOffersNamesTheBackendOfEachSystem(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		platform keychain.Platform
		want     keychain.Backend
		offered  bool
	}{
		"macOS":        {platform: keychain.Platform{GOOS: "darwin"}, want: keychain.BackendSecurity, offered: true},
		"Linux":        {platform: keychain.Platform{GOOS: "linux"}, want: keychain.BackendSecretTool, offered: true},
		"Windows":      {platform: keychain.Platform{GOOS: "windows"}, offered: false},
		"the zero one": {platform: keychain.Platform{}, offered: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			memo := keychain.Remembered(tt.platform)

			// Act
			backend, offered := memo.Offers()

			// Assert
			if offered != tt.offered || (offered && backend != tt.want) {
				t.Errorf("Offers() = %v, %t; want %v, %t", backend, offered, tt.want, tt.offered)
			}
		})
	}
}
