// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// jiraItem is the keychain item the token for jiraAddress is kept in.
const jiraItem keychain.Service = "workflow-jira " + jiraAddress

// errKeychainLocked is a keychain that would not store.
var errKeychainLocked = errors.New("the keychain is locked")

// fakeKeychain is a keychain that keeps what it is handed, and the item it
// was kept under.
type fakeKeychain struct {
	service keychain.Service
	stored  string
}

// store keeps secret under service.
func (k *fakeKeychain) store(_ context.Context, service keychain.Service, secret string) error {
	k.service, k.stored = service, secret

	return nil
}

// refusingKeychain is a keychain that will not store.
func refusingKeychain(context.Context, keychain.Service, string) error {
	return errKeychainLocked
}

func TestWriteKeepsTheTokenOutOfTheFileWhereThereIsAKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := &fakeKeychain{}
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = kept.store
	request := answered()

	// Act
	written, err := guide.Write(t.Context(), request)
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Assert
	contents, err := os.ReadFile(written.Path)
	if err != nil {
		t.Fatalf("reading what was written: %v", err)
	}

	cfg, _, err := config.ReadFile(written.Path)
	if err != nil || strings.Contains(string(contents), typedToken) || cfg.Jira.Token != "" {
		t.Errorf("the file holds the token (%v):\n%s", err, contents)
	}

	if kept.stored != typedToken || kept.service != jiraItem || !written.Keychain {
		t.Errorf("the keychain kept %q under %q (written %+v), want the typed token under %q",
			kept.stored, kept.service, written, jiraItem)
	}
}

func TestWriteKeepsTheTokenInAPrivateFileWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())

	// Act
	written, err := guide.Write(t.Context(), answered())
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Assert
	cfg, _, err := config.ReadFile(written.Path)
	if err != nil || cfg.Jira.Token.Reveal() != typedToken || written.Keychain {
		t.Errorf("wrote %+v (%v), keychain %t; want the token in the file alone", cfg.Redacted().Jira, err,
			written.Keychain)
	}

	info, err := os.Stat(written.Path)
	if err != nil || info.Mode().Perm() != config.FileMode {
		t.Errorf("the file's mode = %v (%v), want %v", info.Mode().Perm(), err, config.FileMode)
	}
}

func TestWriteReportsAKeychainThatWouldNotStore(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = refusingKeychain
	request := answered()

	// Act
	_, err := guide.Write(t.Context(), request)

	// Assert
	if !errors.Is(err, errKeychainLocked) {
		t.Errorf("Write = %v, want the keychain's refusal", err)
	}
}

func TestWriteIgnoresTheKeychainWithJiraLeftOut(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = (&fakeKeychain{}).store
	request := setup.Request{}

	// Act
	written, err := guide.Write(t.Context(), request)

	// Assert
	if err != nil || written.Keychain {
		t.Errorf("Write = %+v, %v; want the file written with nothing for the keychain", written, err)
	}
}

// keptNothing is an undo that notes it was called, taking nothing back.
func keptNothing(undone *bool) setup.Undo {
	return func() error {
		*undone = true

		return nil
	}
}

func TestKeepSecretsRefusesAnEmptyToken(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := &fakeKeychain{}
	undone := false

	// Act
	err := setup.KeepSecrets(t.Context(), kept.store, keptNothing(&undone),
		[]setup.Secret{setup.JiraSecret(config.Jira{BaseURL: jiraAddress})})

	// Assert
	if !errors.Is(err, setup.ErrNoToken) || kept.stored != "" || !undone {
		t.Errorf("KeepSecrets = %v, keychain %q, undone %t; want ErrNoToken, nothing stored and the write taken "+
			"back", err, kept.stored, undone)
	}
}

func TestKeepSecretsWithoutAKeychainIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	undone := false
	secrets := []setup.Secret{setup.JiraSecret(config.Jira{BaseURL: jiraAddress, Token: typedToken})}

	// Act
	err := setup.KeepSecrets(t.Context(), nil, keptNothing(&undone), secrets)

	// Assert
	if !errors.Is(err, setup.ErrNoKeychain) || !undone {
		t.Errorf("KeepSecrets = %v, undone %t; want %v and the write taken back", err, undone, setup.ErrNoKeychain)
	}
}

func TestKeepSecretsKeepsTheTokenInTheItemForItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := &fakeKeychain{}
	undone := false
	settings := config.Jira{BaseURL: "https://jira.other.example/", Token: typedToken, TokenCommand: "pass show jira"}

	// Act
	err := setup.KeepSecrets(t.Context(), kept.store, keptNothing(&undone), []setup.Secret{setup.JiraSecret(settings)})

	// Assert
	if err != nil || undone || kept.service != "workflow-jira https://jira.other.example" || kept.stored != typedToken {
		t.Errorf("KeepSecrets = %v, undone %t, the keychain kept %q under %q; want the token under the "+
			"address's own item", err, undone, kept.stored, kept.service)
	}
}

func TestInKeychainLeavesNoSourceOfTheToken(t *testing.T) {
	t.Parallel()

	// Arrange
	settings := config.Jira{BaseURL: jiraAddress, Token: typedToken, TokenCommand: "pass show jira", TokenEnv: "JIRA"}

	// Act
	held := setup.InKeychain(settings)

	// Assert
	if want := (config.Jira{BaseURL: jiraAddress}); !reflect.DeepEqual(held, want) {
		t.Errorf("InKeychain = a token %t, command %q, env %q; want no source of the token left",
			held.Token != "", held.TokenCommand, held.TokenEnv)
	}
}

func TestWriteWithAnEmptyTokenLeavesTheKeychainAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	stored := false
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = func(context.Context, keychain.Service, string) error {
		stored = true

		return nil
	}
	request := setup.Request{Answers: setup.Answers{Jira: config.Jira{BaseURL: jiraAddress}}}

	// Act
	written, err := guide.Write(t.Context(), request)

	// Assert
	cfg, _, loadErr := config.ReadFile(written.Path)
	if err != nil || stored || written.Keychain || written.Path != guide.Where.Path() || loadErr != nil ||
		cfg.Jira.BaseURL != jiraAddress || cfg.Jira.Token != "" {
		t.Errorf("Write = %+v, %v, keychain called %t; wrote %+v (%v); want the home file written with Jira's "+
			"address and no token, and nothing for the keychain", written, err, stored, cfg.Redacted().Jira, loadErr)
	}
}

func TestWriteWhoseFileCannotBeMadeLeavesTheKeychainAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := &fakeKeychain{}
	guide := setup.Guide{
		Where: setup.Where{HomeDir: filepath.Join(t.TempDir(), "gone")},
		Doer:  acceptingJira(), StoreSecret: kept.store, Git: proc.Run,
	}
	request := answered()

	// Act
	_, err := guide.Write(t.Context(), request)

	// Assert
	if err == nil || kept.stored != "" {
		t.Errorf("Write = %v, keychain %q; want the write refused before the keychain is touched", err, kept.stored)
	}
}

func TestWriteWhoseKeychainFailsLeavesNoFile(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = refusingKeychain
	request := answered()

	// Act
	_, err := guide.Write(t.Context(), request)

	// Assert
	_, statErr := os.Lstat(guide.Where.Path())
	if !errors.Is(err, errKeychainLocked) || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Write = %v, file %v; want the keychain's refusal and no file left", err, statErr)
	}
}
