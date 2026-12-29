// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"context"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/httpx"
)

// confluenceService names Confluence's line in both reports.
const confluenceService = "confluence"

// checkConfluence asks Confluence whom the token every command would send
// signs in as, refusing the anonymous user it answers a token it did not
// take. With no confluence.base_url there is no Confluence to ask; with no
// token found, nothing is asked, and where it was looked for is said. The
// line names where the token came from, never what it is.
func checkConfluence(ctx context.Context, doer httpx.Doer, run doctorRun) (credentialLine, error) {
	settings := run.cfg.Confluence
	if !settings.Configured() {
		return credentialUnchecked(confluenceService, "not configured")
	}

	token, source, err := run.env.Process.ConfluenceToken(ctx, settings)
	if err != nil {
		return fromSource(source)(credentialMissing(confluenceService, err.Error()))
	}

	settings.Token = token

	user, err := confluence.New(doer, settings).CurrentUser(ctx)
	if err != nil {
		return fromSource(source)(credentialFailed(confluenceService,
			fmt.Sprintf("%v (token from %s)", err, source), err))
	}

	return fromSource(source)(credentialLine{
		Service: confluenceService,
		Detail:  fmt.Sprintf("authenticates as %s (token from %s)", confluenceIdentity(user), source),
	}, nil)
}

// confluenceIdentity names a Confluence user as setup.Identify names a Jira
// one: by display name and login, or by the login alone where Confluence
// withholds the name.
func confluenceIdentity(user confluence.User) string {
	if user.DisplayName == "" {
		return user.Username
	}

	return user.DisplayName + " (" + user.Username + ")"
}
