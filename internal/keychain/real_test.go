// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

// The keychain of the machine the tests run on, reached as workflow reaches
// it: macOS's security, or secret-tool over a Secret Service. Every test
// here is skipped unless WORKFLOW_REAL_KEYCHAIN is 1, which only CI's
// keychain jobs set, each on a keychain it throws away; each keeps items of
// its own, named afresh, and deletes them as it ends.

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// realKeychain is this machine's keychain platform, skipping the test unless
// WORKFLOW_REAL_KEYCHAIN is 1, and failing it on macOS unless the default
// keychain is under $RUNNER_TEMP, the throwaway one CI's job makes, as
// security says under the account's own home: the one the user database
// gives, which workflow runs security under whatever HOME says.
func realKeychain(t *testing.T) keychain.Platform {
	t.Helper()

	if os.Getenv("WORKFLOW_REAL_KEYCHAIN") != "1" {
		t.Skip("reaches this machine's own keychain only where WORKFLOW_REAL_KEYCHAIN=1")
	}

	platform := keychain.System()
	if platform.GOOS != "darwin" {
		return platform
	}

	current, err := platform.CurrentUser()
	if err != nil {
		t.Fatalf("looking up the account whose home holds its keychain: %v", err)
	}

	if current.HomeDir == "" {
		t.Fatalf("the user database names no home for %s, where its keychain would be", current.Username)
	}

	security := proc.Command{
		Name: "security", Path: usrBinSecurity, Args: []string{"default-keychain"},
		Env: []string{"HOME=" + current.HomeDir},
	}

	printed, err := platform.Run(t.Context(), security, nil)
	path, temp := strings.Trim(strings.TrimSpace(string(printed)), `"`), os.Getenv("RUNNER_TEMP")

	if err != nil || temp == "" || !strings.HasPrefix(path, filepath.Clean(temp)+string(filepath.Separator)) {
		t.Fatalf("the default keychain is %q (%v), not under $RUNNER_TEMP (%q): these tests run only on "+
			"the throwaway keychain CI's job makes", path, err, temp)
	}

	return platform
}

// realItem is an item of the test's own in this machine's keychain, named
// afresh and deleted as the test ends.
func realItem(t *testing.T) keychain.Item {
	t.Helper()

	platform := realKeychain(t)

	finding, err := keychain.Remembered(platform).Find(t.Context())
	if err != nil {
		t.Fatalf("finding this machine's keychain: %v", err)
	}

	item, err := finding.Item(keychain.Service("workflow-test-" + rand.Text()))
	if err != nil {
		t.Fatalf("this machine offers no keychain that answers: %v", err)
	}

	t.Cleanup(func() {
		err := item.Delete(context.WithoutCancel(t.Context()))
		if err != nil {
			t.Errorf("deleting %s: %v", item.Where(), err)
		}
	})

	return item
}

func TestRealKeychainIsFound(t *testing.T) {
	t.Parallel()

	// Arrange
	platform := realKeychain(t)

	// Act
	outcome, err := keychain.Probe(t.Context(), platform)

	// Assert
	if err != nil || outcome.Stage() != keychain.StageAvailable {
		t.Errorf("Probe = %+v, %v; want a keychain available", outcome, err)
	}
}

func TestRealKeychainKeepsWhatIsStoredAndReadsItBack(t *testing.T) {
	t.Parallel()

	// Arrange
	item := realItem(t)
	secret := "canary-" + rand.Text()

	// Act
	err := item.Store(t.Context(), secret)

	// Assert
	held, readErr := item.Read(t.Context())
	if err != nil || readErr != nil || held != secret {
		t.Errorf("store = %v, then read = %v, holding the secret stored %t; want it kept as it was",
			err, readErr, held == secret)
	}
}

func TestRealKeychainKeepsASecretOfSpacesQuotesAndBackslashesWhole(t *testing.T) {
	t.Parallel()

	// Arrange
	item := realItem(t)
	secret := `canary "quoted" \back\slashed\ ` + rand.Text() + ` 'single' $HOME;`

	// Act
	err := item.Store(t.Context(), secret)

	// Assert
	held, readErr := item.Read(t.Context())
	if err != nil || readErr != nil || held != secret {
		t.Errorf("store = %v, then read = %v, holding the secret stored %t; want it kept byte for byte",
			err, readErr, held == secret)
	}
}

func TestRealKeychainReplacesASecretStoredAgain(t *testing.T) {
	t.Parallel()

	// Arrange
	item := realItem(t)
	first, second := "canary-"+rand.Text(), "canary-"+rand.Text()

	err := item.Store(t.Context(), first)
	if err != nil {
		t.Fatalf("storing the first secret: %v", err)
	}

	// Act
	err = item.Store(t.Context(), second)

	// Assert
	held, readErr := item.Read(t.Context())
	if err != nil || readErr != nil || held != second {
		t.Errorf("store again = %v, then read = %v, holding the second secret %t; want it replaced",
			err, readErr, held == second)
	}
}

func TestRealKeychainDeletesWhatItKept(t *testing.T) {
	t.Parallel()

	// Arrange
	item := realItem(t)

	err := item.Store(t.Context(), "canary-"+rand.Text())
	if err != nil {
		t.Fatalf("storing: %v", err)
	}

	// Act
	err = item.Delete(t.Context())

	// Assert
	_, readErr := item.Read(t.Context())
	if err != nil || !errors.Is(readErr, keychain.ErrNotStored) {
		t.Errorf("delete = %v, then read = %v; want the item gone", err, readErr)
	}
}

func TestRealKeychainReadsNothingWhereNothingIsKept(t *testing.T) {
	t.Parallel()

	// Arrange
	item := realItem(t)

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNotStored) {
		t.Errorf("read = %v, want %v", err, keychain.ErrNotStored)
	}
}

func TestRealKeychainDeletesWhatIsNotThereAsDone(t *testing.T) {
	t.Parallel()

	// Arrange
	item := realItem(t)

	// Act
	err := item.Delete(t.Context())
	// Assert
	if err != nil {
		t.Errorf("delete of an item never kept = %v, want none", err)
	}
}
