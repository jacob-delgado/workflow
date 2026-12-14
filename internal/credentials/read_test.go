// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

func TestAnOriginSaysWhereACredentialCameFrom(t *testing.T) {
	t.Parallel()

	item := "workflow-jira " + jiraURL
	cases := map[credentials.Origin]string{
		{Source: credentials.SourceKeychainItem, Name: item}:     "the keychain item " + item,
		{Source: credentials.SourceFile}:                         "the configuration file",
		{Source: credentials.SourceVariable, Name: "JIRA_TOKEN"}: "the JIRA_TOKEN environment variable",
		{Source: credentials.SourceProgram}:                      "token_command",
		{Source: credentials.SourceNone}:                         "no token configured",
	}

	for origin, want := range cases {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			// Act
			got := origin.String()

			// Assert
			if got != want {
				t.Errorf("String = %q, want %q", got, want)
			}
		})
	}
}

func TestTheOutcomeOfEachRead(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		err  error
		want credentials.Outcome
	}{
		"a secret kept":     {err: nil, want: credentials.OutcomeKept},
		"no secret kept":    {err: fmt.Errorf("reading: %w", keychain.ErrNotStored), want: credentials.OutcomeNotStored},
		"a locked keychain": {err: keychain.ErrKeychainLocked, want: credentials.OutcomeLocked},
		"any other failure": {err: keychain.ErrNotRead, want: credentials.OutcomeUnreadable},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := credentials.OutcomeOf(tt.err)

			// Assert
			if got != tt.want {
				t.Errorf("OutcomeOf(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// errLocked is what secret-tool says as it refuses to store into a locked
// collection.
var errLocked = &proc.ExitError{
	Program: "secret-tool", Code: 1, Stderr: "secret-tool: Cannot create an item in a locked collection",
}

// secretService is a Secret Service that keeps the last secret stored and
// answers each lookup with it, or refuses every run with refusal.
func secretService(refusal error) keychain.Runner {
	var held []byte

	return func(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
		switch {
		case refusal != nil:
			return nil, refusal
		case program.Args[0] == "store":
			held = input
		case program.Args[0] == "lookup":
			return held, nil
		}

		return nil, nil
	}
}

// onLinux is a Linux with secret-tool, run through run.
func onLinux(run keychain.Runner) keychain.Platform {
	return keychain.Platform{
		GOOS: "linux", Run: run, Exists: func(path string) bool { return path == "/usr/bin/secret-tool" },
		Getenv: func(string) string { return "" },
	}
}

func TestTheStoreOfEachFinding(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		platform keychain.Platform
		want     config.CredentialStore
	}{
		"macOS":                   {platform: keychain.Platform{GOOS: "darwin"}, want: config.CredentialStoreMacOSKeychain},
		"a Secret Service":        {platform: onLinux(secretService(nil)), want: config.CredentialStoreSecretService},
		"a locked Secret Service": {platform: onLinux(secretService(errLocked)), want: config.CredentialStoreSecretService},
		"no keychain":             {platform: keychain.Platform{GOOS: "linux"}, want: config.CredentialStoreFiles},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			finding, err := keychain.Remembered(tt.platform).Find(t.Context())
			if err != nil {
				t.Fatalf("finding the keychain: %v", err)
			}

			// Act
			got := credentials.StoreOf(finding)

			// Assert
			if got != tt.want {
				t.Errorf("StoreOf = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTheStoreOfNoFindingIsUnknown(t *testing.T) {
	t.Parallel()

	// Act
	got := credentials.StoreOf(keychain.Finding{})

	// Assert
	if got != config.CredentialStoreUnknown {
		t.Errorf("StoreOf = %v, want %v", got, config.CredentialStoreUnknown)
	}
}
