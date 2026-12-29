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

// Destination is a place a file may go, and the file it would be.
type Destination struct {
	Place Place
	Path  string
}

// Offer is what a form offers: where the file may go, the repository first,
// and where the token is kept: the keychain, in the item for Jira's address,
// which any file reads, where there is one, and the file elsewhere.
type Offer struct {
	Places      []Destination
	Credentials config.CredentialStore
}

// Request is a setup a form asks for: where, and the answers.
type Request struct {
	Place   Place
	Answers Answers
}

// Written is what a setup wrote: the file, whether the keychain keeps the
// token, and whether git would let the file be committed.
type Written struct {
	Path       string
	Keychain   bool
	NotIgnored bool
}

// Offer is where the file may go here, and where the token is kept.
func (g Guide) Offer() Offer {
	places := g.Where.Places()

	destinations := make([]Destination, 0, len(places))
	for _, place := range places {
		destinations = append(destinations, Destination{Place: place, Path: g.Where.Path(place)})
	}

	return Offer{Places: destinations, Credentials: g.Credentials}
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

// Write writes the file request asks for, unless one is already there: the
// answers over the home file it lies over, the token in the keychain item for
// its address and the webhook in the item for its name where there is a
// keychain. It checks nothing; a form checks the token first and
// says how that went. Everything that can refuse the write does before the
// keychain is touched, and the file is made before the keychain keeps the
// token, so a write that fails leaves the keychain as it was. The keychain
// keeps the token under ctx.
func (g Guide) Write(ctx context.Context, request Request) (Written, error) {
	if request.Place == Home && g.Where.HomeDir == "" {
		return Written{}, ErrNoHome
	}

	path := g.Where.Path(request.Place)

	err := RefuseExisting(path)
	if err != nil {
		return Written{}, err
	}

	layers := g.Where.Layers(request.Place)

	beneath, over, err := Beneath(layers)
	if err != nil {
		return Written{}, err
	}

	undo, err := g.Where.Create(path, layers, g.written(request, request.Answers.Over(beneath)), over)
	if err != nil {
		return Written{}, err
	}

	err = g.keep(ctx, undo, request)
	if err != nil {
		return Written{}, err
	}

	return Written{Path: path, Keychain: g.keepsToken(request), NotIgnored: NotIgnored(ctx, g.Git, path)}, nil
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
	if g.keepsToken(request) {
		err := KeepFor(ctx, g.StoreSecret, undo, request.Answers.Jira)
		if err != nil {
			return err
		}
	}

	if g.keepsConfluenceToken(request) {
		err := KeepConfluenceFor(ctx, g.StoreSecret, undo, request.Answers.Confluence)
		if err != nil {
			return err
		}
	}

	if g.keepsWebhook(request) {
		return KeepWebhookFor(ctx, g.StoreSecret, undo, request.Answers.Webhook)
	}

	return nil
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
