// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jiracli_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jiracli"
)

// jiraURL is the Jira workflow and jira-cli both sign in to.
const jiraURL = "https://jira.example.com"

// login is the Jira login jira-cli signs in as.
const login = "jdoe"

// unparsedURL is an address that does not parse: its port is no number.
const unparsedURL = "https://jira.example.com:port"

// bearer is the auth_type that sends jira-cli's token alone, and basic the
// one that sends it beside the login.
const (
	bearer = "bearer"
	basic  = "basic"
)

// hiddenToken is a token a file holds where a key workflow never reads
// names it, which no error may quote.
const hiddenToken = "jira-cli-file-token-7777"

// configYAML is a configuration jira init writes, with keys workflow never
// reads among those it does.
const configYAML = `installation: Local
server: https://jira.example.com
login: jdoe
auth_type: bearer
project:
  key: PROJ
  type: classic
board:
  id: 7
  name: PROJ board
`

// written is contents in a file of its own, the user's alone, in a new
// directory.
func written(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), ".config.yml")

	err := os.WriteFile(path, []byte(contents), 0o600)
	if err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}

	return path
}

// nobody is the user and group a file is given to, being root.
const nobody = 65534

// ownedByAnotherUser is a regular file the user running the test does not
// own: one it gives away when it can, being root, or else one the system
// keeps, as a test run by a user in CI finds one.
func ownedByAnotherUser(t *testing.T) string {
	t.Helper()

	if os.Geteuid() == 0 {
		path := written(t, configYAML)

		err := os.Chown(path, nobody, nobody)
		if err != nil {
			t.Fatalf("giving the file away: %v", err)
		}

		return path
	}

	path := "/etc/passwd"

	info, err := os.Stat(path)
	if err != nil {
		t.Skipf("no file another user owns: %v", err)
	}

	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) == os.Geteuid() {
		t.Skip("no file another user owns")
	}

	return path
}

// environment is a getenv in which only variables are set.
func environment(variables map[string]string) func(string) string {
	return func(name string) string { return variables[name] }
}

func TestThePathIsTheOneJiraCLIReads(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		variables map[string]string
		want      string
	}{
		"JIRA_CONFIG_FILE first": {
			variables: map[string]string{"JIRA_CONFIG_FILE": "/etc/jira.yml", "XDG_CONFIG_HOME": "/xdg"},
			want:      "/etc/jira.yml",
		},
		"then XDG_CONFIG_HOME": {
			variables: map[string]string{"XDG_CONFIG_HOME": "/xdg"},
			want:      "/xdg/.jira/.config.yml",
		},
		"else the home directory's .config": {want: "/home/jdoe/.config/.jira/.config.yml"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := jiracli.Path(environment(tt.variables), "/home/jdoe")

			// Assert
			if got != tt.want {
				t.Errorf("Path = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadTakesTheServerLoginAndAuthTypeOfJiraInitsFile(t *testing.T) {
	t.Parallel()

	// Arrange
	path := written(t, configYAML)

	// Act
	read, err := jiracli.Read(path)
	// Assert
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	want := jiracli.Config{Server: jiraURL, Login: login, AuthType: bearer}
	if read != want {
		t.Errorf("Read = %+v, want %+v", read, want)
	}
}

func TestJiraCLIsVariablesStandInForTheKeysTheyName(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		variables map[string]string
		want      jiracli.Config
	}{
		"each set": {
			variables: map[string]string{
				"JIRA_SERVER": "https://jira.elsewhere.example", "JIRA_LOGIN": "other", "JIRA_AUTH_TYPE": basic,
			},
			want: jiracli.Config{Server: "https://jira.elsewhere.example", Login: "other", AuthType: basic},
		},
		"each empty, as none": {
			variables: map[string]string{"JIRA_SERVER": "", "JIRA_LOGIN": "", "JIRA_AUTH_TYPE": ""},
			want:      jiracli.Config{Server: jiraURL, Login: login, AuthType: bearer},
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			read := jiracli.Config{Server: jiraURL, Login: login, AuthType: bearer}

			// Act
			got := read.InEffect(environment(tt.variables))

			// Assert
			if got != tt.want {
				t.Errorf("InEffect = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestReadOfNoFileIsNotExist(t *testing.T) {
	t.Parallel()

	// Act
	_, err := jiracli.Read(filepath.Join(t.TempDir(), ".config.yml"))

	// Assert
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read = %v, want %v", err, fs.ErrNotExist)
	}
}

func TestReadRefusesAFileTooLargeToBeJiraCLIs(t *testing.T) {
	t.Parallel()

	// Arrange
	path := written(t, configYAML+"# "+strings.Repeat("x", 1<<20)+"\n")

	// Act
	_, err := jiracli.Read(path)

	// Assert
	if !errors.Is(err, jiracli.ErrTooLarge) {
		t.Errorf("Read = %v, want %v", err, jiracli.ErrTooLarge)
	}
}

func TestReadRefusesALink(t *testing.T) {
	t.Parallel()

	// Arrange
	target := written(t, configYAML)
	link := filepath.Join(t.TempDir(), ".config.yml")

	err := os.Symlink(target, link)
	if err != nil {
		t.Fatalf("linking: %v", err)
	}

	// Act
	_, err = jiracli.Read(link)

	// Assert
	if !errors.Is(err, jiracli.ErrLinked) {
		t.Errorf("Read = %v, want %v", err, jiracli.ErrLinked)
	}
}

func TestReadRefusesAFileOthersMayWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	path := written(t, configYAML)

	err := os.Chmod(path, 0o602)
	if err != nil {
		t.Fatalf("chmod: %v", err)
	}

	// Act
	_, err = jiracli.Read(path)

	// Assert
	if !errors.Is(err, config.ErrUntrustedFile) {
		t.Errorf("Read = %v, want %v", err, config.ErrUntrustedFile)
	}
}

func TestReadRefusesAFileAnotherUserOwns(t *testing.T) {
	t.Parallel()

	// Arrange
	path := ownedByAnotherUser(t)

	// Act
	_, err := jiracli.Read(path)

	// Assert
	if !errors.Is(err, config.ErrUntrustedFile) {
		t.Errorf("Read = %v, want %v", err, config.ErrUntrustedFile)
	}
}

func TestReadRefusesADirectory(t *testing.T) {
	t.Parallel()

	// Act
	_, err := jiracli.Read(t.TempDir())

	// Assert
	if !errors.Is(err, jiracli.ErrNotAFile) {
		t.Errorf("Read = %v, want %v", err, jiracli.ErrNotAFile)
	}
}

func TestReadRefusesWhatIsNotYAMLWithoutQuotingIt(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"not YAML":        "server: [" + hiddenToken + "\n",
		"not a mapping":   "- " + hiddenToken + "\n",
		"a server list":   "server: [" + hiddenToken + "]\n",
		"an alias bomb":   "a: &a [x, x]\nb: &b [*a, *a]\nserver: *b\n",
		"tab indentation": "server:\n\t" + hiddenToken + "\n",
	}

	for name, contents := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			path := written(t, contents)

			// Act
			_, err := jiracli.Read(path)

			// Assert
			if !errors.Is(err, jiracli.ErrUnparsed) || strings.Contains(err.Error(), hiddenToken) {
				t.Errorf("Read = %v, want %v quoting nothing the file holds", err, jiracli.ErrUnparsed)
			}
		})
	}
}
