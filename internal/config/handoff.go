// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"slices"
)

// ErrTokenNotKept is a save's refusal: the keychain did not keep a token
// typed into the editor, so nothing was written.
var ErrTokenNotKept = errors.New("the keychain did not keep the token typed; nothing was saved")

// ErrNoAddress is a save's refusal, where a keychain keeps credentials: a
// secret typed with no address to keep its item under, so nothing was
// written. A Jira token needs jira.base_url, a Confluence token
// confluence.base_url, and a forge token a remote that names its host or
// forge.host; the refusal names the key to set.
var ErrNoAddress = errors.New("a credential typed has no address to keep it under in the keychain, " +
	"so nothing was saved")

// ErrRepositoryAddress is a save's refusal, where a keychain keeps
// credentials: a secret typed would be kept for, and so sent to, an address
// other than the home file's, which a repository's file chose or the save
// would write into one, so nothing was written.
var ErrRepositoryAddress = errors.New("a credential typed would be kept for an address a repository's file sets, " +
	"so nothing was saved")

// TypedSecret is a credential typed into an editor, for a keychain to keep:
// the key it was typed for, the address its item is kept under, and the
// secret.
type TypedSecret struct {
	Key     string
	Address string
	// Name is a header's name, which with Address names a jira.headers
	// value's item; empty for every other key.
	Name   string
	Secret Secret
}

// handOff hands what the file written does not hold to where it is kept: the
// tokens typed to the keychain, then the Slack secrets typed to be placed,
// which spends the refresh token.
func (edit Edit) handOff(incoming Config) error {
	kept := edit.typedKept(incoming)
	if len(kept) > 0 {
		err := edit.KeepSecrets(typedSecrets(edit.addressed(incoming), kept))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrTokenNotKept, err)
		}
	}

	if edit.placesSlackCredentials(incoming) {
		return edit.PlaceSlackCredentials(edit.slackTyped(incoming))
	}

	return nil
}

// typedSlackSecrets reports Slack user-token secrets that differ from the
// ones read: typed into the editor, not sent back as they were shown.
func (edit Edit) typedSlackSecrets(incoming Config) bool {
	return incoming.Messaging.RefreshToken != edit.Read.Messaging.RefreshToken
}

// placesSlackCredentials reports Slack secrets typed that are placed outside
// the file: wherever PlaceSlackCredentials is wired, whatever the file read
// holds, which a keychain ignores. Secrets removed are no secrets typed.
func (edit Edit) placesSlackCredentials(incoming Config) bool {
	return edit.PlaceSlackCredentials != nil && edit.slackTyped(incoming).Messaging.HoldsUserTokenSecrets()
}

// slackTyped is incoming with only the Slack secrets typed into the editor:
// each one sent back as it was read left blank, so the keychain's own stands
// for it where they are placed, never the file's, which a keychain ignores;
// and no access token, which a refresh replaces.
func (edit Edit) slackTyped(incoming Config) Config {
	typed := incoming
	if typed.Messaging.RefreshToken == edit.Read.Messaging.RefreshToken {
		typed.Messaging.RefreshToken = ""
	}

	typed.Messaging.AccessToken, typed.Messaging.ExpiresAt = "", ""

	return typed
}

// heldSecretFields are the credentials incoming may hold in the file: every
// one but a token typed that the keychain will keep.
func (edit Edit) heldSecretFields(incoming Config) []secretField {
	var fields []secretField

	typed := edit.typedKept(incoming)

	for _, kept := range keptCredentials(incoming) {
		if !slices.ContainsFunc(typed, kept.same) {
			fields = append(fields, kept.field)
		}
	}

	return fields
}

// typedKept are the tokens typed into the editor — not sent back as they
// were shown — where a keychain keeps them.
func (edit Edit) typedKept(incoming Config) []keptCredential {
	if edit.KeepSecrets == nil {
		return nil
	}

	var typed []keptCredential

	for _, kept := range keptCredentials(incoming) {
		value := kept.field.value(incoming)
		if value != "" && value != kept.field.value(edit.Read) {
			typed = append(typed, kept)
		}
	}

	return typed
}

// typedSecrets are the tokens kept, typed into incoming, as the keychain is
// handed them: each with its key and the address it is kept for.
func typedSecrets(incoming Config, kept []keptCredential) []TypedSecret {
	typed := make([]TypedSecret, 0, len(kept))
	for _, credential := range kept {
		typed = append(typed, TypedSecret{
			Key: credential.key, Address: credential.address(incoming), Name: credential.name,
			Secret: credential.field.value(incoming),
		})
	}

	return typed
}

// refuseAddressless refuses a token typed, each of typed, with no address in
// incoming to keep its item under, naming each and the key to set.
func refuseAddressless(incoming Config, typed []keptCredential) error {
	var refused []error

	for _, kept := range typed {
		if kept.address(incoming) == "" {
			refused = append(refused, fmt.Errorf("%s: %w; set %s first", kept.key, ErrNoAddress, kept.addressKey))
		}
	}

	return errors.Join(refused...)
}

// refuseRepositoryAddress refuses each token typed, of typed, whose address
// in incoming is not the one the home file alone gives, where edit saves to
// a repository's file: a repository's file may have come from anyone, and
// never chooses where a credential is kept and sent, as `workflow secret
// set` never lets it. It names the key that sets the address.
func (edit Edit) refuseRepositoryAddress(incoming Config, typed []keptCredential) error {
	if edit.Files.Repo == "" || len(typed) == 0 {
		return nil
	}

	home, _, err := LoadLayersAt(Files{Home: edit.Files.Home})
	if err != nil {
		return err
	}

	var refused []error

	for _, kept := range typed {
		if kept.address(edit.addressed(incoming)) != kept.address(edit.addressed(home)) {
			refused = append(refused, fmt.Errorf("%s: %w: %s differs from the home file's; keep it with "+
				"`workflow secret set`, naming the address yourself", kept.key, ErrRepositoryAddress, kept.addressKey))
		}
	}

	return errors.Join(refused...)
}

// addressed is incoming as the keychain addresses its credentials: with
// forge.host the host the base remote names, where it names one, since the
// forge is reached there and its token read from that host's item.
func (edit Edit) addressed(incoming Config) Config {
	if edit.RemoteHost != "" {
		incoming.Forge.Host = edit.RemoteHost
	}

	return incoming
}
