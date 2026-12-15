// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

// A forge token typed into the web's Settings, where a keychain keeps
// credentials, is kept for the host the repository's remote points at, where
// the forge is reached, though no forge.host names it.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// typedForgeToken is a forge token typed into Settings, and remoteHost the
// host the repository's remote points at.
const (
	typedForgeToken = "typed-forge-token-3333"
	remoteHost      = "github.com"
)

func TestATypedForgeTokenIsKeptForTheRemotesHost(t *testing.T) {
	t.Parallel()

	// Arrange
	homeFile := filepath.Join(t.TempDir(), config.FileName)

	err := os.WriteFile(homeFile, []byte(`{"jira": {"project": "OSS"}}`), config.FileMode)
	if err != nil {
		t.Fatalf("writing the home file: %v", err)
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: homeFile})
	if err != nil {
		t.Fatalf("reading the home file: %v", err)
	}

	var kept []config.TypedSecret

	deps := webserver.Deps{
		KeepSecrets: func(_ context.Context, typed []config.TypedSecret) error {
			kept = typed

			return nil
		},
		Credentials: config.CredentialStoreMacOSKeychain, RemoteHost: remoteHost,
	}
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{Version: webtest.TestVersion})
	edited := cfg.Redacted()
	edited.Forge.Token = typedForgeToken

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, edited))

	// Assert
	want := []config.TypedSecret{{Key: config.KeyForgeToken, Address: remoteHost, Secret: typedForgeToken}}
	if saved.Code != http.StatusOK || !reflect.DeepEqual(kept, want) {
		t.Errorf("status = %d: %s, kept %+v; want 200 and the token kept for github.com", saved.Code,
			saved.Body.String(), kept)
	}

	if written, _ := os.ReadFile(homeFile); strings.Contains(string(written), typedForgeToken) {
		t.Errorf("the home file holds %q; want the token kept out", written)
	}
}
