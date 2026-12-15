// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/messaging/directory"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/slackauth"
)

// slackLockName is the file a Slack token refresh is made under, beside the
// store, so every workflow running on the machine takes turns.
const slackLockName = "slack-refresh.lock"

// ErrSlackAPIRefused reports a credentials.SlackAPIVariable that would send
// the Slack token in clear text off this machine, or that is no address at
// all.
var ErrSlackAPIRefused = errors.New(credentials.SlackAPIVariable +
	" must be an https:// address, or http:// to this machine (127.0.0.1, ::1 or localhost)")

// liveMessaging is the messaging settings every post reads: those workflow
// started with, until the web's Settings saves others.
type liveMessaging struct {
	lock     sync.Mutex
	settings config.Messaging
}

// current is the settings in effect now.
func (l *liveMessaging) current() config.Messaging {
	l.lock.Lock()
	defer l.lock.Unlock()

	return l.settings
}

// replace puts settings in effect for every post and directory read after it.
func (l *liveMessaging) replace(settings config.Messaging) {
	l.lock.Lock()
	defer l.lock.Unlock()

	l.settings = settings
}

// messagingSetup is what a post is made from: the settings in effect, the
// configuration files a user token's credentials may be kept in, where
// credentials are kept, and the transport and request log.
type messagingSetup struct {
	settings      func() config.Messaging
	files         config.Files
	store         config.CredentialStore
	httpTransport httpx.Doer
	log           *RequestLog
	env           Environment
}

// messagingDeps is what a surface asks of the messaging service. Each post is
// made by a client built from the settings in effect, whose user token is
// asked for anew, since a rotating token can run out between two posts. The
// Slack directory is read through the session's directory, which answers
// messaging.ErrNoCredential while the settings in effect have no Slack user
// token.
func messagingDeps(setup messagingSetup, slack *directory.Slack) seams.Messaging {
	bound := seams.Messaging{Post: func(ctx context.Context, channel, text string) error {
		settings, err := setup.env.postedWith(ctx, setup.store, setup.settings())
		if err != nil {
			return err
		}

		return messagingClient(setup, settings).Post(ctx, channel, text)
	}}

	return withDirectory(bound, slack)
}

// postedWith is settings as a post is made with them where store keeps
// credentials: over a webhook under a keychain, with the URL the keychain
// item settings name keeps in place of any the file holds, which is never
// read there; otherwise as they are. A webhook named nowhere, or kept
// nowhere, is no credential, saying how to keep one.
func (e Environment) postedWith(
	ctx context.Context, store config.CredentialStore, settings config.Messaging,
) (config.Messaging, error) {
	if settings.Mode() != config.MessagingWebhook || store == config.CredentialStoreFiles {
		return settings, nil
	}

	if settings.Webhook == "" {
		return config.Messaging{}, fmt.Errorf("%w: no webhook is named; set messaging.webhook, and keep its URL "+
			"with `workflow secret set webhook <name>`", messaging.ErrNoCredential)
	}

	kept, err := e.readKept(ctx, keychain.Webhook(settings.Webhook),
		"keep one with `workflow secret set webhook "+settings.Webhook+"`")
	if errors.Is(err, keychain.ErrNotStored) {
		return config.Messaging{}, fmt.Errorf("%w: %w", messaging.ErrNoCredential, err)
	}

	if err != nil {
		return config.Messaging{}, fmt.Errorf("reading the webhook %s from the keychain: %w", settings.Webhook, err)
	}

	settings.WebhookURL = config.Secret(strings.TrimSpace(kept))

	return settings, nil
}

// messagingClient builds the client a post is made with, from settings: over
// the webhook they name, whose path is its credential and is never logged,
// or with the Slack user token they set up.
func messagingClient(setup messagingSetup, settings config.Messaging) messaging.Client {
	service := strings.ToLower(settings.Service())

	if settings.Mode() != config.MessagingUser {
		//nolint:bodyclose // wrap only relays the response; the messaging client reads and closes its body.
		return messaging.New(setup.log.wrapWebhook(service, setup.httpTransport), messaging.APIBase, settings)
	}

	//nolint:bodyclose // Wrap only relays the response; the client reads and closes its body.
	do := setup.log.Wrap(service, setup.httpTransport)
	base, toSlack := setup.env.slackAPIUnder(setup.store, do)

	return messaging.New(toSlack, base, settings).WithToken(
		setup.env.SlackToken(config.Config{Messaging: settings, Path: setup.files.Target(), Files: setup.files}, do),
	)
}

// SlackAPI is where the Slack Web API is asked and the transport to ask it
// through, where credentials are kept as the keychain found here under ctx
// says: messaging.APIBase over transport, or the address
// credentials.SlackAPIVariable names in the environment, unless that store
// ignores it. An address it refuses comes back with a transport that refuses
// every request, so nothing is sent — and no token leaves — anywhere.
func (e Environment) SlackAPI(ctx context.Context, transport httpx.Doer) (string, httpx.Doer) {
	// A look cut short leaves the store Unknown, which honors no address off
	// this machine, as a keychain does not.
	store, _ := e.CredentialStore(ctx)

	return e.slackAPIUnder(store, transport)
}

// slackAPIUnder is SlackAPI where store keeps credentials: an address it
// ignores is no address, and Slack's own is asked.
func (e Environment) slackAPIUnder(store config.CredentialStore, transport httpx.Doer) (string, httpx.Doer) {
	address := e.Getenv(credentials.SlackAPIVariable)
	if credentials.SlackAPIIgnored(store, address) {
		address = ""
	}

	base, err := slackAPIBase(address)
	if err != nil {
		return messaging.APIBase, func(*http.Request) (*http.Response, error) { return nil, err }
	}

	return base, transport
}

// slackAPIBase is value, the address credentials.SlackAPIVariable names, or
// messaging.APIBase when it is unset or empty.
func slackAPIBase(value string) (string, error) {
	if value == "" {
		return messaging.APIBase, nil
	}

	address, err := url.Parse(value)
	if err != nil || address.Host == "" {
		return "", ErrSlackAPIRefused
	}

	if address.Scheme == "https" || address.Scheme == "http" && httpx.OnThisMachine(address.Hostname()) {
		return value, nil
	}

	return "", ErrSlackAPIRefused
}

// SlackStore is where cfg keeps its Slack user token's credentials on this
// machine, as slackauth.Choose says by the keychain found here: the keychain,
// or the configuration file, written under the save locks. doctor, the login
// and every post go through it, so they cannot come to look in different
// places. The keychain is looked for under ctx; where ctx cuts that short,
// the store keeps nothing, and says why at every read and write.
func (e Environment) SlackStore(ctx context.Context, cfg config.Config) slackauth.Store {
	finding, err := e.Keychain.Find(ctx)
	if err != nil {
		return slackauth.Unreachable(fmt.Errorf("finding the keychain: %w", err))
	}

	return slackauth.Choose(finding, cfg, e.SaveLocks())
}

// SlackRefresher refreshes the Slack user token of the app clientID names,
// through do, at the address SlackAPI says under ctx.
func (e Environment) SlackRefresher(ctx context.Context, clientID string, do httpx.Doer) slackauth.Refresher {
	base, toSlack := e.SlackAPI(ctx, do)

	return slackauth.Refresher{Do: toSlack, Base: base, ClientID: clientID, Now: time.Now}
}

// SlackToken hands out cfg's Slack user token, refreshing it through do when it
// is about to run out, under a lock every workflow on the machine shares. Its
// failures read as the messaging client's: none set up is no credential, a
// Slack not reached is unreachable, a wait Slack asked for is a rate limit,
// and a refresh Slack refused is a credential it would not accept.
func (e Environment) SlackToken(cfg config.Config, do httpx.Doer) messaging.TokenSource {
	return func(ctx context.Context, expired config.Secret) (config.Secret, error) {
		source := slackauth.Source{
			Store: e.SlackStore(ctx, cfg), Refresher: e.SlackRefresher(ctx, cfg.Messaging.ClientID, do),
			Lock: e.SlackRefreshLock(cfg.Path), Now: time.Now,
		}

		token, err := source.Token(ctx, expired)

		return token, asMessagingError(err)
	}
}

// asMessagingError is a token source's failure as the messaging client's error.
// A lock held elsewhere, a wait Slack asked for, and a store that would not
// take a write, found before anything was spent, are no refusal of the token,
// which still works, so they keep their own words; a status Slack gave no
// verdict with is the messaging client's unexpected status.
func asMessagingError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, slackauth.ErrNotLoggedIn), errors.Is(err, slackauth.ErrNotKept):
		return fmt.Errorf("%w: %w", messaging.ErrNoCredential, err)
	case errors.Is(err, slackauth.ErrLocked), errors.Is(err, httpx.ErrRateLimited),
		errors.Is(err, slackauth.ErrKeepRefused):
		return err
	case errors.Is(err, slackauth.ErrUnreachable):
		return fmt.Errorf("%w: %w", messaging.ErrUnreachable, err)
	case errors.Is(err, slackauth.ErrUnexpectedStatus):
		return fmt.Errorf("%w: %w", messaging.ErrUnexpectedStatus, err)
	default:
		return fmt.Errorf("%w: %w", messaging.ErrRejected, err)
	}
}

// SlackRefreshLock is the lock a Slack user token of the configuration at
// configPath is refreshed and kept under: a post's refresh takes it, and so do
// a login and Settings, which spend a refresh token too, so two workflows
// never spend the same one, nor keep a pair over the one another just kept.
func (e Environment) SlackRefreshLock(configPath string) func(ctx context.Context) (func(), error) {
	return slackauth.FileLock(e.slackLockPath(configPath))
}

// slackLockPath is where the refresh lock lives: beside the store, or beside
// the configuration file where the store has no directory.
func (e Environment) slackLockPath(configPath string) string {
	dir, err := e.StateDir()
	if err != nil || dir == "" {
		dir = filepath.Dir(configPath)
	}

	return filepath.Join(dir, slackLockName)
}

// PlaceSlackCredentials is Controls.PlaceSlackCredentials with the keychain
// found here, under ctx, refreshing through transport. Where a keychain keeps
// a Slack user token's secrets, those typed into Settings are spent on a
// refresh and the new pair kept there, once the file that holds none of them
// is written, under the refresh lock, which a wait on gives up as ctx ends;
// with no keychain here it is nil, and the file keeps them.
func (e Environment) PlaceSlackCredentials(
	ctx context.Context, transport httpx.Doer,
) func(context.Context, config.Config) error {
	if !e.keychainKeeps(ctx) {
		return nil
	}

	return func(ctx context.Context, cfg config.Config) error {
		unlock, err := e.SlackRefreshLock(cfg.Path)(ctx)
		if err != nil {
			return err
		}
		defer unlock()

		return e.renewTyped(ctx, transport, cfg)
	}
}

// renewTyped spends the Slack secrets typed into cfg, each left blank taken
// from those the keychain keeps, on a refresh through transport, and keeps
// the pair Slack gives back there, once the keychain is proved to take a
// write: one that would not is slackauth.ErrKeepRefused, with nothing spent.
// It runs under the refresh lock, so the pair it reads is not one another
// workflow is spending.
func (e Environment) renewTyped(ctx context.Context, transport httpx.Doer, cfg config.Config) error {
	secretless := cfg
	secretless.Messaging.ClientSecret, secretless.Messaging.RefreshToken = "", ""
	secretless.Messaging.AccessToken, secretless.Messaging.ExpiresAt = "", ""

	store := e.SlackStore(ctx, secretless)

	starting, err := keptUnlessTyped(ctx, store, cfg.Messaging)
	if err != nil {
		return err
	}

	err = store.Prove(ctx)
	if err != nil {
		return err
	}

	// Slack spends the refresh token as it answers, so the refresh and the
	// keep run whatever becomes of the caller: one who left between them
	// would lose the only pair that still works.
	renewing := context.WithoutCancel(ctx)

	renewed, err := e.SlackRefresher(ctx, cfg.Messaging.ClientID, transport).Refresh(renewing, starting)
	if err != nil {
		return asMessagingError(err)
	}

	return store.Keep(renewing, renewed)
}

// keptUnlessTyped is the secrets typed into settings, each one left blank
// taken from those inKeychain already keeps, so changing one leaves the other.
// A keychain that keeps none is the secrets typed; one that cannot be read
// is its failure, before anything is spent, since it would not keep the pair
// a refresh gave either.
func keptUnlessTyped(
	ctx context.Context, inKeychain slackauth.Store, settings config.Messaging,
) (slackauth.Credentials, error) {
	starting := slackauth.Credentials{ClientSecret: settings.ClientSecret, RefreshToken: settings.RefreshToken}

	kept, err := inKeychain.Load(ctx)
	if errors.Is(err, slackauth.ErrNotLoggedIn) {
		return starting, nil
	}

	if err != nil {
		return slackauth.Credentials{}, fmt.Errorf("reading what the keychain keeps: %w", err)
	}

	if starting.ClientSecret == "" {
		starting.ClientSecret = kept.ClientSecret
	}

	if starting.RefreshToken == "" {
		starting.RefreshToken = kept.RefreshToken
	}

	return starting, nil
}

// slackUserClient is the client a directory reads with: built from the
// settings in effect, and messaging.ErrNoCredential while they post with no
// Slack user token — a webhook, Teams or Discord cannot read the directory.
// Only Slack has a user-token mode, so the mode alone says the service is
// Slack.
func slackUserClient(setup messagingSetup) func() (messaging.Client, error) {
	return func() (messaging.Client, error) {
		if setup.settings().Mode() != config.MessagingUser {
			return messaging.Client{}, messaging.ErrNoCredential
		}

		return messagingClient(setup, setup.settings()), nil
	}
}

// withDirectory is bound with the directory's reads.
func withDirectory(bound seams.Messaging, slack *directory.Slack) seams.Messaging {
	bound.ChannelMembers = slack.ChannelMembers
	bound.UserGroups = slack.UserGroups
	bound.RefreshDirectory = slack.Refresh
	bound.Workspace = slack.Workspace
	bound.Grant = slack.Grant

	return bound
}
