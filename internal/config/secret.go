// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// secretMask is what a Secret renders as. It is not the value, and not a prefix
// of it — Redacted keeps a recognizable tail for display; this is the fallback
// for anything that never went through it.
const secretMask = "****"

// Secret is a credential the configuration carries: a token, or a webhook URL
// that is a credential in its own right.
//
// It is a named type with a String and a GoString that mask rather than a bare
// string, and that is a guard, not a decoration: every verb a string takes —
// %v, %s, %q, %x, %X and %#v — goes through one of them and yields the mask,
// as does a Secret in an exported field or a map printed with %v, %+v or %#v.
// fmt calls neither method for a verb a string rejects (%d, %t, ...), which go
// vet's printf check, on in the linters, flags, nor for a Secret in an
// unexported field. Redact already masks wherever a configuration is shown on
// purpose; this stands behind it, so a future raw %v of a Config cannot print
// what Redact was never asked to hide. Reading the real value takes an
// explicit Reveal, which is easy to find in review and impossible to do by
// accident.
type Secret string

var (
	_ fmt.Stringer   = Secret("")
	_ fmt.GoStringer = Secret("")
)

// String masks the secret.
func (s Secret) String() string {
	if s == "" {
		return ""
	}

	return secretMask
}

// GoString masks the secret under %#v, quoted so the output still reads as Go
// syntax: "****", or "" for an empty Secret.
func (s Secret) GoString() string {
	return strconv.Quote(s.String())
}

// Reveal returns the real value. Call it only where the credential is sent, or
// inspected to validate it — never where it might be printed.
func (s Secret) Reveal() string {
	return string(s)
}

// CredentialStore is where every credential is read from: a keychain, or the
// files, the environment and programs. It is the one spelling the config,
// doctor and the --web API share. The zero value is Unknown, never asked,
// which no reader takes for the files: it reports every credential missing,
// and credentials.Apply refuses it.
type CredentialStore int

const (
	// CredentialStoreUnknown is a store no one has looked for yet.
	CredentialStoreUnknown CredentialStore = iota
	// CredentialStoreMacOSKeychain is the macOS keychain.
	CredentialStoreMacOSKeychain
	// CredentialStoreSecretService is a Linux desktop's Secret Service.
	CredentialStoreSecretService
	// CredentialStoreFiles is the configuration files, the environment and
	// programs, where there is no keychain.
	CredentialStoreFiles
)

// Spelled is the store as every report spells it, doctor's JSON and the
// --web API alike: keychain, secret_service or files; and whether it has a
// spelling, which a store no one has looked for has not. A map keyed by
// every store, so exhaustive names a store added later until it is spelled
// here.
func (s CredentialStore) Spelled() (string, bool) {
	spelled := map[CredentialStore]string{
		CredentialStoreUnknown:       "",
		CredentialStoreMacOSKeychain: "keychain",
		CredentialStoreSecretService: "secret_service",
		CredentialStoreFiles:         "files",
	}[s]

	return spelled, spelled != ""
}

// Layer is which configuration file a setting was read from.
type Layer int

const (
	// LayerHome is the home directory's file.
	LayerHome Layer = iota
	// LayerRepository is the repository's file, layered over it.
	LayerRepository
)

// HeldCredential is a credential, or the source of one, a configuration file
// sets: the file it is in and its key, never its value.
type HeldCredential struct {
	Layer Layer
	Key   string
}

// The keys of the credentials, and the sources of one, a file may set: a
// setting's key, not a credential.
const (
	KeyJiraToken        = "jira.token"
	KeyJiraTokenEnv     = "jira.token_env"          //nolint:gosec // a setting's key, not a credential
	KeyJiraTokenCommand = "jira.token_command"      //nolint:gosec // a setting's key, not a credential
	KeyRefreshToken     = "messaging.refresh_token" //nolint:gosec // a setting's key, not a credential
	KeyAccessToken      = "messaging.access_token"  //nolint:gosec // a setting's key, not a credential
	KeyForgeToken       = "forge.token"
	KeyWebhookURL       = "messaging.webhook_url"
	// KeyWebhook names the webhook a keychain keeps: a name, not a
	// credential.
	KeyWebhook = "messaging.webhook"
	// KeyJiraHeaders is jira.headers, each of whose values is held as
	// KeyJiraHeaders, a dot, and the header's name.
	KeyJiraHeaders = "jira.headers"
	// KeyConfluenceToken is the Confluence token, sent to
	// confluence.base_url alone.
	KeyConfluenceToken        = "confluence.token"
	KeyConfluenceTokenEnv     = "confluence.token_env"
	KeyConfluenceTokenCommand = "confluence.token_command"
)

// heldIn is every credential, and every source of one, the layer decoded as
// cfg sets.
func heldIn(layer Layer, cfg Config) []HeldCredential {
	var held []HeldCredential

	for key, value := range map[string]string{
		KeyJiraToken: cfg.Jira.Token.Reveal(), KeyJiraTokenEnv: cfg.Jira.TokenEnv,
		KeyJiraTokenCommand: cfg.Jira.TokenCommand,
		KeyRefreshToken:     cfg.Messaging.RefreshToken.Reveal(), KeyAccessToken: cfg.Messaging.AccessToken.Reveal(),
		KeyConfluenceToken: cfg.Confluence.Token.Reveal(), KeyConfluenceTokenEnv: cfg.Confluence.TokenEnv,
		KeyConfluenceTokenCommand: cfg.Confluence.TokenCommand,
		KeyForgeToken:             cfg.Forge.Token.Reveal(), KeyWebhookURL: cfg.Messaging.WebhookURL.Reveal(),
	} {
		if value != "" {
			held = append(held, HeldCredential{Layer: layer, Key: key})
		}
	}

	for name, value := range cfg.Jira.Headers {
		if value != "" {
			held = append(held, HeldCredential{Layer: layer, Key: KeyJiraHeaders + "." + name})
		}
	}

	return held
}

// keptCredential is a credential an editor may type that a keychain keeps,
// in the item for its key, the address it names and, for a header, its
// name: its field, that address, and the configuration without it, as the
// file is written where the keychain keeps it.
type keptCredential struct {
	key   string
	name  string
	field secretField
	// addressKey is the key that sets the address, for a refusal to name.
	addressKey string
	address    func(Config) string
	without    func(Config) Config
}

// keptCredentials are every credential a keychain keeps that an editor may
// type into cfg: the Jira token, for jira.base_url, the Confluence token, for
// confluence.base_url, the forge token, for
// its host as Edit.addressed sets it, the webhook's URL, for
// messaging.webhook, and each header cfg names, for jira.base_url and its
// name.
func keptCredentials(cfg Config) []keptCredential {
	return append(fixedCredentials(), headerCredentials(cfg)...)
}

// headerCredentials are the value of each header cfg names, kept for
// jira.base_url and its name; the file keeps the name, with no value.
func headerCredentials(cfg Config) []keptCredential {
	kept := make([]keptCredential, 0, len(cfg.Jira.Headers))
	for _, name := range slices.Sorted(maps.Keys(cfg.Jira.Headers)) {
		kept = append(kept, keptCredential{
			key: KeyJiraHeaders, name: name,
			field:      secretField{path: KeyJiraHeaders, value: func(cfg Config) Secret { return cfg.Jira.Headers[name] }},
			addressKey: "jira.base_url",
			address:    func(cfg Config) string { return cfg.Jira.BaseURL },
			without: func(cfg Config) Config {
				cfg.Jira.Headers = maps.Clone(cfg.Jira.Headers)
				cfg.Jira.Headers[name] = ""

				return cfg
			},
		})
	}

	return kept
}

// fixedCredentials are the credentials a keychain keeps that every
// configuration has a field for.
func fixedCredentials() []keptCredential {
	return []keptCredential{
		{
			key:        KeyJiraToken,
			field:      secretField{path: KeyJiraToken, value: func(cfg Config) Secret { return cfg.Jira.Token }},
			addressKey: "jira.base_url",
			address:    func(cfg Config) string { return cfg.Jira.BaseURL },
			without: func(cfg Config) Config {
				cfg.Jira.Token = ""

				return cfg
			},
		},
		{
			key:        KeyConfluenceToken,
			field:      secretField{path: KeyConfluenceToken, value: func(cfg Config) Secret { return cfg.Confluence.Token }},
			addressKey: "confluence.base_url",
			address:    func(cfg Config) string { return cfg.Confluence.BaseURL },
			without: func(cfg Config) Config {
				cfg.Confluence.Token = ""

				return cfg
			},
		},
		{
			key:        KeyForgeToken,
			field:      secretField{path: KeyForgeToken, value: func(cfg Config) Secret { return cfg.Forge.Token }},
			addressKey: "forge.host",
			address:    func(cfg Config) string { return cfg.Forge.Host },
			without: func(cfg Config) Config {
				cfg.Forge.Token = ""

				return cfg
			},
		},
		{
			key:        KeyWebhookURL,
			field:      secretField{path: KeyWebhookURL, value: func(cfg Config) Secret { return cfg.Messaging.WebhookURL }},
			addressKey: "messaging.webhook",
			address:    func(cfg Config) string { return cfg.Messaging.Webhook },
			without: func(cfg Config) Config {
				cfg.Messaging.WebhookURL = ""

				return cfg
			},
		},
	}
}

// same reports other the same credential as k: the same key, and for a
// header the same name.
func (k keptCredential) same(other keptCredential) bool {
	return other.key == k.key && other.name == k.name
}
