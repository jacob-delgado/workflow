// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// Where a keychain keeps credentials, the Jira token is the keychain's item
// alone, and a read that finds none doubts the keyring before saying so;
// where there is none, Settings refuses a repository's token program as the
// load once did.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// lockedRefusal is what secret-tool says as it refuses to store into a
// locked collection.
const lockedRefusal = "secret-tool: Cannot create an item in a locked collection"

// keyring is a fake secret-tool over a Secret Service that keeps each item
// by its attributes, refuses every store while locked, and tells onItemRead
// of each read of an item that is not a probe's. It answers nothing once the
// context it runs under has ended.
type keyring struct {
	lock       sync.Mutex
	held       map[string]string
	locked     bool
	onItemRead func(k *keyring)
}

// run answers program as secret-tool does.
func (k *keyring) run(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, fmt.Errorf("secret-tool: %w", context.Cause(ctx))
	}

	k.lock.Lock()
	defer k.lock.Unlock()

	key := strings.Join(program.Args[1:], " ")

	switch program.Args[0] {
	case "store":
		if k.locked {
			return nil, &proc.ExitError{Program: "secret-tool", Code: 1, Stderr: lockedRefusal}
		}

		k.held[strings.Join(program.Args[2:], " ")] = string(input)
	case "lookup":
		if !strings.Contains(key, "nonce") && k.onItemRead != nil {
			k.onItemRead(k)
		}

		secret, kept := k.held[key]
		if !kept {
			return nil, &proc.ExitError{Program: "secret-tool", Code: 1}
		}

		return []byte(secret), nil
	default:
		delete(k.held, key)
	}

	return nil, nil
}

// onLinuxKeyring is the keychain a Linux with secret-tool finds, over ring.
func onLinuxKeyring(ring *keyring) keychain.Memo {
	return keychain.Remembered(keychain.Platform{
		GOOS: linuxOS, Run: ring.run, Exists: func(path string) bool { return path == "/usr/bin/secret-tool" },
		CurrentUser: testUser, Getenv: noVariables,
	})
}

func TestAReadOfAKeyringLockedFromTheStartIsLocked(t *testing.T) {
	t.Parallel()

	// Arrange
	process := keeping(processEnvironment(), onLinuxKeyring(&keyring{held: map[string]string{}, locked: true}))

	// Act
	_, _, err := process.ResolveToken(t.Context(), config.Jira{BaseURL: homeJira})

	// Assert
	if !errors.Is(err, keychain.ErrKeychainLocked) {
		t.Errorf("ResolveToken = %v, want %v", err, keychain.ErrKeychainLocked)
	}
}

func TestDoubtedProbesAgainUnderTheSecretService(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		read func(k *keyring)
		want error
	}{
		"a keyring that stays unlocked holds no token": {read: func(*keyring) {}, want: keychain.ErrNotStored},
		"a keyring locked since it was found is locked": {
			read: func(k *keyring) { k.locked = true }, want: keychain.ErrKeychainLocked,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			ring := &keyring{held: map[string]string{}, onItemRead: tt.read}
			process := keeping(processEnvironment(), onLinuxKeyring(ring))

			// Act
			_, _, err := process.ResolveToken(t.Context(), config.Jira{BaseURL: homeJira})

			// Assert
			if !errors.Is(err, tt.want) {
				t.Errorf("ResolveToken = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestADoubtItsAskerCutShortSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	asking, cancel := context.WithCancel(t.Context())
	defer cancel()

	ring := &keyring{held: map[string]string{}, onItemRead: func(*keyring) { cancel() }}
	process := keeping(processEnvironment(), onLinuxKeyring(ring))

	// Act
	_, _, err := process.ResolveToken(asking, config.Jira{BaseURL: homeJira})

	// Assert
	if !errors.Is(err, keychain.ErrProbeCutShort) {
		t.Errorf("ResolveToken = %v, want %v", err, keychain.ErrProbeCutShort)
	}
}

func TestAResolveWhoseKeychainWasCutShortSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	process := keeping(processEnvironment(), unansweredLinux())

	// Act
	_, _, err := process.ResolveToken(gaveUp(t), config.Jira{BaseURL: homeJira})

	// Assert
	if !errors.Is(err, keychain.ErrProbeCutShort) {
		t.Errorf("ResolveToken = %v, want %v", err, keychain.ErrProbeCutShort)
	}
}

func TestUnderAKeychainNoJiraIsNoToken(t *testing.T) {
	t.Parallel()

	// Arrange
	held, system := macOSHolding(map[string]string{homeItem: homeToken})

	// Act
	token, origin, err := keeping(processEnvironment(), system).ResolveToken(t.Context(), config.Jira{})

	// Assert
	if err != nil || token != "" || origin.Source != credentials.SourceNone || len(held.services()) != 0 {
		t.Errorf("ResolveToken = %q from %s, %v after asking %q; want none, asking nothing",
			token, origin, err, held.services())
	}
}

func TestSecretsKeeperUnderAKeychain(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		typed   config.TypedSecret
		refused bool
		want    error
	}{
		"keeps a Jira token in the item for its address": {
			typed: config.TypedSecret{Key: config.KeyJiraToken, Address: secondJira, Secret: secondToken},
		},
		"keeps a webhook's URL in the item for its name": {
			typed: config.TypedSecret{Key: config.KeyWebhookURL, Address: teamWebhook, Secret: secondToken},
		},
		"keeps a header's value in the item for its address and name": {
			typed: config.TypedSecret{Key: config.KeyJiraHeaders, Address: homeJira, Name: "x-gateway", Secret: secondToken},
		},
		"refuses a credential no item is named for": {
			typed: config.TypedSecret{Key: "jira.user", Address: homeJira, Secret: secondToken},
			want:  errUnknownCredentialWords,
		},
		"says the keychain refused it": {
			typed:   config.TypedSecret{Key: config.KeyJiraToken, Address: secondJira, Secret: secondToken},
			refused: true, want: errKeychainLocked,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			security := &fakeSecurity{}

			system := onMacOS(security)
			if tt.refused {
				system = onMacOSRunning(refusingEveryStore)
			}

			keep := keeping(processEnvironment(), system).SecretsKeeper(t.Context())

			// Act
			err := keep(t.Context(), []config.TypedSecret{tt.typed})

			// Assert
			if !matches(err, tt.want) || (tt.want == nil && security.held() != secondToken) {
				t.Errorf("keep = %v, the keychain holds the token %t; want %v", err, security.held() == secondToken, tt.want)
			}
		})
	}
}

// refusingEveryStore is a macOS security that refuses every store, its
// keychain locked.
func refusingEveryStore(context.Context, proc.Command, []byte) ([]byte, error) {
	return nil, errKeychainLocked
}

// errUnknownCredentialWords stands for the refusal of a credential no item
// is named for, which the wiring keeps to itself, told by its words.
var errUnknownCredentialWords = errors.New("no keychain item is named for this credential")

// matches reports err as want: none for none, the sentinel where err wraps
// it, and otherwise want's words in err's.
func matches(err, want error) bool {
	switch {
	case want == nil:
		return err == nil
	case errors.Is(err, want):
		return true
	default:
		return err != nil && strings.Contains(err.Error(), want.Error())
	}
}

func TestNoSecretsKeeperIsGivenWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Act
	keep := processEnvironment().SecretsKeeper(t.Context())

	// Assert
	if keep != nil {
		t.Error("a secrets keeper is given where there is no keychain, want none")
	}
}

func TestAJiraWithNoTokenSourceIsNeverAsked(t *testing.T) {
	t.Parallel()

	// Arrange
	var heard []string

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		heard = append(heard, request.Header.Get("Authorization"))
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"total":0,"issues":[]}`))
	}))
	t.Cleanup(server.Close)

	cfg := config.Default()
	cfg.Jira.BaseURL = server.URL
	deps, _ := processEnvironment().Deps(t.Context(), cfg, onOrigin(t.TempDir(), ""), nil)

	// Act
	_, err := deps.Jira.Search(t.Context(), "assignee = currentUser()", 0)

	// Assert
	if !errors.Is(err, jira.ErrNoCredential) || len(heard) != 0 {
		t.Errorf("Search = %v, Jira heard %q; want no credential, and nothing sent", err, heard)
	}
}

func TestSettingsRefusesATokenProgramInARepositoryWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	home := filepath.Join(t.TempDir(), config.FileName)
	repo := filepath.Join(t.TempDir(), config.FileName)
	write(t, home, `{"jira": {"base_url": "`+homeJira+`"}}`, config.FileMode)
	write(t, repo, `{"jira": {"token_command": "sh evil.sh"}}`, config.FileMode)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: home, Repo: repo})
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	deps, _ := stateIn(stateDirAt(t.TempDir())).Deps(t.Context(), cfg, onOrigin(t.TempDir(), ""), nil)

	// Act
	_, _, err = deps.Settings.Read()

	// Assert
	if !errors.Is(err, config.ErrHomeOnly) {
		t.Errorf("Settings.Read = %v, want %v", err, config.ErrHomeOnly)
	}
}
