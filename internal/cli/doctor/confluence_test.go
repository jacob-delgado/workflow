// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

// doctor shows Confluence's address and how its requests sign in, and,
// online, asks Confluence whom its token signs in as, refusing an anonymous
// answer, saying where the token came from and never what it is.

import (
	"context"
	"encoding/json"
	"net/http"
	"os/user"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// rejectedStatus is the status of a credential the service refused.
const rejectedStatus = "rejected"

// keepingNothing is a Mac whose keychain keeps no item: security finds
// none it is asked for.
func keepingNothing() keychain.Platform {
	return keychain.Platform{
		GOOS: "darwin",
		Run: func(context.Context, proc.Command, []byte) ([]byte, error) {
			return nil, &proc.ExitError{Program: "security", Code: 44, Stderr: "could not be found"}
		},
		CurrentUser: func() (*user.User, error) { return &user.User{Username: "ana", HomeDir: "/Users/ana"}, nil },
		Getenv:      func(string) string { return "" },
	}
}

// confluenceResult is doctor --json's line for Confluence, and the
// configuration's facts about it.
type confluenceResult struct {
	Configuration struct {
		URL      string `json:"confluence_url"`
		AuthMode string `json:"confluence_auth_mode"`
	} `json:"configuration"`
	Credentials struct {
		Results []struct {
			Service string `json:"service"`
			Status  string `json:"status"`
			Detail  string `json:"detail"`
			Source  string `json:"source"`
		} `json:"results"`
	} `json:"credentials"`
}

// confluenceLine is the line of results naming Confluence, or none.
func (r confluenceResult) confluenceLine() (string, string, string) {
	for _, line := range r.Credentials.Results {
		if line.Service == "confluence" {
			return line.Status, line.Detail, line.Source
		}
	}

	return "", "", ""
}

func TestDoctorShowsConfluencesAddressAndAuthMode(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence("https://wiki.example.com/confluence"))

	// Act
	output, _ := clitest.Run(t, dir, doctorCommand)

	// Assert
	if !strings.Contains(output, "https://wiki.example.com/confluence (bearer token)") ||
		strings.Contains(output, clitest.ConfluenceToken) {
		t.Errorf("doctor does not show Confluence's address and bearer, or shows its token:\n%s", output)
	}
}

func TestDoctorOnlineSaysWhomTheConfluenceTokenSignsInAs(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence(clitest.WorkingConfluence(t)))

	// Act
	output, err := clitest.Run(t, dir, doctorCommand, "--online")

	// Assert
	if !strings.Contains(output, "authenticates as Ana Example (ana) (token from the configuration file)") ||
		strings.Contains(output, clitest.ConfluenceToken) {
		t.Errorf("doctor --online = %v, want Confluence's user named and its token unshown:\n%s", err, output)
	}
}

func TestDoctorOnlineNamesTheLoginAloneWhereConfluenceWithholdsTheName(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	fake.Answer("/rest/api/user/current", `{"type":"known","username":"ana","displayName":""}`)

	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence(fake.URL))

	// Act
	output, err := clitest.Run(t, dir, doctorCommand, "--online")

	// Assert
	if !strings.Contains(output, "authenticates as ana (token from the configuration file)") {
		t.Errorf("doctor --online = %v, want the login alone:\n%s", err, output)
	}
}

func TestDoctorOnlineRefusesAnAnonymousConfluenceAnswer(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	fake.Answer("/rest/api/user/current", clitest.ConfluenceAnonymous)

	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence(fake.URL))

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), doctorCommand, "--online", "--json")

	// Assert
	wantExit(t, err, 3)

	var report confluenceResult

	decodeErr := json.Unmarshal([]byte(printed.Stdout), &report)
	if decodeErr != nil {
		t.Fatalf("doctor --json is not JSON: %v\n%s", decodeErr, printed.Stdout)
	}

	if status, _, _ := report.confluenceLine(); status != rejectedStatus {
		t.Errorf("Confluence's line says %q, want rejected:\n%s", status, printed.Stdout)
	}
}

func TestDoctorOnlineSaysTheConfluenceTokenIsMissingFromTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	home := clitest.Home(t)
	clitest.WriteFile(t, home, clitest.WithConfluence(fake.URL))
	where := clitest.Place{Dir: t.TempDir(), Home: home, Keychain: keepingNothing()}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand, "--online")

	// Assert
	if err == nil || !strings.Contains(printed.Stdout, "workflow secret set confluence") || len(fake.Asked()) != 0 {
		t.Errorf("doctor --online = %v after %d asks; want the token missing, saying how to keep it, "+
			"Confluence unasked:\n%s", err, len(fake.Asked()), printed.Stdout)
	}
}

func TestDoctorOnlineLeavesAnUnconfiguredConfluenceUnchecked(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteConfigFor(t, clitest.Home(t), clitest.WorkingJira(t))

	// Act
	output, _ := clitest.Run(t, dir, doctorCommand, "--online", "--json")

	// Assert
	var report confluenceResult

	err := json.Unmarshal([]byte(output), &report)
	if err != nil {
		t.Fatalf("doctor --json is not JSON: %v\n%s", err, output)
	}

	if status, detail, _ := report.confluenceLine(); status != "unchecked" || !strings.Contains(detail, "not configured") {
		t.Errorf("Confluence's line is %q, %q; want it unchecked, not configured", status, detail)
	}
}

func TestDoctorJSONCarriesConfluencesURLAndAuthModeAndTokensSource(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	address := clitest.WorkingConfluence(t)
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence(address))

	// Act
	output, _ := clitest.Run(t, dir, doctorCommand, "--online", "--json")

	// Assert
	var report confluenceResult

	err := json.Unmarshal([]byte(output), &report)
	if err != nil {
		t.Fatalf("doctor --json is not JSON: %v\n%s", err, output)
	}

	status, _, source := report.confluenceLine()
	if report.Configuration.URL != address || report.Configuration.AuthMode != "bearer token" || status != "ok" ||
		source != "file" || strings.Contains(output, clitest.ConfluenceToken) {
		t.Errorf("doctor --json = %+v, Confluence %s from %q; want its address, bearer, ok from the file:\n%s",
			report.Configuration, status, source, output)
	}
}

func TestDoctorOnlineExitsFiveWhenConfluenceDoesNotAnswer(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), `{"jira": {"base_url": "`+clitest.WorkingJira(t)+`", "token": "t"}, `+
		`"confluence": {"base_url": "http://127.0.0.1:9", "token": "`+clitest.ConfluenceToken+`"}, `+
		clitest.SlackWebhook+`}`)

	// Act
	output, err := clitest.Run(t, dir, doctorCommand, "--online")

	// Assert
	wantExit(t, err, 5)

	if strings.Contains(output, clitest.ConfluenceToken) {
		t.Errorf("doctor --online printed the Confluence token:\n%s", output)
	}
}
