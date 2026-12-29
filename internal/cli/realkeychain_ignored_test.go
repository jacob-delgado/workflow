// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Each source of a credential the keychain stands in for, planted with a
// canary of its own beside the credential the machine's own keychain keeps:
// the command that would read it sends the kept one, the fake service on
// this machine never hears the planted one, no program the source names
// runs, the source is named, and neither canary is found where it may not
// be. Every test here is skipped unless WORKFLOW_REAL_KEYCHAIN is 1, and
// they run one at a time, as realkeychain_test.go says.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// plantedVariable is the variable a jira.token_env names.
const plantedVariable = "WF_REAL_JIRA_TOKEN"

// ignoring is a world on the machine's own keychain, which keeps the
// credentials kept, beside a planted source of another, planted, whose
// program, where it names one, leaves marker once it runs.
type ignoring struct {
	where   clitest.Place
	service *recorder
	kept    []string
	planted string
	marker  string
}

// plantedProgram is a program of the test's own on its runs' PATH, named
// name, that leaves a marker as it runs and prints planted, and the marker.
func plantedProgram(t *testing.T, name, planted string) string {
	t.Helper()

	marker := filepath.Join(t.TempDir(), name+"-ran")
	clitest.WriteExecutable(t, filepath.Join(clitest.ProgramsOf(t), name),
		"#!/bin/sh\n: >'"+marker+"'\necho '"+planted+"'\n", 0o755)

	return marker
}

// planting is template with PLANTED read as planted and PROGRAM as program.
func planting(template, planted, program string) string {
	return strings.NewReplacer("PLANTED", planted, "PROGRAM", program).Replace(template)
}

// jiraIgnoring is a Jira behind a gateway whose token and header value the
// keychain keeps, and whose home file's jira section is section beside its
// address: a template planting a canary, PLANTED, or the path of a program
// that prints it, PROGRAM. plantedVariable holds the canary too.
func jiraIgnoring(t *testing.T, section string) ignoring {
	t.Helper()

	jira, token, header, planted := realJira(t), canary(t), canary(t), canary(t)
	marker := plantedProgram(t, "print-token", planted)
	program := filepath.Join(clitest.ProgramsOf(t), "print-token")
	where := realPlace(t, t.TempDir(), keychain.JiraToken(jira.url), keychain.JiraHeader(jira.url, realHeaderName))

	clitest.WriteFile(t, where.Home, `{"jira": {"base_url": "`+jira.url+`", `+planting(section, planted, program)+`}}`)
	clitest.SetVariable(t, plantedVariable, planted)
	keep(t, where, token, "jira")
	keep(t, where, header, "jira-header", realHeaderName)

	return ignoring{where: where, service: jira, kept: []string{token, header}, planted: planted, marker: marker}
}

// requireIgnored fails the test unless the run that printed and ended with
// err sent the service every credential kept and never the one planted, ran
// no program the source names, warned of it as warning once on stderr, and
// left no canary where it may not be.
func (w ignoring) requireIgnored(t *testing.T, printed clitest.Streams, err error, warning string) {
	t.Helper()

	w.requireKeptSent(t, printed, err)
	w.requireNeverSent(t, printed)

	if strings.Count(printed.Stderr, warning) != 1 {
		t.Errorf("stderr said %q; want %q once", printed.Stderr, warning)
	}
}

// requireKeptSent fails the test unless the run that printed and ended with
// err sent the service every credential kept.
func (w ignoring) requireKeptSent(t *testing.T, printed clitest.Streams, err error) {
	t.Helper()

	sent := w.service.sent()
	for number, kept := range w.kept {
		if !strings.Contains(sent, kept) {
			t.Errorf("the run = %v; the service was not sent credential %d kept (%+v)", err, number, printed)
		}
	}
}

// requireNeverSent fails the test where the service heard the planted
// canary, the source's program ran, or a canary is where it may not be: a
// kept one anywhere in the world or what was printed, a planted one in what
// was printed.
func (w ignoring) requireNeverSent(t *testing.T, printed clitest.Streams) {
	t.Helper()

	if strings.Contains(w.service.sent(), w.planted) {
		t.Error("the service was sent the planted credential")
	}

	_, err := os.Stat(w.marker)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the planted source's program ran (%v)", err)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, w.planted) {
		t.Error("the output holds the planted credential")
	}

	requireNowhere(t, w.where, printed, w.kept...)
}

// The warnings a source in the home file, or the environment, is named with.
const (
	ignoredHomeToken   = "jira.token in ~/.workflow.json is ignored"
	ignoredHomeEnv     = "jira.token_env in ~/.workflow.json is ignored"
	ignoredHomeCommand = "jira.token_command in ~/.workflow.json is ignored"
	ignoredHomeHeader  = "jira.headers." + realHeaderName + " in ~/.workflow.json is ignored"
	ignoredHomeWebhook = "messaging.webhook_url in ~/.workflow.json is ignored"
	gatewayUnplanted   = `"headers": {"` + realHeaderName + `": ""}`
)

func TestRealKeychainIgnoresAJiraTokenInTheHomeFile(t *testing.T) {
	// Arrange
	world := jiraIgnoring(t, gatewayUnplanted+`, "token": "PLANTED"`)

	// Act
	printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "issues")

	// Assert
	world.requireIgnored(t, printed, err, ignoredHomeToken)
}

func TestRealKeychainNeverReadsAJiraTokenInARepositoryFile(t *testing.T) {
	// Arrange
	world := jiraIgnoring(t, gatewayUnplanted)
	leftover := clitest.WriteFile(t, world.where.Dir, `{"jira": {"token": "`+world.planted+`"}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "issues")

	// Assert
	world.requireKeptSent(t, printed, err)
	world.requireNeverSent(t, printed)

	if strings.Contains(printed.Stderr, leftover) {
		t.Errorf("stderr said %q; want nothing of %s, which is never read", printed.Stderr, leftover)
	}
}

func TestRealKeychainIgnoresTheVariableJiraTokenEnvNames(t *testing.T) {
	// Arrange
	world := jiraIgnoring(t, gatewayUnplanted+`, "token_env": "`+plantedVariable+`"`)

	// Act
	printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "issues")

	// Assert
	world.requireIgnored(t, printed, err, ignoredHomeEnv)
}

func TestRealKeychainNeverRunsJiraTokenCommand(t *testing.T) {
	// Arrange
	world := jiraIgnoring(t, gatewayUnplanted+`, "token_command": "PROGRAM"`)

	// Act
	printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "issues")

	// Assert
	world.requireIgnored(t, printed, err, ignoredHomeCommand)
}

func TestRealKeychainIgnoresAJiraHeaderValueInTheHomeFile(t *testing.T) {
	// Arrange
	world := jiraIgnoring(t, `"headers": {"`+realHeaderName+`": "PLANTED"}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "issues")

	// Assert
	world.requireIgnored(t, printed, err, ignoredHomeHeader)
}

// slackIgnoring is a Slack login the keychain keeps, beside a home file
// whose key holds a planted secret of Slack's.
func slackIgnoring(t *testing.T, key string) ignoring {
	t.Helper()

	code, access, refresh, planted := canary(t), canary(t), canary(t), canary(t)
	slack := realSlack(t, installation(access, refresh))
	person := browserOpening(t, 0, approving(code))
	where := realPlace(t, t.TempDir())
	clitest.WriteFile(t, where.Home, `{"messaging": {"kind": "slack", "channel": "#dev", "client_id": "`+
		clitest.SlackClientID+`", "`+key+`": "`+planted+`"}}`)

	printed, err := clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")
	if err != nil {
		t.Fatalf("slack login = %v (%+v)", err, printed)
	}

	awaitBrowsed(t, person)

	return ignoring{
		where: where, service: slack, kept: []string{code, access, refresh}, planted: planted,
		marker: filepath.Join(t.TempDir(), "no-program"),
	}
}

// requireListed fails the test unless doctor's report, printed, names what
// in the home file among the sources it ignores.
func requireListed(t *testing.T, printed clitest.Streams, what string) {
	t.Helper()

	if !strings.Contains(printed.Stdout, what) {
		t.Errorf("doctor does not name %s among the sources it ignores:\n%s", what, printed.Stdout)
	}
}

func TestRealKeychainIgnoresEachSlackSecretInTheHomeFile(t *testing.T) {
	for _, key := range []string{"refresh_token", "access_token"} {
		t.Run(key, func(t *testing.T) {
			// Arrange
			world := slackIgnoring(t, key)

			// Act
			printed, _ := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "doctor", "--online")

			// Assert
			if !strings.Contains(world.service.sent(), "xoxe.xoxp-1-"+world.kept[1]) {
				t.Errorf("Slack was not asked with the access token kept:\n%s", printed.Stdout)
			}

			world.requireNeverSent(t, printed)
			requireListed(t, printed, "messaging."+key+" in ~/.workflow.json")
		})
	}
}

func TestRealKeychainIgnoresAWebhookURLInTheHomeFile(t *testing.T) {
	// Arrange
	kept, planted, forgeToken := newRecorder(t, nil), newRecorder(t, nil), canary(t)
	_, repo, forgeSettings := realForge(t, "github")
	path, plantedPath := canary(t), canary(t)
	address, plantedAddress := kept.url+"/services/"+path, planted.url+"/services/"+plantedPath
	where := realPlace(t, repo, keychain.Webhook(realWebhook), keychain.ForgeToken(forgeLoopback))
	clitest.WriteFile(t, where.Home, `{"forge": {`+forgeSettings+`}, "messaging": {"webhook": "`+realWebhook+
		`", "webhook_url": "`+plantedAddress+`"}}`)
	keep(t, where, address, "webhook")
	keep(t, where, forgeToken, "forge", forgeLoopback)

	world := ignoring{
		where: where, service: planted, kept: []string{path, forgeToken}, planted: plantedPath,
		marker: filepath.Join(t.TempDir(), "no-program"),
	}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "announce", "--yes")

	// Assert
	if err != nil || kept.requests() != 1 || planted.requests() != 0 {
		t.Errorf("announce --yes = %v (%+v), posting %d times to the webhook kept and %d to the file's; want one, none",
			err, printed, kept.requests(), planted.requests())
	}

	world.requireNeverSent(t, printed)

	if strings.Count(printed.Stderr, ignoredHomeWebhook) != 1 {
		t.Errorf("stderr said %q; want %q once", printed.Stderr, ignoredHomeWebhook)
	}
}

// forgeIgnoring is a forge of forgeKind whose token the keychain keeps,
// beside a home file whose forge section sets more, the settings after its
// kind and host, a template that may plant a canary, PLANTED; gh and glab
// print the canary and leave their markers.
func forgeIgnoring(t *testing.T, forgeKind, more string) (ignoring, string) {
	t.Helper()

	token, planted := canary(t), canary(t)
	service, repo, forgeSettings := realForge(t, forgeKind)
	where := realPlace(t, repo, keychain.ForgeToken(forgeLoopback))
	ghRan, glabRan := plantedProgram(t, "gh", planted), plantedProgram(t, "glab", planted)

	clitest.WriteFile(t, where.Home, `{"forge": {`+forgeSettings+planting(more, planted, "")+`}}`)
	keep(t, where, token, "forge", forgeLoopback)

	return ignoring{where: where, service: service, kept: []string{token}, planted: planted, marker: ghRan}, glabRan
}

func TestRealKeychainIgnoresAForgeTokenInTheHomeFile(t *testing.T) {
	// Arrange
	world, _ := forgeIgnoring(t, "github", `, "token": "PLANTED"`)

	// Act
	printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	if !strings.Contains(world.service.sent(), world.kept[0]) {
		t.Errorf("doctor --online = %v; the forge was not sent the token kept:\n%s", err, printed.Stdout)
	}

	world.requireNeverSent(t, printed)
	requireListed(t, printed, "forge.token in ~/.workflow.json")
}

func TestRealKeychainIgnoresEachForgeTokenVariable(t *testing.T) {
	for _, name := range forge.TokenVariables() {
		t.Run(name, func(t *testing.T) {
			// Arrange
			kind := map[bool]string{false: "github", true: "gitlab"}[strings.Contains(name, "LAB")]
			world, _ := forgeIgnoring(t, kind, "")
			clitest.SetVariable(t, name, world.planted)

			// Act
			printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "doctor", "--online")

			// Assert
			if !strings.Contains(world.service.sent(), world.kept[0]) {
				t.Errorf("doctor --online = %v; the forge was not sent the token kept:\n%s", err, printed.Stdout)
			}

			world.requireNeverSent(t, printed)
			requireListed(t, printed, "$"+name+" in the environment")
		})
	}
}

func TestRealKeychainGoesThroughGhOrGlabUnderForgeCLI(t *testing.T) {
	for forgeKind, program := range map[string]string{"github": "gh", "gitlab": "glab"} {
		t.Run(forgeKind, func(t *testing.T) {
			// Arrange
			// The token kept is not what the requests carry: forge.cli hands
			// them to the forge's CLI, which here prints a canary, no answer.
			world, glabRan := forgeIgnoring(t, forgeKind, `, "cli": true`)
			ran := map[string]string{"gh": world.marker, "glab": glabRan}[program]

			// Act
			printed, err := clitest.RunStreamsAt(t, world.where, clitest.UnusedPrompt(t), "doctor", "--online")

			// Assert
			_, statErr := os.Stat(ran)
			if statErr != nil {
				t.Errorf("doctor --online = %v; %s never ran (%v):\n%s", err, program, statErr, printed.Stdout)
			}

			if strings.Contains(world.service.sent(), world.kept[0]) {
				t.Error("the forge was sent the token kept, which forge.cli routes around")
			}

			if strings.Contains(printed.Stdout+printed.Stderr, world.planted) {
				t.Errorf("the output holds what %s printed", program)
			}

			requireNowhere(t, world.where, printed, world.kept...)

			if strings.Contains(printed.Stdout+printed.Stderr, "forge.cli in ~/.workflow.json") {
				t.Errorf("doctor names forge.cli among the sources it ignores:\n%s", printed.Stdout)
			}
		})
	}
}

func TestRealKeychainIgnoresASlackAPIOffThisMachine(t *testing.T) {
	// Arrange
	where := realPlace(t, t.TempDir())
	clitest.WriteFile(t, where.Home, `{"messaging": {"kind": "slack", "client_id": "`+clitest.SlackClientID+`"}}`)
	host := strings.ToLower(canary(t))
	clitest.SetVariable(t, credentials.SlackAPIVariable, "https://"+host+".example.invalid")

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	warning := "$" + credentials.SlackAPIVariable + " in the environment is ignored"
	if err != nil || strings.Count(printed.Stderr, warning) != 1 {
		t.Errorf("config show = %v, stderr %q; want %q once", err, printed.Stderr, warning)
	}

	if strings.Contains(strings.ToLower(printed.Stdout+printed.Stderr), host) {
		t.Error("the output names the planted Slack API's host")
	}
}
