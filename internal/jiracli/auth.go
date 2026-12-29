// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jiracli

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrNoServer reports a configuration that names no server.
var ErrNoServer = errors.New("jira-cli's configuration names no server")

// ErrOtherServer reports a server other than the Jira workflow is pointed
// at: its token is never sent anywhere else.
var ErrOtherServer = errors.New("jira-cli signs in to another Jira than jira.base_url")

// ErrNoLogin reports a configuration that names no login, which jira-cli
// keeps its token under.
var ErrNoLogin = errors.New("jira-cli's configuration names no login")

// ErrAuthUnsupported reports a sign-in workflow cannot send: a client
// certificate, or an auth_type jira-cli does not know.
var ErrAuthUnsupported = errors.New("jira-cli sends its token in a way workflow does not")

// The auth_type values jira-cli sends a token by; none at all is basic.
const (
	authBasic  = "basic"
	authBearer = "bearer"
)

// Auth is how jira-cli sends its token: as the password of HTTP Basic beside
// Login, or alone as a Bearer token. Login is also what jira-cli keeps the
// token under.
type Auth struct {
	Login string
	Basic bool
}

// For is how jira-cli's token is sent to the Jira at baseURL, or why it is
// not: its server is another Jira (ErrOtherServer), by scheme, host or port,
// whatever path either names; it names no server or login; or it signs in
// as workflow does not (ErrAuthUnsupported).
func (c Config) For(baseURL string) (Auth, error) {
	if c.Server == "" {
		return Auth{}, ErrNoServer
	}

	if !sameOrigin(c.Server, baseURL) {
		return Auth{}, ErrOtherServer
	}

	if c.Login == "" {
		return Auth{}, ErrNoLogin
	}

	basic, err := sendsBasic(c.AuthType)
	if err != nil {
		return Auth{}, err
	}

	return Auth{Login: c.Login, Basic: basic}, nil
}

// sendsBasic reports whether jira-cli sends its token by HTTP Basic, by its
// auth_type: basic, or none at all, as jira-cli defaults; bearer is not; any
// other, a client certificate among them, is ErrAuthUnsupported.
func sendsBasic(authType string) (bool, error) {
	switch authType {
	case "", authBasic:
		return true, nil
	case authBearer:
		return false, nil
	default:
		return false, fmt.Errorf("%w: auth_type %q", ErrAuthUnsupported, printable(authType))
	}
}

// printable is value with every byte outside printable ASCII left out, so a
// file's word reaches no terminal as a sequence.
func printable(value string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}

		return r
	}, value)
}

// sameOrigin reports two addresses a request reaches the same server at: the
// same scheme, host, whatever its case, and port, a scheme's default port
// spelled or not; neither naming a login.
func sameOrigin(server, baseURL string) bool {
	one, oneErr := url.Parse(server)
	other, otherErr := url.Parse(baseURL)

	if oneErr != nil || otherErr != nil || one.User != nil || other.User != nil {
		return false
	}

	return one.Scheme != "" && strings.EqualFold(one.Scheme, other.Scheme) &&
		strings.EqualFold(one.Hostname(), other.Hostname()) && port(one) == port(other)
}

// port is the port address reaches, its scheme's default where it names
// none.
func port(address *url.URL) string {
	if named := address.Port(); named != "" {
		return named
	}

	return map[string]string{"https": "443", "http": "80"}[strings.ToLower(address.Scheme)]
}
