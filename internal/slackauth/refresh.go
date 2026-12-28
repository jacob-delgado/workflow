// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package slackauth keeps a Slack user token posting past the twelve hours a
// rotating token lasts: it refreshes the token through Slack's oauth.v2.access,
// keeps each new pair where the configuration says — the keychain or the
// configuration file — and hands out a token with time left on it, refreshing
// under a lock so two processes do not spend the same single-use refresh token.
package slackauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/httpx"
)

var (
	// ErrRefreshRefused reports Slack turning a refresh down, in its own code —
	// invalid_refresh_token, invalid_client_id and the like.
	ErrRefreshRefused = errors.New("refreshing the Slack user token was refused")
	// ErrNotAUserToken reports a refresh or a login that answered with a token
	// other than a user token, which is the only kind workflow posts with.
	ErrNotAUserToken = errors.New("slack gave no user token")
	// ErrUnreachable reports a refresh or a login's exchange that never
	// reached Slack, or an answer that could not be read.
	ErrUnreachable = errors.New("could not reach Slack for the user token")
	// ErrUnexpectedStatus reports a refresh or an exchange Slack answered with
	// a status other than the 200 its every verdict comes with, or the 429
	// that asks to wait.
	ErrUnexpectedStatus = errors.New("slack answered with an unexpected status for the user token")
)

// clientIDField is the form field, and the authorize page's parameter, the
// app's client ID is sent in.
const clientIDField = "client_id"

// accessPath is Slack's method that swaps a refresh token, or a login's code,
// for a new pair.
const accessPath = "/oauth.v2.access"

// answerLimit bounds how much of Slack's answer is read.
const answerLimit = 64 << 10

// Credentials are a Slack user token's rotating credentials: the access and
// refresh tokens each refresh replaces, with when the access token expires.
// No client secret is among them: the app has PKCE on, so Slack refreshes
// for its client ID alone.
type Credentials struct {
	RefreshToken config.Secret
	AccessToken  config.Secret
	ExpiresAt    time.Time
}

// Refresher refreshes a user token through Slack's API at Base, for the app
// ClientID names, telling the time with Now.
type Refresher struct {
	Do       httpx.Doer
	Base     string
	ClientID string
	Now      func() time.Time
}

// tokenAnswer is the part of Slack's answer at oauth.v2.access a refresh or
// a login reads: a refresh's user token is at the top, and a login's is
// AuthedUser's.
type tokenAnswer struct {
	OK           bool         `json:"ok"`
	Error        string       `json:"error"`
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
	TokenType    string       `json:"token_type"`
	ExpiresIn    int          `json:"expires_in"`
	AuthedUser   *tokenAnswer `json:"authed_user"`
}

// Refresh swaps credentials' refresh token for a new pair, for the app's
// client ID alone, which is all Slack asks of an app with PKCE on. The
// refresh token it used is spent, so the pair it returns is the one to keep.
// No credential reaches an error it returns.
func (r Refresher) Refresh(ctx context.Context, credentials Credentials) (Credentials, error) {
	form := url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {credentials.RefreshToken.Reveal()}, clientIDField: {r.ClientID},
	}

	request, err := accessRequest(ctx, r.Base, form)
	if err != nil {
		return Credentials{}, err
	}

	answer, err := ask(r.Do, r.Base, request)
	if err != nil {
		return Credentials{}, err
	}

	if !answer.OK {
		return Credentials{}, refreshRefused(answer.Error)
	}

	return userPair(answer, r.Now, ErrRefreshRefused)
}

// refreshRefused is ErrRefreshRefused in Slack's own code. A refresh token
// Slack no longer takes, which with PKCE on is one past its 30 days, says
// to log in again.
func refreshRefused(code string) error {
	if code == "invalid_refresh_token" {
		return fmt.Errorf("%w: %s; a refresh token lasts 30 days, so run `workflow slack login` again",
			ErrRefreshRefused, code)
	}

	return fmt.Errorf("%w: %s", ErrRefreshRefused, slackCode(code))
}

// accessRequest is a POST of form to oauth.v2.access at base.
func accessRequest(ctx context.Context, base string, form url.Values) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+accessPath, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("%w: the API address could not be used", ErrUnreachable)
	}

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	return request, nil
}

// ask sends request through do to Slack at base and reads its answer. Slack
// gives every verdict, a refusal included, with a 200; a 429 asks to wait,
// and any other status says something its body is no verdict on.
func ask(do httpx.Doer, base string, request *http.Request) (tokenAnswer, error) {
	response, err := do(request)
	if err != nil {
		return tokenAnswer{}, httpx.Unreachable(ErrUnreachable, base, err)
	}
	defer func() { _ = response.Body.Close() }()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		return tokenAnswer{}, httpx.RateLimited(response.Header)
	default:
		return tokenAnswer{}, fmt.Errorf("%w: %d", ErrUnexpectedStatus, response.StatusCode)
	}

	body, err := httpx.Read(response.Body, answerLimit)
	if err != nil {
		return tokenAnswer{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}

	var answer tokenAnswer

	err = json.Unmarshal(body, &answer)
	if err != nil {
		return tokenAnswer{}, fmt.Errorf("%w: its answer was not JSON", ErrUnreachable)
	}

	return answer, nil
}

// userPair is the user token answer gives, expiring as long after now says
// as Slack says, or why it gives none: a token of another kind is
// ErrNotAUserToken, and one without its pair or its lifetime is incomplete.
func userPair(answer tokenAnswer, now func() time.Time, incomplete error) (Credentials, error) {
	switch {
	case answer.TokenType != "user":
		return Credentials{}, fmt.Errorf("%w: it answered a %q token", ErrNotAUserToken, slackCode(answer.TokenType))
	case answer.AccessToken == "" || answer.RefreshToken == "" || answer.ExpiresIn <= 0:
		return Credentials{}, fmt.Errorf("%w: its answer left out the new token or its lifetime", incomplete)
	}

	return Credentials{
		RefreshToken: config.Secret(answer.RefreshToken),
		AccessToken:  config.Secret(answer.AccessToken),
		ExpiresAt:    now().UTC().Add(time.Duration(answer.ExpiresIn) * time.Second),
	}, nil
}

// slackCode is a code from Slack's answer as it may be shown: Slack's codes are
// short snake_case words, so anything else — which no real answer holds — is
// left out rather than shown.
func slackCode(code string) string {
	if code == "" || len(code) > 64 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz_0123456789") != "" {
		return "no reason given"
	}

	return code
}
