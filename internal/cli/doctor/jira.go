// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"context"
	"fmt"
	"slices"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// jiraLookup is Jira's token as every command finds it, looked for once so
// the configuration's review and the Jira check judge by the same one: the
// settings Jira's requests are sent with, the token and the login beside it
// among them, where it came from, and why there is none. Its zero value is no
// look made.
type jiraLookup struct {
	settings config.Jira
	origin   credentials.Origin
	err      error
}

// lookUpJira finds Jira's token for run where doctor looks for one: online, for any
// Jira, which its check asks with it; offline only where the files keep
// credentials and set no source of a token of workflow's own, so the look
// reads jira-cli's configuration, its variable and its .netrc alone, and no
// keychain item or program. Offline under a keychain, no item is read, and
// the review takes workflow's own item to be kept, as it always has.
func lookUpJira(ctx context.Context, run doctorRun) jiraLookup {
	settings := run.cfg.Jira
	if !settings.Configured() || !run.online && !unkeptAndUnset(settings, run.store) {
		return jiraLookup{}
	}

	sent, origin, err := run.env.Process.JiraCredential(ctx, settings)

	return jiraLookup{settings: sent, origin: origin, err: err}
}

// unkeptAndUnset reports settings naming no source of a Jira token where
// store keeps credentials in the files.
func unkeptAndUnset(settings config.Jira, store config.CredentialStore) bool {
	return store == config.CredentialStoreFiles && settings.AuthMode() == config.AuthNone
}

// found reports a token found to send.
func (lookup jiraLookup) found() bool {
	return lookup.err == nil && lookup.settings.Token != ""
}

// authMode is how Jira's requests sign in, as doctor names it: as the token
// found is sent, jira-cli's beside its own login, where the look found one;
// else as settings say where store keeps credentials.
func (lookup jiraLookup) authMode(settings config.Jira, store config.CredentialStore) config.AuthMode {
	if lookup.found() {
		return lookup.settings.AuthMode()
	}

	return settings.AuthModeUnder(store)
}

// missing is the fields missing of missing that are still missing once the
// look is counted: Jira's token is not, where the look found one, jira-cli's
// in its place.
func (lookup jiraLookup) missing(missing []string) []string {
	if !lookup.found() {
		return missing
	}

	return slices.DeleteFunc(missing, func(key string) bool { return key == config.KeyJiraToken })
}

// checkJira asks Jira who the token the look found, the one every command
// would send, workflow's own or jira-cli's, authenticates as, carrying the
// jira.headers values every command's requests carry. With no jira.base_url
// there is no Jira to ask: the forge's issues are the tracker, and the
// forge's own check covers them. Doctor asks only of a configuration that
// loaded, and loading refuses any jira.base_url the client would.
func checkJira(
	ctx context.Context, doer jira.Doer, process wiring.Environment, lookup jiraLookup,
) (credentialLine, error) {
	if !lookup.settings.Configured() {
		return credentialUnchecked("jira", "not configured — the forge's issues are the tracker")
	}

	settings, source := lookup.settings, lookup.origin
	if lookup.err != nil {
		return fromSource(source)(credentialMissing("jira", lookup.err.Error()))
	}

	var err error

	settings.Headers, err = process.HeadersSent(ctx, settings)
	if err != nil {
		return fromSource(source)(credentialMissing("jira", err.Error()))
	}

	user, err := jira.New(doer, settings).Myself(ctx)
	if err != nil {
		return fromSource(source)(credentialFailed("jira", fmt.Sprintf("%v (token from %s)", err, source), err))
	}

	return fromSource(source)(credentialLine{
		Service: "jira", Detail: fmt.Sprintf("authenticates as %s (token from %s)", setup.Identify(user), source),
	}, nil)
}

// fromSource is a check's line and outcome with the line naming source, as
// doctor --json spells it, as the place its token came from.
func fromSource(source credentials.Origin) func(credentialLine, error) (credentialLine, error) {
	return func(line credentialLine, err error) (credentialLine, error) {
		line.Source = source.Source.Spelled()

		return line, err
	}
}
