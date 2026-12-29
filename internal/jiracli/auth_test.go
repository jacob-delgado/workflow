// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jiracli_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/jiracli"
)

func TestForSendsJiraCLIsTokenToItsOwnServerAlone(t *testing.T) {
	t.Parallel()

	other := jiracli.ErrOtherServer

	cases := map[string]struct {
		server, baseURL string
		want            error
	}{
		"the same address":               {server: jiraURL, baseURL: jiraURL},
		"trailing slashes":               {server: jiraURL + "/", baseURL: jiraURL + "//"},
		"a context path":                 {server: jiraURL + "/jira", baseURL: jiraURL},
		"the host in another case":       {server: "https://JIRA.example.com", baseURL: jiraURL},
		"the default port spelled":       {server: "https://jira.example.com:443", baseURL: jiraURL},
		"http's default port spelled":    {server: "http://localhost:80", baseURL: "http://localhost"},
		"another host":                   {server: "https://jira.other.example", baseURL: jiraURL, want: other},
		"another scheme":                 {server: "http://jira.example.com", baseURL: jiraURL, want: other},
		"another port":                   {server: "https://jira.example.com:8443", baseURL: jiraURL, want: other},
		"a host that only begins alike":  {server: "https://jira.example.com.evil.example", baseURL: jiraURL, want: other},
		"a login in the server":          {server: "https://x@jira.other.example", baseURL: jiraURL, want: other},
		"no server at all":               {server: "", baseURL: jiraURL, want: jiracli.ErrNoServer},
		"a server that is no address":    {server: "jira.example.com", baseURL: jiraURL, want: other},
		"a server that does not parse":   {server: unparsedURL, baseURL: jiraURL, want: other},
		"a base URL that does not parse": {server: jiraURL, baseURL: unparsedURL, want: other},
		"a login in the base URL":        {server: jiraURL, baseURL: "https://x@jira.example.com", want: other},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			read := jiracli.Config{Server: tt.server, Login: login, AuthType: bearer}

			// Act
			_, err := read.For(tt.baseURL)

			// Assert
			if !errors.Is(err, tt.want) {
				t.Errorf("For = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestForSendsTheTokenAsJiraCLIDoes(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		authType string
		want     jiracli.Auth
	}{
		"bearer alone":              {authType: bearer, want: jiracli.Auth{Login: login, Basic: false}},
		"basic beside the login":    {authType: basic, want: jiracli.Auth{Login: login, Basic: true}},
		"basic where none is named": {authType: "", want: jiracli.Auth{Login: login, Basic: true}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			read := jiracli.Config{Server: jiraURL, Login: login, AuthType: tt.authType}

			// Act
			auth, err := read.For(jiraURL)

			// Assert
			if err != nil || auth != tt.want {
				t.Errorf("For = %+v, %v; want %+v", auth, err, tt.want)
			}
		})
	}
}

func TestForRefusesASignInWorkflowCannotSend(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		read jiracli.Config
		want error
	}{
		"a client certificate": {
			read: jiracli.Config{Server: jiraURL, Login: login, AuthType: "mtls"}, want: jiracli.ErrAuthUnsupported,
		},
		"an auth type jira-cli does not know": {
			read: jiracli.Config{Server: jiraURL, Login: login, AuthType: "kerberos"}, want: jiracli.ErrAuthUnsupported,
		},
		"an auth type holding a terminal's controls": {
			read: jiracli.Config{Server: jiraURL, Login: login, AuthType: "mtls\x1b[31mé"}, want: jiracli.ErrAuthUnsupported,
		},
		"no login": {read: jiracli.Config{Server: jiraURL, AuthType: bearer}, want: jiracli.ErrNoLogin},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := tt.read.For(jiraURL)

			// Assert
			if !errors.Is(err, tt.want) || strings.ContainsFunc(err.Error(), outsidePrintableASCII) {
				t.Errorf("For = %q, want %v in printable words", err, tt.want)
			}
		})
	}
}

// outsidePrintableASCII reports a rune no terminal draws as itself alone.
func outsidePrintableASCII(r rune) bool {
	return r < ' ' || r > '~'
}
