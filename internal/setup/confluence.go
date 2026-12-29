// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup

import (
	"context"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
)

// CheckConfluence asks Confluence over doer whom the token in settings signs
// in as, and names them.
func CheckConfluence(ctx context.Context, doer confluence.Doer, settings config.Confluence) (string, error) {
	user, err := confluence.New(doer, settings).CurrentUser(ctx)
	if err != nil {
		return "", fmt.Errorf("checking the token with Confluence: %w", err)
	}

	return IdentifyConfluence(user), nil
}

// IdentifyConfluence names a Confluence user as Identify names a Jira one:
// by display name and login, or by the login alone where Confluence
// withholds the name.
func IdentifyConfluence(user confluence.User) string {
	if user.DisplayName == "" {
		return user.Username
	}

	return user.DisplayName + " (" + user.Username + ")"
}

// withConfluence is settings with the address and token asked for in place
// of its own, or settings as they were when the question was left blank.
func withConfluence(settings, asked config.Confluence) config.Confluence {
	if asked.BaseURL == "" {
		return settings
	}

	settings.BaseURL, settings.Token = asked.BaseURL, asked.Token
	settings.TokenCommand, settings.TokenEnv = "", ""

	return settings
}

// ConfluenceInKeychain is settings with no source of their token, which the
// keychain keeps, as the file a setup writes before the keychain keeps the
// token (KeepSecrets, ConfluenceSecret) holds them.
func ConfluenceInKeychain(settings config.Confluence) config.Confluence {
	settings.Token, settings.TokenCommand, settings.TokenEnv = "", "", ""

	return settings
}
