// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package config owns the workflow configuration file, which holds the
// credentials for the services workflow talks to.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"

	"github.com/jacob-delgado/workflow/internal/httpx"
)

// FileName is the configuration file's name in both search locations.
const FileName = ".workflow.json"

// Guidance shown wherever a configuration is missing, so the first steps read
// the same on every surface.
const (
	// NoConfigHeadline says no configuration was found.
	NoConfigHeadline = "No " + FileName + " found."
	// InitStep names the command that writes a starting configuration.
	InitStep = "Create one with `workflow config init`."
	// DoctorStep names the command that checks it.
	DoctorStep = "Then run `workflow doctor` to see what is still missing."
)

// notSet is how an empty setting is shown: as something a reader can act on,
// rather than as a blank.
const notSet = "(not set)"

// FileMode is the permission a configuration file is written with. It holds API
// tokens, so nobody but the owner may read it.
const FileMode os.FileMode = 0o600

// Errors returned by this package. Callers distinguish them with errors.Is.
var (
	// ErrNotFound reports that no configuration file exists in either location.
	ErrNotFound = errors.New("no " + FileName + " found")
	// ErrInvalid reports a file that exists but could not be understood.
	ErrInvalid = errors.New("invalid " + FileName)
	// ErrUnknownVersion reports a file naming a format version this build does
	// not know how to read.
	ErrUnknownVersion = errors.New("unknown configuration version")
	// ErrInvalidBaseURL reports a jira.base_url that is not an absolute https
	// URL, or an http one to this machine.
	ErrInvalidBaseURL = errors.New("jira.base_url is not an absolute https URL, or http to this machine")
	// ErrCredentialInBaseURL reports userinfo embedded in jira.base_url.
	ErrCredentialInBaseURL = errors.New("jira.base_url carries a username and password")
	// ErrSameName reports two names a map holds apart that are matched as one:
	// two jira.headers equal but for case, or two branch.prefixes types.
	ErrSameName = errors.New("two names that are matched as one")
	// ErrUnknownForgeKind reports a forge.kind that names neither forge.
	ErrUnknownForgeKind = errors.New("forge.kind is not github or gitlab")
)

// Jira describes how to reach an on-premises Jira instance.
type Jira struct {
	// BaseURL is the root of the Jira instance, e.g. https://jira.example.com.
	BaseURL string `json:"base_url"`
	// Token is a personal access token. Leave it empty to take the token from
	// TokenCommand or TokenEnv instead, so the file holds no secret. Where a
	// keychain keeps credentials, none of the three is read: the token is the
	// keychain item keychain.JiraToken names for BaseURL alone.
	Token Secret `json:"token"`
	// TokenCommand is a program that prints the token, such as
	// "pass show jira/token"; TokenEnv is an environment variable that holds it.
	// Only the home directory's file may set either.
	TokenCommand string `json:"token_command"`
	TokenEnv     string `json:"token_env"`
	// User is optional. Leave it empty for token (Bearer) authentication; set it
	// to authenticate with HTTP Basic instead.
	User string `json:"user"`
	// Headers are extra HTTP headers sent with every Jira request, added after
	// the token, for a Jira reached through a proxy that wants one of its own —
	// an SSO gateway checking a header, say. A value may be a secret, so each
	// is a Secret, masked wherever the configuration is shown.
	Headers map[string]Secret `json:"headers"`
	// Views are named issue lists the pane can move between, each a label and its
	// JQL. Empty keeps the one built-in list: open issues assigned to you.
	Views []JiraView `json:"views"`
	// Project is the Jira project key, such as "PROJ". When set, only a branch
	// naming a key in that project is read as an issue, so a name like
	// fix/UTF-8-decoding is not mistaken for one. Empty falls back to a looser
	// guard that rejects common technical tokens (UTF, SHA, CVE) by shape alone.
	Project string `json:"project"`
	// MarkdownComments rewrites a comment written in Markdown as the wiki markup
	// Jira renders before posting it, so headings, emphasis, code and links come
	// out formatted rather than literal. On by default; false posts a comment
	// unchanged, for one already written in wiki markup.
	MarkdownComments bool `json:"markdown_comments"`
	// ReviewStatus is the status an issue moves to once its pull request is open,
	// e.g. "In Review". Opening a pull request offers the change to this status by
	// name — "in review" and "in progress" share a category, so the loop cannot
	// pick it out on its own. Empty makes no offer.
	ReviewStatus string `json:"review_status"`
	// AddressFromHome reports that BaseURL is the one the home directory's
	// file sets, as a read of the files finds it: false where a repository's
	// file sets another, and for a configuration not read from the files. A
	// credential workflow did not keep for this address itself, jira-cli's,
	// is sent only where it holds, so a repository never chooses where one
	// goes.
	AddressFromHome bool `json:"-"`
}

// Messaging describes how workflow posts team updates. Kind picks the service;
// Slack alone offers two transports, of which a configuration sets up exactly
// one — a rotating user token, which posts as you anywhere you can post and
// reports back what it posted, or an incoming webhook fixed to one channel —
// while Teams, Discord and a plain webhook post over an incoming webhook only.
type Messaging struct {
	// Kind is the service posts go to: "slack" (the default when empty),
	// "teams", "discord", or a plain "webhook". It decides the body and the link
	// markup the notifier sends.
	Kind MessagingKind `json:"kind"`
	// ClientID is the Slack app's client ID, which a rotating user token is
	// logged in and refreshed with. It is no secret: the app has PKCE on, so
	// it has no client secret workflow keeps; `workflow slack login` writes
	// it.
	ClientID string `json:"client_id"`
	// RefreshToken, AccessToken and ExpiresAt are the Slack user token's
	// rotating credentials when this file is where they are kept, where there
	// is no keychain. workflow rewrites all three after every refresh. The
	// access token starts "xoxe.xoxp-", the refresh token "xoxe-1-"; ExpiresAt
	// is RFC 3339 UTC.
	RefreshToken Secret `json:"refresh_token"`
	AccessToken  Secret `json:"access_token"`
	ExpiresAt    string `json:"expires_at"`
	// WebhookURL is an incoming webhook. It is a credential in its own right —
	// anyone holding it can post to that channel — so it is masked wherever a
	// token would be.
	WebhookURL Secret `json:"webhook_url"`
	// Webhook names the incoming webhook a keychain keeps, in its item
	// workflow-webhook <name>, where there is one; WebhookURL is read there
	// no longer. It is no secret, a name, so a repository's file may name
	// another of the webhooks you keep.
	Webhook string `json:"webhook"`
	// Channel is the channel updates are posted to, e.g. "#dev-workflow". It
	// applies to a Slack user token only; a webhook carries its own channel.
	Channel string `json:"channel"`
	// Channels are further channels a user-token post may be routed to at post
	// time, for a change that concerns another team. The default Channel is
	// always available too.
	Channels []string `json:"channels"`
	// Announcement shapes the Slack review message from named placeholders —
	// {author}, {noun}, {title}, {url}, {key}, {summary}, {issue_url}. Empty, or
	// any non-Slack kind, uses the built-in message. Substituted values are
	// always escaped.
	Announcement string `json:"announcement"`
	// AutoAnnounce arms the announcement of a pull request the terminal or
	// --web opens, to post once its CI passes. On by default; false arms
	// nothing, as a repository with no CI may want, while asking to announce
	// once CI passes still waits.
	AutoAnnounce bool `json:"auto_announce"`
}

// Forge describes the Git forge credential — which workflow usually does not
// need to hold at all.
type Forge struct {
	// Kind is "github" or "gitlab", and is needed only for an on-premises host
	// whose name says neither — a GitHub Enterprise Server and a self-managed
	// GitLab look identical from a git remote, and their APIs differ.
	Kind string `json:"kind"`
	// Host is the host Kind and Token were written for, such as
	// git.example.com.
	Host string `json:"host"`
	// Token is a GitHub or GitLab personal access token, consulted only when
	// neither the environment nor gh supplies one, and only where no keychain
	// keeps credentials.
	//
	// It is deliberately absent from Missing(). Reporting it as missing would
	// fail `workflow doctor` for everyone correctly relying on `gh auth login`,
	// which is the common case and the one worth encouraging.
	Token Secret `json:"token"`
	// CLI routes forge API calls through the forge's own command-line tool — gh
	// for GitHub, glab for GitLab — instead of over HTTP directly, so the login
	// those tools already hold carries the request, even where a token is
	// found. This is what reaches a forge behind an SSO gateway a bare token
	// cannot. It falls back to HTTP when the tool is not installed. Off, the
	// tool still carries the calls where no token is found.
	CLI bool `json:"cli"`
}

// CurrentVersion is the configuration format version this build writes and
// reads. A file may leave it out — an unversioned file is read as the current
// version — but a file that names a version this build does not know is refused
// rather than half-read against a format it was not written for.
const CurrentVersion = "1"

// Config is the whole configuration file.
type Config struct {
	// Version is the file format's version; empty means the current one. It is
	// first so `config init` writes it at the top of the file.
	Version     string      `json:"version"`
	Jira        Jira        `json:"jira"`
	Confluence  Confluence  `json:"confluence"`
	Messaging   Messaging   `json:"messaging"`
	Forge       Forge       `json:"forge"`
	UI          UI          `json:"ui"`
	Timing      Timing      `json:"timing"`
	Branch      Branch      `json:"branch"`
	Commit      Commit      `json:"commit"`
	PullRequest PullRequest `json:"pull_request"`
	Store       Store       `json:"store"`
	Taskwarrior Taskwarrior `json:"taskwarrior"`
	Issues      Issues      `json:"issues"`
	// Path is the file a save of this configuration writes: the repository's
	// file when there is one, otherwise the home directory's. It is not part of
	// the file format.
	Path string `json:"-"`
	// Files are the files this configuration was read from, the repository's
	// layered over the home directory's. Not part of the file format either.
	Files Files `json:"-"`
	// Held is every source of a credential the files set, by file and key,
	// never its value: what credentials.Apply refuses, or ignores where a
	// keychain keeps credentials. A repository's own jira.token_env and
	// jira.token_command are held and never merged.
	Held []HeldCredential `json:"-"`
}

// Default is the configuration before any file is read: every setting that has
// a default holds it. A file is decoded over it, so a setting the file leaves out
// keeps its default — which a bool cannot do by itself, since its zero value is
// false.
//
// Every error path returns it as well. The interface still opens without a
// configuration, to say what is wrong, and it should open working normally.
func Default() Config {
	return Config{
		Version:   CurrentVersion,
		Jira:      Jira{BaseURL: "", Token: "", User: "", MarkdownComments: true},
		Messaging: Messaging{ClientID: "", WebhookURL: "", Channel: "", AutoAnnounce: true},
		Forge:     Forge{Kind: "", Host: "", Token: ""},
		UI:        UI{Mouse: true, ASCII: false},
		Path:      "",
	}
}

// Template is the starting configuration `workflow config init` writes.
func Template() Config {
	return Config{
		Version: CurrentVersion,
		Jira: Jira{
			BaseURL:          "https://jira.example.com",
			Token:            "",
			User:             "",
			MarkdownComments: true,
		},
		Messaging: Messaging{
			Kind:         KindSlack,
			ClientID:     "",
			WebhookURL:   "",
			Channel:      "#dev-workflow",
			AutoAnnounce: true,
		},
		Forge: Forge{Kind: "", Host: "", Token: ""},
		UI:    UI{Mouse: true, ASCII: false},
		Path:  "",
	}
}

// Configured reports that a Jira instance is set as the issue tracker, by its
// base URL. When it is not, the forge's own issues back the Issues pane instead.
func (j Jira) Configured() bool {
	return j.BaseURL != ""
}

// AuthMode reports how requests to this Jira instance authenticate.
func (j Jira) AuthMode() AuthMode {
	if !j.hasToken() {
		return AuthNone
	}

	return j.withToken()
}

// AuthModeUnder is how requests to this Jira authenticate where store keeps
// credentials: a keychain keeps a token for every Jira address, read at
// first use, so a Jira there authenticates with one; the files authenticate
// as AuthMode says; and a store not yet looked for gives none. A map keyed by
// every store, as credentials.Apply's is.
func (j Jira) AuthModeUnder(store CredentialStore) AuthMode {
	return map[CredentialStore]func(Jira) AuthMode{
		CredentialStoreUnknown:       func(Jira) AuthMode { return AuthNone },
		CredentialStoreMacOSKeychain: Jira.inKeychain,
		CredentialStoreSecretService: Jira.inKeychain,
		CredentialStoreFiles:         Jira.AuthMode,
	}[store](j)
}

// inKeychain is how requests authenticate where a keychain keeps the token:
// with one wherever there is a Jira to send it to.
func (j Jira) inKeychain() AuthMode {
	if !j.Configured() {
		return AuthNone
	}

	return j.withToken()
}

// withToken is how requests authenticate with a token: HTTP Basic beside a
// user, Bearer alone.
func (j Jira) withToken() AuthMode {
	if j.User != "" {
		return AuthBasic
	}

	return AuthBearer
}

// hasToken reports that a token is configured — in the file, or from a
// command or an environment variable resolved at runtime.
func (j Jira) hasToken() bool {
	return j.Token != "" || j.TokenCommand != "" || j.TokenEnv != ""
}

// Service names the messaging service posts go to, for display.
func (m Messaging) Service() string {
	return m.Kind.Service()
}

// Mode reports how this configuration posts. Parse refuses a Slack block that
// sets up both a user token and a webhook, and a user token on any other kind,
// so at most one transport is ever set up.
func (m Messaging) Mode() MessagingMode {
	if m.Kind.webhookOnly() {
		if m.hasWebhook() {
			return MessagingWebhook
		}

		return MessagingNone
	}

	switch {
	case m.hasUserToken():
		return MessagingUser
	case m.hasWebhook():
		return MessagingWebhook
	default:
		return MessagingNone
	}
}

// Target describes where messages go, for display.
//
// It never returns the webhook URL. That URL is itself the credential, so even
// a masked form has no business in output people are invited to paste into bug
// reports.
func (m Messaging) Target() string {
	channel := m.Channel
	if channel == "" {
		channel = "(no channel set)"
	}

	return map[MessagingMode]string{
		MessagingUser:    channel,
		MessagingWebhook: "the channel its webhook is bound to",
		MessagingNone:    notSet,
	}[m.Mode()]
}

// ChannelChoices are the channels a user-token post can be sent to: the default
// channel first, then the alternates, without duplicates or blanks. A webhook
// carries its own channel and offers none.
func (m Messaging) ChannelChoices() []string {
	if m.Mode() != MessagingUser {
		return nil
	}

	var choices []string

	for _, channel := range append([]string{m.Channel}, m.Channels...) {
		if channel != "" && !slices.Contains(choices, channel) {
			choices = append(choices, channel)
		}
	}

	return choices
}

// HoldsUserTokenSecrets reports that this file keeps the user token's rotating
// credentials — either token — which makes the file, not the keychain, where
// they are read and written.
func (m Messaging) HoldsUserTokenSecrets() bool {
	return m.RefreshToken != "" || m.AccessToken != ""
}

// hasWebhook reports a webhook set up: its URL in this file, or the name of
// one a keychain keeps.
func (m Messaging) hasWebhook() bool {
	return m.WebhookURL != "" || m.Webhook != ""
}

// hasUserToken reports that a Slack user token is set up: its app named, or any
// of its rotating credentials held in this file.
func (m Messaging) hasUserToken() bool {
	return m.ClientID != "" || m.HoldsUserTokenSecrets()
}

// Problems reports settings that load but are unwise — a webhook sent over
// plain http — as opposed to Missing, which reports what is still empty. A
// configuration can be complete and still not work, so doctor should say
// which values are bad rather than call such a file all clear; a value that
// can never work is refused when the file loads instead.
func (c Config) Problems() []string {
	var problems []string

	if hook := c.Messaging.WebhookURL; hook != "" && !secureURL(hook.Reveal()) {
		problems = append(problems, "messaging.webhook_url is not an https URL")
	}

	return problems
}

// CheckBaseURL reports whether raw can be jira.base_url: an absolute https URL
// with a host, or an http one to this machine, since every request carries the
// token and every jira.headers value; and with no username or password, which
// net/http would turn into an Authorization header competing with the
// configured token. The error never quotes raw, which may carry that password.
func CheckBaseURL(raw string) error {
	return checkAddress(raw, addressRefusals{invalid: ErrInvalidBaseURL, login: ErrCredentialInBaseURL, query: false})
}

// addressRefusals are the errors an address a credential is sent to is
// refused with, each naming the key that sets it: one that is no usable
// address, and one that carries a login; and whether a query or a fragment
// makes it no usable address, as for an address requests are built under
// as a URL rather than by appending a path to its text.
type addressRefusals struct {
	invalid error
	login   error
	query   bool
}

// checkAddress reports whether raw can be an address a credential is sent
// to, as CheckBaseURL says, refusing it with refusals. The error never
// quotes raw.
func checkAddress(raw string, refusals addressRefusals) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		// Deliberately unwrapped: the parse error quotes the whole URL.
		return refusals.invalid
	}

	if parsed.User != nil {
		return refusals.login
	}

	err = checkWebAddress(parsed, refusals.invalid)
	if err != nil {
		return err
	}

	if refusals.query && (parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "") {
		return fmt.Errorf("%w: it carries a query or a fragment", refusals.invalid)
	}

	return nil
}

// checkWebAddress refuses parsed, with invalid, unless it is an absolute
// https URL with a host, or an http one to this machine.
func checkWebAddress(parsed *url.URL, invalid error) error {
	if parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return invalid
	}

	if parsed.Scheme == "http" && !httpx.OnThisMachine(parsed.Hostname()) {
		return fmt.Errorf("%w: over http the token would cross the network in the clear", invalid)
	}

	return nil
}

// secureURL reports whether raw is an https URL with a host.
func secureURL(raw string) bool {
	parsed, err := url.Parse(raw)

	return err == nil && parsed.Scheme == "https" && parsed.Host != ""
}

// validateJira refuses a jira.base_url that can never be Jira's address, so a
// password in it never reaches the store's key for the instance or a caller
// that forgot to check it. None at all is no Jira, which is valid.
func (c Config) validateJira() error {
	if c.Jira.BaseURL == "" {
		return nil
	}

	err := CheckBaseURL(c.Jira.BaseURL)
	if err != nil {
		return refusing("jira.base_url", err)
	}

	return nil
}

// validateForge refuses a forge.kind that is not spelled as the API's
// contract spells a forge, in lowercase with nothing around it, so every
// surface reads the one spelling the file holds.
func (c Config) validateForge() error {
	switch c.Forge.Kind {
	case "", "github", "gitlab":
		return nil
	default:
		return refusing("forge.kind", fmt.Errorf("%w: %q", ErrUnknownForgeKind, c.Forge.Kind))
	}
}
