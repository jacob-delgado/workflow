// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package clitest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// RealKeychainVariable opts a run of the tests into this machine's own
// keychain, set to 1: only CI's keychain jobs set it, each on a keychain of
// its own that it throws away.
const RealKeychainVariable = "WORKFLOW_REAL_KEYCHAIN"

// RealKeychain is this machine's own keychain, for a test that proves
// workflow against it rather than against a fake. The test is skipped unless
// RealKeychainVariable is 1. It fails, overwriting nothing, where an item it
// touches already holds a secret — keychain.Slack and keychain.SlackProbe,
// which a Slack login keeps, and each of touched — and on macOS where the
// default keychain is not under $RUNNER_TEMP, the throwaway one CI's job
// makes, as security says under the account's own home, so it never runs
// against a person's own. Every item it touches is
// deleted when the test ends.
func RealKeychain(t *testing.T, touched ...keychain.Service) keychain.Platform {
	t.Helper()

	if os.Getenv(RealKeychainVariable) != "1" {
		t.Skip("reaches this machine's own keychain only where " + RealKeychainVariable + "=1")
	}

	platform := keychain.System()
	if platform.GOOS == "darwin" {
		requireThrowawayKeychain(t, platform)
	}

	finding, err := keychain.Remembered(platform).Find(t.Context())
	if err == nil {
		_, err = finding.Item(keychain.Slack)
	}

	if err != nil {
		t.Fatalf("the real keychain tests need a keychain that answers: %v", err)
	}

	services := append([]keychain.Service{keychain.Slack, keychain.SlackProbe}, touched...)

	items := make([]keychain.Item, 0, len(services))
	for _, service := range services {
		items = append(items, unheldItem(t, finding, service))
	}

	t.Cleanup(func() { deleteItems(t, items) })

	return platform
}

// unheldItem is the item for service in the keychain finding found, failing
// the test where it already holds a secret, or cannot be read to say.
func unheldItem(t *testing.T, finding keychain.Finding, service keychain.Service) keychain.Item {
	t.Helper()

	item, err := finding.Item(service)
	if err != nil {
		t.Fatalf("naming %s: %v", service, err)
	}

	_, err = item.Read(t.Context())
	if !errors.Is(err, keychain.ErrNotStored) {
		t.Fatalf("%s holds a secret already, or cannot be read (%v): the real keychain tests overwrite "+
			"nothing, so they run only on a keychain of their own", item.Where(), err)
	}

	return item
}

// deleteItems deletes each of items, as a test that touched them ends: under
// a context that outlives the test's own, which has ended by then.
func deleteItems(t *testing.T, items []keychain.Item) {
	t.Helper()

	for _, item := range items {
		err := item.Delete(context.WithoutCancel(t.Context()))
		if err != nil {
			t.Errorf("deleting %s: %v", item.Where(), err)
		}
	}
}

// requireThrowawayKeychain fails the test unless macOS's default keychain is
// under $RUNNER_TEMP, as security says under the account's own home, the
// one the user database gives: the home workflow runs security under, so
// the keychain checked is the one workflow uses, whatever HOME the test
// binary and each world set.
func requireThrowawayKeychain(t *testing.T, platform keychain.Platform) {
	t.Helper()

	current, err := platform.CurrentUser()
	if err != nil {
		t.Fatalf("looking up the account whose home holds its keychain: %v", err)
	}

	if current.HomeDir == "" {
		t.Fatalf("the user database names no home for %s, where its keychain would be", current.Username)
	}

	temp := os.Getenv("RUNNER_TEMP")
	security := proc.Command{
		Name: "security", Path: "/usr/bin/security", Args: []string{"default-keychain"},
		Env: []string{"HOME=" + current.HomeDir},
	}

	printed, err := platform.Run(t.Context(), security, nil)
	if err != nil {
		t.Fatalf("asking security for the default keychain: %v", err)
	}

	path := strings.Trim(strings.TrimSpace(string(printed)), `"`)
	if temp == "" || !strings.HasPrefix(path, filepath.Clean(temp)+string(filepath.Separator)) {
		t.Fatalf("the default keychain is %s, not under $RUNNER_TEMP (%q): the real keychain tests run "+
			"only on the throwaway keychain CI's job makes", path, temp)
	}
}
