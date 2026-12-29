// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup

import (
	"context"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// Guide is setup as a form asks for it, all answers at once: where it runs,
// the transports Jira and Confluence are checked over, where credentials are
// kept here, the keychain, keeping a secret under the item named, under the
// context it is asked under, nil where there is none, or under a dry run, and
// the git that asks whether the file written is ignored, as NotIgnored says.
type Guide struct {
	Where       Where
	Doer        jira.Doer
	Confluence  confluence.Doer
	Credentials config.CredentialStore
	StoreSecret func(ctx context.Context, service keychain.Service, secret string) error
	Git         gitrepo.Runner
}

// Offer is what a form offers: the file it writes, the home directory's,
// empty where no home directory is known, and where the token is kept: the
// keychain, in the item for Jira's address, where there is one, and the file
// elsewhere.
type Offer struct {
	Path        string
	Credentials config.CredentialStore
}

// Request is a setup a form asks for: the answers.
type Request struct {
	Answers Answers
}

// Written is what a setup wrote: the file, whether the keychain keeps any
// secret answered — the Jira token, the Confluence token or the webhook —
// and whether git would let the file be committed.
type Written struct {
	Path       string
	Keychain   bool
	NotIgnored bool
}

// Offer is the file setup writes here, and where the token is kept.
func (g Guide) Offer() Offer {
	return Offer{Path: g.Where.Path(), Credentials: g.Credentials}
}

// Check asks Jira who the token in settings authenticates as.
func (g Guide) Check(ctx context.Context, settings config.Jira) (string, error) {
	return Check(ctx, g.Doer, settings)
}

// CheckConfluence asks Confluence who the token in settings authenticates
// as.
func (g Guide) CheckConfluence(ctx context.Context, settings config.Confluence) (string, error) {
	return CheckConfluence(ctx, g.Confluence, settings)
}

// Write writes the home file with request's answers, unless one is already
// there or no home directory is known: the token in the keychain item for
// its address and the webhook in the item for its name where there is a
// keychain. It checks nothing; a form checks the token first and
// says how that went. Everything that can refuse the write does before the
// keychain is touched, and the file is made before the keychain keeps
// anything, so a write refused before then leaves the keychain as it was.
// Where the keychain refuses a secret, the file is taken back, but a secret
// it kept before that one, the Jira token ahead of the Confluence token and
// the webhook, stays kept: the one just answered, in place of what the item
// held. The keychain keeps each under ctx.
func (g Guide) Write(ctx context.Context, request Request) (Written, error) {
	path := g.Where.Path()
	if path == "" {
		return Written{}, ErrNoHome
	}

	err := RefuseExisting(path)
	if err != nil {
		return Written{}, err
	}

	undo, err := g.Where.Create(g.written(request, request.Answers.Over(config.Default())))
	if err != nil {
		return Written{}, err
	}

	err = g.keep(ctx, undo, request)
	if err != nil {
		return Written{}, err
	}

	kept := g.keepsToken(request) || g.keepsConfluenceToken(request) || g.keepsWebhook(request)

	return Written{Path: path, Keychain: kept, NotIgnored: NotIgnored(ctx, g.Git, path)}, nil
}

// written is cfg as the file request asks for holds it: without the token
// or the webhook's URL the keychain keeps.
func (g Guide) written(request Request, cfg config.Config) config.Config {
	if g.keepsToken(request) {
		cfg.Jira = InKeychain(cfg.Jira)
	}

	if g.keepsConfluenceToken(request) {
		cfg.Confluence = ConfluenceInKeychain(cfg.Confluence)
	}

	if g.keepsWebhook(request) {
		cfg.Messaging = WebhookInKeychain(cfg.Messaging)
	}

	return cfg
}

// keep keeps the tokens and the webhook request answers in the keychain,
// where it keeps them, under ctx, taking the write back with undo where it
// refuses.
func (g Guide) keep(ctx context.Context, undo Undo, request Request) error {
	return KeepSecrets(ctx, g.StoreSecret, undo, g.secrets(request))
}

// secrets are the secrets request answers that the keychain keeps, in the
// order it keeps them: the Jira token, the Confluence token, the webhook.
func (g Guide) secrets(request Request) []Secret {
	var secrets []Secret

	if g.keepsToken(request) {
		secrets = append(secrets, JiraSecret(request.Answers.Jira))
	}

	if g.keepsConfluenceToken(request) {
		secrets = append(secrets, ConfluenceSecret(request.Answers.Confluence))
	}

	if g.keepsWebhook(request) {
		secrets = append(secrets, WebhookSecret(request.Answers.Webhook))
	}

	return secrets
}

// keepsWebhook reports whether the keychain keeps the webhook request
// answers: wherever there is a keychain and a webhook answered.
func (g Guide) keepsWebhook(request Request) bool {
	return g.StoreSecret != nil && request.Answers.Webhook != ""
}

// keepsToken reports whether the keychain keeps the token request answers:
// wherever there is a keychain, and never with Jira left out or no token to
// keep.
func (g Guide) keepsToken(request Request) bool {
	return g.StoreSecret != nil && request.Answers.Jira.BaseURL != "" && request.Answers.Jira.Token != ""
}

// keepsConfluenceToken reports whether the keychain keeps the Confluence
// token request answers: wherever there is a keychain, and never with
// Confluence left out or no token to keep.
func (g Guide) keepsConfluenceToken(request Request) bool {
	answered := request.Answers.Confluence

	return g.StoreSecret != nil && answered.Configured() && answered.Token != ""
}
