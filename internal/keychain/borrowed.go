// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
)

// JiraCLIService is the service jira-cli keeps a Jira token under, through
// go-keyring, for the Jira login it signs in as.
const JiraCLIService Service = "jira-cli"

// The prefixes go-keyring puts before a secret it encoded as it kept it in
// the macOS keychain: base64, as every version since 0.2.4 keeps one, and
// hex, as an older one did.
const (
	goKeyringBase64 = "go-keyring-base64:"
	goKeyringHex    = "go-keyring-encoded:"
)

// Borrowed is an item another program keeps in the keychain, under a
// service and an account that program chose: read, never kept or deleted.
type Borrowed struct {
	service Service
	account string
	keeper  Backend
	backend backend
}

// JiraCLI is the item jira-cli keeps the token of the Jira user login in,
// in the keychain the Finding found, refused as Item refuses one.
func (f Finding) JiraCLI(login string) (Borrowed, error) {
	item, err := f.Item(JiraCLIService)
	if err != nil {
		return Borrowed{}, err
	}

	return Borrowed{service: JiraCLIService, account: login, keeper: item.keeper, backend: item.backend}, nil
}

// Read is the secret the item holds, as the program that keeps it encoded
// it, or ErrNotStored when there is none. An account holding a control
// character is refused before anything runs. Any other failure is
// ErrNotRead, never with what the item holds.
func (b Borrowed) Read(ctx context.Context) (string, error) {
	if strings.ContainsFunc(b.account, unicode.IsControl) {
		return "", fmt.Errorf("%w: the account of %q", ErrNameNotPrintable, b.service)
	}

	return b.backend.findBorrowed(ctx, b.service, b.account)
}

// Where says where the item is kept, for a person to read: the keychain and
// the item's service, never the account it is kept under.
func (b Borrowed) Where() string {
	return b.keeper.String() + " (" + string(b.service) + ")"
}

// goKeyringDecoded is secret as go-keyring reads back one it kept in the
// macOS keychain: after its base64 or hex prefix, decoded, and anything else
// as it is. One that does not decode is ErrNotRead, never quoting it.
func goKeyringDecoded(secret string) (string, error) {
	if encoded, found := strings.CutPrefix(secret, goKeyringBase64); found {
		return decodedWith(base64.StdEncoding.DecodeString, encoded)
	}

	if encoded, found := strings.CutPrefix(secret, goKeyringHex); found {
		return decodedWith(hex.DecodeString, encoded)
	}

	return secret, nil
}

// decodedWith is encoded as decode reads it, or ErrNotRead.
func decodedWith(decode func(string) ([]byte, error), encoded string) (string, error) {
	decoded, err := decode(encoded)
	if err != nil {
		return "", fmt.Errorf("%w: the item does not decode as go-keyring encoded it", ErrNotRead)
	}

	return string(decoded), nil
}
