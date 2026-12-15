// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package slackauth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// stored is the credentials as the keychain holds them: one line of JSON.
type stored struct {
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
	AccessToken  string `json:"access_token"`
	ExpiresAt    string `json:"expires_at"`
}

// KeychainStore keeps the credentials in item, one line of JSON in the
// keychain, and a login's app in the one of files the secrets would be read
// from were the file to keep them: the home directory's where there is one,
// which every directory reads, as every directory reads the keychain. A
// login's naming holds locks, as config.SaveLayers does.
func KeychainStore(item keychain.Item, locks config.SaveLocks, files config.Files) Store {
	probe := item.Under(keychain.SlackProbe)

	return Store{
		where: item.Where(),
		load:  func(ctx context.Context) (Credentials, error) { return loadKeychain(ctx, item) },
		save:  func(ctx context.Context, credentials Credentials) error { return saveKeychain(ctx, item, credentials) },
		login: keychainLogin(item, locks, files),
		prove: func(ctx context.Context) error { return proveKeychain(ctx, probe) },
		proveLogin: func(ctx context.Context) error {
			err := proveFile(files, secretsFile(files))
			if err != nil {
				return err
			}

			return proveKeychain(ctx, probe)
		},
	}
}

// proveKeychain proves the keychain would keep a pair by storing a fresh
// value in probe, which reads it back as every store does, then deleting it.
// A keychain is locked or unlocked as a whole, so the probe meets what a
// keep would, whether or not a pair is held; and a fresh value cannot pass
// the read back on a probe an earlier run left.
func proveKeychain(ctx context.Context, probe keychain.Item) error {
	err := probe.Store(ctx, rand.Text())
	if err != nil {
		return err
	}

	return probe.Delete(ctx)
}

// keychainLogin is a login that names its app in the one of files the secrets
// would be read from, then keeps its credentials in item, and takes the naming
// back when the keychain refuses them: so a pair is never kept without its
// app, and an app is left named only for the pair it is for.
func keychainLogin(
	item keychain.Item, locks config.SaveLocks, files config.Files,
) func(context.Context, string, Credentials) error {
	return func(ctx context.Context, clientID string, credentials Credentials) error {
		path := secretsFile(files)

		var before config.Messaging

		err := saveFile(locks, files, path, func(messaging config.Messaging) config.Messaging {
			before = messaging

			return naming(clientID)(messaging)
		})
		if err != nil {
			return err
		}

		err = saveKeychain(ctx, item, credentials)
		if err != nil {
			return errors.Join(err, saveFile(locks, files, path, renaming(before)))
		}

		return nil
	}
}

// loadKeychain reads the credentials item holds.
func loadKeychain(ctx context.Context, item keychain.Item) (Credentials, error) {
	line, err := item.Read(ctx)
	if errors.Is(err, keychain.ErrNotStored) {
		return Credentials{}, ErrNotLoggedIn
	}

	if err != nil {
		return Credentials{}, err
	}

	var held stored

	err = json.Unmarshal([]byte(line), &held)
	if err != nil || held.RefreshToken == "" || held.ClientSecret == "" {
		return Credentials{}, fmt.Errorf("the keychain's %s entry is not workflow's: %w", keychain.Slack, ErrNotLoggedIn)
	}

	expires, err := expiry(held.ExpiresAt)
	if err != nil {
		return Credentials{}, err
	}

	return Credentials{
		ClientSecret: config.Secret(held.ClientSecret), RefreshToken: config.Secret(held.RefreshToken),
		AccessToken: config.Secret(held.AccessToken), ExpiresAt: expires,
	}, nil
}

// saveKeychain keeps credentials in item.
func saveKeychain(ctx context.Context, item keychain.Item, credentials Credentials) error {
	line, err := json.Marshal(stored{
		ClientSecret: credentials.ClientSecret.Reveal(), RefreshToken: credentials.RefreshToken.Reveal(),
		AccessToken: credentials.AccessToken.Reveal(), ExpiresAt: stamp(credentials.ExpiresAt),
	})
	if err != nil {
		return fmt.Errorf("encoding the credentials: %w", err)
	}

	return item.Store(ctx, string(line))
}
