// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/slackauth"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// slackApp and slackChannel are the Slack user token's app and channel the
// settings tests save.
const (
	slackApp     = "1234.5678"
	slackChannel = "#dev"
)

const (
	// keptSecret and keptRefresh are the user token's secrets a file already
	// holds; typedRefresh is a refresh token typed into Settings.
	keptSecret   = "client-secret-kept-1111"
	keptRefresh  = "slack-refresh-kept-2222"
	keptAccess   = "xoxe.xoxp-kept-3333"
	typedRefresh = "slack-refresh-typed-4444"
)

// errSlackSaysNo is Slack refusing the secrets Settings typed.
var errSlackSaysNo = errors.New("invalid_refresh_token")

// fileKeepingSlack is a configuration file that keeps the user token's
// secrets itself, as on Linux, and the configuration read from it.
func fileKeepingSlack(t *testing.T) config.Config {
	t.Helper()

	cfg := config.Default()
	cfg.Path = filepath.Join(t.TempDir(), config.FileName)
	cfg.Messaging = config.Messaging{
		Kind: config.KindSlack, ClientID: slackApp, Channel: slackChannel,
		ClientSecret: keptSecret, RefreshToken: keptRefresh, AccessToken: keptAccess,
		ExpiresAt: "2026-09-30T20:00:00Z",
	}

	_, err := config.SaveLayers(config.SaveLocks{}, config.Files{Home: cfg.Path}, cfg, config.Revision{})
	if err != nil {
		t.Fatalf("writing the configuration: %v", err)
	}

	return cfg
}

// placingNothing is a PlaceSlackCredentials that fails the test if called.
func placingNothing(t *testing.T) func(context.Context, config.Config) error {
	t.Helper()

	return func(context.Context, config.Config) error {
		t.Error("the Slack secrets were placed")

		return errSlackSaysNo
	}
}

// typingRefresh is cfg with a new refresh token typed over its own.
func typingRefresh(cfg config.Config) config.Config {
	cfg.Messaging.RefreshToken = typedRefresh

	return cfg
}

// keychainKept is a configuration naming a Slack app whose secrets the
// keychain keeps, with no file written yet.
func keychainKept(t *testing.T) config.Config {
	t.Helper()

	cfg := config.Default()
	cfg.Path = filepath.Join(t.TempDir(), config.FileName)
	cfg.Messaging = config.Messaging{Kind: config.KindSlack, ClientID: slackApp, Channel: slackChannel}

	return cfg
}

func TestSlackSecretsSavedInSettingsArePlacedAndKeptOutOfTheFile(t *testing.T) {
	t.Parallel()

	// Arrange
	var placed []config.Config

	used := make(chan config.Messaging, 1)
	cfg := config.Default()
	cfg.Path = filepath.Join(t.TempDir(), ".workflow.json")
	deps := webserver.Deps{
		PlaceSlackCredentials: func(_ context.Context, withSecrets config.Config) error {
			placed = append(placed, withSecrets)

			return nil
		},
		UseMessagingSettings: func(settings config.Messaging) { used <- settings },
	}
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{Version: webtest.TestVersion})
	next := cfg
	next.Messaging = config.Messaging{
		Kind: config.KindSlack, ClientID: slackApp, ClientSecret: "client-secret-9999",
		RefreshToken: "slack-refresh-8888", Channel: slackChannel,
	}

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, next))

	// Assert
	if saved.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", saved.Code, saved.Body.String())
	}

	if len(placed) != 1 || placed[0].Messaging.RefreshToken.Reveal() != "slack-refresh-8888" {
		t.Fatalf("placed %d configurations, want the one carrying the typed refresh token", len(placed))
	}

	written, _, err := config.LoadLayersAt(config.Files{Home: cfg.Path})
	if err != nil || written.Messaging.HoldsUserTokenSecrets() || written.Messaging.ClientID != slackApp {
		t.Errorf("the file reads %+v, %v; want the client ID and no secret", written.Messaging, err)
	}

	if settings := <-used; settings.ClientID != slackApp {
		t.Errorf("the next post would use %+v, want the settings just saved", settings)
	}
}

func TestSlackSecretsSentBackMaskedAreKeptAsTheyWere(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := fileKeepingSlack(t)
	handler := webtest.ServeWith(t, webserver.Deps{PlaceSlackCredentials: placingNothing(t)}, cfg, webserver.Info{})
	read := webtest.Get(t, handler, "/api/config")

	// Act
	saved := webtest.PutConfigOver(t, handler, read.Body.String(), read.Header().Get("ETag"))

	// Assert
	for _, secret := range []string{keptSecret, keptRefresh, keptAccess} {
		if strings.Contains(read.Body.String(), secret) {
			t.Errorf("the read sent a Slack secret back unmasked: %s", read.Body.String())
		}
	}

	written, _, err := config.LoadLayersAt(config.Files{Home: cfg.Path})
	held := written.Messaging

	kept := held.ClientSecret == keptSecret && held.RefreshToken == keptRefresh && held.AccessToken == keptAccess &&
		held.ExpiresAt == cfg.Messaging.ExpiresAt
	if saved.Code != http.StatusOK || err != nil || !kept {
		t.Errorf("status %d, file %+v, %v; want the secrets kept as they were", saved.Code, held, err)
	}
}

func TestSlackSecretsTypedOverAFileThatKeepsThemArePlacedAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	var placed []config.Messaging

	cfg := fileKeepingSlack(t)
	deps := webserver.Deps{PlaceSlackCredentials: func(_ context.Context, withSecrets config.Config) error {
		placed = append(placed, withSecrets.Messaging)

		return nil
	}}
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, typingRefresh(cfg)))

	// Assert
	if saved.Code != http.StatusOK || len(placed) != 1 || placed[0].RefreshToken != typedRefresh ||
		placed[0].ClientSecret != "" {
		t.Fatalf("status %d, placed %+v: %s; want the typed refresh token placed alone, none of the file's",
			saved.Code, placed, saved.Body.String())
	}

	written, _, err := config.LoadLayersAt(config.Files{Home: cfg.Path})
	if err != nil || written.Messaging.RefreshToken == typedRefresh {
		t.Errorf("the file keeps %+v (%v); want the typed refresh token kept out of it", written.Messaging, err)
	}
}

func TestASlackRefusalOfTypedSecretsSaysWhatToCheck(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := webserver.Deps{PlaceSlackCredentials: func(context.Context, config.Config) error {
		return fmt.Errorf("%w: %w", messaging.ErrRejected, errSlackSaysNo)
	}}
	cfg := keychainKept(t)
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, typingRefresh(cfg)))

	// Assert
	if saved.Code != http.StatusUnprocessableEntity || !strings.Contains(saved.Body.String(), "Slack refused") {
		t.Errorf("status %d: %s; want a 422 saying Slack refused the secrets", saved.Code, saved.Body.String())
	}

	if strings.Contains(saved.Body.String(), typedRefresh) {
		t.Errorf("the answer carries the typed refresh token: %s", saved.Body.String())
	}

	_, err := os.Stat(cfg.Path)
	if err == nil {
		t.Error("the configuration was written though Slack refused the secrets")
	}
}

func TestSlackSecretsAreNotPlacedOverAFileChangedSinceTheRead(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := keychainKept(t)
	handler := webtest.ServeWith(t, webserver.Deps{PlaceSlackCredentials: placingNothing(t)}, cfg, webserver.Info{})
	etag := webtest.Get(t, handler, "/api/config").Header().Get("ETag")

	err := os.WriteFile(cfg.Path, []byte(`{"version":"1"}`), 0o600)
	if err != nil {
		t.Fatalf("editing the file: %v", err)
	}

	// Act
	saved := webtest.PutConfigOver(t, handler, webtest.Marshal(t, typingRefresh(cfg)), etag)

	// Assert
	if saved.Code != http.StatusConflict {
		t.Errorf("status %d: %s; want 409 before the refresh token is spent", saved.Code, saved.Body.String())
	}
}

func TestAFrameGoesOutWhileSlackTakesItsTimeOverASave(t *testing.T) {
	t.Parallel()

	// Arrange
	// Slack is slow to answer the refresh token a save typed; a page's frame
	// read meanwhile does not wait for it.
	held := webtest.NewHeld()
	cfg := keychainKept(t)
	placing := func(ctx context.Context, _ config.Config) error { return held.Wait(ctx) }
	deps := webserver.Deps{PlaceSlackCredentials: placing}
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{Version: webtest.TestVersion})
	body, etag := webtest.Marshal(t, typingRefresh(cfg)), webtest.Get(t, handler, "/api/config").Header().Get("ETag")
	saved := make(chan struct{})

	go func() {
		defer close(saved)

		webtest.PutConfigOver(t, handler, body, etag)
	}()

	<-held.Entered

	frameOnly, cancel := context.WithCancel(t.Context())
	cancel()

	// Act
	framed := webtest.Asking(frameOnly, handler, http.MethodGet, "/api/events")

	// Assert
	select {
	case <-framed:
	case <-time.After(webtest.EndsWithin):
		t.Error("the frame waited for Slack to answer the save, want it sent meanwhile")
	}

	close(held.Release)
	<-saved
	<-framed
}

func TestASaveTakesUpNoneOfItsOwnOverAnEditReadWhileSlackAnswered(t *testing.T) {
	t.Parallel()

	// Arrange
	// While Slack answers a save, the file is edited by hand after the save
	// wrote it, and a page reads that edit; the page's save over it is made
	// over the configuration in effect.
	held := webtest.NewHeld()
	cfg := keychainKept(t)

	var first atomic.Bool

	placing := func(ctx context.Context, _ config.Config) error {
		if first.CompareAndSwap(false, true) {
			return held.Wait(ctx)
		}

		return nil
	}
	handler := webtest.ServeWith(t, webserver.Deps{PlaceSlackCredentials: placing}, cfg,
		webserver.Info{Version: webtest.TestVersion})
	body, etag := webtest.Marshal(t, typingRefresh(cfg)), webtest.Get(t, handler, "/api/config").Header().Get("ETag")
	saved := make(chan struct{})

	go func() {
		defer close(saved)

		webtest.PutConfigOver(t, handler, body, etag)
	}()

	<-held.Entered

	written, err := os.ReadFile(cfg.Path)
	if err != nil {
		t.Fatalf("reading what the save wrote: %v", err)
	}

	webtest.Rewrite(t, cfg.Path, string(written)+"\n")
	edited := webtest.Get(t, handler, "/api/config").Header().Get("ETag")

	close(held.Release)
	<-saved

	// Act
	again := webtest.PutConfigOver(t, handler, body, edited)

	// Assert
	if again.Code != http.StatusOK {
		t.Errorf("the save over the edit read answered %d: %s; want 200", again.Code, again.Body.String())
	}
}

func TestSlackSecretsTypedOverAKeychainThatCannotBeReadSayToUnlockIt(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := webserver.Deps{PlaceSlackCredentials: func(context.Context, config.Config) error {
		return fmt.Errorf("reading what the keychain keeps: %w: security exited with status 51", keychain.ErrNotRead)
	}}
	cfg := keychainKept(t)
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, typingRefresh(cfg)))

	// Assert
	if saved.Code != http.StatusUnprocessableEntity || !strings.Contains(saved.Body.String(), "unlock it") {
		t.Errorf("status %d: %s; want a 422 saying to unlock the keychain", saved.Code, saved.Body.String())
	}

	_, err := os.Stat(cfg.Path)
	if err == nil {
		t.Error("the configuration was written though the keychain could not be read")
	}
}

func TestSlackSecretsTypedIntoAKeychainThatWillNotStoreSayNothingWasSpent(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := webserver.Deps{PlaceSlackCredentials: func(context.Context, config.Config) error {
		return fmt.Errorf("%w (in the macOS keychain (workflow-slack)): %w: security exited with status 51",
			slackauth.ErrKeepRefused, keychain.ErrNotKept)
	}}
	cfg := keychainKept(t)
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, typingRefresh(cfg)))

	// Assert
	if saved.Code != http.StatusUnprocessableEntity || !strings.Contains(saved.Body.String(), "was not spent") ||
		!strings.Contains(saved.Body.String(), "unlock it") {
		t.Errorf("status %d: %s; want a 422 saying nothing was spent, and to unlock the keychain",
			saved.Code, saved.Body.String())
	}

	_, err := os.Stat(cfg.Path)
	if err == nil {
		t.Error("the configuration was written though the keychain would not store")
	}
}

func TestSlackSecretsTypedWhileAnotherWorkflowRefreshesSayToSaveAgain(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := webserver.Deps{PlaceSlackCredentials: func(context.Context, config.Config) error {
		return fmt.Errorf("%w (%s)", slackauth.ErrLocked, "/state/workflow/slack-refresh.lock")
	}}
	cfg := keychainKept(t)
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, typingRefresh(cfg)))

	// Assert
	if saved.Code != http.StatusUnprocessableEntity || !strings.Contains(saved.Body.String(), "save again in a minute") {
		t.Errorf("status %d: %s; want a 422 saying to save again once the refresh is done", saved.Code, saved.Body.String())
	}

	_, err := os.Stat(cfg.Path)
	if err == nil {
		t.Error("the configuration was written though another workflow held the refresh lock")
	}
}
