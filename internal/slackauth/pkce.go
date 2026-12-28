// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package slackauth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
)

// RedirectPort and RedirectPath are where on this machine a login's browser
// is sent back to: the Slack app registers
// http://localhost:8794/slack/callback as a Redirect URL, which Slack treats
// as a desktop redirect once the app has PKCE on.
const (
	RedirectPort = 8794
	RedirectPath = "/slack/callback"
)

// UserScopes are the user token scopes a login asks for: chat:write to post,
// and the four reads tagging needs.
const UserScopes = "chat:write,users:read,channels:read,groups:read,usergroups:read"

// authorizeAddress is Slack's page a person authorizes the app on.
const authorizeAddress = "https://slack.com/oauth/v2/authorize"

var (
	// ErrStateMismatch reports a redirect that does not carry the state this
	// login sent: one this login did not start, which is refused.
	ErrStateMismatch = errors.New("the browser came back without this login's state, so it was refused; " +
		"run `workflow slack login` again")
	// ErrNoCode reports a redirect that carries no code to exchange.
	ErrNoCode = errors.New("the browser came back with no code from Slack; run `workflow slack login` again")
	// ErrNotAuthorized reports Slack sending the browser back without
	// authorizing the app: the person declined, or the workspace refused.
	ErrNotAuthorized = errors.New("slack did not authorize the app")
)

// Proof is one login's proof key, as RFC 7636 makes it: a fresh
// code_verifier, which only the exchange sends, its S256 code_challenge,
// which the authorize URL carries, and a state the redirect must carry back.
// It prints as nothing of itself.
type Proof struct {
	verifier  string
	challenge string
	state     string
}

// NewProof is a fresh Proof: a verifier of 256 random bits and a state of 128,
// each drawn from the characters RFC 7636 allows.
func NewProof() Proof {
	verifier := rand.Text() + rand.Text()
	hashed := sha256.Sum256([]byte(verifier))

	return Proof{verifier: verifier, challenge: base64.RawURLEncoding.EncodeToString(hashed[:]), state: rand.Text()}
}

// String is what a Proof prints as: nothing of its verifier or its state.
func (p Proof) String() string {
	return "a Slack login's proof key"
}

// GoString is String, for %#v.
func (p Proof) GoString() string {
	return p.String()
}

// AuthorizeURL is Slack's authorize page for the app clientID, asking for
// UserScopes alone, with p's challenge and state and the redirect Slack sends
// the browser back to.
func (p Proof) AuthorizeURL(clientID, redirect string) string {
	query := url.Values{
		clientIDField: {clientID}, "scope": {""}, "user_scope": {UserScopes},
		"code_challenge": {p.challenge}, "code_challenge_method": {"S256"},
		"redirect_uri": {redirect}, "state": {p.state},
	}

	return authorizeAddress + "?" + query.Encode()
}

// Check refuses a redirect's query that is not this login's to exchange:
// one that carries another state, or none, is ErrStateMismatch; one with
// Slack's error is ErrNotAuthorized, in Slack's own word; one with no code is
// ErrNoCode. None of them says what the state or the code was.
func (p Proof) Check(query url.Values) error {
	sent := query.Get("state")
	if subtle.ConstantTimeCompare([]byte(sent), []byte(p.state)) != 1 {
		return ErrStateMismatch
	}

	if query.Has("error") {
		return fmt.Errorf("%w: %s", ErrNotAuthorized, slackCode(query.Get("error")))
	}

	if query.Get("code") == "" {
		return ErrNoCode
	}

	return nil
}
