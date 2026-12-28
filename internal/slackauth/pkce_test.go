// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package slackauth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/slackauth"
)

// The redirect URI a login's tests send, the code Slack sends back to it, and
// Slack's word for a person declining.
const (
	redirect     = "http://localhost:8794/slack/callback"
	theCode      = "the-code"
	accessDenied = "access_denied"
	codeKey      = "code"
	stateKey     = "state"
	errorKey     = "error"
)

// authorizeQuery is the query of proof's authorize URL for the app clientID.
func authorizeQuery(t *testing.T, proof slackauth.Proof) url.Values {
	t.Helper()

	address, err := url.Parse(proof.AuthorizeURL(clientID, redirect))
	if err != nil {
		t.Fatalf("the authorize URL does not parse: %v", err)
	}

	return address.Query()
}

func TestTheAuthorizeURLAsksForTheUserScopesWithAnS256Challenge(t *testing.T) {
	t.Parallel()

	// Arrange
	proof := slackauth.NewProof()

	// Act
	address, err := url.Parse(proof.AuthorizeURL(clientID, redirect))

	// Assert
	if err != nil || address.Scheme+"://"+address.Host+address.Path != "https://slack.com/oauth/v2/authorize" {
		t.Fatalf("authorize URL = %v (%v), want Slack's oauth/v2/authorize", address, err)
	}

	query := address.Query()
	want := map[string]string{
		"client_id": clientID, "scope": "", "user_scope": slackauth.UserScopes,
		"code_challenge_method": "S256", "redirect_uri": redirect,
	}

	for name, value := range want {
		if got, sent := query[name]; !sent || got[0] != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}

	if len(query.Get("code_challenge")) != 43 || len(query.Get(stateKey)) < 26 {
		t.Errorf("code_challenge %q and state %q, want a SHA-256 challenge and a state of 128 bits or more",
			query.Get("code_challenge"), query.Get(stateKey))
	}
}

func TestTwoProofsShareNoChallengeAndNoState(t *testing.T) {
	t.Parallel()

	// Act
	first, second := authorizeQuery(t, slackauth.NewProof()), authorizeQuery(t, slackauth.NewProof())

	// Assert
	if first.Get("code_challenge") == second.Get("code_challenge") || first.Get(stateKey) == second.Get(stateKey) {
		t.Errorf("two proofs gave %v and %v, want a fresh challenge and state each", first, second)
	}
}

// verifierOf is the code_verifier proof sends Slack when it exchanges a code.
func verifierOf(t *testing.T, proof slackauth.Proof) string {
	t.Helper()

	server, seen := fakeSlack(t, installed)

	_, err := exchangerFor(server).Exchange(t.Context(), proof, theCode, redirect)
	if err != nil {
		t.Fatalf("exchanging a code: %v", err)
	}

	return seen()[0].form.Get("code_verifier")
}

func TestAProofPrintsNothingOfItself(t *testing.T) {
	t.Parallel()

	// Arrange
	proof := slackauth.NewProof()
	query := authorizeQuery(t, proof)
	verifier := verifierOf(t, proof)

	// Act
	printed := fmt.Sprintf("%v %+v %#v %s", proof, proof, proof, proof)

	// Assert
	for _, part := range []string{query.Get(stateKey), query.Get("code_challenge"), verifier} {
		if part == "" || strings.Contains(printed, part) {
			t.Errorf("a proof printed %q, want nothing of its state, challenge or verifier", printed)
		}
	}
}

// unreserved matches a code_verifier RFC 7636 allows: 43 to 128 of its
// unreserved characters.
var unreserved = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func TestAProofsVerifierIsOneRFC7636Allows(t *testing.T) {
	t.Parallel()

	// Act
	verifier := verifierOf(t, slackauth.NewProof())

	// Assert
	if !unreserved.MatchString(verifier) {
		t.Errorf("the verifier is %d characters, %q, want 43 to 128 of A-Z, a-z, 0-9, '-', '.', '_' and '~'",
			len(verifier), verifier)
	}
}

func TestCheckAcceptsTheRedirectThatCarriesItsStateAndACode(t *testing.T) {
	t.Parallel()

	// Arrange
	proof := slackauth.NewProof()
	state := authorizeQuery(t, proof).Get(stateKey)

	// Act
	err := proof.Check(url.Values{codeKey: {theCode}, stateKey: {state}})
	// Assert
	if err != nil {
		t.Errorf("Check = %v, want the redirect accepted", err)
	}
}

func TestCheckRefusesARedirectThatIsNotThisLogins(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		query func(state string) url.Values
		want  error
	}{
		"another state": {
			query: func(string) url.Values { return url.Values{codeKey: {theCode}, stateKey: {"another-state"}} },
			want:  slackauth.ErrStateMismatch,
		},
		"no state": {
			query: func(string) url.Values { return url.Values{codeKey: {theCode}} },
			want:  slackauth.ErrStateMismatch,
		},
		"no code": {
			query: func(state string) url.Values { return url.Values{stateKey: {state}} },
			want:  slackauth.ErrNoCode,
		},
		"declined": {
			query: func(state string) url.Values { return url.Values{errorKey: {accessDenied}, stateKey: {state}} },
			want:  slackauth.ErrNotAuthorized,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			proof := slackauth.NewProof()
			state := authorizeQuery(t, proof).Get(stateKey)

			// Act
			err := proof.Check(tt.query(state))

			// Assert
			if !errors.Is(err, tt.want) || strings.Contains(err.Error(), state) ||
				strings.Contains(err.Error(), theCode) {
				t.Errorf("Check = %v, want %v, saying nothing of the state or the code", err, tt.want)
			}
		})
	}
}

func TestCheckNamesWhySlackDidNotAuthorizeOnlyInItsOwnWords(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ reason, want string }{
		"Slack's code":     {reason: accessDenied, want: accessDenied},
		"anything else":    {reason: "<script>alert(1)</script>", want: noReason},
		"a code too long":  {reason: strings.Repeat("a", 65), want: noReason},
		"no reason at all": {reason: "", want: noReason},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			proof := slackauth.NewProof()
			state := authorizeQuery(t, proof).Get(stateKey)

			// Act
			err := proof.Check(url.Values{errorKey: {tt.reason}, stateKey: {state}})

			// Assert
			if !errors.Is(err, slackauth.ErrNotAuthorized) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Check = %v, want %v saying %q", err, slackauth.ErrNotAuthorized, tt.want)
			}
		})
	}
}

// exchangerFor is an Exchanger that asks server.
func exchangerFor(server *httptest.Server) slackauth.Exchanger {
	return slackauth.Exchanger{Do: server.Client().Do, Base: server.URL, ClientID: clientID, Now: testNow}
}

// installed is Slack's answer to a user-scope login's code, with token
// rotation on: the user token is authed_user's.
const installed = `{"ok":true,"app_id":"A0APP","team":{"id":"T0ACME"},"authed_user":{"id":"U0ANA",` +
	`"scope":"chat:write","token_type":"user","access_token":"` + newAccess + `","refresh_token":"` + newRefresh +
	`","expires_in":43200}}`

func TestExchangeSendsTheCodeWithTheVerifierAndNoSecret(t *testing.T) {
	t.Parallel()

	// Arrange
	server, seen := fakeSlack(t, installed)
	proof := slackauth.NewProof()
	challenge := authorizeQuery(t, proof).Get("code_challenge")

	// Act
	kept, err := exchangerFor(server).Exchange(t.Context(), proof, theCode, redirect)

	// Assert
	want := slackauth.Credentials{
		RefreshToken: newRefresh, AccessToken: newAccess, ExpiresAt: testNow().Add(12 * time.Hour),
	}
	if err != nil || kept != want {
		t.Fatalf("Exchange = %+v, %v; want authed_user's pair", kept, err)
	}

	wantExchanged(t, seen()[0], challenge)
}

// wantExchanged fails the test unless request exchanged theCode for the app
// at oauth.v2.access, with the redirect and the verifier whose SHA-256 is
// challenge, and sent no secret.
func wantExchanged(t *testing.T, request asked, challenge string) {
	t.Helper()

	hashed := sha256.Sum256([]byte(request.form.Get("code_verifier")))

	if request.path != "/oauth.v2.access" || request.form.Get("client_id") != clientID ||
		request.form.Get(codeKey) != theCode || request.form.Get("redirect_uri") != redirect ||
		base64.RawURLEncoding.EncodeToString(hashed[:]) != challenge {
		t.Errorf("asked %s with %v, want oauth.v2.access with the app, the code, the redirect and the verifier "+
			"whose SHA-256 is the challenge", request.path, request.form)
	}

	if request.form.Has("client_secret") || request.user != "" || request.password != "" {
		t.Errorf("the exchange sent a secret: form %v, Basic %q", request.form, request.user)
	}
}

func TestExchangeReportsSlacksRefusalWithoutTheCode(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeSlack(t, `{"ok":false,"error":"invalid_code_verifier"}`)

	// Act
	_, err := exchangerFor(server).Exchange(t.Context(), slackauth.NewProof(), "secret-code-1234", redirect)

	// Assert
	if !errors.Is(err, slackauth.ErrExchangeRefused) || !strings.Contains(err.Error(), "invalid_code_verifier") ||
		strings.Contains(err.Error(), "secret-code-1234") {
		t.Errorf("Exchange = %v, want Slack's refusal named, and nothing of the code", err)
	}
}

func TestExchangeRefusesAnAnswerWithNoUserToken(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		body string
		want error
	}{
		"a bot's token": {
			body: strings.Replace(installed, `"token_type":"user"`, `"token_type":"bot"`, 1),
			want: slackauth.ErrNotAUserToken,
		},
		"no user's token at all": {
			body: `{"ok":true,"app_id":"A0APP","team":{"id":"T0ACME"}}`,
			want: slackauth.ErrNotAUserToken,
		},
		"an answer without its refresh token": {
			body: strings.Replace(installed, `"refresh_token":"`+newRefresh+`",`, "", 1),
			want: slackauth.ErrExchangeRefused,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			server, _ := fakeSlack(t, tt.body)

			// Act
			_, err := exchangerFor(server).Exchange(t.Context(), slackauth.NewProof(), theCode, redirect)

			// Assert
			if !errors.Is(err, tt.want) {
				t.Errorf("Exchange = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestExchangeReportsAnUnexpectedStatusAsAnswerToTheLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)

	// Act
	_, err := exchangerFor(server).Exchange(t.Context(), slackauth.NewProof(), theCode, redirect)

	// Assert
	if !errors.Is(err, slackauth.ErrUnexpectedStatus) || strings.Contains(err.Error(), "refresh") {
		t.Errorf("Exchange = %v, want %v, saying nothing of a refresh", err, slackauth.ErrUnexpectedStatus)
	}
}

func TestExchangeReportsASlackThatDidNotAnswer(t *testing.T) {
	t.Parallel()

	// Arrange
	exchanger := slackauth.Exchanger{
		Do:   func(*http.Request) (*http.Response, error) { return nil, errNoRoute },
		Base: "https://slack.example.com/api", ClientID: clientID, Now: testNow,
	}

	// Act
	_, err := exchanger.Exchange(t.Context(), slackauth.NewProof(), theCode, redirect)

	// Assert
	if !errors.Is(err, slackauth.ErrUnreachable) {
		t.Errorf("Exchange = %v, want %v", err, slackauth.ErrUnreachable)
	}
}

func TestExchangeReportsAnAddressItCannotUse(t *testing.T) {
	t.Parallel()

	// Arrange
	exchanger := slackauth.Exchanger{Do: http.DefaultClient.Do, Base: "://no address", ClientID: clientID, Now: testNow}

	// Act
	_, err := exchanger.Exchange(t.Context(), slackauth.NewProof(), theCode, redirect)

	// Assert
	if !errors.Is(err, slackauth.ErrUnreachable) {
		t.Errorf("Exchange = %v, want %v", err, slackauth.ErrUnreachable)
	}
}
