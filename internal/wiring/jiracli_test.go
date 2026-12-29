// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// Where workflow finds no Jira token of its own for jira.base_url, it sends
// the one jira-cli keeps for the same Jira, signing in as jira-cli does:
// from jira-cli's keyring item where a keychain answers, else from
// $JIRA_API_TOKEN, then ~/.netrc. Never to another Jira than the home file
// names, and never in place of a failure of workflow's own sources.

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/jiracli"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// The tokens jira-cli keeps, one in each place, and the login it keeps them
// for.
const (
	jiraCLILogin         = "jdoe"
	jiraCLIKeyringToken  = "jira-cli-keyring-token-1212"
	jiraCLIVariableToken = "jira-cli-variable-token-3434"
	jiraCLINetrcToken    = "jira-cli-netrc-token-5656"
)

// jiraCLIItem is the item a fake security keeps jira-cli's token in: its
// service and the login, as go-keyring keeps one.
const jiraCLIItem = "jira-cli/" + jiraCLILogin

// jiraCLIConfig is jira-cli's configuration signing in to server with
// authType.
func jiraCLIConfig(server, authType string) string {
	return "installation: Local\nserver: " + server + "\nlogin: " + jiraCLILogin + "\nauth_type: " + authType + "\n"
}

// securityAccounts is macOS's security keeping each secret by its service
// and account, as go-keyring and workflow both keep one, answering every
// other find with item-not-found, or with status unreadable while set.
type securityAccounts struct {
	lock       sync.Mutex
	kept       map[string]string
	asked      []string
	unreadable bool
}

// run answers find-generic-password -a account -s service -w.
func (s *securityAccounts) run(_ context.Context, program proc.Command, _ []byte) ([]byte, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	account := program.Args[slices.Index(program.Args, "-a")+1]
	item := program.Args[slices.Index(program.Args, "-s")+1] + "/" + account
	s.asked = append(s.asked, item)

	if s.unreadable {
		return nil, &proc.ExitError{Program: securityProgram, Code: unreadableItem}
	}

	secret, kept := s.kept[item]
	if !kept {
		return nil, notKept()
	}

	return []byte(secret + "\n"), nil
}

// items are the items asked for, in order.
func (s *securityAccounts) items() []string {
	s.lock.Lock()
	defer s.lock.Unlock()

	return slices.Clone(s.asked)
}

// jiraCLIWorld is a home directory holding jira-cli's configuration and a
// .netrc, and the variables a run reads.
type jiraCLIWorld struct {
	home      string
	variables map[string]string
}

// newJiraCLIWorld is a home whose jira-cli configuration holds contents,
// with no .netrc and no variable but JIRA_CONFIG_FILE naming it.
func newJiraCLIWorld(t *testing.T, contents string) jiraCLIWorld {
	t.Helper()

	home := t.TempDir()
	path := filepath.Join(home, ".config", ".jira", ".config.yml")

	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	write(t, path, contents, 0o600)

	return jiraCLIWorld{home: home, variables: map[string]string{}}
}

// withNetrc is the world whose .netrc keeps token for jira-cli's machine and
// login.
func (w jiraCLIWorld) withNetrc(t *testing.T, machine, token string) jiraCLIWorld {
	t.Helper()

	write(t, filepath.Join(w.home, ".netrc"),
		"machine "+machine+" login "+jiraCLILogin+" password "+token+"\n", 0o600)

	return w
}

// withVariable is the world with $JIRA_API_TOKEN set to token.
func (w jiraCLIWorld) withVariable(token string) jiraCLIWorld {
	w.variables[jiracli.TokenVariable] = token

	return w
}

// environment is the wiring's environment in the world, finding memo's
// keychain.
func (w jiraCLIWorld) environment(memo keychain.Memo) wiring.Environment {
	return wiring.Environment{
		Home: w.home, Getenv: func(name string) string { return w.variables[name] }, Keychain: memo,
	}
}

// homeSettings are the Jira settings a home file pointing at homeJira, and
// nothing else, gives.
func homeSettings() config.Jira {
	return config.Jira{BaseURL: homeJira}
}

// onMacOSKeeping is macOS's keychain over security keeping kept.
func onMacOSKeeping(kept map[string]string) (*securityAccounts, keychain.Memo) {
	security := &securityAccounts{kept: kept}

	return security, onMacOSRunning(security.run)
}

// leaksNone fails t where err's words carry any of jira-cli's tokens.
func leaksNone(t *testing.T, err error) {
	t.Helper()

	for _, token := range []string{jiraCLIKeyringToken, jiraCLIVariableToken, jiraCLINetrcToken} {
		if err != nil && strings.Contains(err.Error(), token) {
			t.Errorf("the error %q quotes a token of jira-cli's", err)
		}
	}
}

func TestWithNoItemOfItsOwnTheKeychainSendsJiraCLIsKeyringItem(t *testing.T) {
	t.Parallel()

	// Arrange
	security, memo := onMacOSKeeping(map[string]string{jiraCLIItem: jiraCLIKeyringToken})
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).environment(memo)

	// Act
	sent, origin, err := process.JiraCredential(t.Context(), homeSettings())
	// Assert
	if err != nil {
		t.Fatalf("JiraCredential: %v", err)
	}

	if sent.Token.Reveal() != jiraCLIKeyringToken || sent.User != "" {
		t.Errorf("sent %q as %q, want jira-cli's keyring token alone, as Bearer", sent.Token, sent.User)
	}

	if origin.Source != credentials.SourceJiraCLIKeyring || origin.String() != "jira-cli's keyring item" {
		t.Errorf("origin = %q, want jira-cli's keyring item", origin)
	}

	if got := security.items(); !slices.Equal(got, []string{homeItem + "/" + keychainAccount, jiraCLIItem}) {
		t.Errorf("security was asked for %q, want workflow's item, then jira-cli's", got)
	}
}

func TestJiraCLIsBasicSignInIsSentBesideItsLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	_, memo := onMacOSKeeping(map[string]string{jiraCLIItem: jiraCLIKeyringToken})
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "basic")).environment(memo)
	settings := homeSettings()
	settings.User = "someone-else"

	// Act
	sent, _, err := process.JiraCredential(t.Context(), settings)

	// Assert
	if err != nil || sent.User != jiraCLILogin || sent.AuthMode() != config.AuthBasic {
		t.Errorf("sent as %q by %v, %v; want HTTP Basic beside jira-cli's login", sent.User, sent.AuthMode(), err)
	}
}

func TestJiraCLIsVariablesSayWhereItsTokenGoesAndBesideWhichLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	world := newJiraCLIWorld(t, jiraCLIConfig(secondJira, "bearer")).withVariable(jiraCLIVariableToken)
	maps.Copy(world.variables, map[string]string{
		jiracli.ServerVariable: homeJira, jiracli.LoginVariable: "variable-login", jiracli.AuthTypeVariable: "basic",
	})

	// Act
	sent, _, err := world.environment(keychain.Memo{}).JiraCredential(t.Context(), homeSettings())

	// Assert
	if err != nil || sent.Token.Reveal() != jiraCLIVariableToken || sent.User != "variable-login" ||
		sent.AuthMode() != config.AuthBasic {
		t.Errorf("sent %q as %q by %v, %v; want jira-cli's token by HTTP Basic beside $JIRA_LOGIN",
			sent.Token, sent.User, sent.AuthMode(), err)
	}
}

func TestWorkflowsOwnKeychainItemIsSentAndJiraCLIsNeverRead(t *testing.T) {
	t.Parallel()

	// Arrange
	security, memo := onMacOSKeeping(map[string]string{
		homeItem + "/" + keychainAccount: homeToken, jiraCLIItem: jiraCLIKeyringToken,
	})
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).environment(memo)

	// Act
	sent, origin, err := process.JiraCredential(t.Context(), homeSettings())

	// Assert
	if err != nil || sent.Token.Reveal() != homeToken || origin.Source != credentials.SourceKeychainItem {
		t.Errorf("sent %q from %q, %v; want workflow's own item", sent.Token, origin, err)
	}

	if slices.Contains(security.items(), jiraCLIItem) {
		t.Error("jira-cli's item was read, though workflow's own holds a token")
	}
}

func TestAKeychainThatCannotBeReadFallsBackToNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	security, memo := onMacOSKeeping(map[string]string{jiraCLIItem: jiraCLIKeyringToken})
	security.unreadable = true
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).environment(memo)

	// Act
	_, _, err := process.JiraCredential(t.Context(), homeSettings())

	// Assert
	if !errors.Is(err, keychain.ErrNotRead) || slices.Contains(security.items(), jiraCLIItem) {
		t.Errorf("JiraCredential = %v after asking %q, want %v and jira-cli's item unread",
			err, security.items(), keychain.ErrNotRead)
	}
}

func TestWhereAKeychainAnswersJiraCLIsVariableAndNetrcAreIgnored(t *testing.T) {
	t.Parallel()

	// Arrange
	_, memo := onMacOSKeeping(map[string]string{})
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).
		withNetrc(t, "jira.example.com", jiraCLINetrcToken).
		withVariable(jiraCLIVariableToken).environment(memo)

	// Act
	_, _, err := process.JiraCredential(t.Context(), homeSettings())

	// Assert
	if !errors.Is(err, keychain.ErrNotStored) {
		t.Errorf("JiraCredential = %v, want %v: the keychain alone gives a token here", err, keychain.ErrNotStored)
	}

	leaksNone(t, err)
}

func TestJiraCLIsItemIsLookedUpInTheSecretServiceAsGoKeyringKeepsIt(t *testing.T) {
	t.Parallel()

	// Arrange
	ring := &keyring{held: map[string]string{"-- service jira-cli username " + jiraCLILogin: jiraCLIKeyringToken}}
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).environment(onLinuxKeyring(ring))

	// Act
	sent, origin, err := process.JiraCredential(t.Context(), homeSettings())

	// Assert
	if err != nil || sent.Token.Reveal() != jiraCLIKeyringToken || origin.Source != credentials.SourceJiraCLIKeyring {
		t.Errorf("sent %q from %q, %v; want jira-cli's item in the Secret Service", sent.Token, origin, err)
	}
}

func TestWithNoKeychainJiraCLIsTokenIsTheVariableThenTheNetrc(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		variable, netrc string
		wantToken       string
		wantOrigin      string
	}{
		"the variable first": {
			variable: jiraCLIVariableToken, netrc: jiraCLINetrcToken,
			wantToken: jiraCLIVariableToken, wantOrigin: "jira-cli's JIRA_API_TOKEN environment variable",
		},
		"then the .netrc": {
			netrc: jiraCLINetrcToken, wantToken: jiraCLINetrcToken, wantOrigin: "jira-cli's machine in ~/.netrc",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			world := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).withNetrc(t, "jira.example.com", tt.netrc)
			if tt.variable != "" {
				world = world.withVariable(tt.variable)
			}

			// Act
			sent, origin, err := world.environment(keychain.Memo{}).JiraCredential(t.Context(), homeSettings())

			// Assert
			if err != nil || sent.Token.Reveal() != tt.wantToken || origin.String() != tt.wantOrigin {
				t.Errorf("sent %q from %q, %v; want %q from %q", sent.Token, origin, err, tt.wantToken, tt.wantOrigin)
			}
		})
	}
}

// withToken, withTokenCommand and withTokenEnv set one source of the Jira
// token of workflow's own on settings.
func withToken(token config.Secret) func(config.Jira) config.Jira {
	return func(settings config.Jira) config.Jira {
		settings.Token = token

		return settings
	}
}

func withTokenCommand(command string) func(config.Jira) config.Jira {
	return func(settings config.Jira) config.Jira {
		settings.TokenCommand = command

		return settings
	}
}

func withTokenEnv(variable string) func(config.Jira) config.Jira {
	return func(settings config.Jira) config.Jira {
		settings.TokenEnv = variable

		return settings
	}
}

func TestWithNoKeychainWorkflowsOwnSourcesComeFirst(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		settings  func(config.Jira) config.Jira
		wantToken string
		wantErr   bool
	}{
		"the file's token": {
			settings:  withToken(homeFileToken),
			wantToken: homeFileToken,
		},
		"a token command that fails": {
			settings: withTokenCommand("workflow-no-such-program"),
			wantErr:  true,
		},
		"a variable that is empty": {
			settings: withTokenEnv("WORKFLOW_UNSET"),
			wantErr:  true,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			world := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).
				withVariable(jiraCLIVariableToken)
			process := world.environment(keychain.Memo{})
			process.LookPath = proc.LookPath

			// Act
			sent, _, err := process.JiraCredential(t.Context(), tt.settings(homeSettings()))

			// Assert
			if (err != nil) != tt.wantErr || sent.Token.Reveal() != tt.wantToken {
				t.Errorf("sent %q, %v; want %q, an error %t", sent.Token, err, tt.wantToken, tt.wantErr)
			}

			leaksNone(t, err)
		})
	}
}

func TestJiraCLIsTokenIsNeverSentWhereItDoesNotBelong(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		config    string
		settings  config.Jira
		variables map[string]string
		want      error
	}{
		"another host": {
			config: jiraCLIConfig(secondJira, "bearer"), settings: homeSettings(), want: jiracli.ErrOtherServer,
		},
		"another scheme": {
			config: jiraCLIConfig("http://jira.example.com", "bearer"), settings: homeSettings(),
			want: jiracli.ErrOtherServer,
		},
		"another port": {
			config: jiraCLIConfig(homeJira+":8443", "bearer"), settings: homeSettings(), want: jiracli.ErrOtherServer,
		},
		"a client certificate": {
			config: jiraCLIConfig(homeJira, "mtls"), settings: homeSettings(), want: jiracli.ErrAuthUnsupported,
		},
		"a configuration that is not YAML": {
			config: "server: [" + jiraCLIVariableToken + "\n", settings: homeSettings(), want: jiracli.ErrUnparsed,
		},
		"another host $JIRA_SERVER names over the file's": {
			config: jiraCLIConfig(homeJira, "bearer"), settings: homeSettings(),
			variables: map[string]string{jiracli.ServerVariable: secondJira}, want: jiracli.ErrOtherServer,
		},
		"a client certificate $JIRA_AUTH_TYPE names over the file's": {
			config: jiraCLIConfig(homeJira, "bearer"), settings: homeSettings(),
			variables: map[string]string{jiracli.AuthTypeVariable: "mtls"}, want: jiracli.ErrAuthUnsupported,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			world := newJiraCLIWorld(t, tt.config).withNetrc(t, "jira.example.com", jiraCLINetrcToken).
				withVariable(jiraCLIVariableToken)
			maps.Copy(world.variables, tt.variables)

			// Act
			sent, _, err := world.environment(keychain.Memo{}).JiraCredential(t.Context(), tt.settings)

			// Assert
			if !errors.Is(err, tt.want) || sent.Token != "" {
				t.Errorf("sent %q, %v; want nothing, and %v", sent.Token, err, tt.want)
			}

			if err != nil && !strings.Contains(err.Error(), "jira-cli's token is not used") {
				t.Errorf("the error %q does not say why jira-cli's token is not used", err)
			}

			leaksNone(t, err)
		})
	}
}

func TestJiraCLIsTokenGoesToTheHomeFilesJira(t *testing.T) {
	t.Parallel()

	// Arrange
	const key config.RepoKey = "github.com/acme/api"

	home := writeConfig(t, `{"jira": {"base_url": "`+homeJira+`"},`+
		` "repositories": {"`+string(key)+`": {"jira": {"project": "API"}}}}`)

	file, _, err := config.ReadFile(home)
	if err != nil {
		t.Fatalf("loading the file: %v", err)
	}

	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).withVariable(jiraCLIVariableToken).
		environment(keychain.Memo{})

	// Act
	sent, origin, err := process.JiraCredential(t.Context(), file.For(key).Jira)

	// Assert
	if err != nil || sent.Token.Reveal() != jiraCLIVariableToken || origin.Source != credentials.SourceJiraCLIVariable {
		t.Errorf("sent %q from %q, %v; want jira-cli's token, sent to the Jira the home file names", sent.Token,
			origin, err)
	}
}

func TestWithNoJiraCLINothingConfiguredSendsNothingAsBefore(t *testing.T) {
	t.Parallel()

	// Arrange
	process := wiring.Environment{Home: t.TempDir(), Getenv: noVariables}

	// Act
	sent, origin, err := process.JiraCredential(t.Context(), homeSettings())

	// Assert
	if err != nil || sent.Token != "" || origin.Source != credentials.SourceNone {
		t.Errorf("sent %q from %q, %v; want nothing, from no source, and no error", sent.Token, origin, err)
	}
}

func TestWithNoJiraAddressJiraCLIIsNeverRead(t *testing.T) {
	t.Parallel()

	// Arrange
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).withVariable(jiraCLIVariableToken).
		environment(keychain.Memo{})

	// Act
	sent, origin, err := process.JiraCredential(t.Context(), config.Jira{})

	// Assert
	if err != nil || sent.Token != "" || origin.Source != credentials.SourceNone {
		t.Errorf("sent %q from %q, %v; want nothing, with no Jira to send it to", sent.Token, origin, err)
	}
}

func TestJiraCLIsConfigurationAtNoAbsolutePathIsNotRead(t *testing.T) {
	t.Parallel()

	// Arrange
	// No home, and no variable naming jira-cli's configuration, leave a path
	// relative to wherever the command runs.
	process := wiring.Environment{
		Getenv: func(name string) string { return map[string]string{jiracli.TokenVariable: jiraCLIVariableToken}[name] },
	}

	// Act
	sent, origin, err := process.JiraCredential(t.Context(), homeSettings())

	// Assert
	if err != nil || sent.Token != "" || origin.Source != credentials.SourceNone {
		t.Errorf("sent %q from %q, %v; want nothing read of jira-cli's", sent.Token, origin, err)
	}
}

func TestWithNoKeychainNeitherTheVariableNorTheNetrcSaysWhy(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		process func(world jiraCLIWorld) wiring.Environment
		want    error
	}{
		"no .netrc": {
			process: func(world jiraCLIWorld) wiring.Environment { return world.environment(keychain.Memo{}) },
			want:    fs.ErrNotExist,
		},
		"a .netrc at no absolute path": {
			process: func(world jiraCLIWorld) wiring.Environment {
				world.variables[jiracli.ConfigVariable] = filepath.Join(world.home, ".config", ".jira", ".config.yml")
				process := world.environment(keychain.Memo{})
				process.Home = ""

				return process
			},
			want: jiracli.ErrNotInNetrc,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			process := tt.process(newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")))

			// Act
			sent, _, err := process.JiraCredential(t.Context(), homeSettings())

			// Assert
			if !errors.Is(err, tt.want) || sent.Token != "" || !strings.Contains(err.Error(), "$JIRA_API_TOKEN is not set") {
				t.Errorf("sent %q, %v; want nothing, saying neither the variable nor the .netrc gave one", sent.Token, err)
			}
		})
	}
}

func TestJiraCLIsKeyringItemHoldingNothingSendsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	_, memo := onMacOSKeeping(map[string]string{jiraCLIItem: "   "})
	process := newJiraCLIWorld(t, jiraCLIConfig(homeJira, "bearer")).environment(memo)

	// Act
	sent, _, err := process.JiraCredential(t.Context(), homeSettings())

	// Assert
	if err == nil || sent.Token != "" || !strings.Contains(err.Error(), "no token from jira-cli's keyring item") {
		t.Errorf("sent %q, %v; want nothing, saying jira-cli's item holds none", sent.Token, err)
	}
}
