// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jira

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// anonymousUser is what Data Center reports in X-Ausername when it served a
// request without authenticating it.
const anonymousUser = "anonymous"

// reasonLimit bounds how much of a failed answer is read for its reason. Jira's
// are a few hundred bytes; anything longer is not one.
const reasonLimit = 64 << 10

// reasons is Jira's error body: what was wrong with the request as a whole, and
// what was wrong with each field.
type reasons struct {
	ErrorMessages []string          `json:"errorMessages"`
	Errors        map[string]string `json:"errors"`
}

// answerError translates an answer into an error, root cause first.
//
// A token Data Center does not accept is not refused: the request is served
// ANONYMOUSLY, and Jira says so only in X-Ausername. A search then answers 200
// with an empty list, which would read as "nothing assigned to you", and any
// failure explains what an anonymous user may not do — so the header is checked
// before the status says anything.
//
// After that, Jira's own reason beats the status wherever it gave one: "400"
// tells nobody what to change. 401 is the exception, because its status already
// says it and callers test for ErrUnauthorized by identity.
func (c Client) answerError(response *http.Response, requested *url.URL) error {
	if response.Header.Get("X-Ausername") == anonymousUser {
		return anonymousError(response.StatusCode)
	}

	// Handled here, where the header is in reach: a 429 may carry a JSON body,
	// which the reason path below would otherwise turn into ErrRejected and lose
	// the rate-limit signal.
	if response.StatusCode == http.StatusTooManyRequests {
		return httpx.RateLimited(response.Header)
	}

	err := statusError(response.StatusCode, requested)
	if err == nil || errors.Is(err, ErrUnauthorized) {
		return err
	}

	reason := c.reason(response.Body)
	if reason == "" {
		// A reason-less 404 is a missing API or context path, not a missing
		// resource — a proxy's HTML page, say — so it stays ErrNoAPI rather than
		// being marked not-found.
		return err
	}

	rejected := fmt.Errorf("%w: %s", ErrRejected, reason)

	switch response.StatusCode {
	case http.StatusNotFound:
		return alsoError{err: rejected, also: ErrNotFound}
	case http.StatusForbidden:
		return alsoError{err: rejected, also: ErrForbidden}
	default:
		return rejected
	}
}

// anonymousError is the refusal of an answer Jira served anonymously. One
// below 400 is a success, as an anonymous write anyone may make is, so it says
// it may have been done; redirects never reach here, refused by the transport.
func anonymousError(status int) error {
	if status < http.StatusBadRequest {
		return fmt.Errorf("%w: %w", ErrUnauthorized, ErrServedAnonymously)
	}

	return ErrUnauthorized
}

// alsoError marks an explained answer with what its status says as well — a
// 404 not-found, a 403 forbidden — without losing Jira's reason: errors.Is finds
// also here and ErrRejected through Unwrap, and the message stays the reason.
type alsoError struct {
	err  error
	also error
}

var _ error = alsoError{}

func (e alsoError) Error() string { return e.err.Error() }

func (e alsoError) Unwrap() error { return e.err }

func (e alsoError) Is(target error) bool { return target == e.also }

// reason reads Jira's explanation from a failed answer, or "" when the body is
// not one — such as the HTML page of a proxy standing where Jira should be.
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

	explained := slices.Clone(answer.ErrorMessages)
	for _, field := range slices.Sorted(maps.Keys(answer.Errors)) {
		explained = append(explained, answer.Errors[field])
	}

	return c.masked(strings.Join(explained, "; "))
}

// masked hides every credential the client sends in text a server chose,
// which is about to be printed: the token, the Basic credential it is encoded
// into, and each header's value.
func (c Client) masked(text string) string {
	for _, secret := range c.sent() {
		text = strings.ReplaceAll(text, secret, config.Redact(secret))
	}

	return text
}

// sent is each credential a request carries, as a server could echo it back:
// the token, which cannot be empty here, since newRequest sends nothing
// without one; under Basic, the user and token as their header encodes them;
// and each header's value that is not empty, since replacing "" would splice
// the mask between every character.
func (c Client) sent() []string {
	token := c.settings.Token.Reveal()
	secrets := []string{token}

	if c.settings.AuthMode() == config.AuthBasic {
		secrets = append(secrets, base64.StdEncoding.EncodeToString([]byte(c.settings.User+":"+token)))
	}

	for _, value := range c.settings.Headers {
		if revealed := value.Reveal(); revealed != "" {
			secrets = append(secrets, revealed)
		}
	}

	return secrets
}
