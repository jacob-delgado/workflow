// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/jiracli"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// errNoToken is a token source that is set but gives nothing to send.
var errNoToken = errors.New("no token")

// errNoTokenConfigured is no source of the Jira token set at all.
var errNoTokenConfigured = errors.New("no token configured")

// ErrRepositoryChoseJira reports a jira.base_url a repository's file set:
// jira-cli's token, which workflow did not keep for that address itself, is
// never sent where a repository chose.
var ErrRepositoryChoseJira = errors.New("jira.base_url comes from a repository's file, " +
	"and a repository never chooses where jira-cli's token goes")

// errNoJiraCLI is a machine with no configuration of jira-cli's to read: no
// file where jira-cli reads one, or no absolute path to it.
var errNoJiraCLI = errors.New("no configuration of jira-cli's")

// errJiraCLINotUsed begins why jira-cli's token was not sent.
var errJiraCLINotUsed = errors.New("jira-cli's token is not used")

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
	return e.resolveToken(ctx, jiraSources(settings))
}

// tokenSources are where a service's token may be found: the file's own, the
// variable and the command the file names, and the keychain item kept for
// the service's address, none where no address is set; with the service's
// name, and how to keep a token in that item, for a refusal to say.
type tokenSources struct {
	service  string
	token    config.Secret
	variable string
	command  string
	item     keychain.Service
	keepOne  string
}

// resolveToken finds the token sources give, as ResolveToken says.
func (e Environment) resolveToken(
	ctx context.Context, sources tokenSources,
) (config.Secret, credentials.Origin, error) {
	store, err := e.CredentialStore(ctx)
	if err != nil {
		return "", credentials.Origin{}, err
	}

	if store == config.CredentialStoreFiles {
		return e.filesToken(ctx, sources)
	}

	return e.keychainToken(ctx, sources)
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
func (e Environment) filesToken(
	ctx context.Context, sources tokenSources,
) (config.Secret, credentials.Origin, error) {
	switch {
	case sources.token != "":
		return sources.token, credentials.Origin{Source: credentials.SourceFile}, nil
	case sources.variable != "":
		origin := credentials.Origin{Source: credentials.SourceVariable, Name: sources.variable}

		return config.Secret(strings.TrimSpace(e.Getenv(sources.variable))), origin, nil
	case sources.command != "":
		return e.fromCommand(ctx, sources.command)
	default:
		return "", credentials.Origin{Source: credentials.SourceNone}, nil
	}
}

// keychainToken is the token the keychain keeps in sources' item, named as
// its origin; none where sources name no item.
func (e Environment) keychainToken(
	ctx context.Context, sources tokenSources,
) (config.Secret, credentials.Origin, error) {
	if sources.item == "" {
		return "", credentials.Origin{Source: credentials.SourceNone}, nil
	}

	origin := credentials.Origin{Source: credentials.SourceKeychainItem, Name: string(sources.item)}

	token, err := e.readKept(ctx, sources.item, sources.keepOne)
	if err != nil {
		return "", origin, fmt.Errorf("reading the %s token from %s: %w", sources.service, origin, err)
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
		config.KeyConfluenceToken: func(typed config.TypedSecret) keychain.Service {
			return keychain.ConfluenceToken(typed.Address)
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

// JiraCredential is settings as Jira's requests carry them: with the token
// workflow finds for them by its own means, as ResolveToken finds it, one a
// set source gives none of refused; or, where those find none at all, the
// keychain keeping no item for the address, or, with no keychain, no source
// being set, with jira-cli's, as jiraCLICredential finds it. Any other
// failure, a keychain that cannot be read or a token command that fails, is
// never answered with jira-cli's. Why jira-cli's is not sent, where it keeps
// a configuration, is said after what workflow found; with none, nothing is.
func (e Environment) JiraCredential(
	ctx context.Context, settings config.Jira,
) (config.Jira, credentials.Origin, error) {
	token, origin, err := e.resolveSetToken(ctx, settings)
	settings.Token = token

	if !foundNone(settings, origin, err) {
		return settings, origin, err
	}

	borrowed, borrowedOrigin, notUsed := e.jiraCLICredential(ctx, settings)

	switch {
	case notUsed == nil:
		return borrowed, borrowedOrigin, nil
	case errors.Is(notUsed, errNoJiraCLI):
		return settings, origin, err
	default:
		return settings, origin, fmt.Errorf("%w; %w: %w", cmp.Or(err, errNoTokenConfigured), errJiraCLINotUsed, notUsed)
	}
}

// foundNone reports workflow's own sources finding no token for settings'
// Jira, as ResolveToken answered with origin and err: the keychain keeps no
// item for the address, or, with no keychain, no source is set.
func foundNone(settings config.Jira, origin credentials.Origin, err error) bool {
	if err != nil {
		return origin.Source == credentials.SourceKeychainItem &&
			credentials.OutcomeOf(err) == credentials.OutcomeNotStored
	}

	return origin.Source == credentials.SourceNone && settings.Configured()
}

// jiraCLICredential is settings carrying the token jira-cli keeps for their
// Jira, signed in as jira-cli signs in: beside its login by HTTP Basic, or
// alone as Bearer, where workflow's own lookup found none. It is refused
// where readJiraCLI finds no configuration of jira-cli's, or cannot read it;
// where a repository's file chose the address; where jira-cli signs in to
// another Jira or as workflow cannot; and where jiraCLIToken finds none.
func (e Environment) jiraCLICredential(
	ctx context.Context, settings config.Jira,
) (config.Jira, credentials.Origin, error) {
	read, err := e.readJiraCLI()
	if err != nil {
		return settings, credentials.Origin{}, err
	}

	if !settings.AddressFromHome {
		return settings, credentials.Origin{}, ErrRepositoryChoseJira
	}

	auth, err := read.For(settings.BaseURL)
	if err != nil {
		return settings, credentials.Origin{}, err
	}

	token, origin, err := e.jiraCLIToken(ctx, read, auth)
	if err != nil {
		return settings, credentials.Origin{}, err
	}

	settings.Token, settings.User = token, ""
	if auth.Basic {
		settings.User = auth.Login
	}

	return settings, origin, nil
}

// readJiraCLI is jira-cli's configuration as jira-cli signs in with it here,
// its variables over its file's keys. It is errNoJiraCLI where jira-cli
// keeps no configuration, or none at an absolute path, since a relative one
// would be read from wherever the command runs, a repository's working tree
// say.
func (e Environment) readJiraCLI() (jiracli.Config, error) {
	path := jiracli.Path(e.Getenv, e.Home)
	if !filepath.IsAbs(path) {
		return jiracli.Config{}, errNoJiraCLI
	}

	read, err := jiracli.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return jiracli.Config{}, errNoJiraCLI
	}

	if err != nil {
		return jiracli.Config{}, err
	}

	return read.InEffect(e.Getenv), nil
}

// jiraCLIToken is the token jira-cli keeps for auth's login, and where, by
// the keychain found here: where one keeps credentials, jira-cli's keyring
// item alone, since workflow reads nothing else there; where the files do,
// $JIRA_API_TOKEN, then the .netrc's machine for read's server and the
// login. The keychain was found, and asked, for workflow's own token a
// moment ago and is remembered, so finding it again fails only for a context
// ended in between.
func (e Environment) jiraCLIToken(
	ctx context.Context, read jiracli.Config, auth jiracli.Auth,
) (config.Secret, credentials.Origin, error) {
	finding, err := e.Keychain.Find(ctx)
	if err != nil {
		return "", credentials.Origin{}, fmt.Errorf("finding the keychain: %w", err)
	}

	if credentials.StoreOf(finding) == config.CredentialStoreFiles {
		return e.jiraCLIUnkept(read, auth)
	}

	return jiraCLIKept(ctx, finding, auth)
}

// jiraCLIKept is the token jira-cli's keyring item keeps for auth's login, in
// the keychain finding found.
func jiraCLIKept(
	ctx context.Context, finding keychain.Finding, auth jiracli.Auth,
) (config.Secret, credentials.Origin, error) {
	origin := credentials.Origin{Source: credentials.SourceJiraCLIKeyring}

	item, err := finding.JiraCLI(auth.Login)
	if err != nil {
		return "", origin, err
	}

	token, err := item.Read(ctx)
	if err != nil {
		return "", origin, fmt.Errorf("reading %s: %w", item.Where(), err)
	}

	return nonEmpty(token, origin)
}

// jiraCLIUnkept is the token jira-cli reads outside a keychain:
// $JIRA_API_TOKEN, then the .netrc's machine for read's server and auth's
// login, a .netrc at no absolute path read as none.
func (e Environment) jiraCLIUnkept(read jiracli.Config, auth jiracli.Auth) (config.Secret, credentials.Origin, error) {
	variable := credentials.Origin{Source: credentials.SourceJiraCLIVariable, Name: jiracli.TokenVariable}
	if token := strings.TrimSpace(e.Getenv(jiracli.TokenVariable)); token != "" {
		return config.Secret(token), variable, nil
	}

	path := jiracli.NetrcPath(e.Getenv, e.Home)
	netrc := credentials.Origin{Source: credentials.SourceJiraCLINetrc, Name: workdirs.Shown(path, e.Home)}

	if !filepath.IsAbs(path) {
		return "", netrc, fmt.Errorf("$%s is not set, and %w at no absolute path", jiracli.TokenVariable,
			jiracli.ErrNotInNetrc)
	}

	token, err := jiracli.NetrcToken(path, read.Server, auth.Login)
	if err != nil {
		return "", netrc, fmt.Errorf("$%s is not set, and %w", jiracli.TokenVariable, err)
	}

	return nonEmpty(token, netrc)
}

// nonEmpty is token from origin, trimmed, refused where it is empty.
func nonEmpty(token string, origin credentials.Origin) (config.Secret, credentials.Origin, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return "", origin, fmt.Errorf("%w from %s", errNoToken, origin)
	}

	return config.Secret(trimmed), origin, nil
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
