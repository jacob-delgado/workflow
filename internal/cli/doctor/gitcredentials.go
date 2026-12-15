// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// shellHelper is how a helper git runs as a shell command is named: its
// text is never shown, since it can hold a password of its own.
const shellHelper = "a shell command"

// plaintextHelper is git's helper that keeps passwords in a file, unencrypted.
const plaintextHelper = "store"

// helperFacts is one credential helper git asks for the base remote's
// password, as both reports give it: its program, whether it keeps them in
// the keychain this system offers, and, where it does not, the warning; and
// that keychain's backend, which the prose report's advice names.
type helperFacts struct {
	Helper   string `json:"helper"`
	Keychain bool   `json:"keychain"`
	Warning  string `json:"warning,omitempty"`
	offered  keychain.Backend
}

// credentialHelperFacts are the helpers git asks for a password to remote in
// repository, each held to the keychain memo's system offers: macOS's, and
// Linux's Secret Service whether or not one answers there, since a helper
// that keeps git's passwords outside it is worth a warning either way. Any
// other system offers none to hold them to, and none is checked; nor where
// git asks none, over SSH say. remote is the base remote's URL as git
// remote get-url gives it, url.<base>.insteadOf applied; a pushurl, or a
// pushInsteadOf, that sends a push elsewhere is not followed.
func credentialHelperFacts(
	ctx context.Context, memo keychain.Memo, repository gitrepo.Repository, remote string,
) []helperFacts {
	backend, offered := memo.Offers()
	if !offered {
		return nil
	}

	helpers := repository.CredentialHelpers(ctx, remote)
	facts := make([]helperFacts, 0, len(helpers))

	for _, helper := range helpers {
		facts = append(facts, heldTo(helperProgram(helper), backend))
	}

	return facts
}

// helperProgram is the program a helper runs, by the name git gives it:
// git-credential-<name>'s name, or a path's last element so named, without
// any of its arguments; or shellHelper for a shell command.
func helperProgram(helper gitrepo.CredentialHelper) string {
	command := strings.TrimSpace(string(helper))
	if strings.HasPrefix(command, "!") {
		return shellHelper
	}

	return sanitize.Line(strings.TrimPrefix(filepath.Base(firstWord(command)), "git-credential-"))
}

// firstWord is the program command names, as the shell git runs a helper
// through reads it: the text inside a leading pair of quotes, a path with a
// space in it say, else all before the first space or tab. It approximates
// the shell: no escape, and no quote within a word, is read.
func firstWord(command string) string {
	for _, quote := range []string{`"`, "'"} {
		if quoted, found := strings.CutPrefix(command, quote); found {
			word, _, _ := strings.Cut(quoted, quote)

			return word
		}
	}

	word, _, _ := strings.Cut(strings.ReplaceAll(command, "\t", " "), " ")

	return word
}

// keychainHelpers are the helpers that keep git's passwords in the keychain
// backend reaches, the one to set first: osxkeychain, or Git Credential
// Manager, in the macOS keychain; libsecret in the Secret Service.
func keychainHelpers(backend keychain.Backend) []string {
	return map[keychain.Backend][]string{
		keychain.BackendSecurity:   {"osxkeychain", "manager", "manager-core"},
		keychain.BackendSecretTool: {"libsecret"},
	}[backend]
}

// heldTo is program's facts held to the keychain backend reaches: kept
// there, or a warning that says where it keeps them instead, store's file
// by name.
func heldTo(program string, backend keychain.Backend) helperFacts {
	switch {
	case slices.Contains(keychainHelpers(backend), program):
		return helperFacts{Helper: program, Keychain: true, offered: backend}
	case program == plaintextHelper:
		return helperFacts{Helper: program, Warning: program + " keeps git's passwords in plaintext, " +
			"in ~/.git-credentials by default", offered: backend}
	default:
		return helperFacts{
			Helper: program, Warning: program + " keeps git's passwords outside " + backend.String(), offered: backend,
		}
	}
}

// row is the helper's Git helper row in the prose report.
func (facts helperFacts) row() string {
	if facts.Keychain {
		return facts.Helper + " (keeps git's passwords in the keychain)"
	}

	return facts.Warning
}

// reportCredentialHelpers writes a Git helper row for each of helpers, and,
// where any keeps git's passwords outside the keychain it was held to, what
// to set instead: a warning, which leaves the run's verdict as it was.
func reportCredentialHelpers(out io.Writer, helpers []helperFacts) {
	for _, helper := range helpers {
		field(out, "Git helper", helper.row())
	}

	warned := slices.IndexFunc(helpers, func(helper helperFacts) bool { return !helper.Keychain })
	if warned < 0 {
		return
	}

	backend := helpers[warned].offered
	fmt.Fprintf(out, "\nKeep git's passwords in %s: set credential.helper to %s, "+
		"and remove each helper warned of above.\n", backend, keychainHelpers(backend)[0])
}
