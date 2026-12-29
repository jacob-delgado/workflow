// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup

import (
	"context"
	"errors"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// Secret is a secret a setup keeps in the keychain once its file is
// written: the item it is kept under, the secret, what it is, in words, and
// what the file holds in its place, in words.
type Secret struct {
	Item   keychain.Service
	Value  config.Secret
	What   string
	InFile string
}

// JiraSecret is the Jira token answered, kept in the item for its address;
// the file holds none (InKeychain).
func JiraSecret(answered config.Jira) Secret {
	return Secret{
		Item: keychain.JiraToken(answered.BaseURL), Value: answered.Token, What: "the Jira token", InFile: "holds none",
	}
}

// ConfluenceSecret is the Confluence token answered, kept in the item for
// its address; the file holds none (ConfluenceInKeychain).
func ConfluenceSecret(answered config.Confluence) Secret {
	return Secret{
		Item: keychain.ConfluenceToken(answered.BaseURL), Value: answered.Token, What: "the Confluence token",
		InFile: "holds none",
	}
}

// WebhookSecret is the webhook answered, kept in the item for the name the
// file gives it (WebhookInKeychain).
func WebhookSecret(webhook config.Secret) Secret {
	return Secret{Item: keychain.Webhook(keptWebhookName), Value: webhook, What: "the webhook", InFile: "names it"}
}

// KeepSecrets keeps each of secrets in turn in the keychain through store,
// under ctx, for the file a setup just wrote, which reads them from there.
// The keychain is touched only once the file is written. Where there is no
// keychain the keep is refused with ErrNoKeychain, and an empty secret with
// ErrNoToken before store is asked, since kept it would replace whatever
// the item held. The first secret refused takes the write back with undo: a
// file the setup made goes, and one it replaced holds what it held before,
// at the owner-only mode. A secret kept before the one refused stays kept.
func KeepSecrets(
	ctx context.Context, store func(ctx context.Context, service keychain.Service, secret string) error, undo Undo,
	secrets []Secret,
) error {
	for _, secret := range secrets {
		err := keepSecret(ctx, store, secret)
		if err != nil {
			return errors.Join(err, undo())
		}
	}

	return nil
}

// keepSecret keeps secret in its item through store, under ctx.
func keepSecret(
	ctx context.Context, store func(ctx context.Context, service keychain.Service, secret string) error,
	secret Secret,
) error {
	if store == nil {
		return ErrNoKeychain
	}

	if secret.Value == "" {
		return fmt.Errorf("%w: %s", ErrNoToken, secret.What)
	}

	err := store(ctx, secret.Item, secret.Value.Reveal())
	if err != nil {
		return fmt.Errorf("storing %s in the keychain: %w", secret.What, err)
	}

	return nil
}
