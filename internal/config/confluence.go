// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import "errors"

// The refusals of a confluence.base_url, each naming its key, so a
// Confluence address is never told as Jira's.
var (
	// ErrInvalidConfluenceURL reports a confluence.base_url that is not an
	// absolute https URL, or an http one to this machine, or one carrying a
	// query or a fragment.
	ErrInvalidConfluenceURL = errors.New("confluence.base_url is not an absolute https URL, or http to this machine")
	// ErrCredentialInConfluenceURL reports userinfo embedded in
	// confluence.base_url.
	ErrCredentialInConfluenceURL = errors.New("confluence.base_url carries a username and password")
)

// Confluence describes how to reach a Confluence Data Center instance, which
// workflow only reads. It is optional: with no base URL nothing asks it
// anything.
type Confluence struct {
	// BaseURL is the root of the Confluence instance, with its context path,
	// such as https://wiki.example.com or https://example.com/confluence.
	BaseURL string `json:"base_url"`
	// Token is a personal access token, sent as Bearer. Leave it empty to
	// take the token from TokenCommand or TokenEnv instead, so the file holds
	// no secret. Where a keychain keeps credentials, none of the three is
	// read: the token is the keychain item keychain.ConfluenceToken names for
	// BaseURL alone.
	Token Secret `json:"token"`
	// TokenCommand is a program that prints the token; TokenEnv is an
	// environment variable that holds it. Only the home directory's file may
	// set either.
	TokenCommand string `json:"token_command"`
	TokenEnv     string `json:"token_env"`
}

// Configured reports that a Confluence instance is set, by its base URL.
func (c Confluence) Configured() bool {
	return c.BaseURL != ""
}

// AuthMode reports how requests to this Confluence authenticate where the
// files keep credentials: Bearer wherever a source of the token is set.
func (c Confluence) AuthMode() AuthMode {
	if c.Token == "" && c.TokenCommand == "" && c.TokenEnv == "" {
		return AuthNone
	}

	return AuthBearer
}

// AuthModeUnder is how requests to this Confluence authenticate where store
// keeps credentials, as Jira.AuthModeUnder says of Jira: a keychain keeps a
// token for every address, the files as AuthMode says, and a store not yet
// looked for gives none.
func (c Confluence) AuthModeUnder(store CredentialStore) AuthMode {
	return map[CredentialStore]func(Confluence) AuthMode{
		CredentialStoreUnknown:       func(Confluence) AuthMode { return AuthNone },
		CredentialStoreMacOSKeychain: Confluence.inKeychain,
		CredentialStoreSecretService: Confluence.inKeychain,
		CredentialStoreFiles:         Confluence.AuthMode,
	}[store](c)
}

// inKeychain is how requests authenticate where a keychain keeps the token:
// with one wherever there is a Confluence to send it to.
func (c Confluence) inKeychain() AuthMode {
	if !c.Configured() {
		return AuthNone
	}

	return AuthBearer
}

// missing names the Confluence field still needed where store keeps
// credentials: the token, once confluence.base_url is set and no source of
// one is, as Jira's missing says of Jira's.
func (c Confluence) missing(store CredentialStore) []string {
	if c.AuthModeUnder(store) == AuthNone && c.Configured() {
		return []string{KeyConfluenceToken}
	}

	return nil
}

// CheckConfluenceURL reports whether raw can be confluence.base_url, as
// CheckBaseURL says of jira.base_url, and refuses as well one that carries a
// query or a fragment, which no request is built under. The error never
// quotes raw.
func CheckConfluenceURL(raw string) error {
	return checkAddress(raw, addressRefusals{
		invalid: ErrInvalidConfluenceURL, login: ErrCredentialInConfluenceURL, query: true,
	})
}

// validateConfluence refuses a confluence.base_url that can never be
// Confluence's address. None at all is no Confluence, which is valid.
func (c Config) validateConfluence() error {
	if !c.Confluence.Configured() {
		return nil
	}

	err := CheckConfluenceURL(c.Confluence.BaseURL)
	if err != nil {
		return refusing("confluence.base_url", err)
	}

	return nil
}
