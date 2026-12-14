// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// Token source descriptions doctor reports, so the reader knows where a
// credential came from without the credential being shown.
const (
	sourceFile    = "the configuration file"
	sourceCommand = "token_command"
	sourceNone    = "no token configured"
)

// errNoToken is a token source that is set but gives nothing to send.
var errNoToken = errors.New("no token")

// errTokenCommandFailed is a token command that ran and gave no token.
var errTokenCommandFailed = errors.New("the token command failed")

// ResolveToken finds the Jira token settings name — the file's own, the
// keychain item kept for its address in the keychain found here, an environment
// variable, or a command, in that order — and names where it came from, so a
// token need never be written into the file. The keychain item is the one for
// the address the token goes to, so a token kept for another address is never
// read for this one.
//
// A command is split on spaces and run as a program, no shell, so it stays pure
// Go and works on every platform; wrap a pipeline in a script if one is needed.
func (e Environment) ResolveToken(ctx context.Context, settings config.Jira) (config.Secret, string, error) {
	switch {
	case settings.Token != "":
		return settings.Token, sourceFile, nil
	case settings.Keychain:
		return e.jiraToken(ctx, settings)
	case settings.TokenEnv != "":
		variable := settings.TokenEnv

		return config.Secret(strings.TrimSpace(e.Getenv(variable))), "the " + variable + " environment variable", nil
	case settings.TokenCommand != "":
		return e.fromCommand(ctx, settings.TokenCommand)
	default:
		return "", sourceNone, nil
	}
}

// Keeper keeps a secret typed into setup or Settings in the keychain found
// here, under the item named, bounded as keychain.Item.Store is so a keychain
// that never answers cannot hold the save open. It is nil where no keychain
// is found under ctx, so the file keeps the secret.
func (e Environment) Keeper(
	ctx context.Context,
) func(ctx context.Context, service keychain.Service, secret string) error {
	if !e.keychainKeeps(ctx) {
		return nil
	}

	return func(ctx context.Context, service keychain.Service, secret string) error {
		item, err := e.keychainItem(ctx, service)
		if err != nil {
			return err
		}

		return item.Store(ctx, secret)
	}
}

// keychainKeeps reports whether a keychain keeps typed secrets here, by what
// finding it under ctx found: one does at every stage but Absent, which found
// none. A keychain that refused, or one whose finding ctx cut short, keeps
// them too, so a secret is never written into the file while a keychain may
// be there: its keep fails, as the keychain's item does, and the save with it.
func (e Environment) keychainKeeps(ctx context.Context) bool {
	finding, err := e.Keychain.Find(ctx)
	if err != nil {
		return true
	}

	return finding.Stage() != keychain.StageAbsent
}

// keychainItem is the item for service in the keychain found here, or why
// there is none to reach.
func (e Environment) keychainItem(ctx context.Context, service keychain.Service) (keychain.Item, error) {
	finding, err := e.Keychain.Find(ctx)
	if err != nil {
		return keychain.Item{}, fmt.Errorf("finding the keychain: %w", err)
	}

	return finding.Item(service)
}

// jiraToken reads the token the keychain keeps for settings' address, naming
// the item it read as its source.
func (e Environment) jiraToken(ctx context.Context, settings config.Jira) (config.Secret, string, error) {
	service := keychain.JiraToken(settings.BaseURL)
	source := "the keychain item " + string(service)

	item, err := e.keychainItem(ctx, service)
	if err != nil {
		return "", source, fmt.Errorf("jira.keychain reads none here: %w", err)
	}

	token, err := item.Read(ctx)
	if err != nil {
		return "", source, fmt.Errorf("reading the Jira token: %w", err)
	}

	return config.Secret(strings.TrimSpace(token)), source, nil
}

// fromCommand runs the token command and returns its trimmed output.
func (e Environment) fromCommand(ctx context.Context, command string) (config.Secret, string, error) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", sourceCommand, nil
	}

	out, err := e.Run(ctx, fields[0], fields[1:]...)
	if err != nil {
		return "", sourceCommand, commandFailure(fields[0], err)
	}

	return config.Secret(strings.TrimSpace(string(out))), sourceCommand, nil
}

// commandFailure is why the token command gave no token, told by the kind of
// failure alone and never in proc's words, which carry what the program wrote
// to standard error: a command that reads a secret can print it, or what leads
// to it, as it fails.
func commandFailure(program string, err error) error {
	for _, kind := range []error{proc.ErrNotFound, proc.ErrTimedOut} {
		if errors.Is(err, kind) {
			return fmt.Errorf("%w: %s: %w", errTokenCommandFailed, program, kind)
		}
	}

	return fmt.Errorf("%w: %s; run it yourself to see why", errTokenCommandFailed, program)
}

// resolveSetToken finds the token a source the configuration sets gives, and
// where it came from, and refuses one that gives nothing: sent, an empty
// credential would only be turned away, for a reason the user could not act
// on.
func (e Environment) resolveSetToken(ctx context.Context, settings config.Jira) (config.Secret, string, error) {
	token, source, err := e.ResolveToken(ctx, settings)
	if err != nil {
		return "", source, err
	}

	if token == "" {
		return "", source, fmt.Errorf("%w from %s", errNoToken, source)
	}

	return token, source, nil
}
