// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

// jira-cli keeps a Jira token in the keychain through go-keyring: under the
// service jira-cli and the Jira login, not the user running workflow, and on
// macOS encoded behind a prefix of go-keyring's own. workflow reads it, and
// never writes it.

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
)

// jiraLogin is the Jira login jira-cli keeps a token under.
const jiraLogin = "jdoe"

// jiraCLIToken is the token jira-cli keeps.
const jiraCLIToken = "jira-cli-token-9999"

// jiraCLIItem is jira-cli's item for jiraLogin in the keychain platform
// finds.
func jiraCLIItem(t *testing.T, platform keychain.Platform, login string) keychain.Borrowed {
	t.Helper()

	finding, err := keychain.Remembered(platform).Find(t.Context())
	if err != nil {
		t.Fatalf("finding the keychain: %v", err)
	}

	item, err := finding.JiraCLI(login)
	if err != nil {
		t.Fatalf("jira-cli's item: %v", err)
	}

	return item
}

func TestJiraCLIsItemIsReadFromSecurityUnderItsServiceAndTheLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	item := jiraCLIItem(t, onMacOS(answeringRunner(&runs, jiraCLIToken+"\n", nil), loggedInAs(loginName), ""), jiraLogin)

	// Act
	token, err := item.Read(t.Context())

	// Assert
	if err != nil || token != jiraCLIToken {
		t.Fatalf("Read = %q, %v; want jira-cli's token", token, err)
	}

	if got := strings.Join(runs[0].program.Args, " "); got != "find-generic-password -a jdoe -s jira-cli -w" {
		t.Errorf("security ran with %q, want jira-cli's service and the Jira login", got)
	}
}

func TestJiraCLIsItemIsDecodedAsGoKeyringEncodedIt(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"base64": "go-keyring-base64:" + base64.StdEncoding.EncodeToString([]byte(jiraCLIToken)),
		"hex":    "go-keyring-encoded:" + hex.EncodeToString([]byte(jiraCLIToken)),
	}

	for name, kept := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			item := jiraCLIItem(t, onMacOS(answeringRunner(&runs, kept+"\n", nil), loggedInAs(loginName), ""), jiraLogin)

			// Act
			token, err := item.Read(t.Context())

			// Assert
			if err != nil || token != jiraCLIToken {
				t.Errorf("Read = %q, %v; want the decoded token", token, err)
			}
		})
	}
}

func TestJiraCLIsItemGoKeyringCannotDecodeIsUnreadAndUnquoted(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	kept := "go-keyring-base64:!!" + jiraCLIToken
	item := jiraCLIItem(t, onMacOS(answeringRunner(&runs, kept+"\n", nil), loggedInAs(loginName), ""), jiraLogin)

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNotRead) || strings.Contains(err.Error(), jiraCLIToken) {
		t.Errorf("Read = %v, want %v without what the item holds", err, keychain.ErrNotRead)
	}
}

func TestJiraCLIsItemSecurityFindsNoneOfIsNotStored(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	item := jiraCLIItem(t, onMacOS(answeringRunner(&runs, "", exitedWith(44)), loggedInAs(loginName), ""), jiraLogin)

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNotStored) {
		t.Errorf("Read = %v, want %v", err, keychain.ErrNotStored)
	}
}

func TestJiraCLIsItemIsLookedUpInTheSecretServiceByGoKeyringsAttributes(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := jiraCLIItem(t, onLinux(service.run), jiraLogin)
	service.answerLookup(func() ([]byte, error) { return []byte(jiraCLIToken), nil })

	// Act
	token, err := item.Read(t.Context())

	// Assert
	if err != nil || token != jiraCLIToken {
		t.Fatalf("Read = %q, %v; want jira-cli's token", token, err)
	}

	runs := service.ran()
	if got := strings.Join(runs[len(runs)-1].program.Args, " "); got != "lookup -- service jira-cli username jdoe" {
		t.Errorf("secret-tool ran with %q, want go-keyring's service and username", got)
	}
}

func TestJiraCLIsItemForALoginLikeAnOptionIsLookedUpAsAValue(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := jiraCLIItem(t, onLinux(service.run), "--help")

	// Act
	_, _ = item.Read(t.Context())

	// Assert
	runs := service.ran()
	if got := strings.Join(runs[len(runs)-1].program.Args, " "); got != "lookup -- service jira-cli username --help" {
		t.Errorf("secret-tool ran with %q, want its options ended before go-keyring's attributes", got)
	}
}

func TestJiraCLIsItemTheSecretServiceHoldsNoneOfIsNotStored(t *testing.T) {
	t.Parallel()

	// Arrange
	item := jiraCLIItem(t, onLinux(newSecretService().run), jiraLogin)

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNotStored) {
		t.Errorf("Read = %v, want %v", err, keychain.ErrNotStored)
	}
}

func TestJiraCLIsItemForALoginWithAControlCharacterRunsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	item := jiraCLIItem(t, onMacOS(answeringRunner(&runs, jiraCLIToken, nil), loggedInAs(loginName), ""), "jdoe\nx")

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNameNotPrintable) || len(runs) != 0 {
		t.Errorf("Read = %v after %d runs, want %v before anything runs", err, len(runs), keychain.ErrNameNotPrintable)
	}
}

func TestJiraCLIsItemIsRefusedWhereNoKeychainIsFound(t *testing.T) {
	t.Parallel()

	// Arrange
	finding, err := keychain.Remembered(keychain.Platform{GOOS: "plan9"}).Find(t.Context())
	if err != nil {
		t.Fatalf("finding the keychain: %v", err)
	}

	// Act
	_, err = finding.JiraCLI(jiraLogin)

	// Assert
	if !errors.Is(err, keychain.ErrNoKeychain) {
		t.Errorf("JiraCLI = %v, want %v", err, keychain.ErrNoKeychain)
	}
}

func TestJiraCLIsItemSaysWhereItIsKept(t *testing.T) {
	t.Parallel()

	// Arrange
	item := jiraCLIItem(t, onMacOS(answeringRunner(new([]ran), "", nil), loggedInAs(loginName), ""), jiraLogin)

	// Act
	where := item.Where()

	// Assert
	if where != "the macOS keychain (jira-cli)" {
		t.Errorf("Where = %q, want the keychain and jira-cli's service, no login", where)
	}
}
