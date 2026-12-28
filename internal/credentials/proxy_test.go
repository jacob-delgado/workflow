// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"maps"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// The services every NO_PROXY case sends a credential to, but where a case
// says otherwise.
const (
	// noProxyName is the variable Go's transport reads the hosts it sends
	// around the proxy from.
	noProxyName = "NO_PROXY"
	// bypassedJira is the Jira the cases send its token to.
	bypassedJira = "https://jira.example.com"
	// bypassedForge is the forge the cases name, whose API is api.github.com.
	bypassedForge = "github.com"
	// bothNamed is a NO_PROXY naming the Jira and the forge.
	bothNamed = "jira.example.com,github.com"
	// teamsWebhook is a webhook kept by its name.
	teamsWebhook = "standup"
)

// servicesAt is a configuration sending a credential to the Jira at jira
// and the forge at forge, with messaging as it is set.
func servicesAt(jira, forge string, messaging config.Messaging) config.Config {
	return config.Config{Jira: config.Jira{BaseURL: jira}, Forge: config.Forge{Host: forge}, Messaging: messaging}
}

// bothServices is the Jira and the forge every case sends a credential to,
// with messaging as it is set.
func bothServices(messaging config.Messaging) config.Config {
	return servicesAt(bypassedJira, bypassedForge, messaging)
}

// proxied reports that the proxy HTTPS_PROXY names is an onlooker of cfg
// where store keeps its credentials, under noProxy, set as NO_PROXY, and
// the other variables set.
func proxied(cfg config.Config, store config.CredentialStore, noProxy string, variables map[string]string) bool {
	set := map[string]string{proxyName: proxyHost + ":3128", noProxyName: noProxy}
	maps.Copy(set, variables)

	for _, onlooker := range onlookersOf(cfg, store, environment(set)) {
		if onlooker.Watch == credentials.WatchProxy {
			return true
		}
	}

	return false
}

func TestNoProxyIsReadAsGosTransportReadsIt(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		noProxy string
		want    bool
	}{
		"with nothing set":              {want: true},
		"naming everything":             {noProxy: "*"},
		"naming each host":              {noProxy: bothNamed},
		"naming the forge's API host":   {noProxy: "jira.example.com,api.github.com"},
		"naming the Jira alone":         {noProxy: "jira.example.com", want: true},
		"by a leading dot":              {noProxy: ".example.com,.github.com"},
		"by a wildcard, in any case":    {noProxy: " *.EXAMPLE.com , *.github.com"},
		"by a dot naming no name under": {noProxy: ".jira.example.com,github.com", want: true},
		"with the port sent to":         {noProxy: "jira.example.com:443,github.com:443"},
		"with another port":             {noProxy: "jira.example.com:8443,github.com", want: true},
		"with a port alone":             {noProxy: ":443,github.com", want: true},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := proxied(bothServices(config.Messaging{}), config.CredentialStoreFiles, given.noProxy, nil)

			// Assert
			if got != given.want {
				t.Errorf("under NO_PROXY=%s the proxy is an onlooker: %t, want %t", given.noProxy, got, given.want)
			}
		})
	}
}

func TestNoProxyIsReadInEitherCaseUpperFirst(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		upper, lower string
		want         bool
	}{
		"in lower case":                   {lower: "*"},
		"in upper case before lower case": {upper: "jira.example.com", lower: "*", want: true},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := proxied(bothServices(config.Messaging{}), config.CredentialStoreFiles, given.upper,
				map[string]string{"no_proxy": given.lower})

			// Assert
			if got != given.want {
				t.Errorf("under NO_PROXY=%s and no_proxy=%s the proxy is an onlooker: %t, want %t",
					given.upper, given.lower, got, given.want)
			}
		})
	}
}

func TestNoProxyNamesAnAddressByItsIP(t *testing.T) {
	t.Parallel()

	byIP := servicesAt("https://10.1.2.3", bypassedForge, config.Messaging{})
	byName := bothServices(config.Messaging{})
	cases := map[string]struct {
		cfg     config.Config
		noProxy string
		want    bool
	}{
		"in a block":             {cfg: byIP, noProxy: "10.0.0.0/8,github.com"},
		"outside a block":        {cfg: byIP, noProxy: "192.168.0.0/16,github.com", want: true},
		"itself":                 {cfg: byIP, noProxy: "10.1.2.3,github.com"},
		"with the port sent to":  {cfg: byIP, noProxy: "10.1.2.3:443,github.com"},
		"with another port":      {cfg: byIP, noProxy: "10.1.2.3:8443,github.com", want: true},
		"another address":        {cfg: byIP, noProxy: "10.1.2.4,github.com", want: true},
		"as a domain":            {cfg: byIP, noProxy: "2.3,github.com", want: true},
		"a block, not a name":    {cfg: byName, noProxy: "10.0.0.0/8,github.com", want: true},
		"an address, not a name": {cfg: byName, noProxy: "10.1.2.3,github.com", want: true},
		"on this machine, by IP": {
			cfg: servicesAt("https://127.0.0.1:8443", bypassedForge, config.Messaging{}), noProxy: bypassedForge,
		},
		"on this machine, by name": {
			cfg: servicesAt("https://localhost:8443", bypassedForge, config.Messaging{}), noProxy: bypassedForge,
		},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := proxied(given.cfg, config.CredentialStoreFiles, given.noProxy, nil)

			// Assert
			if got != given.want {
				t.Errorf("under NO_PROXY=%s the proxy is an onlooker: %t, want %t", given.noProxy, got, given.want)
			}
		})
	}
}

func TestAHostNoOneNamedIsBehindTheProxyUnlessNoProxyNamesEverything(t *testing.T) {
	t.Parallel()

	webhook := config.Messaging{Kind: config.KindTeams, WebhookURL: "https://hooks.example.org/webhook/a1b2"}
	named := config.Messaging{Kind: config.KindTeams, Webhook: teamsWebhook}
	noForgeHost := servicesAt(bypassedJira, "", config.Messaging{})
	cases := map[string]struct {
		cfg     config.Config
		store   config.CredentialStore
		noProxy string
		want    bool
	}{
		"a forge with no forge.host":          {cfg: noForgeHost, noProxy: bothNamed, want: true},
		"a forge with no forge.host, under *": {cfg: noForgeHost, noProxy: "*"},
		"Slack, not named":                    {cfg: bothServices(slackUser().Messaging), noProxy: bothNamed, want: true},
		"Slack, named":                        {cfg: bothServices(slackUser().Messaging), noProxy: bothNamed + ",slack.com"},
		"a webhook the files hold, named":     {cfg: bothServices(webhook), noProxy: bothNamed + ",hooks.example.org"},
		"a webhook the files hold, not named": {cfg: bothServices(webhook), noProxy: bothNamed, want: true},
		"a webhook over plain http, which HTTPS_PROXY does not carry": {
			cfg:     bothServices(config.Messaging{Kind: config.KindTeams, WebhookURL: "http://hooks.example.org/a1b2"}),
			noProxy: bothNamed,
		},
		"a webhook that cannot be read": {
			cfg:     bothServices(config.Messaging{Kind: config.KindTeams, WebhookURL: "https://hooks.example.org/%zz"}),
			noProxy: bothNamed + ",hooks.example.org", want: true,
		},
		"a webhook the files name, not hold": {
			cfg: bothServices(named), noProxy: bothNamed + ",hooks.example.org", want: true,
		},
		"a webhook a keychain keeps": {
			cfg: bothServices(named), store: config.CredentialStoreSecretService,
			noProxy: bothNamed + ",hooks.example.org", want: true,
		},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			store := given.store
			if store == config.CredentialStoreUnknown {
				store = config.CredentialStoreFiles
			}

			// Act
			got := proxied(given.cfg, store, given.noProxy, nil)

			// Assert
			if got != given.want {
				t.Errorf("under NO_PROXY=%s the proxy is an onlooker: %t, want %t", given.noProxy, got, given.want)
			}
		})
	}
}

func TestTheFilesSlackAddressIsWhereNoProxyMustNameSlack(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		store config.CredentialStore
		want  bool
	}{
		"where the files honor it":    {store: config.CredentialStoreFiles},
		"where a keychain ignores it": {store: config.CredentialStoreMacOSKeychain, want: true},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			variables := map[string]string{credentials.SlackAPIVariable: slackElsewhere}

			// Act
			got := proxied(bothServices(slackUser().Messaging), given.store, bothNamed+",slack-proxy.example.com",
				variables)

			// Assert
			if got != given.want {
				t.Errorf("with Slack at %s the proxy is an onlooker: %t, want %t", slackElsewhere, got, given.want)
			}
		})
	}
}
