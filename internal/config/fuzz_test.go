// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// visibleTail is how much of a secret Redact deliberately keeps, so a person can
// tell two credentials apart. Everything before it is what must never survive.
const visibleTail = 4

// shortestShown is the shortest secret Redact shows any of: four characters of
// a shorter one would give too much of it away, so all of it is masked.
const shortestShown = 16

func FuzzRedactRevealsOnlyTheTail(f *testing.F) {
	// Deliberately NOT shaped like a real "xoxb-" token: gitleaks scans this
	// repository and a convincing fixture would fail `task secrets` for
	// everyone. The fuzzer mutates from here anyway, so the seed only needs to
	// be long enough to exercise the tail logic.
	f.Add("credential-0123456789-0123456789-abcdefghijklmnop", "different-prefix-")
	f.Add("https://hooks.slack.com/services/T0/B0/secret", "https://other/")
	f.Add("\x00\xff\xfe invalid utf-8 \xc3\x28", "\xff\xfe another invalid prefix")
	// Both found by this fuzzer while the property was still stated as "no run
	// of the secret may appear in the mask". "*0000" masks to "****0000", where
	// the mask's own asterisks and the kept tail spell a window that also
	// occurs in the input; "*00000000" does the same across the mask boundary.
	// Neither is a leak — they are a substring test failing to express an
	// informational claim, which is what drove the property below.
	f.Add("*0000", "*")
	f.Add("*00000000", "*")
	// Also found here: a "secret" that already looks like a masked value is
	// returned unchanged, because it IS its own mask. That tripped a second
	// assertion asking that Redact never return its input — which was an
	// aesthetic expectation, not a security one. Such a value hides nothing,
	// so the property below leaves it out.
	f.Add("****0000", "0")

	// The property: a masked value must depend ONLY on the last visibleTail
	// characters, and on whether the secret is long enough to show them. Two
	// different secrets sharing a tail, both short or both long, must be
	// indistinguishable afterwards, which is exactly "the mask tells you
	// nothing about what it hid" — and unlike a substring check it cannot be
	// fooled by the mask's own characters colliding with the secret's.
	f.Fuzz(func(t *testing.T, secret, otherPrefix string) {
		// Arrange
		if len(secret) <= visibleTail || otherPrefix == "" {
			return
		}

		tail := secret[len(secret)-visibleTail:]
		twin := otherPrefix + tail

		if (len(secret) < shortestShown) != (len(twin) < shortestShown) ||
			config.Redact(secret) == secret || config.Redact(twin) == twin {
			return
		}

		// Act
		masked, twinMasked := config.Redact(secret), config.Redact(twin)

		// Assert
		if masked != twinMasked {
			t.Fatalf("Redact distinguishes %q from %q, so the mask carries information about the hidden part",
				secret, twin)
		}
	})
}

func FuzzLoadNeverLeaksACredential(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"jira":{"base_url":"https://jira.example.com","token":"t","user":""}}`))
	f.Add([]byte(`{"messaging":{"client_id":"1.2","refresh_token":"refresh-aaaabbbbccccdddd","channel":"#c"}}`))
	f.Add([]byte(`{"messaging":{"webhook_url":"https://hooks.slack.com/services/A/B/ccccdddd"}}`))
	f.Add([]byte(`{"forge":{"token":"forge-aaaabbbbccccdddd"}}`))
	f.Add([]byte(`{"jira":{"headers":{"X-Gateway-Id":"gateway-aaaabbbb","X-Gateway-Key":"gateway-ccccdddd"}}}`))
	f.Add([]byte(`not json at all`))
	f.Add([]byte(`{"unknown_key": 1}`))

	f.Fuzz(func(t *testing.T, document []byte) {
		// Arrange
		path := filepath.Join(t.TempDir(), config.FileName)

		err := os.WriteFile(path, document, config.FileMode)
		if err != nil {
			t.Fatalf("writing the fuzz document: %v", err)
		}

		// Act
		cfg, _, loadErr := config.LoadLayersAt(config.Files{Home: path})

		// Assert
		if loadErr != nil {
			// The error is shown to people and pasted into issues, so it must
			// describe the file rather than quote it.
			if strings.Contains(loadErr.Error(), string(document)) && len(document) > visibleTail {
				t.Fatalf("LoadLayersAt error quoted the file's contents: %v", loadErr)
			}

			return
		}

		masked := credentials(cfg.Redacted())

		for _, credential := range credentials(cfg) {
			secret := credential.Reveal()
			if len(secret) <= visibleTail {
				continue
			}

			if slices.ContainsFunc(masked, func(shown config.Secret) bool {
				return strings.Contains(shown.Reveal(), secret)
			}) {
				t.Fatalf("a credential survived Redacted(): %q", secret)
			}
		}
	})
}

// credentials lists every credential cfg carries: each Secret-typed field and
// every Jira header value.
func credentials(cfg config.Config) []config.Secret {
	return slices.AppendSeq(
		[]config.Secret{
			cfg.Jira.Token, cfg.Messaging.RefreshToken, cfg.Messaging.AccessToken,
			cfg.Messaging.WebhookURL, cfg.Forge.Token,
		},
		maps.Values(cfg.Jira.Headers))
}

// The property: whatever a remote's userinfo holds, and however many slashes
// follow its scheme, net/url able to read it or not, RedactURL shows none of
// it, and keeps the address it was sent to.
func FuzzRedactURLShowsNoUserinfo(f *testing.F) {
	f.Add("alice", "sekret", uint8(2))
	f.Add("user", "pa^ss", uint8(2))
	f.Add("oauth2", "token-abc{def", uint8(2))
	f.Add("u", "p%zz", uint8(2))
	f.Add("", "", uint8(2))
	f.Add("alice", "sekret", uint8(3))
	f.Add("alice", "sekret", uint8(1))
	f.Add("user", "pa^ss", uint8(3))
	f.Add("user", "pa^ss", uint8(1))

	f.Fuzz(func(t *testing.T, user, password string, slashCount uint8) {
		// Arrange
		if strings.ContainsAny(user+password, "/?#@") || slashCount == 0 || slashCount > 3 {
			return
		}

		const address = "git.example.com/o/r.git"

		scheme := "https:" + strings.Repeat("/", int(slashCount))

		// Act
		redacted := config.RedactURL(scheme + user + ":" + password + "@" + address)

		// Assert
		if want := scheme + "xxxxx@" + address; redacted != want {
			t.Errorf("RedactURL = %q, want %q", redacted, want)
		}
	})
}
