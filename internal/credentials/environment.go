// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials

import (
	"cmp"
	"net/url"
	"slices"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/jiracli"
)

// SlackAPIVariable names the environment variable that points every Slack
// Web API request at another address than Slack's own: a fake under test, or
// a proxy. It is never a configuration key: no file sends a Slack token
// anywhere but Slack, and the environment is set by whoever runs workflow.
const SlackAPIVariable = "WORKFLOW_SLACK_API"

// SlackAPIIgnored reports that store leaves address, what SlackAPIVariable
// names, unused, so Slack's own is asked: a keychain's Slack secrets go to
// Slack, or to this machine (a fake under test), alone, so where a keychain
// keeps them, or before a store is looked for, an address set off this
// machine, or none at all, is ignored. The files honor any address; unset is
// nothing to ignore. A map keyed by every store, as Apply's is.
func SlackAPIIgnored(store config.CredentialStore, address string) bool {
	anywhere := map[config.CredentialStore]bool{
		config.CredentialStoreUnknown:       false,
		config.CredentialStoreMacOSKeychain: false,
		config.CredentialStoreSecretService: false,
		config.CredentialStoreFiles:         true,
	}[store]

	return address != "" && !anywhere && !onThisMachine(address)
}

// onThisMachine reports an address whose host only this machine answers to.
func onThisMachine(address string) bool {
	parsed, err := url.Parse(address)

	return err == nil && httpx.OnThisMachine(parsed.Hostname())
}

// InEnvironment is every variable getenv sets that store leaves unread, by
// its name, in order: where a keychain keeps credentials, each forge token
// variable set (forge.TokenVariables), jira-cli's token variable, read only
// where there is no keychain, and SlackAPIVariable naming an address off
// this machine. None where the files keep them, nor where no
// one has looked for a keychain. A map keyed by every store, as Apply's is.
func InEnvironment(store config.CredentialStore, getenv func(string) string) Ignored {
	listedHere := map[config.CredentialStore]bool{
		config.CredentialStoreUnknown:       false,
		config.CredentialStoreMacOSKeychain: true,
		config.CredentialStoreSecretService: true,
		config.CredentialStoreFiles:         false,
	}[store]

	if !listedHere {
		return nil
	}

	var ignored Ignored

	for _, name := range append(forge.TokenVariables(), jiracli.TokenVariable) {
		if getenv(name) != "" {
			ignored = append(ignored, IgnoredSource{Where: WhereEnvironment, What: "$" + name})
		}
	}

	if SlackAPIIgnored(store, getenv(SlackAPIVariable)) {
		ignored = append(ignored, IgnoredSource{Where: WhereEnvironment, What: "$" + SlackAPIVariable})
	}

	slices.SortFunc(ignored, func(a, b IgnoredSource) int { return cmp.Compare(a.What, b.What) })

	return ignored
}

// FromEnvironment is the sources of i in the environment, which a reread of
// the files leaves as they were.
func (i Ignored) FromEnvironment() Ignored {
	var environment Ignored

	for _, source := range i {
		if source.Where == WhereEnvironment {
			environment = append(environment, source)
		}
	}

	return environment
}
