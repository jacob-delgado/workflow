// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit_test

import (
	"context"
	"errors"
	"os/user"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// ignoredToken is what a run is warned with of a Jira token in the home file
// where a keychain keeps credentials.
const ignoredToken = "jira.token in ~/.workflow.json is ignored"

// onMacOSHolding is an environment run from a directory of t's own on macOS,
// whose home file holds a Jira token the keychain leaves unread.
func onMacOSHolding(t *testing.T) cmdkit.Environment {
	t.Helper()

	return onMacOSWith(t, `{"jira": {"base_url": "https://jira.example.com", "token": "jira-token-1234"}}`)
}

// onMacOSWith is an environment run from a directory of t's own on macOS,
// whose home file holds contents.
func onMacOSWith(t *testing.T, contents string) cmdkit.Environment {
	t.Helper()

	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: keychain.Platform{
		GOOS: "darwin", CurrentUser: user.Current, Getenv: func(string) string { return "" },
	}}
	clitest.WriteFile(t, where.Home, contents)

	return clitest.EnvironmentFor(t, where)
}

func TestEachIgnoredSourceIsWarnedOnceARun(t *testing.T) {
	t.Parallel()

	// Arrange
	env := onMacOSHolding(t)
	root := probeTree(env, func(cmd *cobra.Command, _ []string) error {
		_, firstErr := cmdkit.LoadFromEnvironment(cmd)
		_, secondErr := cmdkit.LoadFromEnvironment(cmd)

		return errors.Join(firstErr, secondErr)
	})

	// Act
	printed, err := runTree(t, root, probeCommand)

	// Assert
	if err != nil || strings.Count(printed.Stderr, ignoredToken) != 1 || strings.Contains(printed.Stderr, "1234") {
		t.Errorf("probe = %v, stderr %q; want %q once, and no token", err, printed.Stderr, ignoredToken)
	}
}

func TestAnIgnoredConfluenceTokenIsWarnedOfOnceNamingItsFix(t *testing.T) {
	t.Parallel()

	// Arrange
	const secret = "confluence-test-token-not-real"

	env := onMacOSWith(t, `{"confluence": {"base_url": "https://wiki.example.com", "token": "`+secret+`"}}`)
	root := probeTree(env, func(cmd *cobra.Command, _ []string) error {
		_, err := cmdkit.LoadFromEnvironment(cmd)

		return err
	})

	// Act
	printed, err := runTree(t, root, probeCommand)

	// Assert
	const warned = "confluence.token in ~/.workflow.json is ignored"
	if err != nil || strings.Count(printed.Stderr, warned) != 1 ||
		!strings.Contains(printed.Stderr, "`workflow secret set confluence`") || strings.Contains(printed.Stderr, secret) {
		t.Errorf("probe = %v, stderr %q; want %q once with its fix, and no token", err, printed.Stderr, warned)
	}
}

func TestOnlyACommandUnderTheRootIsWarnedAsItConnects(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		args []string
		want int
	}{
		"bare workflow, which opens a surface": {args: nil, want: 0},
		"a command":                            {args: []string{probeCommand}, want: 1},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			env := onMacOSHolding(t)
			root := probeTree(env, func(cmd *cobra.Command, _ []string) error {
				conn, err := cmdkit.ConnectLeniently(cmd)
				conn.CloseLog()

				return err
			})

			// Act
			printed, err := runTree(t, root, tt.args...)

			// Assert
			if got := strings.Count(printed.Stderr, ignoredToken); err != nil || got != tt.want {
				t.Errorf("%s = %v, warned %d times (%q); want %d", name, err, got, printed.Stderr, tt.want)
			}
		})
	}
}

func TestAKeychainLookedForAndCutShortIsWhyNothingLoaded(t *testing.T) {
	t.Parallel()

	// Arrange
	env, dir := inATempDir(t)
	clitest.WriteFile(t, clitest.Home(t), `{"jira": {"base_url": "https://jira.example.com"}}`)

	env.Process.Keychain = keychain.Remembered(keychain.Platform{
		GOOS:   "linux",
		Exists: func(path string) bool { return path == "/usr/bin/secret-tool" },
		Run: func(ctx context.Context, _ proc.Command, _ []byte) ([]byte, error) {
			<-ctx.Done()

			return nil, context.Cause(ctx)
		},
	})
	gone, cancel := context.WithCancel(t.Context())
	cancel()

	// Act
	_, err := cmdkit.LoadCredentialed(gone, env.Process, wiring.Workspace{Root: dir, Dir: dir})

	// Assert
	if !errors.Is(err, keychain.ErrProbeCutShort) {
		t.Errorf("LoadCredentialed = %v, want %v", err, keychain.ErrProbeCutShort)
	}
}

// slackAddressWarned is what a run is warned with of a Slack address off
// this machine where the files keep credentials.
const slackAddressWarned = "$WORKFLOW_SLACK_API, the Slack address slack-proxy.example.com, is sent the Slack secrets"

func TestASlackAddressTheFilesSendSecretsToIsWarnedOnceARunAndAProxyNever(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t)}
	clitest.WriteFile(t, where.Home, `{"jira": {"base_url": "https://jira.example.com", "token": "jira-token-1234"},
  "messaging": {"client_id": "1234.5678"}}`)
	clitest.SetVariable(t, "WORKFLOW_SLACK_API", "https://slack-proxy.example.com/api/")
	clitest.SetVariable(t, "HTTPS_PROXY", "proxy.example.com:3128")

	root := probeTree(clitest.EnvironmentFor(t, where), func(cmd *cobra.Command, _ []string) error {
		_, firstErr := cmdkit.LoadFromEnvironment(cmd)
		_, secondErr := cmdkit.LoadFromEnvironment(cmd)

		return errors.Join(firstErr, secondErr)
	})

	// Act
	printed, err := runTree(t, root, probeCommand)

	// Assert
	warned := strings.Count(printed.Stderr, slackAddressWarned)
	if err != nil || warned != 1 || strings.Contains(printed.Stderr, "HTTPS_PROXY") {
		t.Errorf("probe = %v, stderr %q; want %q once, and no proxy", err, printed.Stderr, slackAddressWarned)
	}
}
