// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// errNoToken is a token source that is set but gives nothing to send.
var errNoToken = errors.New("no token")

// errTokenCommandFailed is a token command that ran and gave no token.
var errTokenCommandFailed = errors.New("the token command failed")

// errUnknownCredential is a typed secret for a key no keychain item is named
// for.
var errUnknownCredential = errors.New("no keychain item is named for this credential")

// ResolveToken finds the Jira token for settings and says where it came
// from, so a token need never be written into the file. Where a keychain
// keeps credentials it is the keychain item for settings' address alone,
// whatever settings say of a token, a variable or a command: one kept for
// another address is never read for this one, and nothing else is read in
// its place. Where there is none it is the file's own, then the environment
// variable token_env names, then token_command's output, in that order.
//
// A command is split on spaces and run as a program, no shell, so it stays pure
// Go and works on every platform; wrap a pipeline in a script if one is needed.
func (e Environment) ResolveToken(
	ctx context.Context, settings config.Jira,
) (config.Secret, credentials.Origin, error) {
	store, err := e.CredentialStore(ctx)
	if err != nil {
		return "", credentials.Origin{}, err
	}

	if store == config.CredentialStoreFiles {
		return e.filesToken(ctx, settings)
	}

	return e.keychainToken(ctx, settings)
}

// CredentialStore is where credentials are kept on this machine, as the
// keychain found here under ctx says; its error is that finding's, cut short.
func (e Environment) CredentialStore(ctx context.Context) (config.CredentialStore, error) {
	finding, err := e.Keychain.Find(ctx)
	if err != nil {
		return config.CredentialStoreUnknown, fmt.Errorf("finding the keychain: %w", err)
	}

	return credentials.StoreOf(finding), nil
}

// filesToken is the token the files, the environment or a program give,
// where there is no keychain.
func (e Environment) filesToken(ctx context.Context, settings config.Jira) (config.Secret, credentials.Origin, error) {
	switch {
	case settings.Token != "":
		return settings.Token, credentials.Origin{Source: credentials.SourceFile}, nil
	case settings.TokenEnv != "":
		variable := settings.TokenEnv
		origin := credentials.Origin{Source: credentials.SourceVariable, Name: variable}

		return config.Secret(strings.TrimSpace(e.Getenv(variable))), origin, nil
	case settings.TokenCommand != "":
		return e.fromCommand(ctx, settings.TokenCommand)
	default:
		return "", credentials.Origin{Source: credentials.SourceNone}, nil
	}
}

// keychainToken is the token the keychain keeps for settings' address, the
// item named as its origin; none where settings name no Jira.
func (e Environment) keychainToken(
	ctx context.Context, settings config.Jira,
) (config.Secret, credentials.Origin, error) {
	if !settings.Configured() {
		return "", credentials.Origin{Source: credentials.SourceNone}, nil
	}

	service := keychain.JiraToken(settings.BaseURL)
	origin := credentials.Origin{Source: credentials.SourceKeychainItem, Name: string(service)}

	token, err := e.readKept(ctx, service, "keep one with `workflow secret set jira`")
	if err != nil {
		return "", origin, fmt.Errorf("reading the Jira token from %s: %w", origin, err)
	}

	return config.Secret(strings.TrimSpace(token)), origin, nil
}

// readKept is the secret the keychain found here keeps under service. One
// it holds none of is told apart from a keyring locked since it was found,
// whose read says nothing either: the keychain is doubted, probed again where
// that can tell, before the secret is said to be not kept, with keepOne, how
// to keep one.
func (e Environment) readKept(ctx context.Context, service keychain.Service, keepOne string) (string, error) {
	item, err := e.keychainItem(ctx, service)
	if err != nil {
		return "", err
	}

	secret, err := item.Read(ctx)
	if credentials.OutcomeOf(err) != credentials.OutcomeNotStored {
		return secret, err
	}

	doubted, doubtErr := e.Keychain.Doubt(ctx)
	if doubtErr != nil {
		return "", fmt.Errorf("finding the keychain: %w", doubtErr)
	}

	_, lockedErr := doubted.Item(service)
	if lockedErr != nil {
		return "", lockedErr
	}

	return "", fmt.Errorf("%w; %s", err, keepOne)
}

// Keeper keeps a secret typed into setup or config init in the keychain
// found here, under the item named, bounded as keychain.Item.Store is so a
// keychain that never answers cannot hold the write open. It is nil where
// there is no keychain under ctx, so the file keeps the secret.
func (e Environment) Keeper(
	ctx context.Context,
) func(ctx context.Context, service keychain.Service, secret string) error {
	if !e.keychainKeeps(ctx) {
		return nil
	}

	return e.keep
}

// keep keeps secret in the keychain found here, under service.
func (e Environment) keep(ctx context.Context, service keychain.Service, secret string) error {
	item, err := e.keychainItem(ctx, service)
	if err != nil {
		return err
	}

	return item.Store(ctx, secret)
}

// SecretsKeeper keeps each credential typed into Settings in the keychain
// found here, in the item for its key and address, as config.Edit.KeepSecrets
// takes it; nil where there is no keychain under ctx, so the file keeps them.
func (e Environment) SecretsKeeper(ctx context.Context) func(ctx context.Context, typed []config.TypedSecret) error {
	if !e.keychainKeeps(ctx) {
		return nil
	}

	return func(ctx context.Context, typed []config.TypedSecret) error {
		for _, secret := range typed {
			service, known := itemFor(secret)
			if !known {
				return fmt.Errorf("%s: %w", secret.Key, errUnknownCredential)
			}

			err := e.keep(ctx, service, secret.Secret.Reveal())
			if err != nil {
				return err
			}
		}

		return nil
	}
}

// itemFor is the keychain item a credential typed is kept in, by its key,
// its address and, for a header, its name, and false for a key no item is
// named for.
func itemFor(typed config.TypedSecret) (keychain.Service, bool) {
	named, known := map[string]func(typed config.TypedSecret) keychain.Service{
		config.KeyJiraToken: func(typed config.TypedSecret) keychain.Service {
			return keychain.JiraToken(typed.Address)
		},
		config.KeyForgeToken: func(typed config.TypedSecret) keychain.Service {
			return keychain.ForgeToken(forge.Hostname(typed.Address))
		},
		config.KeyWebhookURL: func(typed config.TypedSecret) keychain.Service { return keychain.Webhook(typed.Address) },
		config.KeyJiraHeaders: func(typed config.TypedSecret) keychain.Service {
			return keychain.JiraHeader(typed.Address, typed.Name)
		},
	}[typed.Key]
	if !known {
		return "", false
	}

	return named(typed), true
}

// keychainKeeps reports whether a keychain keeps typed secrets here, by what
// finding it under ctx found: everywhere but the files. A keychain that
// refused, or one whose finding ctx cut short, keeps them too, so a secret is
// never written into the file while a keychain may be there: its keep fails,
// as the keychain's item does, and the save with it.
func (e Environment) keychainKeeps(ctx context.Context) bool {
	store, err := e.CredentialStore(ctx)

	return err != nil || store != config.CredentialStoreFiles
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

// fromCommand runs the token command and returns its trimmed output.
func (e Environment) fromCommand(ctx context.Context, command string) (config.Secret, credentials.Origin, error) {
	origin := credentials.Origin{Source: credentials.SourceProgram}

	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", origin, nil
	}

	out, err := e.Run(ctx, fields[0], fields[1:]...)
	if err != nil {
		return "", origin, commandFailure(fields[0], err)
	}

	return config.Secret(strings.TrimSpace(string(out))), origin, nil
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
func (e Environment) resolveSetToken(
	ctx context.Context, settings config.Jira,
) (config.Secret, credentials.Origin, error) {
	token, origin, err := e.ResolveToken(ctx, settings)
	if err != nil {
		return "", origin, err
	}

	if token == "" && origin.Source != credentials.SourceNone {
		return "", origin, fmt.Errorf("%w from %s", errNoToken, origin)
	}

	return token, origin, nil
}
