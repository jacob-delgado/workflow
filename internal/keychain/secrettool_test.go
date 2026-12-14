// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// slackAttributes are what the Secret Service finds the Slack item for jacob
// by.
func slackAttributes() []string {
	return []string{"application", "workflow", "service", "workflow-slack", "account", loginName}
}

func TestSecretToolGetsTheSecretOnStdinAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)
	probed := len(service.ran())

	// Act
	err := item.Store(t.Context(), "s3cret value")

	// Assert
	runs := service.ran()[probed:]
	if err != nil || len(runs) != 2 {
		t.Fatalf("Store = %v after %d runs, want the store and its read back", err, len(runs))
	}

	store := runs[0].program

	want := append([]string{storeStep, "--label=workflow: workflow-slack"}, slackAttributes()...)

	if !slices.Equal(store.Args, want) || strings.Contains(strings.Join(store.Args, " "), "s3cret") {
		t.Errorf("secret-tool ran with %q, want %q, the secret kept off the arguments", store.Args, want)
	}

	if runs[0].input != "s3cret value" || store.Path != secretToolPath || store.Name != secretToolProgram {
		t.Errorf("secret-tool %q at %q read %q, want %s reading the secret, byte for byte",
			store.Name, store.Path, runs[0].input, secretToolPath)
	}

	if !slices.Contains(store.Env, "LC_ALL=C") || !slices.Contains(store.Env, "LANGUAGE=") {
		t.Errorf("secret-tool ran with %q added to its environment, want the C locale", store.Env)
	}
}

func TestSecretToolReadsWhatItKept(t *testing.T) {
	t.Parallel()

	// Arrange
	item := secretServiceItem(t, newSecretService())

	err := item.Store(t.Context(), "s3cret")
	if err != nil {
		t.Fatalf("Store = %v", err)
	}

	// Act
	secret, err := item.Read(t.Context())

	// Assert
	if err != nil || secret != "s3cret" {
		t.Errorf("Read = %q, %v; want the secret kept", secret, err)
	}
}

// secret-tool cuts a secret past 8192 bytes short and still exits 0.
func TestSecretToolRefusesASecretItWouldCut(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)
	probed := len(service.ran())

	// Act
	err := item.Store(t.Context(), strings.Repeat("x", 8193))

	// Assert
	if !errors.Is(err, keychain.ErrSecretTooLong) || len(service.ran()) != probed {
		t.Errorf("Store = %v after %d runs; want ErrSecretTooLong and nothing run", err, len(service.ran())-probed)
	}
}

func TestSecretToolRefusesAnEmptyOrMultilineSecret(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		secret string
		want   error
	}{
		"empty":        {secret: "", want: keychain.ErrSecretEmpty},
		"a line break": {secret: "first\nsecond", want: keychain.ErrSecretNotOneLine},
		"a NUL byte":   {secret: "cut\x00short", want: keychain.ErrSecretNotOneLine},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			service := newSecretService()
			item := secretServiceItem(t, service)
			probed := len(service.ran())

			// Act
			err := item.Store(t.Context(), tt.secret)

			// Assert
			if !errors.Is(err, tt.want) || len(service.ran()) != probed {
				t.Errorf("Store = %v after %d runs; want %v and nothing run", err, len(service.ran())-probed, tt.want)
			}
		})
	}
}

func TestSecretToolLookupOfNoItemIsNotStored(t *testing.T) {
	t.Parallel()

	// Arrange
	item := secretServiceItem(t, newSecretService())

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNotStored) || !strings.Contains(err.Error(), "locked") {
		t.Errorf("Read = %v, want ErrNotStored, saying the keyring may be locked", err)
	}
}

// What secret-tool says as it fails is told by its exit status alone, as
// security's is.
func TestSecretToolFailureNeverQuotesItsWords(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)
	service.lookupRefusal = "secret-tool: SECRET-VALUE nearby"

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNotRead) || errors.Is(err, keychain.ErrNotStored) ||
		strings.Contains(err.Error(), "SECRET-VALUE") {
		t.Errorf("Read = %v, want ErrNotRead told without what secret-tool said", err)
	}
}

func TestSecretToolRefusedStoreIsNotKept(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)
	service.storeRefusal = "secret-tool: s3cret refused"

	// Act
	err := item.Store(t.Context(), "s3cret")

	// Assert
	if !errors.Is(err, keychain.ErrNotKept) || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("Store = %v, want ErrNotKept told without what secret-tool said", err)
	}
}

func TestSecretToolStoreReadBackOtherIsNotKept(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)
	service.lookupAnswer = "old-secret"

	// Act
	err := item.Store(t.Context(), "new-secret")

	// Assert
	if !errors.Is(err, keychain.ErrNotKept) || strings.Contains(err.Error(), "new-secret") ||
		strings.Contains(err.Error(), "old-secret") {
		t.Errorf("Store = %v, want ErrNotKept naming neither secret", err)
	}
}

func TestSecretToolClearOfNoItemSucceeds(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)
	probed := len(service.ran())

	// Act
	err := item.Delete(t.Context())

	// Assert
	runs := service.ran()[probed:]

	cleared := append([]string{clearStep}, slackAttributes()...)

	if err != nil || len(runs) != 1 || !slices.Equal(runs[0].program.Args, cleared) {
		t.Errorf("Delete = %v after %+v, want one clear of the item and nothing to clear taken as done", err, runs)
	}
}

func TestSecretToolClearWithWordsIsNotDeleted(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)
	service.clearRefusal = "secret-tool: SECRET-VALUE nearby"

	// Act
	err := item.Delete(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNotDeleted) || strings.Contains(err.Error(), "SECRET-VALUE") {
		t.Errorf("Delete = %v, want ErrNotDeleted told without what secret-tool said", err)
	}
}

func TestSecretToolDeleteForgetsTheItem(t *testing.T) {
	t.Parallel()

	// Arrange
	service := newSecretService()
	item := secretServiceItem(t, service)

	err := item.Store(t.Context(), "s3cret")
	if err != nil {
		t.Fatalf("Store = %v", err)
	}

	// Act
	err = item.Delete(t.Context())

	// Assert
	if err != nil || service.holds() != 0 {
		t.Errorf("Delete = %v, leaving %d items; want the item gone", err, service.holds())
	}
}

// Only an exit of 1 that says nothing is secret-tool finding no item; any
// other failure of a lookup is one it could not make.
func TestSecretToolLookupThatSaysAnythingIsNotRead(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		output string
		err    error
	}{
		"another status":      {err: &proc.ExitError{Program: secretToolProgram, Code: 2}},
		"an exit with output": {output: "partial", err: secretToolSaid("")},
		"an exit with words":  {err: secretToolSaid("secret-tool: no reply")},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			service := newSecretService()
			item := secretServiceItem(t, service)
			service.answerLookup(func() ([]byte, error) { return []byte(tt.output), tt.err })

			// Act
			_, err := item.Read(t.Context())

			// Assert
			if !errors.Is(err, keychain.ErrNotRead) || errors.Is(err, keychain.ErrNotStored) {
				t.Errorf("Read = %v, want ErrNotRead", err)
			}
		})
	}
}
