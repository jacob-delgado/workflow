// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// proxyPassword is the password the proxy's address carries in
// watchedPlace, which no output may show.
const proxyPassword = "proxy-password-never-shown"

// watchedPlace is a machine with no keychain, whose home file holds a Jira
// token and a webhook's URL, behind a proxy whose address carries a login, trusting a bundle
// of certificates of its own.
func watchedPlace(t *testing.T) clitest.Place {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "https://jira.example.com", "token": "`+jiraSecret+`"}, `+
		`"messaging": {"webhook_url": "https://hooks.slack.example/services/`+jiraSecret+`"}}`)
	clitest.SetVariable(t, "HTTPS_PROXY", "http://ana:"+proxyPassword+"@proxy.example.com:3128")
	clitest.SetVariable(t, "SSL_CERT_FILE", "/etc/workflow/certs.pem")

	return clitest.Place{Dir: home, Home: home}
}

// readableFix is what to do about a credential every program can read, as
// doctor's prose report says it under one.
const readableFix = "  workflow keeps credentials in a keychain where it finds one; with none here, " +
	"run a program you do not trust as another user, or in a container."

// seenByLines are the lines of doctor's Seen by row: its first and those
// indented under it, each an onlooker or, indented further, what to do
// about the one above it.
func seenByLines(output string) []string {
	var lines []string

	for line := range strings.SplitSeq(output, "\n") {
		if value, found := strings.CutPrefix(line, "Seen by:"); found {
			lines = append(lines, strings.TrimLeft(value, " "))

			continue
		}

		if len(lines) > 0 && strings.HasPrefix(line, valueIndent) {
			lines = append(lines, strings.TrimPrefix(line, valueIndent))

			continue
		}

		if len(lines) > 0 {
			break
		}
	}

	return lines
}

func TestDoctorListsWhoElseSeesACredentialAndWhatToDo(t *testing.T) {
	t.Parallel()

	// Arrange
	where := watchedPlace(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand)

	// Assert
	want := []string{
		"$HTTPS_PROXY, the proxy proxy.example.com:3128, carries each request workflow sends with a credential " +
			"to a host NO_PROXY does not name, and can read the credential where this machine trusts a certificate " +
			"the proxy holds.",
		"  Unset it, or name each service's host in NO_PROXY, with forge.host set to the forge's, unless you " +
			"trust that proxy.",
		"$SSL_CERT_FILE, the certificates at /etc/workflow/certs.pem, decides whom workflow trusts with a " +
			"credential: whoever holds the key to one of them, or can change them, can read every request that " +
			"carries one.",
		"  Unset it to trust the system's own certificates, unless you chose these.",
		"jira.token in ~/.workflow.json can be read by every program you run as yourself, an agent among them.",
		readableFix,
		"messaging.webhook_url in ~/.workflow.json can be read by every program you run as yourself, an agent " +
			"among them.",
		readableFix,
	}

	if got := seenByLines(printed.Stdout); !slices.Equal(got, want) {
		t.Errorf("Seen by: %q\nwant     %q\n%s", got, want, printed.Stdout)
	}
}

func TestDoctorShowsNoCredentialOrLoginOfAnOnlooker(t *testing.T) {
	t.Parallel()

	// Arrange
	where := watchedPlace(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand)

	// Assert
	everything := printed.Stdout + printed.Stderr
	if strings.Contains(everything, jiraSecret) || strings.Contains(everything, proxyPassword) ||
		len(seenByLines(printed.Stdout)) == 0 {
		t.Errorf("doctor listed no onlooker, or showed a credential or a login:\n%s", everything)
	}
}

func TestOnlookersLeaveDoctorsVerdictAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	where := watchedPlace(t)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand)

	// Assert
	wantExit(t, err, 0)

	if len(seenByLines(printed.Stdout)) == 0 {
		t.Errorf("doctor listed no onlooker:\n%s", printed.Stdout)
	}
}

// onlookersReport is doctor --json's credentials.onlookers, as a script
// reads it.
type onlookersReport struct {
	Onlookers []struct {
		Watch string `json:"watch"`
		Where string `json:"where"`
		File  string `json:"file"`
		What  string `json:"what"`
		At    string `json:"at"`
		Fix   string `json:"fix"`
	} `json:"onlookers"`
}

// onlookersAsJSON is doctor --json's onlookers where runs, and what it
// printed.
func onlookersAsJSON(t *testing.T, where clitest.Place) (onlookersReport, string) {
	t.Helper()

	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand, "--json")

	var report struct {
		Credentials onlookersReport `json:"credentials"`
	}

	err := json.Unmarshal([]byte(printed.Stdout), &report)
	if err != nil {
		t.Fatalf("doctor --json is not JSON: %v\n%s", err, printed.Stdout)
	}

	return report.Credentials, printed.Stdout
}

func TestDoctorJSONCarriesTheOnlookers(t *testing.T) {
	t.Parallel()

	// Arrange
	where := watchedPlace(t)

	// Act
	got, output := onlookersAsJSON(t, where)

	// Assert
	listed := make([]string, 0, len(got.Onlookers))
	for _, onlooker := range got.Onlookers {
		listed = append(listed, strings.Join([]string{
			onlooker.Watch, onlooker.Where, onlooker.File, onlooker.What,
			onlooker.At,
		}, " ")+": "+onlooker.Fix)
	}

	want := []string{
		"proxy environment  $HTTPS_PROXY proxy.example.com:3128: Unset it, or name each service's host in " +
			"NO_PROXY, with forge.host set to the forge's, unless you trust that proxy.",
		"certificates environment  $SSL_CERT_FILE /etc/workflow/certs.pem: Unset it to trust the system's own " +
			"certificates, unless you chose these.",
		"readable home_file ~/.workflow.json jira.token :" + strings.TrimPrefix(readableFix, " "),
		"readable home_file ~/.workflow.json messaging.webhook_url :" + strings.TrimPrefix(readableFix, " "),
	}
	if !slices.Equal(listed, want) {
		t.Errorf("onlookers = %q\nwant        %q", listed, want)
	}

	if strings.Contains(output, jiraSecret) || strings.Contains(output, proxyPassword) {
		t.Errorf("doctor --json showed a credential or a login:\n%s", output)
	}
}

func TestDoctorJSONHasNullOnlookersWhereThereAreNone(t *testing.T) {
	t.Parallel()

	// Arrange
	where := ignoringPlace(t)

	// Act
	_, output := onlookersAsJSON(t, where)

	// Assert
	if !strings.Contains(output, `"onlookers": null`) {
		t.Errorf("doctor --json = %s, want onlookers null", output)
	}
}
