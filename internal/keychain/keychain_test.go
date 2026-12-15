// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

import (
	"context"
	"errors"
	"os/user"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// securityProgram is the program the keychain drives.
const securityProgram = "security"

// macOS is the system whose keychain is reached through security.
const macOS = "darwin"

// errKeychainLocked stands in for security refusing to store.
var errKeychainLocked = errors.New("security: exit status 51")

// errUnknownUser stands in for the OS failing to look up the current user.
var errUnknownUser = errors.New("user: unknown userid 501")

// ran is one program a fake Runner was asked to run, and what it was handed on
// its standard input.
type ran struct {
	program proc.Command
	input   string
}

// recordingRunner is a Runner that records what it is asked to run and
// answers with err, or, where err is nil, as a security that keeps what it is
// handed does.
func recordingRunner(runs *[]ran, err error) keychain.Runner {
	keeping := securityKeeping()

	return func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
		*runs = append(*runs, ran{program: program, input: string(input)})

		if err != nil {
			return nil, err
		}

		return keeping(ctx, program, input)
	}
}

// securityKeeping is a fake security that keeps the secret each
// add-generic-password line on its input hands it, under that line's service,
// answers find-generic-password -w with the secret kept under the service
// asked for, and delete-generic-password by forgetting it, exiting 44 where
// none is kept.
func securityKeeping() keychain.Runner {
	kept := map[string]string{}

	return func(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
		if program.Args[0] == "-i" {
			words := securityWords(string(input))
			kept[wordAfter(words, "-s")] = wordAfter(words, "-w")

			return nil, nil
		}

		service := wordAfter(program.Args, "-s")

		secret, ok := kept[service]
		if !ok {
			return nil, exitedWith(44)
		}

		if program.Args[0] == "delete-generic-password" {
			delete(kept, service)

			return nil, nil
		}

		return []byte(secret + "\n"), nil
	}
}

// securityWords splits a line of security's input into its words, as its own
// parser does: a double-quoted word may hold spaces, and a backslash takes the
// next character as it is.
func securityWords(line string) []string {
	var (
		words           []string
		word            strings.Builder
		quoted, escaped bool
	)

	for _, char := range strings.TrimSuffix(line, "\n") {
		switch {
		case escaped:
			escaped = false

			word.WriteRune(char)
		case char == '\\':
			escaped = true
		case char == '"':
			quoted = !quoted
		case char == ' ' && !quoted:
			words = append(words, word.String())
			word.Reset()
		default:
			word.WriteRune(char)
		}
	}

	return append(words, word.String())
}

// wordAfter is the word that follows flag in words, or "" where none does.
func wordAfter(words []string, flag string) string {
	at := slices.Index(words, flag)
	if at < 0 || at+1 == len(words) {
		return ""
	}

	return words[at+1]
}

// onMacOS is macOS running security through run, for the user lookup finds,
// with $USER set to user.
func onMacOS(run keychain.Runner, lookup keychain.UserLookup, user string) keychain.Platform {
	return keychain.Platform{GOOS: macOS, Run: run, CurrentUser: lookup, Getenv: userIs(user)}
}

// loggedInAs is a user lookup that finds a user whose login name is name.
func loggedInAs(name string) keychain.UserLookup {
	return func() (*user.User, error) {
		return &user.User{Username: name}, nil
	}
}

// failedLookup is a user lookup the OS cannot answer.
func failedLookup() (*user.User, error) {
	return nil, errUnknownUser
}

// userIs is a getenv in which $USER is name and nothing else is set.
func userIs(name string) func(string) string {
	return func(key string) string {
		if key == "USER" {
			return name
		}

		return ""
	}
}

// jiraItem is the service a Jira token is kept under for one address, a name
// holding a space.
const jiraItem = "workflow-jira https://jira.example.com"

// storerFor is the macOS store for a user logged in as jacob, running
// security through a recordingRunner that answers with err.
func storerFor(
	t *testing.T, runs *[]ran, err error,
) func(ctx context.Context, service keychain.Service, secret string) error {
	t.Helper()

	return storeOn(t, onMacOS(recordingRunner(runs, err), loggedInAs(loginName), ""))
}

// storeOn keeps a secret under the service named, in the item the keychain
// platform offers finds for it, as every caller of Finding.Item does.
func storeOn(
	t *testing.T, platform keychain.Platform,
) func(ctx context.Context, service keychain.Service, secret string) error {
	t.Helper()

	return func(ctx context.Context, service keychain.Service, secret string) error {
		finding, err := keychain.Remembered(platform).Find(ctx)
		if err != nil {
			return err
		}

		item, err := finding.Item(service)
		if err != nil {
			return err
		}

		return item.Store(ctx, secret)
	}
}

// itemOn is the item for service in the keychain platform offers, found as
// the command finds it.
func itemOn(t *testing.T, platform keychain.Platform, service keychain.Service) keychain.Item {
	t.Helper()

	finding, err := keychain.Remembered(platform).Find(t.Context())
	if err != nil {
		t.Fatalf("finding the keychain: %v", err)
	}

	item, err := finding.Item(service)
	if err != nil {
		t.Fatalf("the keychain's item %s: %v", service, err)
	}

	return item
}

func TestEachJiraAddressNamesAnItemOfItsOwn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		base string
		want keychain.Service
	}{
		"an address":                {base: "https://jira.example.com", want: jiraItem},
		"another address":           {base: "https://jira.other.example", want: "workflow-jira https://jira.other.example"},
		"an address with a path":    {base: "https://example.com/jira", want: "workflow-jira https://example.com/jira"},
		"the same address, slashed": {base: "https://jira.example.com//", want: jiraItem},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := keychain.JiraToken(tt.base)

			// Assert
			if got != tt.want {
				t.Errorf("JiraToken(%q) = %q, want %q", tt.base, got, tt.want)
			}
		})
	}
}

func TestAKeychainStoreSavesUnderTheServiceNamedUpdatably(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	store := storerFor(t, &runs, nil)

	// Act
	err := store(t.Context(), jiraItem, "s3cret")
	// Assert
	if err != nil {
		t.Errorf("store = %v, want the secret kept", err)
	}

	want := ran{
		program: proc.Command{Name: securityProgram, Args: []string{"-i"}},
		input:   `add-generic-password -U -a "jacob" -s "workflow-jira https://jira.example.com" -w "s3cret"` + "\n",
	}
	if len(runs) != 2 || runs[0].program.Name != want.program.Name ||
		!slices.Equal(runs[0].program.Args, want.program.Args) || runs[0].input != want.input {
		t.Errorf("store ran %+v, want %+v, then the secret read back", runs, want)
	}
}

func TestAKeychainStoreKeepsTheSecretOutOfTheArguments(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	store := storerFor(t, &runs, nil)

	// Act
	err := store(t.Context(), jiraItem, "s3cret")

	// Assert
	if err != nil || len(runs) != 2 {
		t.Fatalf("store ran %d programs, %v; want the store and its read back", len(runs), err)
	}

	for _, arg := range append([]string{runs[0].program.Name}, runs[0].program.Args...) {
		if strings.Contains(arg, "s3cret") {
			t.Errorf("the secret is in the command's arguments: %q", runs[0].program.Args)
		}
	}

	if !strings.Contains(runs[0].input, "s3cret") {
		t.Errorf("the secret is not on the command's input: %q", runs[0].input)
	}
}

func TestAKeychainStoreQuotesTheSecretForSecurity(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		plain, quoted string
	}{
		"spaces":         {plain: "two words", quoted: `"two words"`},
		"a double quote": {plain: `say "hi"`, quoted: `"say \"hi\""`},
		"a backslash":    {plain: `back\slash\`, quoted: `"back\\slash\\"`},
		"shell words":    {plain: `it's $HOME; #x`, quoted: `"it's $HOME; #x"`},
		"empty":          {plain: "", quoted: `""`},
	}

	for name, secret := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			store := storerFor(t, &runs, nil)

			// Act
			err := store(t.Context(), jiraItem, secret.plain)

			// Assert
			want := `add-generic-password -U -a "jacob" -s "` + jiraItem + `" -w ` + secret.quoted + "\n"
			if err != nil || len(runs) != 2 || runs[0].input != want {
				t.Errorf("store(%q) sent %+v, %v; want the line %q, then a read back", secret.plain, runs, err, want)
			}
		})
	}
}

func TestAKeychainStoreRefusesASecretThatCannotBeOneLine(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"a line break": "first\nsecond",
		"a NUL byte":   "cut\x00short",
		"too long":     strings.Repeat("x", 4096),
	}

	for name, secret := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			store := storerFor(t, &runs, nil)

			// Act
			err := store(t.Context(), jiraItem, secret)

			// Assert
			if !errors.Is(err, keychain.ErrSecretNotOneLine) {
				t.Errorf("store = %v; want ErrSecretNotOneLine", err)
			}

			if len(runs) != 0 {
				t.Errorf("store ran %d programs for a refused secret, want none", len(runs))
			}
		})
	}
}

// security -i reads each line of its input as a command, so a name or an
// account holding a line break would hand it a second command of the name's
// choosing, and one holding a NUL would cut the line short. Any other
// control character is refused alike, so a name never carries one into a
// keychain, nor from it into a line a person reads.
func TestStoreHandsSecurityOneLine(t *testing.T) {
	t.Parallel()

	injected, escape := "\ndelete-keychain login.keychain", "\x1b]52;c;x\x07"
	cases := map[string]struct {
		service keychain.Service
		user    string
	}{
		"a line break in the service": {service: keychain.Slack + keychain.Service(injected), user: loginName},
		"a NUL in the service":        {service: keychain.Slack + "\x00", user: loginName},
		"an escape in the service":    {service: keychain.Slack + keychain.Service(escape), user: loginName},
		"a line break in the account": {service: keychain.Slack, user: loginName + injected},
		"a NUL in the account":        {service: keychain.Slack, user: loginName + "\x00"},
		"an escape in the account":    {service: keychain.Slack, user: loginName + escape},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			store := storeOn(t, onMacOS(recordingRunner(&runs, nil), failedLookup, tt.user))

			// Act
			err := store(t.Context(), tt.service, "s3cret")

			// Assert
			if !errors.Is(err, keychain.ErrNameNotPrintable) || len(runs) != 0 {
				t.Errorf("store = %v after %d runs; want ErrNameNotPrintable and security never run", err, len(runs))
			}
		})
	}
}

// A name is refused whatever is asked of its item, not only a store.
func TestReadOfAnItemNamedWithAControlCharacterRunsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	item := itemOn(t, onMacOS(recordingRunner(&runs, nil), failedLookup, loginName), keychain.Slack+"\x1b[2J")

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNameNotPrintable) || len(runs) != 0 {
		t.Errorf("read = %v after %d runs; want ErrNameNotPrintable and security never run", err, len(runs))
	}
}

func TestAKeychainStoreReportsARefusedStore(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	store := storerFor(t, &runs, errKeychainLocked)

	// Act
	err := store(t.Context(), jiraItem, "s3cret")

	// Assert
	if !errors.Is(err, keychain.ErrNotKept) {
		t.Errorf("store = %v; want ErrNotKept", err)
	}
}

// security reads the secret on its input, and what it prints as it fails can
// quote that input back, so a refused store is told by its exit status alone.
func TestAKeychainStoreTellsARefusedStoreWithoutWhatSecurityPrinted(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	printed := &proc.ExitError{Program: securityProgram, Code: 1, Stderr: `add-generic-password -w "s3cret": failed`}
	store := storerFor(t, &runs, printed)

	// Act
	err := store(t.Context(), jiraItem, "s3cret")

	// Assert
	if !errors.Is(err, keychain.ErrNotKept) || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("store = %v; want ErrNotKept told without the secret security echoed", err)
	}
}

// A security that never answers must not hold config init open, so the store
// runs it under proc.DefaultRunTimeout, the bound proc.Run gives a quick read.
func TestAKeychainStoreBoundsSecurityByTheDefaultRunTimeout(t *testing.T) {
	t.Parallel()

	// Arrange
	var (
		deadline time.Time
		bounded  bool
	)

	keeping := securityKeeping()
	runner := func(ctx context.Context, program proc.Command, input []byte) ([]byte, error) {
		deadline, bounded = ctx.Deadline()

		return keeping(ctx, program, input)
	}
	store := storeOn(t, onMacOS(runner, loggedInAs(loginName), ""))
	before := time.Now()

	// Act
	err := store(t.Context(), jiraItem, "s3cret")
	after := time.Now()

	// Assert
	if err != nil || !bounded {
		t.Fatalf("store = %v, with security given a deadline %t; want it run under one", err, bounded)
	}

	if deadline.Before(before.Add(proc.DefaultRunTimeout)) || deadline.After(after.Add(proc.DefaultRunTimeout)) {
		t.Errorf("security's deadline is %s after the store began, want %s", deadline.Sub(before), proc.DefaultRunTimeout)
	}
}

func TestAKeychainStoreNamesTheAccountAfterTheUser(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		lookup  keychain.UserLookup
		user    string
		account string
	}{
		"the current user's login name": {lookup: loggedInAs(loginName), user: "someone-else", account: `"jacob"`},
		"$USER when the lookup fails":   {lookup: failedLookup, user: "fallback", account: `"fallback"`},
		"$USER when the user has no login name": {
			lookup: loggedInAs(""), user: "fallback", account: `"fallback"`,
		},
		"a name quoted for security": {lookup: failedLookup, user: `two "words"`, account: `"two \"words\""`},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			store := storeOn(t, onMacOS(recordingRunner(&runs, nil), tt.lookup, tt.user))

			// Act
			err := store(t.Context(), jiraItem, "s3cret")

			// Assert
			want := "add-generic-password -U -a " + tt.account + ` -s "` + jiraItem + `" -w "s3cret"` + "\n"
			if err != nil || len(runs) != 2 || runs[0].input != want {
				t.Errorf("store sent %+v, %v; want the line %q, then a read back", runs, err, want)
			}
		})
	}
}

func TestAKeychainStoreRefusesWithoutAnAccountName(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		lookup keychain.UserLookup
		causes []error
	}{
		"the lookup fails": {lookup: failedLookup, causes: []error{keychain.ErrNoAccount, errUnknownUser}},
		"no login name":    {lookup: loggedInAs(""), causes: []error{keychain.ErrNoAccount}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var runs []ran

			store := storeOn(t, onMacOS(recordingRunner(&runs, nil), tt.lookup, ""))

			// Act
			err := store(t.Context(), jiraItem, "s3cret")

			// Assert
			for _, cause := range tt.causes {
				if !errors.Is(err, cause) {
					t.Errorf("store = %v; want it to wrap %v", err, cause)
				}
			}

			if len(runs) != 0 {
				t.Errorf("store ran %d programs without an account, want none", len(runs))
			}
		})
	}
}

func TestAForgeTokensItemIsNamedForItsHost(t *testing.T) {
	t.Parallel()

	// Act
	service := keychain.ForgeToken("github.example.com")

	// Assert
	if service != "workflow-forge github.example.com" {
		t.Errorf("ForgeToken = %q, want workflow-forge and the host", service)
	}
}

func TestAWebhooksItemIsNamedForItsName(t *testing.T) {
	t.Parallel()

	// Act
	service := keychain.Webhook("team releases")

	// Assert
	if service != "workflow-webhook team releases" {
		t.Errorf("Webhook = %q, want workflow-webhook and the name", service)
	}
}
