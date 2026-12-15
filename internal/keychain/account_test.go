// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

// Whose an item is: the account each is kept for, the login name of the
// user, and a store refused where no name can be found.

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
		"$USER when the lookup fails":   {lookup: failedLookup, user: "fallback", account: `"fallback"`},
		"$USER when the user has no login name": {
			lookup: loggedInAs(""), user: "fallback", account: `"fallback"`,
		},
		"a name quoted for security": {lookup: failedLookup, user: `two "words"`, account: `"two \"words\""`},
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
