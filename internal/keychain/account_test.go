// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

// Whose an item is: the account each is kept for, the login name of the
// user, and a store refused where no name can be found. On macOS a lookup
// that fails refuses a store anyway, for want of the account's home
// (home_test.go), so $USER standing in for a lookup that fails is proved on
// the Secret Service, which needs none.

import (
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
)

func TestAKeychainStoreNamesTheAccountAfterTheUser(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		lookup  keychain.UserLookup
		user    string
		account string
	}{
		"the current user's login name": {lookup: loggedInAs(loginName), user: "someone-else", account: `"jacob"`},
		"$USER when the user has no login name": {
			lookup: loggedInAs(""), user: "fallback", account: `"fallback"`,
		},
		"a name quoted for security": {lookup: loggedInAs(""), user: `two "words"`, account: `"two \"words\""`},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			store := storeOn(t, onMacOS(recordingRunner(&runs, nil), tt.lookup, tt.user))

			// Act
			err := store(t.Context(), jiraItem, "s3cret")

			// Assert
			want := "add-generic-password -U -a " + tt.account + ` -s "` + jiraItem + `" -w "s3cret"` + "\n"
			if err != nil || len(runs) != 2 || runs[0].input != want {
				t.Errorf("store sent %+v, %v; want the line %q, then a read back", runs, err, want)
			}
		})
	}
}

func TestAKeychainStoreRefusesWithoutAnAccountName(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		lookup keychain.UserLookup
		causes []error
	}{
		"the lookup fails": {lookup: failedLookup, causes: []error{keychain.ErrNoAccount, errUnknownUser}},
		"no login name":    {lookup: loggedInAs(""), causes: []error{keychain.ErrNoAccount}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			store := storeOn(t, onMacOS(recordingRunner(&runs, nil), tt.lookup, ""))

			// Act
			err := store(t.Context(), jiraItem, "s3cret")

			// Assert
			for _, cause := range tt.causes {
				if !errors.Is(err, cause) {
					t.Errorf("store = %v; want it to wrap %v", err, cause)
				}
			}

			if len(runs) != 0 {
				t.Errorf("store ran %d programs without an account, want none", len(runs))
			}
		})
	}
}

func TestASecretServiceStoreNamesTheAccountAfterUserWhenTheLookupFails(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	platform := onLinux(service.run)
	platform.CurrentUser, platform.Getenv = failedLookup, userIs("fallback")
	store := storeOn(t, platform)

	// Act
	err := store(t.Context(), jiraItem, "s3cret")

	// Assert
	var accounts []string

	for _, run := range service.ran() {
		if run.program.Args[0] == storeStep && wordAfter(run.program.Args, "service") == jiraItem {
			accounts = append(accounts, wordAfter(run.program.Args, "account"))
		}
	}

	if err != nil || len(accounts) != 1 || accounts[0] != "fallback" {
		t.Errorf("store = %v, keeping the item for the accounts %q; want it kept for $USER, fallback", err, accounts)
	}
}
