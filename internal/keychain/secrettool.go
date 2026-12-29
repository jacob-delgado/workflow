// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// ErrSecretEmpty reports an empty secret, which secret-tool would keep as
// one, in place of whatever the item held.
var ErrSecretEmpty = errors.New("the secret is empty")

// ErrSecretTooLong reports a secret longer than secret-tool keeps: it cuts
// one past maxSecretTool bytes short and still exits 0.
var ErrSecretTooLong = errors.New("the secret is longer than secret-tool keeps")

// secretToolPath is libsecret's secret-tool, run by its path and never looked
// up on PATH, as security is.
const secretToolPath = "/usr/bin/secret-tool" //nolint:gosec // a program's path, not a credential

// maxSecretTool is the longest secret secret-tool keeps whole.
const maxSecretTool = 8192

// secretToolNone is the status secret-tool exits with, saying nothing, when
// no item matches a lookup or a clear; any other failure says why on
// standard error.
const secretToolNone = 1

// application is the attribute every item workflow keeps in the Secret
// Service carries, beside its service and account.
const application = "workflow"

// serviceAttribute is the attribute an item's service is kept under, by
// workflow and go-keyring alike.
const serviceAttribute = "service"

// secretTool is the Secret Service, reached through secret-tool run by run.
// An item is found by its attributes, application, service and account, and
// its label names it for a person reading the keyring.
type secretTool struct {
	run Runner
}

var _ backend = secretTool{}

// store keeps secret for account under service, the secret on secret-tool's
// input byte for byte and never one of its arguments, then reads it back. A
// secret secret-tool would not keep whole is refused before anything runs:
// an empty one, one past maxSecretTool bytes, and one with a line break or a
// NUL byte, which security could not keep either.
func (s secretTool) store(ctx context.Context, service Service, account, secret string) error {
	err := refuseForSecretTool(secret)
	if err != nil {
		return err
	}

	_, err = s.secretTool(ctx, storeArgs(service, attributes(service, account)), []byte(secret))
	if err != nil {
		return failed("secret-tool", ErrNotKept, err)
	}

	return holds(ctx, "secret-tool", s.lookup(attributes(service, account)), service, secret)
}

// refuseForSecretTool is why secret-tool would not keep secret whole, or nil.
func refuseForSecretTool(secret string) error {
	switch {
	case secret == "":
		return ErrSecretEmpty
	case strings.ContainsAny(secret, notOneLine):
		return fmt.Errorf("%w: it holds a line break or a NUL byte", ErrSecretNotOneLine)
	case len(secret) > maxSecretTool:
		return fmt.Errorf("%w: it is longer than %d bytes", ErrSecretTooLong, maxSecretTool)
	default:
		return nil
	}
}

// find is the secret kept for account under service. secret-tool's lookup
// exits 1 and says nothing where no item matches, which is ErrNotStored, and
// so does a lookup in a locked collection, so its words say that too; any
// other failure is ErrNotRead, told by its exit status alone.
func (s secretTool) find(ctx context.Context, service Service, account string) (string, error) {
	return s.findBy(ctx, service, attributes(service, account))
}

// findBorrowed is the secret go-keyring keeps for account under service,
// found by the attributes it keeps one under, as find finds one of
// workflow's. The account is another program's login, read from a file, so
// "--" ends secret-tool's options before it: GOption reads an option
// anywhere in its arguments, and a login such as --help would otherwise be
// one.
func (s secretTool) findBorrowed(ctx context.Context, service Service, account string) (string, error) {
	return s.findBy(ctx, service, []string{"--", serviceAttribute, string(service), "username", account})
}

// findBy is the secret of the item found by attributes, named service in an
// error, failing as find says.
func (s secretTool) findBy(ctx context.Context, service Service, attributes []string) (string, error) {
	output, err := s.lookup(attributes)(ctx)
	if silentNone(output, err) {
		return "", fmt.Errorf("%w, or the keyring is locked: %s", ErrNotStored, service)
	}

	if err != nil {
		return "", failed("secret-tool", ErrNotRead, err)
	}

	return string(output), nil
}

// delete clears the secret kept for account under service; one secret-tool
// matches none of is deleted already. Any other failure is ErrNotDeleted.
func (s secretTool) delete(ctx context.Context, service Service, account string) error {
	_, err := s.secretTool(ctx, append([]string{"clear"}, attributes(service, account)...), nil)
	if silentNone(nil, err) {
		return nil
	}

	if err != nil {
		return failed("secret-tool", ErrNotDeleted, err)
	}

	return nil
}

// silentNone reports secret-tool's answer where no item matches: exit 1
// with nothing on standard output or standard error.
func silentNone(output []byte, err error) bool {
	code, stderr, exited := proc.Failure(err)

	return exited && code == secretToolNone && len(output) == 0 && stderr == ""
}

// lookup is the read of the secret the item found by attributes holds.
func (s secretTool) lookup(attributes []string) func(ctx context.Context) ([]byte, error) {
	return func(ctx context.Context) ([]byte, error) {
		return s.secretTool(ctx, append([]string{"lookup"}, attributes...), nil)
	}
}

// attributes are what the Secret Service finds account's item under service
// by.
func attributes(service Service, account string) []string {
	return []string{"application", application, serviceAttribute, string(service), "account", account}
}

// storeArgs are secret-tool's arguments that keep a secret under attributes,
// labeled for service.
func storeArgs(service Service, attributes []string) []string {
	return append([]string{"store", "--label=workflow: " + string(service)}, attributes...)
}

// secretTool runs secret-tool with args, input on its standard input,
// bounded as security is, in the C locale, so the words it fails with are
// the ones the probe tells its answers by.
func (s secretTool) secretTool(ctx context.Context, args []string, input []byte) ([]byte, error) {
	program := proc.Command{Name: "secret-tool", Path: secretToolPath, Args: args, Env: []string{"LC_ALL=C", "LANGUAGE="}}

	return bounded(ctx, s.run, program, input)
}
