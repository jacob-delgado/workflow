// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// ErrProbeCutShort reports a probe its asker's context ended before it
// answered: no answer, so nothing is remembered of it.
var ErrProbeCutShort = errors.New("finding the keychain was cut short")

// errProbeTimedOut is the cause a probe's own bound ends it with.
var errProbeTimedOut = errors.New("the Secret Service did not answer in time")

// ProbeTimeout bounds a probe of the Secret Service whole: its store, read
// back and clear. One that has not answered by then, waiting on an unlock
// prompt nobody answers say, is Unusable, never Absent.
const ProbeTimeout = 5 * time.Second

// probeService is the item a probe stores, reads back and clears, each under
// a nonce of its own, so two probes never meet in one item.
const probeService Service = "workflow-probe"

// The words secret-tool fails a probe's store with, in the C locale, that
// tell a machine with no Secret Service from one whose Secret Service
// refused. They are matched, never quoted.
const (
	noSessionBus        = "Cannot autolaunch D-Bus"
	noSecretService     = "was not provided by any .service files"
	noDefaultCollection = "Object does not exist at path"
	lockedCollection    = "locked collection"
)

// Backend is the program a keychain is reached through. It is which program,
// not whether one is there: a machine with none has an Outcome that is Absent.
type Backend int

const (
	// BackendSecurity is macOS's own /usr/bin/security.
	BackendSecurity Backend = iota
	// BackendSecretTool is libsecret's /usr/bin/secret-tool, over the
	// Secret Service a desktop session's keyring serves.
	BackendSecretTool
)

// String is the keychain the backend reaches, in a person's words.
func (b Backend) String() string {
	return map[Backend]string{
		BackendSecurity:   "the macOS keychain",
		BackendSecretTool: "the Secret Service",
	}[b]
}

// AbsentReason is why a machine offers no keychain workflow reaches.
type AbsentReason int

const (
	// AbsentNotOffered is a system workflow reaches no keychain on: neither
	// macOS nor Linux.
	AbsentNotOffered AbsentReason = iota
	// AbsentNoSecretTool is a Linux with no /usr/bin/secret-tool.
	AbsentNoSecretTool
	// AbsentNoSessionBus is a Linux with no D-Bus session to find a Secret
	// Service on: a server, a container, SSH without one.
	AbsentNoSessionBus
	// AbsentNoSecretService is a session bus no Secret Service answers on.
	AbsentNoSecretService
	// AbsentNoDefaultCollection is a Secret Service with no default
	// collection to keep an item in.
	AbsentNoDefaultCollection
)

// String is the reason in a person's words.
func (r AbsentReason) String() string {
	return map[AbsentReason]string{
		AbsentNotOffered:          "workflow reaches no keychain on this system",
		AbsentNoSecretTool:        "there is no " + secretToolPath,
		AbsentNoSessionBus:        "there is no D-Bus session to find a Secret Service on",
		AbsentNoSecretService:     "no Secret Service answers on the session bus",
		AbsentNoDefaultCollection: "the Secret Service has no default keyring",
	}[r]
}

// UnusableReason is why a keychain that is there refused its probe.
type UnusableReason int

const (
	// UnusableLocked is a keyring that is locked.
	UnusableLocked UnusableReason = iota
	// UnusableStoreRefused is a keyring that refused to keep the probe's
	// item for another reason.
	UnusableStoreRefused
	// UnusableReadBackDiffers is a keyring that kept the probe's item but
	// did not read it back as it was kept.
	UnusableReadBackDiffers
	// UnusableClearRefused is a keyring that would not clear the probe's
	// item once it was read back.
	UnusableClearRefused
	// UnusableProbeTimedOut is a keyring that did not answer within
	// ProbeTimeout.
	UnusableProbeTimedOut
)

// String is the reason in a person's words.
func (r UnusableReason) String() string {
	return map[UnusableReason]string{
		UnusableLocked:          "the keyring is locked",
		UnusableStoreRefused:    "the keyring refused to keep an item",
		UnusableReadBackDiffers: "the keyring did not read back what it kept",
		UnusableClearRefused:    "the keyring would not clear an item",
		UnusableProbeTimedOut:   "the keyring did not answer in time",
	}[r]
}

// Outcome is one probe's answer: a keychain Available through its Backend,
// Absent for an AbsentReason, or there but Unusable for an UnusableReason.
// Its Stage is which. The zero Outcome is no answer at all, StageUnknown.
type Outcome struct {
	stage    Stage
	platform Platform
	backend  Backend
	absent   AbsentReason
	unusable UnusableReason
}

// Stage is which answer the probe gave: StageAvailable, StageAbsent or
// StageUnusable.
func (o Outcome) Stage() Stage {
	return o.stage
}

// Backend is the program an Available keychain is reached through.
func (o Outcome) Backend() Backend {
	return o.backend
}

// Absent is why an Absent outcome found no keychain.
func (o Outcome) Absent() AbsentReason {
	return o.absent
}

// Unusable is why an Unusable outcome's keychain refused.
func (o Outcome) Unusable() UnusableReason {
	return o.unusable
}

// item is the item for service in the keychain an Available outcome found,
// reached through its backend's program. A map keyed by every Backend, so
// exhaustive names a backend added later until its program is placed here.
func (o Outcome) item(service Service) Item {
	program := map[Backend]backend{
		BackendSecurity:   security{run: o.platform.Run, currentUser: o.platform.CurrentUser},
		BackendSecretTool: secretTool{run: o.platform.Run},
	}[o.backend]

	return Item{
		service: service, keeper: o.backend, backend: program,
		currentUser: o.platform.CurrentUser, getenv: o.platform.Getenv,
	}
}

// available is the outcome of a keychain on platform reached through backend.
func available(platform Platform, backend Backend) Outcome {
	return Outcome{stage: StageAvailable, platform: platform, backend: backend}
}

// absent is the outcome of a machine with no keychain, for reason.
func absent(reason AbsentReason) Outcome {
	return Outcome{stage: StageAbsent, absent: reason}
}

// unusable is the outcome of a Secret Service that refused, for reason.
func unusable(reason UnusableReason) Outcome {
	return Outcome{stage: StageUnusable, backend: BackendSecretTool, unusable: reason}
}

// Probe finds the keychain platform offers, once: it remembers nothing, which
// Remembered does. macOS always has one, reached through /usr/bin/security,
// and nothing runs to say so. Linux has one only where /usr/bin/secret-tool
// is there and a Secret Service keeps, reads back and clears an item of the
// probe's own; where none answers it is Absent, and where one answers but
// refuses it is Unusable, which a credential read fails closed on. Any other
// system is Absent. Its error is ErrProbeCutShort alone, for a probe ctx
// ended before it answered.
func Probe(ctx context.Context, platform Platform) (Outcome, error) {
	backend, offered := offeredOn(platform.GOOS)
	if !offered {
		return absent(AbsentNotOffered), nil
	}

	return map[Backend]func(context.Context, Platform) (Outcome, error){
		BackendSecurity:   unprobed,
		BackendSecretTool: probeSecretService,
	}[backend](ctx, platform)
}

// offeredOn is the backend a keychain is reached through on goos, whether or
// not one answers there, and true: macOS's security, Linux's secret-tool. Any
// other system offers none, and is false. It is the one place a system is
// told to its backend, for Probe and Memo.Offers alike.
func offeredOn(goos string) (Backend, bool) {
	switch goos {
	case "darwin":
		return BackendSecurity, true
	case "linux":
		return BackendSecretTool, true
	default:
		return BackendSecurity, false
	}
}

// unprobed is macOS's keychain on platform, which is always there, so
// nothing runs to say so.
func unprobed(_ context.Context, platform Platform) (Outcome, error) {
	return available(platform, BackendSecurity), nil
}

// probeSecretService is the Secret Service's answer to a probe on platform,
// bounded by ProbeTimeout, or ErrProbeCutShort where ctx ended first.
func probeSecretService(ctx context.Context, platform Platform) (Outcome, error) {
	if platform.Exists == nil || !platform.Exists(secretToolPath) {
		return absent(AbsentNoSecretTool), nil
	}

	limited, cancel := context.WithTimeoutCause(ctx, ProbeTimeout, errProbeTimedOut)
	defer cancel()

	outcome := prove(limited, platform)

	switch {
	case outcome.stage == StageAvailable:
		return outcome, nil
	case ctx.Err() != nil:
		return Outcome{}, fmt.Errorf("%w: %w", ErrProbeCutShort, context.Cause(ctx))
	case limited.Err() != nil:
		return unusable(UnusableProbeTimedOut), nil
	default:
		return outcome, nil
	}
}

// prove stores a fresh value in an item of the probe's own, reads it back
// and clears it, and is what that says of the Secret Service. Once the store
// is made the clear is asked whatever became of the read back, so a probe
// leaves no item behind where it can help it.
func prove(ctx context.Context, platform Platform) Outcome {
	tool := secretTool{run: platform.Run}
	nonce := []string{"application", application, serviceAttribute, string(probeService), "nonce", rand.Text()}
	value := rand.Text()

	_, err := tool.secretTool(ctx, storeArgs(probeService, nonce), []byte(value))
	if err != nil {
		return refused(err)
	}

	held, readErr := tool.lookup(nonce)(ctx)
	clearErr := clearProbe(ctx, tool, nonce)

	switch {
	case readErr != nil || string(held) != value:
		return unusable(UnusableReadBackDiffers)
	case clearErr != nil:
		return unusable(UnusableClearRefused)
	default:
		return available(platform, BackendSecretTool)
	}
}

// clearProbe clears the probe's item, found by nonce. It runs whatever
// became of ctx: a read back that its bound or its asker cut short leaves
// the item kept, in the user's own keyring, and a clear under the ended
// context would run nothing. It is bounded by ProbeTimeout of its own
// instead, so a keyring that stopped answering holds it that long at most.
func clearProbe(ctx context.Context, tool secretTool, nonce []string) error {
	clearing, cancel := context.WithTimeout(context.WithoutCancel(ctx), ProbeTimeout)
	defer cancel()

	_, err := tool.secretTool(clearing, append([]string{"clear"}, nonce...), nil)

	return err
}

// refused is what a probe's store that failed says of the Secret Service,
// told by the words secret-tool failed with: no session bus, no Secret
// Service on it, or no default collection is Absent; a locked collection,
// or any other refusal, is Unusable.
func refused(err error) Outcome {
	_, stderr, _ := proc.Failure(err)

	switch {
	case strings.Contains(stderr, noSessionBus):
		return absent(AbsentNoSessionBus)
	case strings.Contains(stderr, noSecretService):
		return absent(AbsentNoSecretService)
	case strings.Contains(stderr, noDefaultCollection):
		return absent(AbsentNoDefaultCollection)
	case strings.Contains(stderr, lockedCollection):
		return unusable(UnusableLocked)
	default:
		return unusable(UnusableStoreRefused)
	}
}
