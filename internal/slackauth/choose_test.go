// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package slackauth_test

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/slackauth"
)

// secretToolPath is the one secret-tool a Secret Service is reached through.
const secretToolPath = "/usr/bin/secret-tool"

// secretService is a fake secret-tool over a Secret Service that keeps one
// value at a time, the last one stored, or refuses every store with refusal.
type secretService struct {
	lock    sync.Mutex
	held    string
	refusal string
}

// run answers program as secret-tool does.
func (s *secretService) run(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	switch {
	case s.refusal != "":
		return nil, &proc.ExitError{Program: "secret-tool", Code: 1, Stderr: s.refusal}
	case program.Args[0] == "store":
		s.held = string(input)
	case program.Args[0] == "lookup":
		return []byte(s.held), nil
	}

	return nil, nil
}

// linuxRunning is a Linux with secret-tool, reached through run, for
// keychainUser.
func linuxRunning(run keychain.Runner) keychain.Platform {
	return keychain.Platform{
		GOOS: "linux", Run: run, Exists: func(path string) bool { return path == secretToolPath },
		CurrentUser: func() (*user.User, error) { return &user.User{Username: keychainUser}, nil },
		Getenv:      func(string) string { return "" },
	}
}

// found is what finding the keychain on platform found.
func found(t *testing.T, platform keychain.Platform) keychain.Finding {
	t.Helper()

	finding, err := keychain.Remembered(platform).Find(t.Context())
	if err != nil {
		t.Fatalf("finding the keychain: %v", err)
	}

	return finding
}

func TestChooseUnderEachFinding(t *testing.T) {
	t.Parallel()

	held := config.Messaging{ClientID: clientID, RefreshToken: oldRefresh}
	named := config.Messaging{ClientID: clientID}
	macOS := func(t *testing.T) keychain.Finding {
		t.Helper()

		return found(t, macOSRunning((&keychainByService{kept: map[string]string{}}).run))
	}
	secretTool := func(t *testing.T) keychain.Finding {
		t.Helper()

		return found(t, linuxRunning((&secretService{}).run))
	}
	cases := map[string]struct {
		finding   func(t *testing.T) keychain.Finding
		messaging config.Messaging
		want      string
	}{
		"the macOS keychain keeps it": {finding: macOS, messaging: named, want: "the macOS keychain (workflow-slack)"},
		"the Secret Service keeps it": {
			finding: secretTool, messaging: named, want: "the Secret Service (workflow-slack)",
		},
		"a file holding it leaves the keychain keeping it": {
			finding: secretTool, messaging: held, want: "the Secret Service (workflow-slack)",
		},
		"a file holding it leaves the macOS keychain keeping it": {
			finding: macOS, messaging: held, want: "the macOS keychain (workflow-slack)",
		},
		"with no keychain the file keeps it": {
			finding: func(t *testing.T) keychain.Finding {
				t.Helper()

				return found(t, keychain.Platform{GOOS: "linux"})
			},
			messaging: named, want: inTheFile,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := config.Config{Messaging: tt.messaging, Path: "/home/example/.workflow.json"}

			// Act
			store := slackauth.Choose(tt.finding(t), cfg, config.SaveLocks{})

			// Assert
			if got := store.Where(); !strings.Contains(got, tt.want) {
				t.Errorf("Choose kept it in %q, want %s", got, tt.want)
			}
		})
	}
}

func TestChooseUnderAKeychainThatCannotBeReachedReadsNothing(t *testing.T) {
	t.Parallel()

	locked := &secretService{refusal: "secret-tool: Cannot create an item in a locked collection"}
	cases := map[string]struct {
		finding func(t *testing.T) keychain.Finding
		want    error
	}{
		"a locked Secret Service": {
			finding: func(t *testing.T) keychain.Finding {
				t.Helper()

				return found(t, linuxRunning(locked.run))
			},
			want: keychain.ErrKeychainLocked,
		},
		"a keychain not yet looked for": {
			finding: func(*testing.T) keychain.Finding { return keychain.Finding{} },
			want:    keychain.ErrNotAsked,
		},
	}

	operations := map[string]func(ctx context.Context, store slackauth.Store) error{
		"load": func(ctx context.Context, store slackauth.Store) error {
			_, err := store.Load(ctx)

			return err
		},
		"save": func(ctx context.Context, store slackauth.Store) error {
			return store.Save(ctx, slackauth.Credentials{})
		},
		"prove": func(ctx context.Context, store slackauth.Store) error { return store.Prove(ctx) },
		"prove a login": func(ctx context.Context, store slackauth.Store) error {
			return store.ProveLogin(ctx)
		},
		"keep a login": func(ctx context.Context, store slackauth.Store) error {
			return store.KeepLogin(ctx, clientID, slackauth.Credentials{})
		},
	}

	for name, tt := range cases {
		for operation, run := range operations {
			t.Run(name+", "+operation, func(t *testing.T) {
				t.Parallel()

				// Arrange
				cfg := config.Config{Messaging: config.Messaging{ClientID: clientID}, Path: "/home/example/.workflow.json"}
				store := slackauth.Choose(tt.finding(t), cfg, config.SaveLocks{})

				// Act
				err := run(t.Context(), store)

				// Assert
				if !errors.Is(err, tt.want) {
					t.Errorf("%s = %v, want %v", operation, err, tt.want)
				}
			})
		}
	}
}

func TestALoginUnderTheKeychainIsRefusedOverAFileThatDoesNotParse(t *testing.T) {
	t.Parallel()

	// Arrange
	home := filepath.Join(t.TempDir(), config.FileName)

	err := os.WriteFile(home, []byte(`{"messaging": `), config.FileMode)
	if err != nil {
		t.Fatalf("writing the file: %v", err)
	}

	cfg := config.Config{Messaging: config.Messaging{ClientID: clientID}, Path: home, Files: config.Files{Home: home}}
	finding := found(t, macOSRunning((&keychainByService{kept: map[string]string{}}).run))

	// Act
	err = slackauth.Choose(finding, cfg, config.SaveLocks{}).ProveLogin(t.Context())

	// Assert
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("ProveLogin = %v, want the file that does not parse refused before the keychain is asked", err)
	}
}
