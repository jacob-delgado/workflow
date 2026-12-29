// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// Watch is how an onlooker comes to see a credential.
type Watch int

const (
	// WatchProxy is a proxy every request with a credential goes through.
	WatchProxy Watch = iota
	// WatchCertificates is a bundle of certificates that decides whom a
	// request with a credential trusts.
	WatchCertificates
	// WatchSlackAddress is an address off this machine the files send the
	// Slack secrets to.
	WatchSlackAddress
	// WatchReadable is a credential every program run as you can read: a key
	// of a file, or a variable.
	WatchReadable
)

// Spelled is watch as doctor's JSON and the web API spell it: proxy,
// certificates, slack_address or readable. A map keyed by every Watch, so
// exhaustive names one added later until it is spelled here.
func (w Watch) Spelled() string {
	return map[Watch]string{
		WatchProxy:        "proxy",
		WatchCertificates: "certificates",
		WatchSlackAddress: "slack_address",
		WatchReadable:     "readable",
	}[w]
}

// Onlooker is someone other than the service a credential is for who can
// see it, or a request carrying it: how it watches, where it is set, what
// sets it, a key of a file or a variable, and what it is at, a proxy's or an
// address's host or a bundle's path, none for a readable credential. It holds
// no credential, and no login a proxy's address carries, so nothing built
// from it can show one.
type Onlooker struct {
	Watch Watch
	Where Where
	What  string
	At    string
}

// Onlookers is every onlooker of a directory: the proxy, the certificates,
// the Slack address, then each readable credential by where it is and what
// it is.
type Onlookers []Onlooker

// The variables crypto/x509's loadSystemRoots reads a bundle of
// certificates from, which workflow's requests honor.
const (
	certFileVariable = "SSL_CERT_FILE"
	certDirVariable  = "SSL_CERT_DIR"
)

// Lookout is where the onlookers of a directory's credentials are looked
// for: where the credentials are kept, Store; the environment the run was
// given, Getenv, which Store must not be Unknown without; and the operating
// system it runs on, GOOS, which decides whether a bundle of certificates a
// variable names is trusted. A surface keeps it so a hand edit of the files
// is looked at again.
type Lookout struct {
	Store  config.CredentialStore
	Getenv func(string) string
	GOOS   string
}

// Onlookers is every onlooker of the credentials cfg names: a proxy and a
// bundle of certificates wherever a credential is sent; where the files keep
// them, an address off this machine the Slack secrets go to, and every
// credential the files and the environment hold, which any program run as
// you can read. In order: by how each watches, then where it is, then what it
// is, each once. None where no one has looked for a keychain, since no
// credential is read there.
func (l Lookout) Onlookers(cfg config.Config) Onlookers {
	if l.Store == config.CredentialStoreUnknown {
		return nil
	}

	onlookers := append(l.proxy(cfg), l.certificates()...)
	if l.Store == config.CredentialStoreFiles {
		onlookers = append(onlookers, l.slackAddress(cfg)...)
		onlookers = append(onlookers, readableVariables(cfg, l.Getenv)...)
		onlookers = append(onlookers, readableIn(cfg)...)
	}

	slices.SortFunc(onlookers, func(a, b Onlooker) int {
		return cmp.Or(cmp.Compare(a.Watch, b.Watch), cmp.Compare(a.Where, b.Where), cmp.Compare(a.What, b.What))
	})

	return slices.Compact(onlookers)
}

// certificates is each bundle of certificates Go's transport trusts in
// place of, or beside, the system's, by its variable and its path: even the
// system's own, since whoever can change what the variable names decides
// whom a credential is sent to. None where Go ignores the variables.
func (l Lookout) certificates() Onlookers {
	if l.platformOverridesCertificates() {
		return nil
	}

	var bundles Onlookers

	for _, name := range []string{certFileVariable, certDirVariable} {
		path := l.Getenv(name)
		if path != "" {
			bundles = append(bundles, Onlooker{
				Watch: WatchCertificates, Where: WhereEnvironment, What: "$" + name, At: sanitize.Line(path),
			})
		}
	}

	return bundles
}

// platformOverridesCertificates reports that Go asks the operating system
// whom to trust whatever the variables name: on macOS and Windows, under a
// GODEBUG whose last x509sslcertoverrideplatform setting is 0. Linux has no
// trust store of its own to ask.
func (l Lookout) platformOverridesCertificates() bool {
	asksPlatform := []string{"darwin", "ios", "windows"}
	if !slices.Contains(asksPlatform, l.GOOS) {
		return false
	}

	override := ""

	for setting := range strings.SplitSeq(l.Getenv("GODEBUG"), ",") {
		value, found := strings.CutPrefix(setting, "x509sslcertoverrideplatform=")
		if found {
			override = value
		}
	}

	return override == "0"
}

// slackAddress is the address SlackAPIVariable names, by its host, where it
// is an https address off this machine and cfg posts to Slack with a user
// token, whose secrets the files send there; none where it is unset, on
// this machine, or one the wiring refuses, plain http or naming no host,
// which is sent nothing, nor where cfg holds no Slack secret to send.
func (l Lookout) slackAddress(cfg config.Config) Onlookers {
	if cfg.Messaging.Mode() != config.MessagingUser {
		return nil
	}

	address, err := url.Parse(l.Getenv(SlackAPIVariable))
	if err != nil || address.Scheme != httpsScheme || address.Host == "" || httpx.OnThisMachine(address.Hostname()) {
		return nil
	}

	return Onlookers{{
		Watch: WatchSlackAddress, Where: WhereEnvironment, What: "$" + SlackAPIVariable, At: sanitize.Line(address.Host),
	}}
}

// readableIn is every credential the files cfg was read from hold: the keys
// that hold a credential's value, not those that name where one is read
// from. Every program run as you can read them where the files keep
// credentials.
func readableIn(cfg config.Config) Onlookers {
	readable := make(Onlookers, 0, len(cfg.Held))

	for _, held := range listed(cfg) {
		if !slices.Contains(tokenSources(), held.What) {
			readable = append(readable, Onlooker{Watch: WatchReadable, Where: held.Where, What: held.What})
		}
	}

	return readable
}

// tokenSources are the keys naming where a token is read from, not a
// token: a program to run and a variable to read, for Jira and Confluence.
func tokenSources() []string {
	return []string{
		config.KeyJiraTokenEnv, config.KeyJiraTokenCommand, config.KeyConfluenceTokenEnv,
		config.KeyConfluenceTokenCommand,
	}
}

// readableVariables is every variable getenv sets that the files have a
// credential read from: each forge token variable, and the ones
// jira.token_env and confluence.token_env name.
func readableVariables(cfg config.Config, getenv func(string) string) Onlookers {
	var readable Onlookers

	for _, name := range append(forge.TokenVariables(), cfg.Jira.TokenEnv, cfg.Confluence.TokenEnv) {
		if name != "" && getenv(name) != "" {
			readable = append(readable, Onlooker{Watch: WatchReadable, Where: WhereEnvironment, What: "$" + name})
		}
	}

	return readable
}

// Sentence is the onlooker in a person's words: what it is and what it
// sees, as Seen says, and what to do about it, as Fix says.
func (o Onlooker) Sentence(path, home string) string {
	return o.Seen(path, home) + " " + o.Fix()
}

// Seen is the onlooker as Named names it and what it sees, a sentence of its
// own: a readable credential's name is its subject, and any other's stands
// beside it, set off by commas.
func (o Onlooker) Seen(path, home string) string {
	joint := ", "
	if o.Watch == WatchReadable {
		joint = " "
	}

	return o.Named(path, home) + joint + o.sees()
}

// Named is the onlooker in a few words, free of control characters: the
// variable that sets it and what it is at, or a readable credential's key
// in its Place.
func (o Onlooker) Named(path, home string) string {
	what := sanitize.Line(o.What)

	return map[Watch]func() string{
		WatchProxy:        func() string { return what + ", the proxy " + o.At },
		WatchCertificates: func() string { return what + ", the certificates at " + o.At },
		WatchSlackAddress: func() string { return what + ", the Slack address " + o.At },
		WatchReadable:     func() string { return what + " in " + o.Where.Place(path, home) },
	}[o.Watch]()
}

// Fix is what to do about the onlooker, a sentence of its own, which every
// surface that lists it gives beside it.
func (o Onlooker) Fix() string {
	return map[Watch]string{
		WatchProxy: "Unset it, or name each service's host in NO_PROXY, with forge.host set to the forge's, " +
			"unless you trust that proxy.",
		WatchCertificates: "Unset it to trust the system's own certificates, unless you chose these.",
		WatchSlackAddress: "Point it at this machine, or unset it.",
		WatchReadable: "workflow keeps credentials in a keychain where it finds one; with none here, " +
			"run a program you do not trust as another user, or in a container.",
	}[o.Watch]
}

// sees is what the onlooker sees, the end of the sentence Seen begins.
func (o Onlooker) sees() string {
	return map[Watch]string{
		WatchProxy: "carries each request workflow sends with a credential to a host NO_PROXY does not name, " +
			"and can read the credential where this machine trusts a certificate the proxy holds.",
		WatchCertificates: "decides whom workflow trusts with a credential: whoever holds the key to one of " +
			"them, or can change them, can read every request that carries one.",
		WatchSlackAddress: "is sent the Slack secrets the files keep, off this machine.",
		WatchReadable:     "can be read by every program you run as yourself, an agent among them.",
	}[o.Watch]
}
