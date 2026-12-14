// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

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

// backend is the program an item reaches the keychain through: each answers
// with the item's sentinels, so an item reads alike whichever it is.
type backend interface {
	// store keeps secret for account under service, replacing any kept
	// there, and reads it back: one that does not hold secret afterwards is
	// ErrNotKept.
	store(ctx context.Context, service Service, account, secret string) error
	// find is the secret kept for account under service, ErrNotStored where
	// none is, and ErrNotRead for any other failure.
	find(ctx context.Context, service Service, account string) (string, error)
	// delete removes the secret kept for account under service; one that
	// holds none is deleted already, and any other failure is ErrNotDeleted.
	delete(ctx context.Context, service Service, account string) error
}

// Item is a secret the keychain holds under service, for the user running
// this program, reached through its backend.
type Item struct {
	service     Service
	backend     backend
	currentUser UserLookup
	getenv      func(string) string
}

// Store saves secret, replacing any the item held, under the login name of
// the user running this program: currentUser's, or getenv's $USER where that
// lookup fails or gives none. The secret is then read back: an item that does
// not hold secret afterwards is ErrNotKept.
func (i Item) Store(ctx context.Context, secret string) error {
	account, err := i.account()
	if err != nil {
		return err
	}

	return i.backend.store(ctx, i.service, account, secret)
}

// Read is the secret the item holds, or ErrNotStored when there is none.
// Any other failure is ErrNotRead.
func (i Item) Read(ctx context.Context) (string, error) {
	account, err := i.account()
	if err != nil {
		return "", err
	}

	return i.backend.find(ctx, i.service, account)
}

// Under is the item for service, run as i is, for the same user.
func (i Item) Under(service Service) Item {
	i.service = service

	return i
}

// Delete removes the secret the item holds; an item that holds none is
// deleted already. Any other failure is ErrNotDeleted.
func (i Item) Delete(ctx context.Context) error {
	account, err := i.account()
	if err != nil {
		return err
	}

	return i.backend.delete(ctx, i.service, account)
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
