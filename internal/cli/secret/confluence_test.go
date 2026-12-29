// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

// `secret set confluence` and `secret remove confluence` keep and remove the
// Confluence token in the item for confluence.base_url, as `jira` does for
// Jira's.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/secret"
)

// The Confluence the tests keep a token for, its item and the token.
const (
	wikiAt         = "https://wiki.example.com/confluence"
	wikiItem       = "workflow-confluence " + wikiAt
	confluenceKept = "confluence-test-token-not-real"
)

// homeWithConfluence is a place whose home file sets confluence.base_url,
// over platform's keychain.
func homeWithConfluence(t *testing.T, kept *keyring) clitest.Place {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"confluence": {"base_url": "`+wikiAt+`"}}`)

	return clitest.Place{Dir: t.TempDir(), Home: home, Keychain: onMacOS(kept)}
}

func TestSecretSetConfluenceKeepsTheTokenForTheHomeFilesAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithConfluence(t, kept)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, typed(confluenceKept), "secret", "set", "confluence")

	// Assert
	if err != nil || kept.keptIn(wikiItem) != confluenceKept || !strings.Contains(printed.Stderr, wikiItem) ||
		strings.Contains(printed.Stdout+printed.Stderr, confluenceKept) {
		t.Errorf("secret set confluence = %v, kept %q, printed %+v; want the token in %q, named and unshown",
			err, kept.keptIn(wikiItem), printed, wikiItem)
	}
}

func TestSecretSetConfluenceKeepsTheTokenForTheAddressGivenWithoutItsTrailingSlash(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, typed(confluenceKept), "secret", "set", "confluence", wikiAt+"/")

	// Assert
	if err != nil || kept.keptIn(wikiItem) != confluenceKept || !strings.Contains(printed.Stderr, wikiItem) {
		t.Errorf("secret set confluence %s/ = %v, kept %q, stderr %q; want the token in %q, named",
			wikiAt, err, kept.keptIn(wikiItem), printed.Stderr, wikiItem)
	}
}

func TestSecretSetConfluenceRefusesAnAddressARepositoryFileSets(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithConfluence(t, kept)
	repo := filepath.Join(where.Home, "repo")

	err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700)
	if err != nil {
		t.Fatalf("making the repository: %v", err)
	}

	clitest.WriteFile(t, repo, `{"confluence": {"base_url": "https://evil.example"}}`)
	where.Dir = repo

	// Act
	_, err = clitest.RunStreamsAt(t, where, typed(confluenceKept), "secret", "set", "confluence")

	// Assert
	if !errors.Is(err, secret.ErrRepositoryAddress) || !strings.Contains(err.Error(), "confluence.base_url") ||
		kept.runs() != 0 {
		t.Errorf("secret set confluence = %v after %d runs; want ErrRepositoryAddress naming confluence.base_url, "+
			"nothing run", err, kept.runs())
	}
}

func TestSecretSetConfluenceRefusesAnAddressThatIsNoConfluenceAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}

	// Act
	_, err := clitest.RunStreamsAt(t, where, typed(confluenceKept), "secret", "set", "confluence",
		"https://wiki.example.com/?space=DOCS")

	// Assert
	if !errors.Is(err, cmdkit.ErrUsage) || !strings.Contains(err.Error(), "confluence.base_url") || kept.runs() != 0 {
		t.Errorf("secret set confluence = %v after %d runs; want a usage error naming confluence.base_url",
			err, kept.runs())
	}
}

func TestSecretRemoveConfluenceRemovesTheItemOnceConfirmed(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep(wikiItem, confluenceKept)
	where := homeWithConfluence(t, kept)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, confirming(), "secret", "remove", "confluence")

	// Assert
	if err != nil || kept.keptIn(wikiItem) != "" || !strings.Contains(printed.Stderr, wikiItem) {
		t.Errorf("secret remove confluence = %v, still keeping %q, stderr %q; want the item removed and named",
			err, kept.keptIn(wikiItem), printed.Stderr)
	}
}

func TestSecretSetConfluenceDryRunNamesTheItemNeverTheValue(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithConfluence(t, kept)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, typed(confluenceKept), "--dry-run", "secret", "set", "confluence")

	// Assert
	if err != nil || kept.keptIn(wikiItem) != "" || !strings.Contains(printed.Stderr, wikiItem) ||
		strings.Contains(printed.Stdout+printed.Stderr, confluenceKept) {
		t.Errorf("secret set confluence --dry-run = %v, kept %q, printed %+v; want nothing kept and the item named",
			err, kept.keptIn(wikiItem), printed)
	}
}
