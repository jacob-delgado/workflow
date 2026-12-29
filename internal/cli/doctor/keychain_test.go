// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// The words secret-tool fails a store with, one for each refusal a probe
// tells apart.
const (
	noSessionBus        = "secret-tool: Cannot autolaunch D-Bus without X11 $DISPLAY"
	noSecretService     = "secret-tool: The name org.freedesktop.secrets was not provided by any .service files"
	noDefaultCollection = "secret-tool: Object does not exist at path “/org/freedesktop/secrets/aliases/default”"
	lockedCollection    = "secret-tool: Cannot create an item in a locked collection"
	otherRefusal        = "secret-tool: the keyring said no"
)

// lookup is secret-tool's command that reads an item.
const lookup = "lookup"

// store is secret-tool's step that keeps an item, by its first argument.
const store = "store"

// secretService is a fake secret-tool a probe meets: it keeps what a store
// hands it and reads it back, unless refusal makes every store fail with
// those words, readBack answers every lookup instead, clearRefused fails the
// clear, or hangs holds every run until its context ends.
type secretService struct {
	refusal      string
	readBack     string
	clearRefused bool
	hangs        bool
}

// platform is the Linux that reaches s through /usr/bin/secret-tool.
func (s secretService) platform() keychain.Platform {
	var kept string

	run := func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
		if s.hangs {
			<-ctx.Done()

			return nil, ctx.Err()
		}

		switch program.Args[0] {
		case store:
			return s.store(program, input, &kept)
		case lookup:
			return []byte(cmp.Or(s.readBack, kept)), nil
		default:
			return s.clear(program)
		}
	}

	return linuxWith(run, true)
}

// store keeps input in kept, or refuses as s says.
func (s secretService) store(program proc.Command, input []byte, kept *string) ([]byte, error) {
	if s.refusal != "" {
		return nil, &proc.ExitError{Program: program.Name, Code: 1, Stderr: s.refusal}
	}

	*kept = string(input)

	return nil, nil
}

// clear clears the item, or refuses as s says.
func (s secretService) clear(program proc.Command) ([]byte, error) {
	if s.clearRefused {
		return nil, &proc.ExitError{Program: program.Name, Code: 1, Stderr: otherRefusal}
	}

	return nil, nil
}

// linuxWith is a Linux whose programs run runs, with /usr/bin/secret-tool
// there or not as hasSecretTool says, and the tests' own user.
func linuxWith(run keychain.Runner, hasSecretTool bool) keychain.Platform {
	return keychain.Platform{
		GOOS: "linux", Run: run, Exists: func(string) bool { return hasSecretTool },
		CurrentUser: func() (*user.User, error) { return &user.User{Username: "fred"}, nil },
		Getenv:      func(string) string { return "" },
	}
}

// macOS is a Mac, whose keychain is never probed: a run fails the test.
func macOS(t *testing.T) keychain.Platform {
	t.Helper()

	return keychain.Platform{
		GOOS: "darwin",
		Run: func(_ context.Context, program proc.Command, _ []byte) ([]byte, error) {
			t.Errorf("doctor ran %s %v to find the macOS keychain", program.Path, program.Args)

			return nil, nil
		},
		CurrentUser: func() (*user.User, error) { return &user.User{Username: "fred", HomeDir: "/Users/fred"}, nil },
		Getenv:      func(string) string { return "" },
	}
}

// whereKept is a doctor run's Credentials row.
func whereKept(t *testing.T, platform keychain.Platform) string {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "https://jira.example.com"}}`)

	printed, _ := clitest.RunStreamsAt(t, clitest.Place{Dir: home, Home: home, Keychain: platform},
		clitest.UnusedPrompt(t), doctorCommand)

	return fieldValue(printed.Stdout, "Credentials")
}

// filesBecause is the Credentials row of a machine with no keychain, for
// reason.
func filesBecause(reason keychain.AbsentReason) string {
	return "files, the environment and programs, since " + reason.String()
}

// refusedBecause is the Credentials row of a Secret Service that refused,
// for reason.
func refusedBecause(reason keychain.UnusableReason) string {
	return "the Secret Service (/usr/bin/secret-tool), which gives none until it answers, since " +
		reason.String() + ": unlock the keyring, or answer its prompt, then run workflow doctor again"
}

func TestDoctorSaysWhereCredentialsAreKept(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		platform func(t *testing.T) keychain.Platform
		want     string
	}{
		{
			name: "the macOS keychain", platform: macOS,
			want: "the macOS keychain (/usr/bin/security) alone",
		},
		{
			name:     "the Secret Service",
			platform: func(*testing.T) keychain.Platform { return secretService{}.platform() },
			want:     "the Secret Service (/usr/bin/secret-tool) alone",
		},
		{
			name:     "a system with no keychain",
			platform: func(*testing.T) keychain.Platform { return keychain.Platform{GOOS: "plan9"} },
			want:     filesBecause(keychain.AbsentNotOffered),
		},
		{
			name:     "a Linux with no secret-tool",
			platform: func(*testing.T) keychain.Platform { return linuxWith(nil, false) },
			want:     filesBecause(keychain.AbsentNoSecretTool),
		},
		{
			name:     "a Linux with no session bus",
			platform: func(*testing.T) keychain.Platform { return secretService{refusal: noSessionBus}.platform() },
			want:     filesBecause(keychain.AbsentNoSessionBus),
		},
		{
			name:     "a session bus with no Secret Service",
			platform: func(*testing.T) keychain.Platform { return secretService{refusal: noSecretService}.platform() },
			want:     filesBecause(keychain.AbsentNoSecretService),
		},
		{
			name: "a Secret Service with no default keyring",
			platform: func(*testing.T) keychain.Platform {
				return secretService{refusal: noDefaultCollection}.platform()
			},
			want: filesBecause(keychain.AbsentNoDefaultCollection),
		},
		{
			name:     "a locked keyring",
			platform: func(*testing.T) keychain.Platform { return secretService{refusal: lockedCollection}.platform() },
			want:     refusedBecause(keychain.UnusableLocked),
		},
		{
			name:     "a keyring that refuses to keep",
			platform: func(*testing.T) keychain.Platform { return secretService{refusal: otherRefusal}.platform() },
			want:     refusedBecause(keychain.UnusableStoreRefused),
		},
		{
			name:     "a keyring that reads back another value",
			platform: func(*testing.T) keychain.Platform { return secretService{readBack: "another"}.platform() },
			want:     refusedBecause(keychain.UnusableReadBackDiffers),
		},
		{
			name:     "a keyring that will not clear",
			platform: func(*testing.T) keychain.Platform { return secretService{clearRefused: true}.platform() },
			want:     refusedBecause(keychain.UnusableClearRefused),
		},
		{
			// Holds the test for keychain.ProbeTimeout, in parallel with the
			// rest.
			name:     "a keyring that does not answer",
			platform: func(*testing.T) keychain.Platform { return secretService{hangs: true}.platform() },
			want:     refusedBecause(keychain.UnusableProbeTimedOut),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			platform := test.platform(t)

			// Act
			got := whereKept(t, platform)

			// Assert
			if got != test.want {
				t.Errorf("Credentials: %q\nwant         %q", got, test.want)
			}
		})
	}
}

// ignoringPlace is a Mac whose home file holds a Jira token and a webhook,
// and a repository under it, in a directory whose name carries a terminal's
// escape, whose file holds another token and a variable to read one from:
// each token a value no output may show, and the name an escape the Ignored
// row may not.
func ignoringPlace(t *testing.T) clitest.Place {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "https://jira.example.com", "token": "`+jiraSecret+`"}, `+
		`"messaging": {"webhook": "team", "webhook_url": "https://hooks.slack.example/services/`+jiraSecret+`"}}`)

	repo := filepath.Join(home, "repo\x1b]52;c;eA==\a")

	err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700)
	if err != nil {
		t.Fatalf("making the repository: %v", err)
	}

	clitest.WriteFile(t, repo, `{"jira": {"token": "repository-`+jiraSecret+`", "token_env": "JIRA_TOKEN"}}`)

	return clitest.Place{Dir: repo, Home: home, Keychain: macOS(t)}
}

// valueIndent is where a row's value starts, past its label.
const valueIndent = "               "

// repositoryFileShown is the repository's file in ignoringPlace, written
// from home.
const repositoryFileShown = "~/repo/.workflow.json"

// ignoredLines are the lines of doctor's Ignored row: its first and those
// indented under it, each a source or, indented further, what to do with the
// one above it.
func ignoredLines(output string) []string {
	var lines []string

	for line := range strings.SplitSeq(output, "\n") {
		if value, found := strings.CutPrefix(line, "Ignored:"); found {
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

// ignoredRows are the sources doctor's Ignored row lists, one a line.
func ignoredRows(output string) []string {
	var rows []string

	for _, line := range ignoredLines(output) {
		if !strings.HasPrefix(line, " ") {
			rows = append(rows, line)
		}
	}

	return rows
}

func TestDoctorListsEachIgnoredSourceAndNoValue(t *testing.T) {
	t.Parallel()

	// Arrange
	where := ignoringPlace(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand)

	// Assert
	shown := repositoryFileShown
	want := []string{
		"jira.token in ~/.workflow.json",
		"messaging.webhook_url in ~/.workflow.json",
		"jira.token in " + shown,
		"jira.token_env in " + shown,
	}

	if got := ignoredRows(printed.Stdout); !slices.Equal(got, want) {
		t.Errorf("Ignored: %q\nwant     %q\n%s", got, want, printed.Stdout)
	}

	if everything := printed.Stdout + printed.Stderr; strings.Contains(everything, jiraSecret) {
		t.Errorf("doctor showed a value:\n%s", everything)
	}
}

func TestDoctorSaysWhatToDoUnderEachIgnoredSource(t *testing.T) {
	t.Parallel()

	// Arrange
	where := ignoringPlace(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand)

	// Assert
	fix := "  Keep it with `workflow secret set jira`, then remove it from there."
	shown := repositoryFileShown
	want := []string{
		"jira.token in ~/.workflow.json", fix,
		"messaging.webhook_url in ~/.workflow.json",
		"  Keep it with `workflow secret set webhook`, then remove it from there.",
		"jira.token in " + shown, fix,
		"jira.token_env in " + shown, fix,
	}

	if got := ignoredLines(printed.Stdout); !slices.Equal(got, want) {
		t.Errorf("Ignored: %q\nwant     %q\n%s", got, want, printed.Stdout)
	}
}

func TestIgnoredSourcesLeaveDoctorsVerdictAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	where := ignoringPlace(t)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand)

	// Assert
	wantExit(t, err, 0)

	if len(ignoredRows(printed.Stdout)) == 0 {
		t.Errorf("doctor listed nothing ignored:\n%s", printed.Stdout)
	}
}

// credentialsReport is doctor --json's credentials, as a script reads it.
type credentialsReport struct {
	Store   string `json:"store"`
	Why     string `json:"why"`
	Ignored []struct {
		Where string `json:"where"`
		File  string `json:"file"`
		What  string `json:"what"`
		Fix   string `json:"fix"`
	} `json:"ignored"`
}

// credentialsAsJSON is doctor --json's credentials where runs.
func credentialsAsJSON(t *testing.T, where clitest.Place) (credentialsReport, string) {
	t.Helper()

	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand, "--json")

	var report struct {
		Credentials credentialsReport `json:"credentials"`
	}

	err := json.Unmarshal([]byte(printed.Stdout), &report)
	if err != nil {
		t.Fatalf("doctor --json is not JSON: %v\n%s", err, printed.Stdout)
	}

	return report.Credentials, printed.Stdout
}

func TestDoctorJSONCarriesTheIgnoredSources(t *testing.T) {
	t.Parallel()

	// Arrange
	where := ignoringPlace(t)

	// Act
	got, output := credentialsAsJSON(t, where)

	// Assert
	shown := repositoryFileShown
	fix := ": Keep it with `workflow secret set jira`, then remove it from there."
	wanted := []string{
		"home_file ~/.workflow.json jira.token" + fix,
		"home_file ~/.workflow.json messaging.webhook_url: Keep it with `workflow secret set webhook`, then remove it " +
			"from there.",
		"repository_file " + shown + " jira.token" + fix,
		"repository_file " + shown + " jira.token_env" + fix,
	}

	listed := make([]string, 0, len(got.Ignored))
	for _, source := range got.Ignored {
		listed = append(listed, source.Where+" "+source.File+" "+source.What+": "+source.Fix)
	}

	if got.Store != "keychain" || got.Why != "" || !slices.Equal(listed, wanted) {
		t.Errorf("credentials = %s, %q, %q\nwant keychain, \"\", %q", got.Store, got.Why, listed, wanted)
	}

	if strings.Contains(output, jiraSecret) {
		t.Errorf("doctor --json showed a value:\n%s", output)
	}
}

func TestDoctorJSONSaysWhyThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "https://jira.example.com", "token": "`+jiraSecret+`"}}`)
	where := clitest.Place{Dir: home, Home: home, Keychain: linuxWith(nil, false)}

	// Act
	got, output := credentialsAsJSON(t, where)

	// Assert
	if got.Store != "files" || got.Why != keychain.AbsentNoSecretTool.String() || got.Ignored != nil {
		t.Errorf("credentials = %+v, want files, %q and nothing ignored:\n%s",
			got, keychain.AbsentNoSecretTool, output)
	}
}

func TestDoctorJSONSaysWhyTheSecretServiceGivesNone(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "https://jira.example.com", "token": "`+jiraSecret+`"}}`)
	where := clitest.Place{Dir: home, Home: home, Keychain: secretService{refusal: lockedCollection}.platform()}

	// Act
	got, output := credentialsAsJSON(t, where)

	// Assert
	if got.Store != "secret_service" || got.Why != keychain.UnusableLocked.String() || len(got.Ignored) != 1 {
		t.Errorf("credentials = %+v, want secret_service, %q and the token ignored:\n%s",
			got, keychain.UnusableLocked, output)
	}
}
