// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package seams

import (
	"context"

	"github.com/jacob-delgado/workflow/internal/confluence"
)

// Confluence is what a surface asks of the configured Confluence, which it
// only ever reads: a search by CQL, from a cursor, a page at a time; a page,
// by its id or by its space and title; the link a piece of content is
// opened at; and the page a person's or an agent's words name. With no
// confluence.base_url each answers confluence.ErrNotConfigured.
type Confluence struct {
	Search    func(ctx context.Context, cql string, from confluence.Cursor, limit int) (confluence.Results, error)
	Page      func(ctx context.Context, ref confluence.PageRef) (confluence.Page, error)
	Address   func(webPath string) (string, error)
	Reference func(given string) (confluence.PageRef, error)
}
