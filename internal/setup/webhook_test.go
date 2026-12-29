// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup_test

// Where a keychain keeps credentials, a setup keeps the webhook answered in
// the keychain item named for Slack, and the file it writes names it.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// answeredWebhook is the webhook a setup is answered with.
const answeredWebhook = "https://hooks.slack.com/services/T0/B0/answered1234"

// webhookAnswered is a setup of the home file answered with a webhook alone.
func webhookAnswered() setup.Request {
	return setup.Request{Answers: setup.Answers{Webhook: answeredWebhook}}
}

func TestWriteKeepsTheWebhookInTheKeychainAndNamesIt(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := &fakeKeychain{}
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = kept.store

	// Act
	written, err := guide.Write(t.Context(), webhookAnswered())

	// Assert
	if err != nil || kept.service != "workflow-webhook slack" || kept.stored != answeredWebhook {
		t.Fatalf("Write = %v, the keychain kept %q under %q; want the webhook under workflow-webhook slack",
			err, kept.stored, kept.service)
	}

	contents, readErr := os.ReadFile(written.Path)
	if readErr != nil || strings.Contains(string(contents), answeredWebhook) ||
		!strings.Contains(string(contents), `"webhook": "slack"`) {
		t.Errorf("the file holds (%v):\n%s\nwant the webhook named, no URL", readErr, contents)
	}
}

func TestWriteWhoseKeychainRefusesTheWebhookLeavesNoFile(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = refusingKeychain

	// Act
	_, err := guide.Write(t.Context(), webhookAnswered())

	// Assert
	_, statErr := os.Lstat(guide.Where.Path())
	if !errors.Is(err, errKeychainLocked) || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Write = %v, file %v; want the keychain's refusal and no file left", err, statErr)
	}
}

func TestWriteWithoutAKeychainKeepsTheWebhookInTheFile(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())

	// Act
	written, err := guide.Write(t.Context(), webhookAnswered())

	// Assert
	cfg, _, readErr := config.ReadFile(written.Path)
	if err != nil || readErr != nil || cfg.Messaging.WebhookURL.Reveal() != answeredWebhook ||
		cfg.Messaging.Webhook != "" {
		t.Errorf("Write = %v (%v), messaging %+v; want the webhook's URL in the file, unnamed",
			err, readErr, cfg.Redacted().Messaging)
	}
}

func TestWriteSaysTheKeychainKeptAWebhookAnsweredAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = (&fakeKeychain{}).store

	// Act
	written, err := guide.Write(t.Context(), webhookAnswered())

	// Assert
	if err != nil || !written.Keychain {
		t.Errorf("Write = %+v, %v; want it to say the keychain kept the webhook", written, err)
	}
}
