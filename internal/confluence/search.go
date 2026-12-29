// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// searchPath is Confluence's search by CQL.
const searchPath = "/rest/api/content/search"

// expandKey is the query key naming what an answer expands.
const expandKey = "expand"

// The bounds of a page of results Confluence is asked for, whatever a
// caller asks, which a caller may hold its own asking to.
const (
	FewestHits = 1
	MostHits   = 50
)

// queryCap bounds a CQL query, once escaped as it is sent: a request line
// past a few kilobytes is refused by the proxies and servers in front of
// Confluence with an answer that says nothing of why.
const queryCap = 6000

// cursorCap bounds a cursor Confluence gives, as one is carried back.
const cursorCap = 512

// The prefixes of a Cursor as String writes it: the start of the next page
// an older Confluence counts by, or the cursor a newer one gives.
const (
	startPrefix  = "start:"
	cursorPrefix = "cursor:"
)

// Errors a search is refused with before anything is sent.
var (
	// ErrBlankQuery is a CQL query with nothing in it.
	ErrBlankQuery = errors.New("the CQL query is blank")
	// ErrQueryTooLong is a CQL query past what a request carries.
	ErrQueryTooLong = errors.New("the CQL query is too long")
	// ErrBadCursor is a cursor a search did not give.
	ErrBadCursor = errors.New("not a cursor a Confluence search gave")
)

// cursorToken matches a cursor Confluence gives, as it is carried back:
// base64's letters with its URL-safe ones.
var cursorToken = regexp.MustCompile(`^[A-Za-z0-9+/=_-]+$`)

// Cursor is where the next page of a search starts: the zero Cursor is the
// first page.
type Cursor struct {
	start int
	token string
}

// String is the cursor as a caller carries it to ParseCursor: "" for the
// first page.
func (c Cursor) String() string {
	switch {
	case c.token != "":
		return cursorPrefix + c.token
	case c.start > 0:
		return startPrefix + strconv.Itoa(c.start)
	default:
		return ""
	}
}

// ParseCursor is the cursor given, as String wrote it, refusing any other
// with ErrBadCursor, never quoting it.
func ParseCursor(given string) (Cursor, error) {
	if given == "" {
		return Cursor{}, nil
	}

	if token, ok := strings.CutPrefix(given, cursorPrefix); ok {
		return tokenCursor(token)
	}

	if start, ok := strings.CutPrefix(given, startPrefix); ok {
		return startCursor(start)
	}

	return Cursor{}, ErrBadCursor
}

// tokenCursor is the cursor a newer Confluence gave, refused where it is not
// one.
func tokenCursor(token string) (Cursor, error) {
	if len(token) > cursorCap || !cursorToken.MatchString(token) {
		return Cursor{}, ErrBadCursor
	}

	return Cursor{start: 0, token: token}, nil
}

// startCursor is the start an older Confluence counts by, refused where it
// is no count.
func startCursor(start string) (Cursor, error) {
	count, err := strconv.Atoi(start)
	if err != nil || count < 0 {
		return Cursor{}, ErrBadCursor
	}

	return Cursor{start: count, token: ""}, nil
}

// Results are a page of a search: its hits, and the cursor of the page after
// it, More false on the last.
type Results struct {
	Hits []Hit
	Next Cursor
	More bool
}

// searchAnswer is Confluence's answer to a search.
type searchAnswer struct {
	Results []content `json:"results"`
	Links   struct {
		Next string `json:"next"`
	} `json:"_links"`
}

// Search asks Confluence for a page of the content cql finds, from the
// cursor given, at most limit, which is held to 1 to 50. The page after is
// asked of the configured address, never at the link Confluence gives for
// it: only its cursor is taken from that link.
func (c Client) Search(ctx context.Context, cql string, from Cursor, limit int) (Results, error) {
	query, err := searchQuery(cql, from, limit)
	if err != nil {
		return Results{}, err
	}

	var answer searchAnswer

	err = c.get(ctx, searchPath, query, answerLimit, &answer)
	if err != nil {
		return Results{}, err
	}

	hits := make([]Hit, 0, len(answer.Results))
	for _, found := range answer.Results {
		hits = append(hits, found.hit())
	}

	next := nextCursor(answer.Links.Next)

	return Results{Hits: hits, Next: next, More: next != (Cursor{})}, nil
}

// CheckQuery refuses a CQL query a search would refuse unsent: one blank,
// or one too long to send.
func CheckQuery(cql string) error {
	if strings.TrimSpace(cql) == "" {
		return ErrBlankQuery
	}

	if len(url.QueryEscape(cql)) > queryCap {
		return fmt.Errorf("%w: %d bytes once escaped, past %d", ErrQueryTooLong, len(url.QueryEscape(cql)), queryCap)
	}

	return nil
}

// searchQuery is the query a search for cql from the cursor given asks,
// refusing a query blank or too long to send.
func searchQuery(cql string, from Cursor, limit int) (url.Values, error) {
	err := CheckQuery(cql)
	if err != nil {
		return nil, err
	}

	query := url.Values{
		"cql":     {cql},
		"limit":   {strconv.Itoa(min(max(limit, FewestHits), MostHits))},
		expandKey: {"space,version"},
	}

	switch {
	case from.token != "":
		query.Set("cursor", from.token)
		query.Set("next", "true")
	case from.start > 0:
		query.Set("start", strconv.Itoa(from.start))
	}

	return query, nil
}

// nextCursor is the cursor the link Confluence gives for the next page
// carries: its cursor where a newer Confluence gives one, else its start;
// none where there is no link, or none workflow can read.
func nextCursor(link string) Cursor {
	parsed, err := url.Parse(link)
	if link == "" || err != nil {
		return Cursor{}
	}

	query := parsed.Query()

	if token := query.Get("cursor"); token != "" {
		cursor, _ := tokenCursor(token)

		return cursor
	}

	cursor, _ := startCursor(query.Get("start"))

	return cursor
}
