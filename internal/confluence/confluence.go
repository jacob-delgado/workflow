// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package confluence reads a Confluence Data Center instance over its REST
// API: whom a token signs in as, a search by CQL, and a page, its storage
// format given as plain text. It never writes. Every request goes to
// confluence.base_url alone, built from it as a URL: no link an answer
// carries is ever followed, and a redirect is refused by the doer the
// wiring hands it.
package confluence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// jsonMediaType is what Confluence is asked to answer in, and what an answer
// must be before it is decoded.
const jsonMediaType = "application/json"

// answerLimit bounds how much of a search's or a user's answer is read;
// pageLimit a page's, whose storage format can run to megabytes; and
// reasonLimit a refusal's, whose message is a line.
const (
	answerLimit = 2 << 20
	pageLimit   = 8 << 20
	reasonLimit = 64 << 10
)

// reasonShown bounds how much of Confluence's reason for a refusal is told.
const reasonShown = 500

// Errors this package returns. Callers distinguish them with errors.Is. A
// refused redirect and a rate limit come back as httpx's ErrRedirected and
// ErrRateLimited, which every client shares.
var (
	// ErrNotConfigured reports no confluence.base_url: there is no Confluence
	// to ask.
	ErrNotConfigured = errors.New("confluence.base_url is not set")
	// ErrBadAddress reports a confluence.base_url no request is sent to.
	ErrBadAddress = errors.New("confluence.base_url is not a usable address")
	// ErrNoCredential reports no Confluence token to send.
	ErrNoCredential = errors.New("no Confluence token to send")
	// ErrUnauthorized reports a token Confluence did not accept.
	ErrUnauthorized = errors.New("confluence did not accept the token")
	// ErrServedAnonymously comes with ErrUnauthorized when Confluence said
	// whom a token signs in as and it was no one: the request was served
	// anonymously.
	ErrServedAnonymously = errors.New("served anonymously")
	// ErrForbidden reports a 403: a token Confluence would not let do this.
	ErrForbidden = errors.New("confluence refused the token for this")
	// ErrNotFound reports a 404 Confluence explained: no such content, or
	// none the token can see, which Confluence does not tell apart.
	ErrNotFound = errors.New("no such content, or the token cannot see it")
	// ErrRejected reports a request Confluence refused and explained; the
	// explanation follows it in the message.
	ErrRejected = errors.New("confluence refused the request")
	// ErrNoAPI reports an address with no Confluence REST API behind it.
	ErrNoAPI = errors.New("no Confluence REST API answered at confluence.base_url")
	// ErrNotJSON reports an answer that was not JSON, which usually means the
	// address reaches a sign-in page rather than Confluence's REST API.
	ErrNotJSON = errors.New("the answer was not JSON")
	// ErrUnexpectedStatus reports any other status.
	ErrUnexpectedStatus = errors.New("unexpected response status")
	// ErrUnreachable reports a request that never got an answer.
	ErrUnreachable = errors.New("could not reach Confluence")
)

// Doer is the HTTP seam this client accepts; see httpx.Doer.
type Doer = httpx.Doer

// Client reads one Confluence instance.
type Client struct {
	do       Doer
	settings config.Confluence
}

// New builds a client for the instance settings describe, which sends over
// do.
func New(do Doer, settings config.Confluence) Client {
	return Client{do: do, settings: settings}
}

// base is the configured address as requests are built under it, without a
// trailing slash, refused where it is not set or no request may be sent to
// it. The error never quotes it.
func (c Client) base() (*url.URL, error) {
	if !c.settings.Configured() {
		return nil, ErrNotConfigured
	}

	err := config.CheckConfluenceURL(c.settings.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadAddress, err)
	}

	// CheckConfluenceURL parsed it already, so this cannot fail.
	parsed, _ := url.Parse(c.settings.BaseURL)
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""

	return parsed, nil
}

// get asks Confluence for path, under the configured address, with query,
// and decodes an answer of at most limit bytes into answer.
func (c Client) get(ctx context.Context, path string, query url.Values, limit int64, answer any) error {
	request, err := c.newRequest(ctx, path, query)
	if err != nil {
		return err
	}

	body, err := c.exchange(request, limit)
	if err != nil {
		return err
	}

	err = json.Unmarshal(body, answer)
	if err != nil {
		return fmt.Errorf("reading Confluence's answer: %w", err)
	}

	return nil
}

// newRequest builds an authenticated GET of path under the configured
// address, refusing one with no address to send it to or no token to send.
func (c Client) newRequest(ctx context.Context, path string, query url.Values) (*http.Request, error) {
	base, err := c.base()
	if err != nil {
		return nil, err
	}

	if c.settings.Token == "" {
		return nil, ErrNoCredential
	}

	target := *base
	target.Path += path
	target.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}

	request.Header.Set("Accept", jsonMediaType)
	request.Header.Set("Authorization", "Bearer "+c.settings.Token.Reveal())

	return request, nil
}

// exchange sends request and returns the body of the answer, at most limit
// bytes, only if Confluence accepted it, and only once nothing in it can
// drive a terminal.
func (c Client) exchange(request *http.Request, limit int64) ([]byte, error) {
	response, err := c.do(request)
	if err != nil {
		return nil, httpx.Unreachable(ErrUnreachable, "", err)
	}
	defer func() { _ = response.Body.Close() }()

	err = c.answerError(response)
	if err != nil {
		return nil, err
	}

	err = mustBeJSON(response)
	if err != nil {
		return nil, err
	}

	body, err := httpx.Read(response.Body, limit)
	if err != nil {
		return nil, fmt.Errorf("reading Confluence's answer: %w", err)
	}

	return sanitize.JSON(body), nil
}

// mustBeJSON refuses an answer that is not JSON: an address that reaches a
// sign-in page answers 200 with HTML.
func mustBeJSON(response *http.Response) error {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != jsonMediaType {
		return fmt.Errorf("%w: does confluence.base_url reach Confluence itself rather than a sign-in page?",
			ErrNotJSON)
	}

	return nil
}

// answerError translates an answer's status into an error, Confluence's
// own reason beside it where it gave one.
func (c Client) answerError(response *http.Response) error {
	switch response.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusTooManyRequests:
		return httpx.RateLimited(response.Header)
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return c.explained(ErrForbidden, response.Body)
	case http.StatusNotFound:
		return c.notFound(response.Body)
	case http.StatusBadRequest:
		return c.explained(ErrRejected, response.Body)
	default:
		return fmt.Errorf("%w: %d", ErrUnexpectedStatus, response.StatusCode)
	}
}

// notFound is a 404: content Confluence says it has none of where it
// explained, and no API at all, a missing context path most often, where
// it did not.
func (c Client) notFound(body io.Reader) error {
	reason := c.reason(body)
	if reason == "" {
		return ErrNoAPI
	}

	return fmt.Errorf("%w: %s", ErrNotFound, reason)
}

// explained is cause, with Confluence's reason where it gave one.
func (c Client) explained(cause error, body io.Reader) error {
	reason := c.reason(body)
	if reason == "" {
		return cause
	}

	return fmt.Errorf("%w: %s", cause, reason)
}

// reasons is Confluence's error body; its message alone is read.
type reasons struct {
	Message string `json:"message"`
}

// reason reads Confluence's explanation from a failed answer, on one line,
// the token masked and cut short; "" when the body is none, as a proxy's
// HTML page is not.
func (c Client) reason(body io.Reader) string {
	raw, err := httpx.Read(body, reasonLimit)
	if err != nil {
		return ""
	}

	var answer reasons

	err = json.Unmarshal(sanitize.JSON(raw), &answer)
	if err != nil {
		return ""
	}

	masked := strings.ReplaceAll(answer.Message, c.settings.Token.Reveal(), config.Redact(c.settings.Token.Reveal()))

	return cut(sanitize.Line(strings.TrimSpace(masked)), reasonShown)
}

// cut is text at most limit runes long.
func cut(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}

	return string(runes[:limit]) + "…"
}
