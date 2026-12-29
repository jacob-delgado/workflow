// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jiracli_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/jiracli"
)

// netrcToken is the password a .netrc keeps for jira-cli's machine and login.
const netrcToken = "netrc-token-5555"

func TestNetrcPathIsTheOneJiraCLIReads(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		variables map[string]string
		want      string
	}{
		"NETRC first":             {variables: map[string]string{"NETRC": "/etc/netrc"}, want: "/etc/netrc"},
		"else the home directory": {want: "/home/jdoe/.netrc"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := jiracli.NetrcPath(environment(tt.variables), "/home/jdoe")

			// Assert
			if got != tt.want {
				t.Errorf("NetrcPath = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNetrcTokenIsThePasswordOfJiraCLIsMachineAndLogin(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		netrc, server string
		want          string
		wantErr       error
	}{
		"its machine and login": {
			netrc:  "machine jira.example.com login jdoe password " + netrcToken + "\n",
			server: jiraURL, want: netrcToken,
		},
		"over lines, after another login": {
			netrc: "machine jira.example.com login someone password other-token\n" +
				"machine jira.example.com\n  login jdoe\n  password " + netrcToken + "\n",
			server: jiraURL, want: netrcToken,
		},
		"with the port jira-cli's server names": {
			netrc:  "machine jira.example.com:8443 login jdoe password " + netrcToken + "\n",
			server: "https://jira.example.com:8443", want: netrcToken,
		},
		"past a macro": {
			netrc: "macdef init\nmachine jira.example.com login jdoe password in-a-macro\n\n" +
				"machine jira.example.com login jdoe password " + netrcToken + "\n",
			server: jiraURL, want: netrcToken,
		},
		"another machine": {
			netrc:  "machine jira.other.example login jdoe password " + netrcToken + "\n",
			server: jiraURL, wantErr: jiracli.ErrNotInNetrc,
		},
		"another login": {
			netrc:  "machine jira.example.com login someone password " + netrcToken + "\n",
			server: jiraURL, wantErr: jiracli.ErrNotInNetrc,
		},
		"a machine after default": {
			netrc:  "default login jdoe password other\nmachine jira.example.com login jdoe password " + netrcToken + "\n",
			server: jiraURL, wantErr: jiracli.ErrNotInNetrc,
		},
		"past a keyword workflow does not read": {
			netrc:  "machine jira.example.com login jdoe account ops password " + netrcToken + "\n",
			server: jiraURL, want: netrcToken,
		},
		"a machine after a default line": {
			netrc:  "default\nmachine jira.example.com login jdoe password " + netrcToken + "\n",
			server: jiraURL, wantErr: jiracli.ErrNotInNetrc,
		},
		"a server that does not parse": {
			netrc:  "machine jira.example.com login jdoe password " + netrcToken + "\n",
			server: unparsedURL, wantErr: jiracli.ErrNotInNetrc,
		},
		"a machine with no password": {
			netrc: "machine jira.example.com login jdoe\n", server: jiraURL, wantErr: jiracli.ErrNotInNetrc,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			path := written(t, tt.netrc)

			// Act
			token, err := jiracli.NetrcToken(path, tt.server, login)

			// Assert
			if token != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("NetrcToken = %q, %v; want %q, %v", token, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestNetrcTokenOfNoFileIsNotExist(t *testing.T) {
	t.Parallel()

	// Act
	_, err := jiracli.NetrcToken(filepath.Join(t.TempDir(), ".netrc"), jiraURL, login)

	// Assert
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("NetrcToken = %v, want %v", err, fs.ErrNotExist)
	}
}

func TestNetrcTokenRefusesALinkWithoutQuotingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	target := written(t, "machine jira.example.com login jdoe password "+netrcToken+"\n")
	link := filepath.Join(t.TempDir(), ".netrc")

	err := os.Symlink(target, link)
	if err != nil {
		t.Fatalf("linking: %v", err)
	}

	// Act
	_, err = jiracli.NetrcToken(link, jiraURL, login)

	// Assert
	if !errors.Is(err, jiracli.ErrLinked) || strings.Contains(err.Error(), netrcToken) {
		t.Errorf("NetrcToken = %v, want %v quoting nothing", err, jiracli.ErrLinked)
	}
}
