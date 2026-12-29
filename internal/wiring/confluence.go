// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// ConfluenceToken finds the Confluence token for settings and says where it
// came from, as ResolveToken finds Jira's: the keychain item for
// confluence.base_url alone where a keychain keeps credentials, else the
// file's own, then the variable token_env names, then token_command's
// output. A source that is set and gives nothing is refused. No other
// program's token is ever read in its place.
func (e Environment) ConfluenceToken(
	ctx context.Context, settings config.Confluence,
) (config.Secret, credentials.Origin, error) {
	token, origin, err := e.resolveToken(ctx, confluenceSources(settings))
	if err != nil {
		return "", origin, err
	}

	if token == "" && origin.Source != credentials.SourceNone {
		return "", origin, fmt.Errorf("%w from %s", errNoToken, origin)
	}

	return token, origin, nil
}

// confluenceSources are where the Confluence token settings describe may be
// found.
func confluenceSources(settings config.Confluence) tokenSources {
	sources := tokenSources{
		service: "Confluence", token: settings.Token, variable: settings.TokenEnv, command: settings.TokenCommand,
		item: "", keepOne: "keep one with `workflow secret set confluence`",
	}
	if settings.Configured() {
		sources.item = keychain.ConfluenceToken(settings.BaseURL)
	}

	return sources
}

// ConfluenceDeps is what a surface asks of the Confluence cfg names, each
// seam reaching it through a client found the first time one is asked,
// under that ask's context, with the token ConfluenceToken finds, over the
// redirect-refusing transport every service shares, each request outlined
// in log where it is not nil. With no confluence.base_url no token is
// looked for, and every seam answers confluence.ErrNotConfigured.
func (e Environment) ConfluenceDeps(cfg config.Config, log *RequestLog) seams.Confluence {
	settings := cfg.Confluence
	addresses := confluence.New(nil, settings)
	//nolint:bodyclose // Wrap only relays the response; the client reads and closes its body.
	transport := log.Wrap("confluence", httpx.Client(requestTimeout(cfg)).Do)
	client := onceConnected(func(ctx context.Context) (confluence.Client, error) {
		return e.connectConfluence(ctx, settings, transport)
	})

	return seams.Confluence{
		Search: func(ctx context.Context, cql string, from confluence.Cursor, limit int) (confluence.Results, error) {
			return ask(ctx, client, func(reader confluence.Client) (confluence.Results, error) {
				return reader.Search(ctx, cql, from, limit)
			})
		},
		Page: func(ctx context.Context, ref confluence.PageRef) (confluence.Page, error) {
			return ask(ctx, client, func(reader confluence.Client) (confluence.Page, error) {
				return readPage(ctx, reader, ref)
			})
		},
		Address:   addresses.Address,
		Reference: func(given string) (confluence.PageRef, error) { return confluence.Reference(settings.BaseURL, given) },
	}
}

// connectConfluence is a client of the Confluence settings name, carrying
// the token found for it over transport; one sending nothing where no
// Confluence is set, and none where its token could not be found.
func (e Environment) connectConfluence(
	ctx context.Context, settings config.Confluence, transport confluence.Doer,
) (confluence.Client, error) {
	if !settings.Configured() {
		return confluence.New(transport, settings), nil
	}

	token, _, err := e.ConfluenceToken(ctx, settings)
	if err != nil {
		return confluence.Client{}, fmt.Errorf("%w: %w", confluence.ErrNoCredential, err)
	}

	settings.Token = token

	return confluence.New(transport, settings), nil
}

// readPage reads the page ref names, finding it by its title in its space
// first where ref names it so.
func readPage(ctx context.Context, reader confluence.Client, ref confluence.PageRef) (confluence.Page, error) {
	if ref.ID != "" {
		return reader.Page(ctx, ref.ID)
	}

	id, err := reader.PageTitled(ctx, ref.Space, ref.Title)
	if err != nil {
		return confluence.Page{}, err
	}

	return reader.Page(ctx, id)
}
