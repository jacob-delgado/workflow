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
	"fmt"
	"os"
	"os/user"
	"runtime"
	"strings"
	"unicode"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// ErrSecretNotOneLine reports a secret that cannot travel on one line of
// security's input: one holding a line break or a NUL byte, or one longer than
// the line security reads.
var ErrSecretNotOneLine = errors.New("the secret cannot be handed to security on one line")

// ErrNameNotPrintable reports an item's name or account that holds a control
// character: a line break, which security -i would read as the start of
// another command, a NUL byte, which would cut its line short, or any other,
// which no keychain is handed.
var ErrNameNotPrintable = errors.New("the item's name or account holds a control character")

// ErrNotStored reports a keychain that holds no secret under the service asked
// for.
var ErrNotStored = errors.New("the keychain holds no secret under that name")

// ErrNoAccount reports that neither the current user's login name nor $USER
// gives the account name security needs to store a secret under.
var ErrNoAccount = errors.New("no account name to store the secret under: neither the current user nor $USER names one")

// ErrNotKept reports a keychain that did not keep the secret it was handed.
var ErrNotKept = errors.New("the keychain did not keep the secret")

// ErrNotDeleted reports a keychain that did not delete the secret it was
// asked to.
var ErrNotDeleted = errors.New("the keychain did not delete the secret")

// ErrNotRead reports a keychain that could not be read for a reason other
// than holding no such secret.
var ErrNotRead = errors.New("the keychain could not be read")

// ErrNoRunner reports a platform handed no way to run the keychain's program:
// one a test built without a runner, which reaches no keychain rather than
// the machine's own.
var ErrNoRunner = errors.New("no runner to reach the keychain with")

// ErrNotWired reports a system with no keychain workflow drives: every one but
// macOS.
var ErrNotWired = errors.New("workflow drives no keychain on this system")

// itemNotFound is the status security exits with when the keychain holds no
// such item (errSecItemNotFound).
const itemNotFound = 44

// securityPath is macOS's own security, run by its path and never looked up
// on PATH, where a program of the same name earlier on it would be handed
// every secret on its input.
const securityPath = "/usr/bin/security"

// maxLine is the longest command line security reads whole from its input, its
// newline included; it would read the rest of a longer one as a second command.
const maxLine = 4095

// Runner runs a program with input on its standard input and returns what it
// wrote to standard output. proc.Capture satisfies it.
type Runner func(ctx context.Context, program proc.Command, input []byte) ([]byte, error)

// UserLookup returns the user running this program. user.Current satisfies it.
type UserLookup func() (*user.User, error)

// Platform is what reaching a keychain reads of the machine: the system it
// is, how its keychain's program is run, and how the account a secret is kept
// under is found: the current user, or the environment variables it reads the
// user's name from where the system cannot say. It is handed in, so a test
// chooses the system and the runner, and the zero Platform, the one every
// test's world gets unless it sets one, reaches no keychain at all. System
// is this machine's.
type Platform struct {
	GOOS        string
	Run         Runner
	CurrentUser UserLookup
	Getenv      func(name string) string
}

// System is this machine's Platform: the system it runs, its programs run as
// proc.Capture runs them, and its user. Only the command's main asks for it,
// which TestOnlyMainReachesTheSystemKeychain holds, so no test reaches the
// keychain of the machine it runs on.
func System() Platform {
	return Platform{GOOS: runtime.GOOS, Run: proc.Capture, CurrentUser: user.Current, Getenv: os.Getenv}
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

// JiraToken is the item the token for the Jira at base is kept in: one item
// for each address, so a token is only ever read back for the address it was
// kept for. An address and the same one with trailing slashes, which a
// request reaches alike, name one item.
func JiraToken(base string) Service {
	return Service(jiraItemPrefix + strings.TrimRight(base, "/"))
}

// Item is a secret the macOS keychain holds under service, for the user running
// this program.
type Item struct {
	service     Service
	run         Runner
	currentUser UserLookup
	getenv      func(string) string
}

// Open is the keychain item for service on platform, and false where no
// keychain is wired: everywhere but macOS, whose built-in `security` it
// drives.
func Open(platform Platform, service Service) (Item, bool) {
	if !Wired(platform.GOOS) {
		return Item{}, false
	}

	return platform.item(service), true
}

// item is the item for service on platform, wired or not.
func (p Platform) item(service Service) Item {
	return Item{service: service, run: p.Run, currentUser: p.CurrentUser, getenv: p.Getenv}
}

// Store saves secret, replacing any the item held. security runs with -i,
// reading the command that stores the secret from its standard input, so the
// secret is never one of the program's arguments. It requires an account name,
// and the secret is stored under the login name of the user running this
// program: currentUser's, or getenv's $USER where that lookup fails or gives
// none. The secret is then read back, since whether security -i exits 0 after
// a command it failed cannot be relied on: an item that does not hold secret
// afterwards is ErrNotKept. The cost is one more run of security per store.
func (i Item) Store(ctx context.Context, secret string) error {
	account, err := i.account()
	if err != nil {
		return err
	}

	line, err := storeLine(i.service, account, secret)
	if err != nil {
		return err
	}

	_, err = i.security(ctx, []string{"-i"}, []byte(line))
	if err != nil {
		return failed(ErrNotKept, err)
	}

	return i.holds(ctx, account, secret)
}

// failed is why security did not do what it was asked, as outcome, told by
// its exit status alone and never in its words: a store hands it the secret
// on its input, and what it prints as it fails can quote that input back.
func failed(outcome, err error) error {
	if code, _, exited := proc.Failure(err); exited {
		return fmt.Errorf("%w: security exited with status %d", outcome, code)
	}

	return fmt.Errorf("%w: %w", outcome, err)
}

// Read is the secret the item holds, or ErrNotStored when there is none.
// Any other failure is ErrNotRead.
func (i Item) Read(ctx context.Context) (string, error) {
	account, err := i.account()
	if err != nil {
		return "", err
	}

	output, err := i.find(ctx, account)
	if code, _, exited := proc.Failure(err); exited && code == itemNotFound {
		return "", fmt.Errorf("%w: %s", ErrNotStored, i.service)
	}

	if err != nil {
		return "", failed(ErrNotRead, err)
	}

	return strings.TrimRight(string(output), "\n"), nil
}

// Under is the item for service, run as i is, for the same user.
func (i Item) Under(service Service) Item {
	i.service = service

	return i
}

// Delete removes the secret the item holds; an item that holds none is
// deleted already. Any other failure is ErrNotDeleted, told by security's
// exit status alone, as failed tells a store's.
func (i Item) Delete(ctx context.Context) error {
	account, err := i.account()
	if err != nil {
		return err
	}

	_, err = i.security(ctx, []string{"delete-generic-password", "-a", account, "-s", string(i.service)}, nil)
	if code, _, exited := proc.Failure(err); exited && code == itemNotFound {
		return nil
	}

	if err != nil {
		return failed(ErrNotDeleted, err)
	}

	return nil
}

// find runs security to find the secret the item holds for account.
func (i Item) find(ctx context.Context, account string) ([]byte, error) {
	args := []string{"find-generic-password", "-a", account, "-s", string(i.service), "-w"}

	return i.security(ctx, args, nil)
}

// holds reports an item that does not hold secret for account, read back, as
// ErrNotKept alone: told by the read's exit status, as failed tells it, or by
// the mismatch, never with what the item holds or secret in the error. It is
// never Read's ErrNotRead or ErrNotStored, which a caller may answer by saving
// again once the keychain is unlocked: the store has been made by now, and
// one that spent something to make it, as a Slack refresh spends its refresh
// token, cannot be made again.
func (i Item) holds(ctx context.Context, account, secret string) error {
	output, err := i.find(ctx, account)
	if err != nil {
		return failed(fmt.Errorf("%w: reading it back", ErrNotKept), err)
	}

	if strings.TrimRight(string(output), "\n") != secret {
		return fmt.Errorf("%w: %s holds another secret", ErrNotKept, i.service)
	}

	return nil
}

// security runs security with args, input on its standard input, bounded as
// proc.Run bounds a quick read whatever ctx is: a store or a read may be asked
// under a context detached from a caller who has left, and a security that
// never answers, one waiting on a locked keychain's unlock dialog say, must not
// hold what waits on it without end. As with proc.Run, only the bound's own
// expiry answers to proc.ErrTimedOut, carried as the context's cause.
func (i Item) security(ctx context.Context, args []string, input []byte) ([]byte, error) {
	if i.run == nil {
		return nil, ErrNoRunner
	}

	timedOut := fmt.Errorf("%w after %s", proc.ErrTimedOut, proc.DefaultRunTimeout)

	bounded, cancel := context.WithTimeoutCause(ctx, proc.DefaultRunTimeout, timedOut)
	defer cancel()

	return i.run(bounded, proc.Command{Name: "security", Path: securityPath, Args: args}, input)
}

// Storer keeps a secret under the service named, in the keychain on
// platform, under the context it is asked under and bounded as Item.Store is.
// It is nil where storing is not wired for platform, so a caller keeps the
// secret elsewhere there. Storing is wired for macOS, through the built-in
// `security`.
func Storer(platform Platform) func(ctx context.Context, service Service, secret string) error {
	if !Wired(platform.GOOS) {
		return nil
	}

	return func(ctx context.Context, service Service, secret string) error {
		return platform.item(service).Store(ctx, secret)
	}
}

// Wired reports a keychain workflow drives on goos: macOS's, through its
// built-in security.
func Wired(goos string) bool {
	return goos == "darwin"
}

// account is the login name the item is kept under, as accountName finds
// it, once the item's name and that account are each found free of control
// characters: one, a line break that would begin a second command on
// security's input say, is refused before anything runs, whichever
// constructor named the item and wherever the account came from, $USER
// included.
func (i Item) account() (string, error) {
	account, err := accountName(i.currentUser, i.getenv)
	if err != nil {
		return "", err
	}

	if strings.ContainsFunc(string(i.service), unicode.IsControl) || strings.ContainsFunc(account, unicode.IsControl) {
		return "", fmt.Errorf("%w: %q", ErrNameNotPrintable, i.service)
	}

	return account, nil
}

// accountName is the login name of the user running this program: the one
// currentUser finds, or $USER where that lookup fails or finds no name.
func accountName(currentUser UserLookup, getenv func(string) string) (string, error) {
	current, err := currentUser()
	if err == nil && current.Username != "" {
		return current.Username, nil
	}

	if name := getenv("USER"); name != "" {
		return name, nil
	}

	if err != nil {
		return "", fmt.Errorf("%w (looking up the current user: %w)", ErrNoAccount, err)
	}

	return "", ErrNoAccount
}

// notOneLine are the bytes a word on security's input line cannot hold: a
// line break ends the command and begins another, and a NUL cuts it short.
const notOneLine = "\n\x00"

// storeLine is security's command line that saves secret for account under
// service, updating an existing entry (-U) rather than adding a second one.
// The service is quoted too, since a Jira token's names the address it is for.
// The item refuses a name or an account holding a line break before the
// line is made.
func storeLine(service Service, account, secret string) (string, error) {
	if strings.ContainsAny(secret, notOneLine) {
		return "", fmt.Errorf("%w: it holds a line break or a NUL byte", ErrSecretNotOneLine)
	}

	line := "add-generic-password -U -a " + quoted(account) + " -s " + quoted(string(service)) +
		" -w " + quoted(secret) + "\n"
	if len(line) > maxLine {
		return "", fmt.Errorf("%w: it is longer than the %d bytes security reads", ErrSecretNotOneLine, maxLine)
	}

	return line, nil
}

// quoted is value as one argument on security's command line: in double
// quotes, with each backslash and double quote escaped by a backslash, which
// security's own parser removes again.
func quoted(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}
