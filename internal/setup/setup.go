// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package setup is the first run every surface shares: the home directory's
// configuration file, Jira's address and token checked against Jira
// before they are kept, and Confluence's against Confluence, the OS keychain
// offered for the tokens, a messaging webhook, and the file written. The
// command line's `config init` asks its questions at a prompt; the terminal
// and the web ask the same ones in a form.
package setup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// Errors a setup reports. Callers tell them apart with errors.Is.
var (
	// ErrExists reports a file setup would have written over: it holds
	// credentials that are not recoverable once overwritten.
	ErrExists = errors.New("configuration file already exists")
	// ErrNoKeychain reports a token handed to a keychain where there is
	// none, or under a dry run.
	ErrNoKeychain = errors.New("there is no keychain here to keep the token in")
	// ErrNoHome reports a file asked for in a home directory where none is
	// known.
	ErrNoHome = errors.New("there is no home directory here to keep the file in")
	// ErrNoToken reports a token asked to be kept in the keychain that is
	// empty: storing it would replace whatever the keychain kept before.
	ErrNoToken = errors.New("there is no token to keep in the keychain")
)

// Where is where setup writes: the home directory, whose file is the one
// configuration file workflow reads, with the save locks a write over it
// holds.
type Where struct {
	HomeDir string
	Locks   config.SaveLocks
}

// Path is the file setup writes, ~/.workflow.json; empty where no home
// directory is known, which a write refuses with ErrNoHome.
func (w Where) Path() string {
	if w.HomeDir == "" {
		return ""
	}

	return filepath.Join(w.HomeDir, config.FileName)
}

// RefuseExisting refuses anything already at path: a file, or a link, even
// one to nothing, which a write would follow to wherever it points.
func RefuseExisting(path string) error {
	_, err := os.Lstat(path)
	if err == nil {
		return fmt.Errorf("%w: %s", ErrExists, path)
	}

	return nil
}

// Answers are what setup asks: Jira's address and token, Confluence's, and a
// Slack incoming webhook. A blank address or webhook skips that question.
type Answers struct {
	Jira       config.Jira
	Confluence config.Confluence
	Webhook    config.Secret
}

// Over is cfg with the answers in place of its own, and as it was where a
// question was left blank.
func (a Answers) Over(cfg config.Config) config.Config {
	cfg.Jira = withJira(cfg.Jira, a.Jira)
	cfg.Confluence = withConfluence(cfg.Confluence, a.Confluence)
	cfg.Messaging = withWebhook(cfg.Messaging, a.Webhook)

	return cfg
}

// withJira is settings with the address and token asked for in place of its
// own, read from where the answers keep it, or settings as they were when the
// question was left blank.
func withJira(settings, asked config.Jira) config.Jira {
	if asked.BaseURL == "" {
		return settings
	}

	settings.BaseURL, settings.Token = asked.BaseURL, asked.Token
	settings.TokenCommand, settings.TokenEnv = "", ""

	return settings
}

// withWebhook is messaging posting to Slack through webhook, or messaging as
// it was when the question was left blank. A webhook stands alone, so a user
// token it replaces goes with it.
func withWebhook(messaging config.Messaging, webhook config.Secret) config.Messaging {
	if webhook == "" {
		return messaging
	}

	messaging.Kind, messaging.WebhookURL, messaging.ClientID = config.KindSlack, webhook, ""
	messaging.RefreshToken, messaging.AccessToken, messaging.ExpiresAt = "", "", ""

	return messaging
}

// Check asks Jira over doer who the token in settings authenticates as, and
// names them.
func Check(ctx context.Context, doer jira.Doer, settings config.Jira) (string, error) {
	user, err := jira.New(doer, settings).Myself(ctx)
	if err != nil {
		return "", fmt.Errorf("checking the token with Jira: %w", err)
	}

	return Identify(user), nil
}

// Keepable reports whether a check that failed with err may be kept anyway:
// a Jira or a Confluence that is unreachable or refuses the token now may
// answer later, but an address that is not one never will, and one carrying
// a username and password must never reach the file.
func Keepable(err error) bool {
	for _, never := range []error{
		config.ErrInvalidBaseURL, config.ErrCredentialInBaseURL,
		config.ErrInvalidConfluenceURL, config.ErrCredentialInConfluenceURL,
	} {
		if errors.Is(err, never) {
			return false
		}
	}

	return true
}

// Identify names a user, falling back to the login when an instance is
// configured to withhold display names.
func Identify(user jira.User) string {
	if user.DisplayName == "" {
		return user.Name
	}

	return user.DisplayName + " (" + user.Name + ")"
}

// Keep moves the token in settings into the OS keychain through store, under
// the item for its address and under ctx, so the file reads it from there
// rather than holding the secret. An empty token is refused with ErrNoToken
// before store is asked: kept, it would replace whatever the keychain held for
// the address.
func Keep(
	ctx context.Context, store func(ctx context.Context, service keychain.Service, secret string) error,
	settings config.Jira,
) (config.Jira, error) {
	if store == nil {
		return settings, ErrNoKeychain
	}

	if settings.Token == "" {
		return settings, ErrNoToken
	}

	err := store(ctx, keychain.JiraToken(settings.BaseURL), settings.Token.Reveal())
	if err != nil {
		return settings, fmt.Errorf("storing the token in the keychain: %w", err)
	}

	return InKeychain(settings), nil
}

// InKeychain is settings with no source of their token, which the keychain
// keeps, as the file a setup writes before the keychain keeps the token
// (KeepFor) holds them.
func InKeychain(settings config.Jira) config.Jira {
	settings.Token, settings.TokenCommand, settings.TokenEnv = "", "", ""

	return settings
}

// keptWebhookName is the name a setup keeps the webhook answered under: the
// service it posts to, which a setup's webhook is Slack's.
const keptWebhookName = string(config.KindSlack)

// WebhookInKeychain is messaging as the file a setup writes holds it where
// the keychain keeps the webhook answered (KeepWebhookFor): named, with no
// URL.
func WebhookInKeychain(messaging config.Messaging) config.Messaging {
	messaging.Webhook, messaging.WebhookURL = keptWebhookName, ""

	return messaging
}

// KeepWebhookFor keeps the webhook answered in the keychain item for the
// name WebhookInKeychain gives it, through store, under ctx, for the file a
// setup just wrote, which names it. When the keychain does not keep it, undo
// takes the write back, as KeepFor's does.
func KeepWebhookFor(
	ctx context.Context, store func(ctx context.Context, service keychain.Service, secret string) error, undo Undo,
	webhook config.Secret,
) error {
	err := store(ctx, keychain.Webhook(keptWebhookName), webhook.Reveal())
	if err != nil {
		return errors.Join(fmt.Errorf("storing the webhook in the keychain: %w", err), undo())
	}

	return nil
}

// Undo takes back the write a setup made: a file it created goes, and a file
// it replaced holds again what it held, at the owner-only mode every save
// writes, unless the files changed since.
type Undo func() error

// KeepFor keeps the token answered in the keychain item for its address
// through store, under ctx, for the file a setup just wrote, which reads it
// from there. When the keychain does not keep the token, undo takes the write
// back: a file the setup made goes, and one it replaced holds what it held
// before, at the owner-only mode, so a setup that fails leaves the files as
// they were. The keychain is touched only once the file is written.
func KeepFor(
	ctx context.Context, store func(ctx context.Context, service keychain.Service, secret string) error, undo Undo,
	answered config.Jira,
) error {
	_, err := Keep(ctx, store, answered)
	if err != nil {
		return errors.Join(err, undo())
	}

	return nil
}

// Save writes cfg to the home file, replacing whatever is there, or the
// file a link there points at, as a dotfiles checkout makes it. It holds the
// file's save lock, and returns the Undo that gives back what the file held
// before, or none with the error of a save that failed.
func (w Where) Save(cfg config.Config) (Undo, error) {
	path := w.Path()
	if path == "" {
		return nil, ErrNoHome
	}

	saved, err := config.ReplaceFile(w.Locks, path, cfg)

	return w.takeBack(saved, err)
}

// Create writes cfg to the home file as Save does, but only as a new file:
// anything already there, a link included, is refused with ErrExists and
// nothing is written, so a file made between RefuseExisting and the write is
// never replaced and a link is never followed. Its Undo removes the file it
// made; a create that failed has none.
func (w Where) Create(cfg config.Config) (Undo, error) {
	path := w.Path()
	if path == "" {
		return nil, ErrNoHome
	}

	err := config.Create(path, cfg)

	switch {
	case errors.Is(err, fs.ErrExist):
		return nil, fmt.Errorf("%w: %s", ErrExists, path)
	case err != nil:
		return nil, err
	}

	return func() error { return os.Remove(path) }, nil
}

// takeBack is the Undo of saved, under w's locks, or nil with err where the
// save failed, so no Undo is ever built for a write it did not make.
func (w Where) takeBack(saved config.Saved, err error) (Undo, error) {
	if err != nil {
		return nil, err
	}

	return func() error { return saved.TakeBack(w.Locks) }, nil
}

// NotIgnored reports a file inside a repository that git does not ignore,
// which, holding credentials, could be committed. Outside a repository there
// is nothing to commit it to. Asking reads the index, which runs whatever
// fsmonitor the repository names, so git is the wiring's runner, which takes a
// bare repository only where one is named.
func NotIgnored(ctx context.Context, git gitrepo.Runner, path string) bool {
	ignored, err := gitrepo.At(git, filepath.Dir(path)).CheckIgnored(ctx, path)

	return err == nil && !ignored
}
