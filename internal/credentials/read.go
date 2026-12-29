// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials

import (
	"errors"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// Source is where a credential's value came from.
type Source int

const (
	// SourceNone is no source at all: none is set.
	SourceNone Source = iota
	// SourceKeychainItem is an item of the keychain.
	SourceKeychainItem
	// SourceFile is a configuration file.
	SourceFile
	// SourceVariable is an environment variable.
	SourceVariable
	// SourceProgram is a program's output.
	SourceProgram
	// SourceJiraCLIKeyring is the keychain item jira-cli keeps its token
	// in.
	SourceJiraCLIKeyring
	// SourceJiraCLIVariable is the environment variable jira-cli reads its
	// token from.
	SourceJiraCLIVariable
	// SourceJiraCLINetrc is the .netrc machine jira-cli reads its token
	// from, the file named.
	SourceJiraCLINetrc
)

// Origin is where a credential came from: its Source, and the name of the
// item, the variable or the program, where the source has one.
type Origin struct {
	Source Source
	Name   string
}

// String is the origin in doctor's words, never the credential.
func (o Origin) String() string {
	return map[Source]string{
		SourceNone:         "no token configured",
		SourceKeychainItem: "the keychain item " + o.Name,
		SourceFile:         "the configuration file",
		SourceVariable:     "the " + o.Name + " environment variable",
		SourceProgram:      "token_command",
		// jira-cli's are named for whose they are, never by the login
		// they are kept under.
		SourceJiraCLIKeyring:  "jira-cli's keyring item",
		SourceJiraCLIVariable: "jira-cli's " + o.Name + " environment variable",
		SourceJiraCLINetrc:    "jira-cli's machine in " + o.Name,
	}[o.Source]
}

// Spelled is the source as doctor's JSON spells it: none, keychain_item,
// file, variable, program, jira_cli_keyring, jira_cli_variable or
// jira_cli_netrc. A map keyed by every Source, so exhaustive names one added
// later until it is spelled here.
func (s Source) Spelled() string {
	return map[Source]string{
		SourceNone:            "none",
		SourceKeychainItem:    "keychain_item",
		SourceFile:            "file",
		SourceVariable:        "variable",
		SourceProgram:         "program",
		SourceJiraCLIKeyring:  "jira_cli_keyring",
		SourceJiraCLIVariable: "jira_cli_variable",
		SourceJiraCLINetrc:    "jira_cli_netrc",
	}[s]
}

// Outcome is what a read of a keychain item found.
type Outcome int

const (
	// OutcomeKept is an item that holds a secret.
	OutcomeKept Outcome = iota
	// OutcomeNotStored is an item that holds none.
	OutcomeNotStored
	// OutcomeLocked is a keychain that did not answer as an unlocked one
	// does.
	OutcomeLocked
	// OutcomeUnreadable is an item that could not be read for any other
	// reason.
	OutcomeUnreadable
)

// OutcomeOf is what a read of a keychain item that failed with err found,
// told by the keychain's sentinels: nil is Kept.
func OutcomeOf(err error) Outcome {
	switch {
	case err == nil:
		return OutcomeKept
	case errors.Is(err, keychain.ErrNotStored):
		return OutcomeNotStored
	case errors.Is(err, keychain.ErrKeychainLocked):
		return OutcomeLocked
	default:
		return OutcomeUnreadable
	}
}

// StoreOf is where credentials are kept, by what finding found of this
// machine's keychain: the macOS keychain or the Secret Service, by the
// program it is reached through, whether it answered or refused, which fails
// closed; the files where there is none; and Unknown while nothing has been
// found. Maps keyed by every Stage and every Backend, as Apply's is.
func StoreOf(finding keychain.Finding) config.CredentialStore {
	keychainStore := map[keychain.Backend]config.CredentialStore{
		keychain.BackendSecurity:   config.CredentialStoreMacOSKeychain,
		keychain.BackendSecretTool: config.CredentialStoreSecretService,
	}[finding.Outcome().Backend()]

	return map[keychain.Stage]config.CredentialStore{
		keychain.StageUnknown:   config.CredentialStoreUnknown,
		keychain.StageProbing:   config.CredentialStoreUnknown,
		keychain.StageAvailable: keychainStore,
		keychain.StageAbsent:    config.CredentialStoreFiles,
		keychain.StageUnusable:  keychainStore,
	}[finding.Stage()]
}
