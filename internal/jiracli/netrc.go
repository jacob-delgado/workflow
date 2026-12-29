// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jiracli

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// ErrNotInNetrc reports a .netrc that keeps no password for jira-cli's
// machine and login.
var ErrNotInNetrc = errors.New("the .netrc keeps no password for jira-cli's server and login")

// TokenVariable names the variable jira-cli reads its token from before any
// other place it keeps one.
const TokenVariable = "JIRA_API_TOKEN" //nolint:gosec // a variable's name, not a credential

// NetrcPath is the .netrc jira-cli reads: $NETRC, else home's .netrc.
func NetrcPath(getenv func(string) string, home string) string {
	if named := getenv("NETRC"); named != "" {
		return named
	}

	return filepath.Join(home, ".netrc")
}

// NetrcToken is the password the .netrc at path keeps for the machine
// server names, its host and any port as written, and login, as jira-cli
// finds it: the first entry naming all three, before any default entry, a
// macro's lines skipped. The file is read as Read reads jira-cli's
// configuration; one that is not there is fs.ErrNotExist, and one with no
// such entry ErrNotInNetrc. Nothing it holds reaches an error's words.
func NetrcToken(path, server, login string) (string, error) {
	contents, err := ownFile(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}

	address, err := url.Parse(server)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, ErrNotInNetrc)
	}

	for _, entry := range netrcEntries(string(contents)) {
		if entry.machine == address.Host && entry.login == login {
			return entry.password, nil
		}
	}

	return "", fmt.Errorf("%s: %w", path, ErrNotInNetrc)
}

// netrcEntry is one machine a .netrc names, with its login and password.
type netrcEntry struct {
	machine, login, password string
}

// netrcReader reads a .netrc's tokens in turn into the entries it keeps.
type netrcReader struct {
	entries []netrcEntry
	current netrcEntry
	inMacro bool
	done    bool
}

// netrcEntries is every complete entry of a .netrc, in order, as Go's own
// cmd/go reads one and jira-cli after it: a macro's lines, up to an empty
// one, skipped, and nothing read past a default entry.
func netrcEntries(contents string) []netrcEntry {
	var reader netrcReader

	for line := range strings.SplitSeq(contents, "\n") {
		reader.line(line)

		if reader.done {
			break
		}
	}

	return reader.entries
}

// line reads one line of a .netrc.
func (r *netrcReader) line(line string) {
	if r.inMacro {
		r.inMacro = line != ""

		return
	}

	fields := strings.Fields(line)

	for index := 0; index+1 < len(fields) && !r.done; index += 2 {
		r.pair(fields[index], fields[index+1])
	}

	if len(fields)%2 == 1 && fields[len(fields)-1] == "default" {
		r.done = true
	}
}

// pair reads one keyword and the value after it, keeping an entry once it
// names a machine, a login and a password.
func (r *netrcReader) pair(keyword, value string) {
	switch keyword {
	case "machine":
		r.current = netrcEntry{machine: value}
	case "default":
		r.done = true
	case "login":
		r.current.login = value
	case "password":
		r.current.password = value
	case "macdef":
		r.inMacro = true
	}

	if r.current.machine != "" && r.current.login != "" && r.current.password != "" {
		r.entries = append(r.entries, r.current)
		r.current = netrcEntry{}
	}
}
