// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package keychain stores a secret in the operating system's keychain and reads
// it back, so a token need never sit in the configuration file. It links
// nothing: it drives the platform's own tool, which is what keeps the build pure
// Go.
package keychain

import (
	"context"
	"errors"
	"net/textproto"
	"os"
	"os/user"
	"runtime"
	"strings"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// ErrNoRunner reports a platform handed no way to run the keychain's program:
// one a test built without a runner, which reaches no keychain rather than
// the machine's own.
var ErrNoRunner = errors.New("no runner to reach the keychain with")

// Runner runs a program with input on its standard input and returns what it
// wrote to standard output. proc.Capture satisfies it.
type Runner func(ctx context.Context, program proc.Command, input []byte) ([]byte, error)

// UserLookup returns the user running this program. user.Current satisfies it.
type UserLookup func() (*user.User, error)

// Platform is what reaching a keychain reads of the machine: the system it
// is, how its keychain's program is run, whether a file is there, and how the
// account a secret is kept under is found: the current user, whose home
// directory is also where macOS's security finds the account's keychain, or
// the environment variables it reads the user's name from where the system
// cannot say. It is handed in, so a test chooses the system and the runner, and the
// zero Platform, the one every test's world gets unless it sets one, reaches
// no keychain at all. System is this machine's.
type Platform struct {
	GOOS        string
	Run         Runner
	Exists      func(path string) bool
	CurrentUser UserLookup
	Getenv      func(name string) string
}

// System is this machine's Platform: the system it runs, its programs run as
// proc.Capture runs them, its files, and its user. Only the command's main
// asks for it, which TestOnlyMainReachesTheSystemKeychain holds, so no test
// reaches the keychain of the machine it runs on.
func System() Platform {
	return Platform{
		GOOS: runtime.GOOS, Run: proc.Capture, Exists: exists, CurrentUser: user.Current, Getenv: os.Getenv,
	}
}

// exists reports whether there is a file at path, as os.Stat finds it.
func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

// Service is the name an item is kept under in the keychain. The constructors
// here are the only place a name is spelled, so two callers can never come to
// keep one secret under different names.
type Service string

// jiraItemPrefix begins the name of every item a Jira token is kept in; the
// address it is for completes it.
const jiraItemPrefix = "workflow-jira "

// Slack is the item a Slack user token's credentials are kept in, one line of
// JSON.
const Slack Service = "workflow-slack"

// SlackProbe is the item a keychain that keeps Slack's credentials proves
// itself by, stored with a fresh value and deleted again, so the item the
// credentials are kept in is never touched by a prove.
const SlackProbe Service = "workflow-slack-probe"

// forgeItemPrefix begins the name of every item a forge token is kept in;
// the host it is for completes it.
const forgeItemPrefix = "workflow-forge "

// ForgeToken is the item the token for the forge at host is kept in, host
// named as the forge compares one (forge.Hostname): one item for each host,
// so a token is only ever sent to the host it was kept for.
func ForgeToken(host string) Service {
	return Service(forgeItemPrefix + host)
}

// jiraHeaderItemPrefix begins the name of every item a jira.headers value is
// kept in; the Jira address and the header's name complete it.
const jiraHeaderItemPrefix = "workflow-jira-header "

// JiraHeader is the item the value of the header named name, sent to the
// Jira at base, is kept in: one item for each address and header, the
// address without its trailing slashes and the name in its canonical form,
// so a name written in another case names the same item, as HTTP reads it as
// the same header.
func JiraHeader(base, name string) Service {
	return Service(jiraHeaderItemPrefix + strings.TrimRight(base, "/") + " " + textproto.CanonicalMIMEHeaderKey(name))
}

// webhookItemPrefix begins the name of every item a webhook's URL is kept
// in; the name messaging.webhook gives completes it.
const webhookItemPrefix = "workflow-webhook "

// Webhook is the item the URL of the incoming webhook named name is kept in.
func Webhook(name string) Service {
	return Service(webhookItemPrefix + name)
}

// JiraToken is the item the token for the Jira at base is kept in: one item
// for each address, so a token is only ever read back for the address it was
// kept for. An address and the same one with trailing slashes, which a
// request reaches alike, name one item.
func JiraToken(base string) Service {
	return Service(jiraItemPrefix + strings.TrimRight(base, "/"))
}

// confluenceItemPrefix begins the name of every item a Confluence token is
// kept in; the address it is for completes it.
const confluenceItemPrefix = "workflow-confluence "

// ConfluenceToken is the item the token for the Confluence at base is kept
// in: one item for each address, the address without its trailing slashes,
// as JiraToken names Jira's.
func ConfluenceToken(base string) Service {
	return Service(confluenceItemPrefix + strings.TrimRight(base, "/"))
}
