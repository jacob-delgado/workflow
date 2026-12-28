// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package slackauth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jacob-delgado/workflow/internal/httpx"
)

// ErrExchangeRefused reports Slack turning down a login's code, in its own
// code — invalid_code, code_expired, invalid_code_verifier, bad_redirect_uri
// and the like — or answering without the pair a login keeps.
var ErrExchangeRefused = errors.New("slack refused the login")

// Exchanger exchanges a login's code for a user token through Slack's API at
// Base, for the app ClientID names, telling the time with Now.
type Exchanger struct {
	Do       httpx.Doer
	Base     string
	ClientID string
	Now      func() time.Time
}

// Exchange swaps the code Slack sent the browser back to redirect with for the
// user token's first pair, proving with proof's verifier that this login
// asked for it. No client secret is sent: an app with PKCE on is a public
// client. Neither the code nor the verifier reaches an error it returns.
func (e Exchanger) Exchange(ctx context.Context, proof Proof, code, redirect string) (Credentials, error) {
	form := url.Values{
		clientIDField: {e.ClientID}, "code": {code}, "code_verifier": {proof.verifier}, "redirect_uri": {redirect},
	}

	request, err := accessRequest(ctx, e.Base, form)
	if err != nil {
		return Credentials{}, err
	}

	answer, err := ask(e.Do, e.Base, request)
	if err != nil {
		return Credentials{}, err
	}

	switch {
	case !answer.OK:
		return Credentials{}, fmt.Errorf("%w: %s", ErrExchangeRefused, slackCode(answer.Error))
	case answer.AuthedUser == nil:
		return Credentials{}, fmt.Errorf("%w: it answered none for you", ErrNotAUserToken)
	default:
		return userPair(*answer.AuthedUser, e.Now, ErrExchangeRefused)
	}
}
