// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package jiracli reads what jira-cli (github.com/ankitpokhrel/jira-cli)
// keeps of a Jira sign-in, for a workflow that finds no token of its own: its
// configuration file, whether its server is the Jira workflow is pointed at,
// how it sends its token, and the token where jira-cli keeps it outside a
// keychain, in $JIRA_API_TOKEN or ~/.netrc. Every file is the user's own
// configuration and still read as untrusted input: bounded, never through a
// link, and only where no one else could have written it.
package jiracli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"go.yaml.in/yaml/v3"

	"github.com/jacob-delgado/workflow/internal/config"
)

// ErrTooLarge reports a file larger than any jira-cli writes.
var ErrTooLarge = errors.New("the file is larger than jira-cli writes one")

// ErrLinked reports a file that is a link, which is never followed.
var ErrLinked = errors.New("the file is a link, which workflow does not follow")

// ErrNotAFile reports a path that names something other than a file.
var ErrNotAFile = errors.New("the path is not a file")

// ErrUnparsed reports a configuration that is not the YAML mapping jira-cli
// writes. Its words never quote the file.
var ErrUnparsed = errors.New("the file is not a YAML mapping as jira-cli writes one")

// maxFileSize bounds a file read: past any configuration jira init writes,
// its custom fields included, and any .netrc a person keeps.
const maxFileSize = 1 << 20

// ConfigVariable names the variable jira-cli reads its configuration's path
// from, before its default.
const ConfigVariable = "JIRA_CONFIG_FILE"

// The variables jira-cli reads in place of its configuration's server, login
// and auth_type, where one is set and not empty, as viper reads a key under
// jira-cli's prefix.
const (
	ServerVariable   = "JIRA_SERVER"
	LoginVariable    = "JIRA_LOGIN"
	AuthTypeVariable = "JIRA_AUTH_TYPE"
)

// Config is jira-cli's configuration, as far as workflow reads it: the
// server it signs in to, the login it signs in as, and how it sends its
// token. It holds no token: jira-cli keeps none in it.
type Config struct {
	Server   string
	Login    string
	AuthType string
}

// file is the part of jira-cli's configuration workflow reads; every other
// key is left unread.
type file struct {
	Server   string `yaml:"server"`
	Login    string `yaml:"login"`
	AuthType string `yaml:"auth_type"` //nolint:tagliatelle // jira-cli's own key
}

// Path is where jira-cli reads its configuration, as it finds it on macOS
// and Linux alike: $JIRA_CONFIG_FILE, else .jira/.config.yml under
// $XDG_CONFIG_HOME, else under home's .config.
func Path(getenv func(string) string, home string) string {
	if named := getenv(ConfigVariable); named != "" {
		return named
	}

	configHome := getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}

	return filepath.Join(configHome, ".jira", ".config.yml")
}

// Read is jira-cli's configuration at path, read as ownFile reads one and
// parsed as YAML. A file that is not there is fs.ErrNotExist. Nothing it
// holds reaches an error's words.
func Read(path string) (Config, error) {
	contents, err := ownFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("jira-cli's configuration %s: %w", path, err)
	}

	var read file

	err = yaml.Unmarshal(contents, &read)
	if err != nil {
		return Config{}, fmt.Errorf("jira-cli's configuration %s: %w", path, ErrUnparsed)
	}

	return Config(read), nil
}

// InEffect is c as jira-cli signs in with it where getenv reads the
// variables: ServerVariable, LoginVariable and AuthTypeVariable, each set and
// not empty, in place of the key it names. jira-cli sends its token, from
// whichever place it keeps it, to that server beside that login, so the
// token is held to the server it would reach.
func (c Config) InEffect(getenv func(string) string) Config {
	return Config{
		Server:   cmp.Or(getenv(ServerVariable), c.Server),
		Login:    cmp.Or(getenv(LoginVariable), c.Login),
		AuthType: cmp.Or(getenv(AuthTypeVariable), c.AuthType),
	}
}

// ownFile is the file at path, refused where it is a link, not a file,
// larger than maxFileSize, or one someone other than the user could have
// written, as config.RefuseUntrusted refuses one; one that is not there is
// fs.ErrNotExist. It is opened without following a link and looked at once
// open, so what is looked at is what is read, and without waiting, so a pipe
// put in its place is refused rather than waited on.
func ownFile(path string) ([]byte, error) {
	//nolint:gosec // the path is the user's own configuration, read as untrusted below
	opened, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, ErrLinked
	}

	if err != nil {
		return nil, fmt.Errorf("opening it: %w", err)
	}

	contents, err := readOpened(opened)

	return contents, errors.Join(err, opened.Close())
}

// readOpened reads opened to its end, once it is a file only the user could
// have written, and no larger than maxFileSize.
func readOpened(opened *os.File) ([]byte, error) {
	info, err := opened.Stat()
	if err != nil {
		return nil, fmt.Errorf("looking at it: %w", err)
	}

	if !info.Mode().IsRegular() {
		return nil, ErrNotAFile
	}

	err = config.RefuseUntrusted(info)
	if err != nil {
		return nil, err
	}

	contents, err := io.ReadAll(io.LimitReader(opened, maxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("reading it: %w", err)
	}

	if len(contents) > maxFileSize {
		return nil, ErrTooLarge
	}

	return contents, nil
}
