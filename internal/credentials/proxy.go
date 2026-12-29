// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials

import (
	"cmp"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// The variables Go's own transport reads its https proxy, and the hosts it
// sends around it, from, upper case first: net/http's ProxyFromEnvironment.
const (
	proxyVariable        = "HTTPS_PROXY"
	proxyVariableLower   = "https_proxy"
	noProxyVariable      = "NO_PROXY"
	noProxyVariableLower = "no_proxy"
)

// httpsScheme is the scheme of every address a credential goes to off this
// machine, the one an https proxy carries.
const httpsScheme = "https"

// unnamed is the address of a service cfg sends a credential to without
// naming where, an https address with no host, which only * names.
const unnamed = httpsScheme + "://"

// proxy is the proxy Go's transport sends a request with a credential
// through, by the variable it reads first that is set, and its host, without
// the login its address may carry; none where it is unset, set to what Go
// cannot read, which sends nothing, or where NO_PROXY sends every request
// cfg makes with a credential around it.
func (l Lookout) proxy(cfg config.Config) Onlookers {
	name := proxyVariable
	if l.Getenv(name) == "" {
		name = proxyVariableLower
	}

	host, readable := proxyHost(l.Getenv(name))
	if !readable || !l.carriesACredential(cfg) {
		return nil
	}

	return Onlookers{{Watch: WatchProxy, Where: WhereEnvironment, What: "$" + name, At: sanitize.Line(host)}}
}

// proxyHost is the host and port of the proxy value names, read as Go's
// transport reads it, an address with no scheme as http; false for none.
func proxyHost(value string) (string, bool) {
	address, err := url.Parse(value)
	if err != nil || address.Scheme == "" || address.Host == "" {
		address, err = url.Parse("http://" + value)
	}

	if err != nil {
		return "", false
	}

	return address.Host, address.Host != ""
}

// carriesACredential reports that the proxy is sent a request with a
// credential: to an address of cfg's that NO_PROXY does not name.
func (l Lookout) carriesACredential(cfg config.Config) bool {
	noProxy := cmp.Or(l.Getenv(noProxyVariable), l.Getenv(noProxyVariableLower))

	return slices.ContainsFunc(l.credentialed(cfg), func(address string) bool {
		return !bypasses(noProxy, address)
	})
}

// credentialed is every address cfg sends a credential to: its forge's
// API, its Jira, its Confluence, and its messaging service's. An address it does not name,
// the forge's where forge.host is unset or a webhook a keychain keeps, is
// one with no host, which NO_PROXY names only as *.
func (l Lookout) credentialed(cfg config.Config) []string {
	addresses := []string{unnamed + forge.APIHost(cfg.Forge.Host)}
	if cfg.Jira.BaseURL != "" {
		addresses = append(addresses, cfg.Jira.BaseURL)
	}

	if cfg.Confluence.Configured() {
		addresses = append(addresses, cfg.Confluence.BaseURL)
	}

	mode := cfg.Messaging.Mode()
	if mode == config.MessagingUser {
		addresses = append(addresses, l.slackAPI())
	}

	if mode == config.MessagingWebhook {
		addresses = append(addresses, l.webhook(cfg.Messaging))
	}

	return addresses
}

// slackAPI is the address the Slack secrets go to: the one SlackAPIVariable
// names, unless the store ignores it, or else Slack's own.
func (l Lookout) slackAPI() string {
	address := l.Getenv(SlackAPIVariable)
	if address == "" || SlackAPIIgnored(l.Store, address) {
		return messaging.APIBase
	}

	return address
}

// webhook is the webhook settings posts to where the files hold it, and
// where a keychain keeps it, or none holds it, the address with no host: a
// keychain is not read to look for onlookers.
func (l Lookout) webhook(settings config.Messaging) string {
	if l.Store != config.CredentialStoreFiles || settings.WebhookURL == "" {
		return unnamed
	}

	return settings.WebhookURL.Reveal()
}

// bypasses reports that a request to address goes around an https proxy, as
// Go's transport sends it under noProxy, NO_PROXY's value: an address over
// plain http, which an https proxy does not carry, one on this machine, or
// one an entry of noProxy names. An address that cannot be read is one with
// no host.
func bypasses(noProxy, address string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		parsed = &url.URL{Scheme: httpsScheme}
	}

	host := strings.ToLower(parsed.Hostname())
	if parsed.Scheme != httpsScheme || httpx.OnThisMachine(host) {
		return true
	}

	port := cmp.Or(parsed.Port(), "443")

	return slices.ContainsFunc(strings.Split(noProxy, ","), func(entry string) bool {
		return entryNames(strings.ToLower(strings.TrimSpace(entry)), host, port)
	})
}

// entryNames reports that entry, of NO_PROXY's list, names the address at
// host and port, as x/net's httpproxy matches it: * every address, a block
// every IP in it, and anything else as namedAt says.
func entryNames(entry, host, port string) bool {
	if entry == "*" {
		return true
	}

	address := net.ParseIP(host)

	_, block, err := net.ParseCIDR(entry)
	if err == nil {
		return address != nil && block.Contains(address)
	}

	return namedAt(entry, host, port, address)
}

// namedAt reports that entry, an IP or a domain with or without a port,
// names host and port, whose IP address is, or nil: an IP itself, and a
// domain itself and every name under it, or with a leading dot or *. only
// those under it; each with its port alone where it names one. Go also folds
// an international name to ASCII on each side; one written one way here and
// the other there is counted as behind the proxy, the safer mistake.
func namedAt(entry, host, port string, address net.IP) bool {
	named, namedPort, err := net.SplitHostPort(entry)
	if err != nil {
		named, namedPort = entry, ""
	}

	if named == "" || namedPort != "" && namedPort != port {
		return false
	}

	namedIP := net.ParseIP(named)
	if namedIP != nil {
		return namedIP.Equal(address)
	}

	return address == nil && domainNames(named, host)
}

// domainNames reports that domain, a NO_PROXY entry naming no IP, names
// host: itself and every name under it, or with a leading dot or *. only
// the names under it.
func domainNames(domain, host string) bool {
	under, wildcard := strings.CutPrefix(domain, "*.")
	if wildcard {
		domain = "." + under
	}

	if strings.HasPrefix(domain, ".") {
		return strings.HasSuffix(host, domain)
	}

	return host == domain || strings.HasSuffix(host, "."+domain)
}
