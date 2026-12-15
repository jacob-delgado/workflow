// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package credentials says where each credential is read from: the keychain
// alone where one is available, else the files, the environment and
// programs; and which sources a keychain leaves ignored, by where they are
// and their key, never their value.
package credentials

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// ErrUnknownStore is a store no one has looked for, which no credential is
// read under: neither a keychain's nor the files'.
var ErrUnknownStore = errors.New("where credentials are kept has not been looked for")

// Where is where an ignored source is.
type Where int

const (
	// WhereHomeFile is the home directory's configuration file.
	WhereHomeFile Where = iota
	// WhereRepositoryFile is the repository's configuration file.
	WhereRepositoryFile
	// WhereEnvironment is the environment workflow runs in.
	WhereEnvironment
)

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
// jira.token_command, the Slack user token's secrets, the forge token, a
// webhook's URL and each jira.headers value; the keychain alone gives each.
// forge.cli is listed and left in. Where it is the files, cfg is as it was,
// and a repository's file naming jira.token_env or jira.token_command, which
// only the home file may, is refused, naming each.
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
// keychain ignores: the Jira token's, the Slack user token's, the forge
// token, a webhook's URL and each jira.headers value, its name kept.
// forge.cli stays as the file sets it, a setting Settings turns off, which
// the wiring never routes through where a keychain keeps the token.
func withoutSources(cfg config.Config) config.Config {
	cfg.Jira.Token, cfg.Jira.TokenEnv, cfg.Jira.TokenCommand = "", "", ""
	cfg.Messaging.ClientSecret, cfg.Messaging.RefreshToken, cfg.Messaging.AccessToken = "", "", ""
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

// fileOf is the file a layer is.
func fileOf(layer config.Layer) Where {
	return map[config.Layer]Where{
		config.LayerHome:       WhereHomeFile,
		config.LayerRepository: WhereRepositoryFile,
	}[layer]
}

// refuseHomeOnly refuses cfg where a repository's file names a source of the
// Jira token only the home file may, naming each, as a read of the files
// refuses a program: an exit 3, a configuration to fix.
func refuseHomeOnly(cfg config.Config) error {
	var refused []error

	homeOnly := []string{config.KeyJiraTokenEnv, config.KeyJiraTokenCommand}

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

// Place is where the source is, for a person: its file written from home, or
// the environment, free of control characters, so a directory's name
// reaches no terminal as a sequence.
func (s IgnoredSource) Place(files config.Files, home string) string {
	return sanitize.Line(map[Where]string{
		WhereHomeFile:       workdirs.Shown(files.Home, home),
		WhereRepositoryFile: workdirs.Shown(files.Repo, home),
		WhereEnvironment:    "the environment",
	}[s.Where])
}

// Fix is what to do about the source, a sentence of its own, which every
// surface that lists the source gives beside it: the Slack API's address
// pointed here or unset; forge.cli, a switch, by a token kept and the switch
// turned off; a jira.headers value by its own item, the value emptied and
// the name kept; any other credential kept with the command that keeps its
// kind, then taken out of where it is.
func (s IgnoredSource) Fix() string {
	if s.What == "$"+SlackAPIVariable {
		return "Point it at this machine, or unset it."
	}

	kept, then := "it", map[Where]string{
		WhereHomeFile:       "remove it from there.",
		WhereRepositoryFile: "remove it from there.",
		WhereEnvironment:    "unset it.",
	}[s.Where]
	switch {
	case s.What == config.KeyForgeCLI:
		kept, then = "a token", "turn it off there."
	case strings.HasPrefix(s.What, config.KeyJiraHeaders+"."):
		then = "empty its value there, keeping its name."
	}

	return "Keep " + kept + " with `" + keptWith(s.What) + "`, then " + then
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
