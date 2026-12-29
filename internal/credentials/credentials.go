// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package credentials says where each credential is read from: the keychain
// alone where one is available, else the files, the environment and
// programs; which sources a keychain leaves ignored, by where they are and
// their key, never their value; and who besides its services can see a
// credential, by variable, key and host, never a credential or a login.
package credentials

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jiracli"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// ErrUnknownStore is a store no one has looked for, which no credential is
// read under: neither a keychain's nor the files'.
var ErrUnknownStore = errors.New("where credentials are kept has not been looked for")

// IgnoredSource is a source of a credential a keychain leaves unread: where
// it is, and what it is, a key of a file or a variable. It holds no value, so
// nothing built from it can show one.
type IgnoredSource struct {
	Where Where
	What  string
}

// Ignored is every source a keychain leaves unread, by where it is, then
// what it is, each once.
type Ignored []IgnoredSource

// Apply is cfg as every surface shows it where store keeps credentials, and
// the sources it ignores there. Where store is a keychain, every credential,
// and every source of one, the files name is taken out of the configuration
// (Shown) and listed by where it is: the Jira token, jira.token_env and
// jira.token_command, the Confluence token and its two sources alike, the
// Slack user token's secrets, the forge token, a webhook's URL and each
// jira.headers value; the keychain alone gives each.
// forge.cli is no source of a credential, gh or glab carrying the forge's
// requests with their own login, and is left as the files set it. Where it
// is the files, cfg is as it was, and a repository's file naming
// jira.token_env or jira.token_command, or Confluence's, or over a home
// file a webhook's URL
// or a Slack user token's secrets, which only the home file may, is
// refused, naming each.
// A store not looked for is refused with ErrUnknownStore. A map keyed by
// every store, not a switch, so exhaustive names a store added later until
// it is placed here, as armed's afterPost is.
func Apply(cfg config.Config, store config.CredentialStore) (config.Config, Ignored, error) {
	refusal := map[config.CredentialStore]func(config.Config) error{
		config.CredentialStoreMacOSKeychain: func(config.Config) error { return nil },
		config.CredentialStoreSecretService: func(config.Config) error { return nil },
		config.CredentialStoreFiles:         refuseHomeOnly,
		config.CredentialStoreUnknown:       func(config.Config) error { return ErrUnknownStore },
	}[store](cfg)

	return Shown(cfg, store), IgnoredIn(cfg, store), refusal
}

// IgnoredIn is every source of a credential the files cfg was read from
// name that store leaves unread, the list Apply gives, without the refusal
// Apply makes where store is the files: none there, nor where no one has
// looked for a keychain. A map keyed by every store, as Apply's is.
func IgnoredIn(cfg config.Config, store config.CredentialStore) Ignored {
	return map[config.CredentialStore]func(config.Config) Ignored{
		config.CredentialStoreMacOSKeychain: listed,
		config.CredentialStoreSecretService: listed,
		config.CredentialStoreFiles:         func(config.Config) Ignored { return nil },
		config.CredentialStoreUnknown:       func(config.Config) Ignored { return nil },
	}[store](cfg)
}

// Shown is cfg as every surface shows it where store keeps credentials, the
// configuration Apply gives, which a save made over a read Apply passed
// shows with no refusal left to make: without a source a keychain ignores
// where store is one, as it is where store is the files, and nothing where
// no one has looked.
func Shown(cfg config.Config, store config.CredentialStore) config.Config {
	return map[config.CredentialStore]func(config.Config) config.Config{
		config.CredentialStoreMacOSKeychain: withoutSources,
		config.CredentialStoreSecretService: withoutSources,
		config.CredentialStoreFiles:         func(cfg config.Config) config.Config { return cfg },
		config.CredentialStoreUnknown:       func(config.Config) config.Config { return config.Config{} },
	}[store](cfg)
}

// withoutSources is cfg without a credential, or a source of one, a
// keychain ignores: the Jira token's, the Confluence token's, the Slack
// user token's, the forge token, a webhook's URL and each jira.headers
// value, its name kept.
func withoutSources(cfg config.Config) config.Config {
	cfg.Jira.Token, cfg.Jira.TokenEnv, cfg.Jira.TokenCommand = "", "", ""
	cfg.Confluence.Token, cfg.Confluence.TokenEnv, cfg.Confluence.TokenCommand = "", "", ""
	cfg.Messaging.RefreshToken, cfg.Messaging.AccessToken = "", ""
	cfg.Forge.Token, cfg.Messaging.WebhookURL = "", ""
	cfg.Jira.Headers = valuesless(cfg.Jira.Headers)

	return cfg
}

// valuesless is headers by their names alone, each value empty: a new map,
// so the configuration read keeps its own; none where there were none.
func valuesless(headers map[string]config.Secret) map[string]config.Secret {
	if headers == nil {
		return nil
	}

	named := make(map[string]config.Secret, len(headers))
	for name := range headers {
		named[name] = ""
	}

	return named
}

// listed is every credential, and every source of one, the files hold, by
// where it is, then what it is, each once.
func listed(cfg config.Config) Ignored {
	ignored := make(Ignored, 0, len(cfg.Held))
	for _, held := range cfg.Held {
		ignored = append(ignored, IgnoredSource{Where: fileOf(held.Layer), What: held.Key})
	}

	slices.SortFunc(ignored, func(a, b IgnoredSource) int {
		return cmp.Or(cmp.Compare(a.Where, b.Where), cmp.Compare(a.What, b.What))
	})

	return slices.Compact(ignored)
}

// tokenSources are the keys naming where a token is read from, not a
// token: a program to run and a variable to read, for Jira and Confluence.
func tokenSources() []string {
	return []string{
		config.KeyJiraTokenEnv, config.KeyJiraTokenCommand, config.KeyConfluenceTokenEnv,
		config.KeyConfluenceTokenCommand,
	}
}

// postingCredentials are what a post is sent with: a webhook's URL, which is
// its own address and is never shown, and a Slack user token's secrets,
// which post as whoever they belong to. A repository's file naming one over
// a home file would send what the home file's Jira says of an issue, its
// key, summary and address, somewhere the repository's author chose, with
// nothing on screen to say where. With no home file, every setting is the
// repository's own, and there is nothing of the home file's to send.
func postingCredentials() []string {
	return []string{config.KeyWebhookURL, config.KeyRefreshToken, config.KeyAccessToken}
}

// fileOf is the file a layer is.
func fileOf(layer config.Layer) Where {
	return map[config.Layer]Where{
		config.LayerHome:       WhereHomeFile,
		config.LayerRepository: WhereRepositoryFile,
	}[layer]
}

// refuseHomeOnly refuses cfg where a repository's file names what only the
// home file may, naming each, as a read of the files refuses a program: an
// exit 3, a configuration to fix. That is a source of the Jira or the
// Confluence token and, beside a home file, what a post is sent with
// (postingCredentials).
func refuseHomeOnly(cfg config.Config) error {
	var refused []error

	homeOnly := tokenSources()
	if cfg.Files.Home != "" {
		homeOnly = append(homeOnly, postingCredentials()...)
	}

	for _, held := range cfg.Held {
		if held.Layer == config.LayerRepository && slices.Contains(homeOnly, held.Key) {
			refused = append(refused, fmt.Errorf("%s: %w", held.Key, config.ErrHomeOnly))
		}
	}

	if len(refused) == 0 {
		return nil
	}

	return fmt.Errorf("%s: %w: %w", cfg.Files.Repo, config.ErrInvalid, errors.Join(refused...))
}

// Sentence is the source in a person's words: what it is, where, why it is
// ignored and what to do about it, as Named names it and Fix says.
func (s IgnoredSource) Sentence(files config.Files, home string) string {
	return s.Named(files, home) + " is ignored: " + s.reason() + " " + s.Fix()
}

// Named is the source in a few words: what it is, in its Place, free of
// control characters, so a key a file chose reaches no terminal as a
// sequence.
func (s IgnoredSource) Named(files config.Files, home string) string {
	return sanitize.Line(s.What) + " in " + s.Place(files, home)
}

// Place is where the source is, for a person, as its Where's Place says.
func (s IgnoredSource) Place(files config.Files, home string) string {
	return s.Where.Place(files, home)
}

// Fix is what to do about the source, a sentence of its own, which every
// surface that lists the source gives beside it: the Slack API's address
// pointed here or unset; a jira.headers value by its own item, the value
// emptied and the name kept; any other credential kept with the command that
// keeps its kind, then taken out of where it is.
func (s IgnoredSource) Fix() string {
	if s.What == "$"+SlackAPIVariable {
		return "Point it at this machine, or unset it."
	}

	then := map[Where]string{
		WhereHomeFile:       "remove it from there.",
		WhereRepositoryFile: "remove it from there.",
		WhereEnvironment:    "unset it.",
	}[s.Where]
	if strings.HasPrefix(s.What, config.KeyJiraHeaders+".") {
		then = "empty its value there, keeping its name."
	}

	return "Keep it with `" + keptWith(s.What) + "`, then " + then
}

// reason is why the source is ignored: the Slack API's address, for the
// secrets it would carry off this machine; any other, a credential the
// keychain alone gives here.
func (s IgnoredSource) reason() string {
	if s.What == "$"+SlackAPIVariable {
		return "it names an address off this machine, and the Slack secrets the keychain keeps go to Slack, " +
			"or to this machine, alone."
	}

	return "workflow reads credentials from the keychain alone here."
}

// keptWith is the command that keeps the credential what names in the
// keychain: for a header's value, secret set jira-header and its name, free
// of control characters; else the first whose keys' prefix what starts with.
func keptWith(what string) string {
	if name, header := strings.CutPrefix(what, config.KeyJiraHeaders+"."); header {
		return "workflow secret set jira-header " + sanitize.Line(name)
	}

	commands := []struct{ prefix, command string }{
		{prefix: config.KeyWebhookURL, command: "workflow secret set webhook"},
		{prefix: "messaging.", command: "workflow slack login"},
		{prefix: "jira.", command: "workflow secret set jira"},
		{prefix: "confluence.", command: "workflow secret set confluence"},
		{prefix: "$" + jiracli.TokenVariable, command: "workflow secret set jira"},
		{prefix: "forge.", command: "workflow secret set forge"},
		{prefix: "$", command: "workflow secret set forge"},
	}

	for _, kept := range commands {
		if strings.HasPrefix(what, kept.prefix) {
			return kept.command
		}
	}

	return "workflow secret set"
}
