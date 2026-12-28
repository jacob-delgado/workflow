// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// The variables and the values the tests set.
const (
	// proxyLogin is the password a proxy's address carries, which no
	// onlooker may hold.
	proxyLogin = "hunter2-proxy-password"
	// proxyName is the variable Go's transport reads its https proxy from.
	proxyName = "HTTPS_PROXY"
	// proxyHost is the host every proxy here is at.
	proxyHost = "proxy.example.com"
	// certFileName is the variable Go reads a bundle of certificates from.
	certFileName = "SSL_CERT_FILE"
	// certFile is the bundle every test that sets one names.
	certFile = "/etc/certs.pem"
	// githubTokenName is a forge token variable.
	githubTokenName = "GITHUB_TOKEN"
	// forgeVariable is the token a forge token variable holds.
	forgeVariable = "forge-variable"
	// linux is the operating system the tests look for onlookers on.
	linux = "linux"
	// macOS is the operating system that asks its own trust store.
	macOS = "darwin"
	// slackNet is a Slack address off this machine.
	slackNet = "https://slack.example.net/api/"
	// slackClient is the Slack app a user token is set up for.
	slackClient = "9876.5432"
)

// environment is a getenv that reads variables alone.
func environment(variables map[string]string) func(string) string {
	return func(name string) string { return variables[name] }
}

// onlookersOf is every onlooker of cfg where store keeps its credentials,
// looked for in the environment getenv reads on Linux.
func onlookersOf(cfg config.Config, store config.CredentialStore, getenv func(string) string) credentials.Onlookers {
	return credentials.Lookout{Store: store, Getenv: getenv, GOOS: linux}.Onlookers(cfg)
}

// readable is the credential what, readable where it is.
func readable(where credentials.Where, what string) credentials.Onlooker {
	return credentials.Onlooker{Watch: credentials.WatchReadable, Where: where, What: what}
}

// slackAt is the Slack address at host.
func slackAt(host string) credentials.Onlooker {
	return credentials.Onlooker{
		Watch: credentials.WatchSlackAddress, Where: credentials.WhereEnvironment,
		What: "$" + credentials.SlackAPIVariable, At: host,
	}
}

// certificatesAt is the bundle of certificates what names, at path.
func certificatesAt(what, path string) credentials.Onlooker {
	return credentials.Onlooker{
		Watch: credentials.WatchCertificates, Where: credentials.WhereEnvironment, What: what, At: path,
	}
}

// slackUser is a configuration posting to Slack with a user token, whose
// secrets go to the Slack address.
func slackUser() config.Config {
	return config.Config{Messaging: config.Messaging{ClientID: slackClient}}
}

// everyStore is each store a keychain was looked for under.
func everyStore() map[string]config.CredentialStore {
	stores := keychains()
	stores["the files"] = config.CredentialStoreFiles

	return stores
}

func TestAProxyIsNamedByItsHostAloneWhateverTheStore(t *testing.T) {
	t.Parallel()

	for name, store := range everyStore() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			getenv := environment(map[string]string{proxyName: "http://ana:" + proxyLogin + "@" + proxyHost + ":3128"})

			// Act
			onlookers := onlookersOf(config.Config{}, store, getenv)

			// Assert
			want := credentials.Onlookers{{
				Watch: credentials.WatchProxy, Where: credentials.WhereEnvironment,
				What: "$" + proxyName, At: proxyHost + ":3128",
			}}
			if !reflect.DeepEqual(onlookers, want) {
				t.Errorf("Onlookers = %+v, want %+v", onlookers, want)
			}
		})
	}
}

func TestTheSentenceOfAProxyCarriesNoLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	getenv := environment(map[string]string{proxyName: "https://ana:" + proxyLogin + "@" + proxyHost})
	onlookers := onlookersOf(config.Config{}, config.CredentialStoreFiles, getenv)

	// Act
	said := onlookers[0].Sentence(config.Files{}, anasHome)

	// Assert
	if strings.Contains(said, proxyLogin) || strings.Contains(said, "ana:") || !strings.Contains(said, proxyHost) {
		t.Errorf("Sentence = %q, want the proxy's host and no login", said)
	}
}

func TestAProxyIsReadAsGosTransportReadsIt(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		variables map[string]string
		want      credentials.Onlookers
	}{
		"with no scheme": {
			variables: map[string]string{proxyName: proxyHost + ":3128"},
			want:      credentials.Onlookers{proxyAt("$"+proxyName, proxyHost+":3128")},
		},
		"with no scheme or port": {
			variables: map[string]string{proxyName: proxyHost},
			want:      credentials.Onlookers{proxyAt("$"+proxyName, proxyHost)},
		},
		"in lower case": {
			variables: map[string]string{"https_proxy": "socks5://proxy.example.com:1080"},
			want:      credentials.Onlookers{proxyAt("$https_proxy", "proxy.example.com:1080")},
		},
		"in upper case before lower": {
			variables: map[string]string{proxyName: "upper.example.com", "https_proxy": "lower.example.com"},
			want:      credentials.Onlookers{proxyAt("$"+proxyName, "upper.example.com")},
		},
		"that Go cannot read":                     {variables: map[string]string{proxyName: "http://proxy.example.com\x00"}},
		"beginning //, which Go reads as no host": {variables: map[string]string{proxyName: "//proxy.example.com"}},
		"that names no host":                      {variables: map[string]string{proxyName: "/path/alone"}},
		"for plain http alone":                    {variables: map[string]string{"HTTP_PROXY": proxyHost}},
		"with none set":                           {variables: map[string]string{}},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			onlookers := onlookersOf(config.Config{}, config.CredentialStoreFiles, environment(given.variables))

			// Assert
			if !reflect.DeepEqual(onlookers, given.want) {
				t.Errorf("Onlookers = %+v, want %+v", onlookers, given.want)
			}
		})
	}
}

// proxyAt is the proxy what names, at host.
func proxyAt(what, host string) credentials.Onlooker {
	return credentials.Onlooker{Watch: credentials.WatchProxy, Where: credentials.WhereEnvironment, What: what, At: host}
}

func TestEveryBundleOfCertificatesIsAnOnlookerEvenTheSystemsOwn(t *testing.T) {
	t.Parallel()

	// Arrange
	getenv := environment(map[string]string{
		certFileName: "/etc/ssl/certs/ca-certificates.crt", "SSL_CERT_DIR": "/etc/ssl/certs",
	})

	// Act
	onlookers := onlookersOf(config.Config{}, config.CredentialStoreMacOSKeychain, getenv)

	// Assert
	want := credentials.Onlookers{
		certificatesAt("$SSL_CERT_DIR", "/etc/ssl/certs"),
		certificatesAt("$"+certFileName, "/etc/ssl/certs/ca-certificates.crt"),
	}
	if !reflect.DeepEqual(onlookers, want) {
		t.Errorf("Onlookers = %+v, want %+v", onlookers, want)
	}
}

func TestABundlesPathReachesNoTerminalAsASequence(t *testing.T) {
	t.Parallel()

	// Arrange
	getenv := environment(map[string]string{certFileName: "/tmp/\x1b[2Jcerts.pem"})
	onlookers := onlookersOf(config.Config{}, config.CredentialStoreFiles, getenv)

	// Act
	said := onlookers[0].Sentence(config.Files{}, anasHome)

	// Assert
	if strings.ContainsFunc(said, unicode.IsControl) || strings.ContainsFunc(onlookers[0].At, unicode.IsControl) {
		t.Errorf("Sentence = %q, at %q; want no control character", said, onlookers[0].At)
	}
}

func TestTheFilesSendTheSlackSecretsToAnAddressOffThisMachine(t *testing.T) {
	t.Parallel()

	// Arrange
	getenv := environment(map[string]string{
		credentials.SlackAPIVariable: "https://ana:" + proxyLogin + "@slack.example.net/api/",
	})

	// Act
	onlookers := onlookersOf(slackUser(), config.CredentialStoreFiles, getenv)

	// Assert
	want := credentials.Onlookers{slackAt("slack.example.net")}
	if !reflect.DeepEqual(onlookers, want) {
		t.Errorf("Onlookers = %+v, want %+v", onlookers, want)
	}
}

func TestNoSlackAddressSeesTheSlackSecretsElsewhere(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		messaging *config.Messaging
		store     config.CredentialStore
		address   string
	}{
		"under a keychain, which ignores it": {
			store: config.CredentialStoreMacOSKeychain, address: slackNet,
		},
		"with no messaging set up": {
			messaging: &config.Messaging{}, store: config.CredentialStoreFiles, address: slackNet,
		},
		"with Slack posting over a webhook": {
			messaging: &config.Messaging{WebhookURL: "https://hooks.slack.com/services/T0/B0/x"},
			store:     config.CredentialStoreFiles, address: slackNet,
		},
		"on this machine":          {store: config.CredentialStoreFiles, address: "https://localhost:9000/api/"},
		"over plain http, refused": {store: config.CredentialStoreFiles, address: "http://slack.example.net/api/"},
		"naming no host, refused":  {store: config.CredentialStoreFiles, address: "https:///api/"},
		"that cannot be read":      {store: config.CredentialStoreFiles, address: "https://[::1"},
		"with none set":            {store: config.CredentialStoreFiles},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			getenv := environment(map[string]string{credentials.SlackAPIVariable: given.address})

			cfg := slackUser()
			if given.messaging != nil {
				cfg.Messaging = *given.messaging
			}

			// Act
			onlookers := onlookersOf(cfg, given.store, getenv)

			// Assert
			if len(onlookers) != 0 {
				t.Errorf("Onlookers = %+v, want none", onlookers)
			}
		})
	}
}

// readableHome is a home file holding a Jira token beside the sources and
// the switch that hold none.
const readableHome = `{"jira": {"base_url": "` + jiraURL + `", "token": "home-token-1234",
  "token_env": "JIRA_PAT", "headers": {"X-Team": "team-header-5678"}}, "forge": {"cli": true}}`

func TestTheFilesLeaveEveryCredentialTheyHoldReadable(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, readableHome, `{"forge": {"token": "repo-forge-token"}}`)
	getenv := environment(map[string]string{"JIRA_PAT": "variable-token", githubTokenName: forgeVariable, "GH_TOKEN": ""})

	// Act
	onlookers := onlookersOf(cfg, config.CredentialStoreFiles, getenv)

	// Assert
	want := credentials.Onlookers{
		readable(credentials.WhereHomeFile, config.KeyJiraHeaders+".X-Team"),
		readable(credentials.WhereHomeFile, config.KeyJiraToken),
		readable(credentials.WhereRepositoryFile, config.KeyForgeToken),
		readable(credentials.WhereEnvironment, "$"+githubTokenName),
		readable(credentials.WhereEnvironment, "$JIRA_PAT"),
	}
	if !reflect.DeepEqual(onlookers, want) {
		t.Errorf("Onlookers = %+v, want %+v", onlookers, want)
	}
}

func TestAVariableNamedTwiceIsReadableOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, `{"jira": {"base_url": "`+jiraURL+`", "token_env": "`+githubTokenName+`"}}`, `{}`)
	getenv := environment(map[string]string{githubTokenName: forgeVariable})

	// Act
	onlookers := onlookersOf(cfg, config.CredentialStoreFiles, getenv)

	// Assert
	want := credentials.Onlookers{readable(credentials.WhereEnvironment, "$"+githubTokenName)}
	if !reflect.DeepEqual(onlookers, want) {
		t.Errorf("Onlookers = %+v, want %+v", onlookers, want)
	}
}

func TestAKeychainLeavesNoCredentialReadable(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, readableHome, `{}`)
			getenv := environment(map[string]string{"JIRA_PAT": "variable-token", githubTokenName: forgeVariable})

			// Act
			onlookers := onlookersOf(cfg, store, getenv)

			// Assert
			if len(onlookers) != 0 {
				t.Errorf("Onlookers = %+v, want none: the keychain alone is read", onlookers)
			}
		})
	}
}

func TestNothingIsSeenWhereNoOneLookedForAKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, readableHome, `{}`)
	getenv := environment(map[string]string{proxyName: proxyHost, certFileName: certFile})

	// Act
	onlookers := onlookersOf(cfg, config.CredentialStoreUnknown, getenv)

	// Assert
	if len(onlookers) != 0 {
		t.Errorf("Onlookers = %+v, want none: no credential is read", onlookers)
	}
}

func TestOnlookersComeInTheOrderOfHowTheyWatch(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, `{"jira": {"base_url": "`+jiraURL+`", "token": "home-token-1234"},
  "messaging": {"client_id": "`+slackClient+`"}}`, `{}`)
	getenv := environment(map[string]string{
		"GITLAB_TOKEN": forgeVariable, credentials.SlackAPIVariable: "https://slack.example.net/",
		certFileName: certFile, proxyName: proxyHost,
	})

	// Act
	onlookers := onlookersOf(cfg, config.CredentialStoreFiles, getenv)

	// Assert
	watches := make([]credentials.Watch, 0, len(onlookers))
	for _, onlooker := range onlookers {
		watches = append(watches, onlooker.Watch)
	}

	want := []credentials.Watch{
		credentials.WatchProxy, credentials.WatchCertificates, credentials.WatchSlackAddress,
		credentials.WatchReadable, credentials.WatchReadable,
	}
	if !reflect.DeepEqual(watches, want) {
		t.Errorf("Onlookers watch %v, want %v", watches, want)
	}
}

func TestAnOnlookerBesideItsNameIsSetOffByCommas(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		onlooker credentials.Onlooker
		want     string
	}{
		"a proxy": {
			onlooker: proxyAt("$"+proxyName, proxyHost),
			want:     "$HTTPS_PROXY, the proxy proxy.example.com, carries each request",
		},
		"a readable credential": {
			onlooker: readable(credentials.WhereHomeFile, config.KeyJiraToken),
			want:     "jira.token in ~/.workflow.json can be read",
		},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			seen := given.onlooker.Seen(config.Files{Home: anasFile}, anasHome)

			// Assert
			if !strings.HasPrefix(seen, given.want) || !strings.HasSuffix(seen, ".") {
				t.Errorf("Seen = %q, want a sentence beginning %q", seen, given.want)
			}
		})
	}
}

func TestEveryOnlookerIsNamedWithWhatToDo(t *testing.T) {
	t.Parallel()

	files := config.Files{Home: anasFile, Repo: apiFile}
	cases := map[credentials.Watch]struct {
		onlooker   credentials.Onlooker
		named, fix string
	}{
		credentials.WatchProxy: {
			onlooker: proxyAt("$"+proxyName, proxyHost+":3128"),
			named:    "$HTTPS_PROXY, the proxy proxy.example.com:3128", fix: "NO_PROXY",
		},
		credentials.WatchCertificates: {
			onlooker: certificatesAt("$"+certFileName, certFile),
			named:    "$SSL_CERT_FILE, the certificates at /etc/certs.pem", fix: "system's own certificates",
		},
		credentials.WatchSlackAddress: {
			onlooker: slackAt("slack.example.net"),
			named:    "$WORKFLOW_SLACK_API, the Slack address slack.example.net", fix: "Point it at this machine",
		},
		credentials.WatchReadable: {
			onlooker: readable(credentials.WhereHomeFile, config.KeyJiraToken),
			named:    "jira.token in ~/.workflow.json", fix: "another user, or in a container",
		},
	}

	for watch, given := range cases {
		t.Run(given.named, func(t *testing.T) {
			t.Parallel()

			// Act
			said := given.onlooker.Sentence(files, anasHome)

			// Assert
			named := given.onlooker.Named(files, anasHome)
			if named != given.named || !strings.HasPrefix(said, named) ||
				!strings.Contains(given.onlooker.Fix(), given.fix) || !strings.HasSuffix(said, given.onlooker.Fix()) {
				t.Errorf("watch %d: Named = %q, Sentence = %q; want %q, beginning it, and a fix saying %q",
					watch, named, said, given.named, given.fix)
			}
		})
	}
}

func TestAHostReachesNoTerminalAsASequence(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		cfg      config.Config
		variable string
		address  string
	}{
		"a proxy's": {variable: proxyName, address: "http://ab%9bcd%e2%80%ae.example:3128"},
		"a Slack address's": {
			cfg: slackUser(), variable: credentials.SlackAPIVariable, address: "https://x%e2%80%aey%c2%9b.example/api/",
		},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			getenv := environment(map[string]string{given.variable: given.address})

			// Act
			onlookers := onlookersOf(given.cfg, config.CredentialStoreFiles, getenv)

			// Assert
			if len(onlookers) != 1 {
				t.Fatalf("Onlookers = %+v, want the one %s names", onlookers, given.variable)
			}

			named := onlookers[0].Named(config.Files{}, anasHome)
			if strings.ContainsAny(named, "\u202e\u009b") || strings.Contains(named, "\x9b") {
				t.Errorf("Named = %q, at %q; want no control character nor direction mark", named, onlookers[0].At)
			}
		})
	}
}

func TestABundleIsAnOnlookerWhereverGoTrustsIt(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		goos, godebug string
		want          bool
	}{
		"on Linux":                                {goos: linux, want: true},
		"on Linux, whatever GODEBUG says":         {goos: linux, godebug: "x509sslcertoverrideplatform=0", want: true},
		"on macOS":                                {goos: macOS, want: true},
		"on macOS, which GODEBUG has ignore it":   {goos: macOS, godebug: "x509sslcertoverrideplatform=0"},
		"on Windows, which GODEBUG has ignore it": {goos: "windows", godebug: "madvdontneed=1,x509sslcertoverrideplatform=0"},
		"on macOS, a later GODEBUG setting winning": {
			goos: macOS, godebug: "x509sslcertoverrideplatform=0,x509sslcertoverrideplatform=1", want: true,
		},
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			lookout := credentials.Lookout{
				Store: config.CredentialStoreMacOSKeychain, GOOS: given.goos,
				Getenv: environment(map[string]string{certFileName: certFile, "GODEBUG": given.godebug}),
			}

			// Act
			onlookers := lookout.Onlookers(config.Config{})

			// Assert
			if got := len(onlookers) == 1; got != given.want {
				t.Errorf("Onlookers = %+v; want the bundle listed: %t", onlookers, given.want)
			}
		})
	}
}
