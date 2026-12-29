// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// slackAddressLogin is the password the Slack address carries in
// slackAddressOffThisMachine, which no output may show.
const slackAddressLogin = "slack-address-password"

// slackAddressWarning is the warning the files' Slack address off this
// machine draws.
const slackAddressWarning = "$" + credentials.SlackAPIVariable + ", the Slack address slack-proxy.example.com, " +
	"is sent the Slack secrets the files keep, off this machine. Point it at this machine, or unset it."

// slackAddressOffThisMachine is a machine with no keychain, asking a Jira of
// the test's own and posting to Slack with a user token, whose environment
// names a Slack address off it, with a login, behind a proxy, trusting
// certificates of its own.
func slackAddressOffThisMachine(t *testing.T) clitest.Place {
	t.Helper()

	return slackAddressBeside(t, `, "messaging": {"client_id": "1234.5678"}`)
}

// slackAddressBeside is slackAddressOffThisMachine with the home file's
// Jira followed by sections, which set its messaging up or not.
func slackAddressBeside(t *testing.T, sections string) clitest.Place {
	t.Helper()

	_, url := hearingJira(t)
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t)}
	clitest.WriteFile(t, where.Home, `{"jira": {"base_url": "`+url+`", "token": "`+fileJiraToken+`"}`+sections+`}`)
	clitest.SetVariable(t, credentials.SlackAPIVariable, "https://ana:"+slackAddressLogin+"@slack-proxy.example.com/api/")
	clitest.SetVariable(t, "HTTPS_PROXY", proxyHere)
	clitest.SetVariable(t, "SSL_CERT_FILE", "/etc/workflow/certs.pem")

	return where
}

func TestACommandWarnsOnceOfASlackAddressTheFilesSendSecretsTo(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{strings.Fields("config show"), {"issues"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()

			// Arrange
			where := slackAddressOffThisMachine(t)

			// Act
			printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), args...)

			// Assert
			if strings.Count(printed.Stderr, slackAddressWarning) != 1 {
				t.Errorf("stderr %q; want %q once", printed.Stderr, slackAddressWarning)
			}

			if strings.Contains(printed.Stdout+printed.Stderr, slackAddressLogin) {
				t.Errorf("the output holds the address's login:\n%s", printed.Stdout+printed.Stderr)
			}
		})
	}
}

func TestACommandLeavesTheProxyAndTheCertificatesToDoctor(t *testing.T) {
	t.Parallel()

	// Arrange
	where := slackAddressOffThisMachine(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	for _, unsaid := range []string{"$HTTPS_PROXY", "$SSL_CERT_FILE", "can be read by every program"} {
		if strings.Contains(printed.Stderr, unsaid) {
			t.Errorf("config show warned of %s; stderr %q", unsaid, printed.Stderr)
		}
	}
}

func TestACommandWithNoSlackUserTokenIsNotWarnedOfTheSlackAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	// Teams posts over its webhook alone, and is sent nothing at the Slack
	// address.
	where := slackAddressBeside(t, `, "messaging": {"kind": "teams", "webhook_url": "https://hooks.example.org/a1"}`)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	if strings.Contains(printed.Stderr, "the Slack address") {
		t.Errorf("config show warned of the Slack address with no Slack set up; stderr %q", printed.Stderr)
	}
}
