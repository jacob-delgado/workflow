// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

// Whose keychain security reaches: the account's own, found through the home
// directory the user database gives, whatever HOME this process was handed,
// and none at all where that lookup cannot say.

import (
	"context"
	"errors"
	"os/user"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
)

// accountHomeDir is the home directory the user database gives the user
// loggedInAs finds: never the HOME the tests run under.
const accountHomeDir = "/Users/jacob"

// homelessAs is a user lookup that finds a user whose login name is name and
// for whom the user database names no home directory.
func homelessAs(name string) keychain.UserLookup {
	return func() (*user.User, error) {
		return &user.User{Username: name}, nil
	}
}

// homeHanded is the HOME a run's environment hands security: the last one
// it sets, as the process's own environment is extended, or "" where it sets
// none.
func homeHanded(program ran) string {
	home := ""

	for _, variable := range program.program.Env {
		if value, ok := strings.CutPrefix(variable, "HOME="); ok {
			home = value
		}
	}

	return home
}

// operation is what a case asks of an item.
type operation func(ctx context.Context, item keychain.Item) error

// storing stores a secret in item.
func storing(ctx context.Context, item keychain.Item) error {
	return item.Store(ctx, "s3cret")
}

// reading reads item's secret, keeping only whether it could.
func reading(ctx context.Context, item keychain.Item) error {
	_, err := item.Read(ctx)

	return err
}

// deleting deletes item's secret.
func deleting(ctx context.Context, item keychain.Item) error {
	return item.Delete(ctx)
}

func TestEverySecurityRunIsHandedTheAccountsOwnHome(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		act  operation
		runs int
	}{
		"a store and its read back": {act: storing, runs: 2},
		"a read":                    {act: reading, runs: 1},
		"a delete":                  {act: deleting, runs: 1},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			item := itemOn(t, onMacOS(recordingRunner(&runs, nil), loggedInAs(loginName), ""), slackService)

			err := item.Store(t.Context(), "s3cret")
			if err != nil {
				t.Fatalf("storing the secret first: %v", err)
			}

			runs = runs[:0]

			// Act
			err = tt.act(t.Context(), item)

			// Assert
			if err != nil || len(runs) != tt.runs {
				t.Fatalf("%s = %v after %d runs, want none after %d", name, err, len(runs), tt.runs)
			}

			for _, run := range runs {
				if home := homeHanded(run); home != accountHomeDir {
					t.Errorf("security %v ran with HOME %q, want the account's own %q", run.program.Args, home, accountHomeDir)
				}
			}
		})
	}
}

func TestASecurityRunFailsClosedWithoutTheAccountsHome(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		lookup keychain.UserLookup
		act    operation
		want   error
		cause  error
	}{
		"a store, the lookup failing": {
			lookup: failedLookup, act: storing, want: keychain.ErrNotKept, cause: errUnknownUser,
		},
		"a read, the lookup failing": {
			lookup: failedLookup, act: reading, want: keychain.ErrNotRead, cause: errUnknownUser,
		},
		"a delete, the lookup failing": {
			lookup: failedLookup, act: deleting, want: keychain.ErrNotDeleted, cause: errUnknownUser,
		},
		"a store, no home named":  {lookup: homelessAs(loginName), act: storing, want: keychain.ErrNotKept},
		"a read, no home named":   {lookup: homelessAs(loginName), act: reading, want: keychain.ErrNotRead},
		"a delete, no home named": {lookup: homelessAs(loginName), act: deleting, want: keychain.ErrNotDeleted},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			item := itemOn(t, onMacOS(recordingRunner(&runs, nil), tt.lookup, loginName), slackService)

			// Act
			err := tt.act(t.Context(), item)

			// Assert
			if !errors.Is(err, tt.want) || len(runs) != 0 {
				t.Errorf("%s = %v after %d runs; want %v and security never run", name, err, len(runs), tt.want)
			}

			if tt.cause != nil && !errors.Is(err, tt.cause) {
				t.Errorf("%s = %v; want it to wrap the lookup's %v", name, err, tt.cause)
			}
		})
	}
}

func TestASecurityRunWhoseLookupFailedSaysSoRatherThanThatNoHomeIsNamed(t *testing.T) {
	t.Parallel()

	cases := map[string]operation{"storing": storing, "reading": reading, "deleting": deleting}

	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			item := itemOn(t, onMacOS(recordingRunner(&runs, nil), failedLookup, loginName), slackService)

			// Act
			err := act(t.Context(), item)

			// Assert
			if err == nil || !strings.Contains(err.Error(), "looking up the current user") ||
				strings.Contains(err.Error(), "names no home") {
				t.Errorf("%s = %v; want the lookup's own failure, not a home the user database does not name", name, err)
			}
		})
	}
}
