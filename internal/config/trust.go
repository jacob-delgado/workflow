// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/jacob-delgado/workflow/internal/fileowner"
)

// ErrUntrustedFile is a configuration file someone other than the user could
// have written: one another user owns, or one others may write.
var ErrUntrustedFile = errors.New("someone other than you could have written this configuration file")

// ErrLinkedFile is a repository's configuration file that is a link: a
// working tree can carry one to any file of the user's, which a save would
// replace.
var ErrLinkedFile = errors.New("a configuration file in a repository may not be a link")

// ErrCredentialInRepository is an edit that would write into a repository's
// file, a file in a working tree git could commit, a credential the files
// read did not hold.
var ErrCredentialInRepository = errors.New("a credential the configuration files do not already hold is " +
	"never written into a repository's file, which git could commit; set it in the home directory's file")

// ErrHomeOnly is a repository's file setting what only the home directory's
// file may: a program to run, or an environment variable to read.
var ErrHomeOnly = errors.New("only the home directory's file may set it")

// The keys a section's token, and the two other sources of it, are written
// under.
const (
	tokenKey        = "token"
	tokenCommandKey = "token_command"
	tokenEnvKey     = "token_env"
)

// credentialSection is a section of the configuration that sends a credential
// to an address it also names.
type credentialSection struct {
	name        string
	address     func(Config) string
	credentials []string
}

// credentialSections are the sections holding a credential, each with the
// address the credential is sent to and the keys that make up the credential.
// A Slack user token goes only to Slack, so for messaging the address is the
// service; a webhook URL is its own address.
func credentialSections() []credentialSection {
	return []credentialSection{
		{
			name:        "jira",
			address:     func(cfg Config) string { return cfg.Jira.BaseURL },
			credentials: []string{tokenKey, tokenCommandKey, tokenEnvKey, "headers"},
		},
		{
			name:        "confluence",
			address:     func(cfg Config) string { return cfg.Confluence.BaseURL },
			credentials: []string{tokenKey, tokenCommandKey, tokenEnvKey},
		},
		{
			name:        "forge",
			address:     func(cfg Config) string { return cfg.Forge.Host },
			credentials: []string{tokenKey},
		},
		{
			name:    "messaging",
			address: func(cfg Config) string { return cfg.Messaging.Kind.Service() },
			credentials: []string{
				"client_id", "refresh_token", "access_token", "expires_at", "webhook_url",
			},
		},
	}
}

// movedSections are the credential sections whose address merged gives a
// value other than home's: the sections whose credentials home must not lend.
func movedSections(home, merged Config) []credentialSection {
	var moved []credentialSection

	for _, section := range credentialSections() {
		if section.address(home) != section.address(merged) {
			moved = append(moved, section)
		}
	}

	return moved
}

// withoutCredentials is beneath with the credentials of each section in moved
// taken out. Keys are matched as encoding/json matches them, whatever their
// case. Decoding already refuses a key spelled in another case than the
// configuration's, so this is the second of two guards, kept so that no
// spelling of a section or of a key in it lends a credential even if a
// layer ever reaches the merge without that check.
func withoutCredentials(beneath any, moved []credentialSection) any {
	return withoutKeys(beneath, moved, func(any) bool { return true })
}

// withoutTokenSources is a repository's file without the Jira and
// Confluence tokens' sources it names, whatever their case: only the home
// file may name one,
// so the read holds them instead of merging them. One the file sets empty is
// kept, and clears the home file's as it always has.
func withoutTokenSources(repository any) any {
	return withoutKeys(repository, tokenSources(), func(value any) bool { return value != "" })
}

// withoutKeys is root with every key of each section in sections, matched
// whatever its case, taken out where named says its value names something.
func withoutKeys(root any, sections []credentialSection, named func(value any) bool) any {
	object, isObject := root.(map[string]any)
	if !isObject {
		return root
	}

	kept := maps.Clone(object)

	for _, section := range sections {
		for name, value := range object {
			held, isObject := value.(map[string]any)
			if isObject && strings.EqualFold(name, section.name) {
				kept[name] = withoutSectionKeys(held, section.credentials, named)
			}
		}
	}

	return kept
}

// withoutSectionKeys is held with every key matching one of keys, whatever
// its case, taken out where named says its value names something.
func withoutSectionKeys(held map[string]any, keys []string, named func(value any) bool) map[string]any {
	lent := maps.Clone(held)

	maps.DeleteFunc(lent, func(name string, value any) bool {
		return named(value) && slices.ContainsFunc(keys, func(key string) bool { return strings.EqualFold(name, key) })
	})

	return lent
}

// homeOnlySetting is a setting only the home directory's file may make: one
// naming a program workflow runs, or an environment variable it reads and
// sends on, or one switching the store, and with it the audit, off or on. A
// repository's file is part of a working tree that may have been cloned from
// anyone, and a file found outside one may be anyone's.
type homeOnlySetting struct {
	key   string
	value func(Config) string
}

// storeDisabledKey is the key that switches the store off.
const storeDisabledKey = "store.disabled"

// homeOnlySettings are the settings only the home directory's file may make:
// every one a save into a repository's file refuses. The store's switch is
// written as a word, never empty, so a save refuses it set either way other
// than the home file sets it.
func homeOnlySettings() []homeOnlySetting {
	return append([]homeOnlySetting{
		{key: KeyJiraTokenCommand, value: func(cfg Config) string { return cfg.Jira.TokenCommand }},
		{key: KeyJiraTokenEnv, value: func(cfg Config) string { return cfg.Jira.TokenEnv }},
		{key: KeyConfluenceTokenCommand, value: func(cfg Config) string { return cfg.Confluence.TokenCommand }},
		{key: KeyConfluenceTokenEnv, value: func(cfg Config) string { return cfg.Confluence.TokenEnv }},
		{key: storeDisabledKey, value: func(cfg Config) string { return strconv.FormatBool(cfg.Store.Disabled) }},
	}, programSettings()...)
}

// refuseStoreSwitch refuses repository, the plain values of the repository's
// file at path, when it sets store.disabled to other than
// home, the home file read over the defaults, sets it: the store keeps the
// audit of what agents wrote, so a file in a working tree an agent can edit
// must not switch it off, nor on over the home file's off. Its value alone
// cannot tell a false the file sets from none, so the read looks for the
// key; a file written whole, which holds every key as home holds it, passes.
func refuseStoreSwitch(path string, repository any, home Config) error {
	disabled, named := storeSwitchIn(repository)
	if !named || disabled == home.Store.Disabled {
		return nil
	}

	return fmt.Errorf("%s: %w: %s: %w", path, ErrInvalid, storeDisabledKey, ErrHomeOnly)
}

// storeSwitchIn is what repository sets store.disabled to, and whether it
// names it. The decoding of its file has already refused a key spelled in
// another case and a value that is no boolean, so the key is looked up as
// the configuration spells it.
func storeSwitchIn(repository any) (bool, bool) {
	object, _ := repository.(map[string]any)
	section, _ := object["store"].(map[string]any)
	disabled, named := section["disabled"].(bool)

	return disabled, named
}

// programSettings are the settings only the home directory's file may make
// that a read of a repository's file refuses: a program workflow runs for
// itself. The Jira and Confluence tokens' sources are not refused at the
// read but left out of it, and held, since where a keychain keeps the token
// they are ignored.
func programSettings() []homeOnlySetting {
	return []homeOnlySetting{
		{key: "taskwarrior.program", value: func(cfg Config) string { return cfg.Taskwarrior.Program }},
	}
}

// tokenSources are the parts of the Jira and Confluence sections a
// repository's file is read without: each token's sources only the home
// directory's file may name.
func tokenSources() []credentialSection {
	return []credentialSection{
		{name: "jira", credentials: []string{tokenCommandKey, tokenEnvKey}},
		{name: "confluence", credentials: []string{tokenCommandKey, tokenEnvKey}},
	}
}

// refuseHomeOnly refuses layer, the repository's file at path, when it makes
// any of settings, which only the home directory's file may, naming each. A
// setting is made when the file sets it to other than what lies beneath it:
// the defaults it is read over, or the home file a save writes it over, from
// which it holds only what differs. Left empty, a setting is not made, so a
// file written whole, which holds every key, passes.
func refuseHomeOnly(path string, layer, beneath Config, settings []homeOnlySetting) error {
	var refused []error

	for _, setting := range settings {
		made := setting.value(layer)
		if made != "" && made != setting.value(beneath) {
			refused = append(refused, fmt.Errorf("%s: %w", setting.key, ErrHomeOnly))
		}
	}

	if len(refused) == 0 {
		return nil
	}

	return fmt.Errorf("%s: %w: %w", path, ErrInvalid, errors.Join(refused...))
}

// The permission bits that let a file's group, and everyone else, write it.
const (
	groupWritable  os.FileMode = 0o020
	othersWritable os.FileMode = 0o002
)

// RefuseUntrusted refuses a file someone other than the user could have
// written, a configuration file of workflow's or of another program's it
// reads: one another user owns, one others may write, or one a group may
// write that is not its owner's own. A system that gives each user a group of
// their own gives it the user's id and no other member, and its umask of 002
// leaves every file the user makes writable by that group alone. A file info
// that names no owner, as one not read from the file system, is refused
// nothing.
func RefuseUntrusted(info fs.FileInfo) error {
	owner, known := fileowner.Of(info)
	mode := info.Mode().Perm()

	switch {
	case !known:
		return nil
	case owner.User != os.Geteuid():
		return fmt.Errorf("%w: another user owns it", ErrUntrustedFile)
	case mode&othersWritable != 0, mode&groupWritable != 0 && owner.Group != owner.User:
		return fmt.Errorf("%w: its mode, %#o, lets others write it; run chmod go-w on it", ErrUntrustedFile, mode)
	}

	return nil
}

// refuseLink refuses path when it is a link, to a file or to none yet: a
// read would follow it, and a save replace whatever it names. The home file
// may be a link, as a dotfiles checkout makes it; a repository's may not.
func refuseLink(path string) error {
	if path == "" {
		return nil
	}

	info, err := os.Lstat(path)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s: %w", path, ErrLinkedFile)
	}

	return nil
}

// secretField is one credential of a configuration, by its path in the file.
type secretField struct {
	path  string
	value func(Config) Secret
}

// slackSecretFields are the Slack user token's credentials, which an editor
// may hand to be kept outside the file.
func slackSecretFields() []secretField {
	return []secretField{
		{path: "messaging.refresh_token", value: func(cfg Config) Secret { return cfg.Messaging.RefreshToken }},
		{path: "messaging.access_token", value: func(cfg Config) Secret { return cfg.Messaging.AccessToken }},
	}
}

// refuseUnheld refuses incoming, edit's read with the editor's changes, when
// edit saves to a repository's file and incoming holds a credential among
// fields that the files read did not hold the same. A read of no file held
// none. One kept, inherited or removed is no refusal.
func (edit Edit) refuseUnheld(incoming Config, fields []secretField) error {
	if edit.Files.Repo == "" {
		return nil
	}

	held := edit.Read
	if !edit.Over.Exists() {
		held = Config{}
	}

	var unheld []string

	for _, field := range fields {
		value := field.value(incoming)
		if value != "" && value != field.value(held) {
			unheld = append(unheld, field.path)
		}
	}

	if len(unheld) == 0 {
		return nil
	}

	slices.Sort(unheld)

	return fmt.Errorf("%s: %w: %s", edit.Files.Repo, ErrCredentialInRepository,
		strings.Join(slices.Compact(unheld), ", "))
}
