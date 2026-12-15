// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package secret is `workflow secret`: keeping a credential in the keychain,
// read from a hidden prompt or standard input and never from an argument,
// and removing it again. Each is a one-shot flow — find the keychain, name
// the item, keep or remove it — so it has no stage of its own to remember.
package secret

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// ErrNoKeychain reports a machine with no keychain to keep a credential in:
// workflow reads its credentials from the files, the environment and
// programs there instead.
var ErrNoKeychain = errors.New("no keychain here")

// ErrNoAddress reports a credential with no address to keep it for: the home
// file sets none, and none was given.
var ErrNoAddress = errors.New("no address to keep the credential for")

// ErrRepositoryAddress reports an address a repository's file sets, which
// never chooses where a credential is kept: it is given as an argument
// instead.
var ErrRepositoryAddress = errors.New("the address in effect comes from a repository's file")

// errUnknownKind is a kind of credential workflow keeps none of.
var errUnknownKind = errors.New("unknown kind of credential")

// kindJira is the one kind of credential kept so far: the Jira token.
const kindJira = "jira"

// mostArguments are the kind and the address it is kept for.
const mostArguments = 2

// NewCmd is `workflow secret`, which groups set and remove.
func NewCmd(prompt cmdkit.Prompt) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secret",
		Short: "Keep a credential in the keychain, or remove it",
		Long: "Keep a credential in the keychain, or remove it, where there is one: macOS,\n" +
			"or Linux with secret-tool and a Secret Service. There workflow reads\n" +
			"credentials from the keychain alone. Its address stays in " + config.FileName + ";\n" +
			"the value is typed at a hidden prompt or piped in, never given as an argument.",
		Args: cobra.NoArgs,
		// Runnable, so NoArgs refuses an unknown subcommand as misuse; declared
		// here, not left to cmdkit.MarkMisuse, so the generated reference shows
		// it too.
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newSetCmd(prompt), newRemoveCmd())

	return cmd
}

// newSetCmd is `workflow secret set`.
func newSetCmd(prompt cmdkit.Prompt) *cobra.Command {
	return &cobra.Command{
		Use:   "set jira [<base_url>]",
		Short: "Keep the Jira token in the keychain",
		Long: "Keep the Jira token for <base_url> in the keychain, replacing any kept for it.\n" +
			"Without <base_url>, it is the home " + config.FileName + "'s jira.base_url; one a\n" +
			"repository's file sets is given as the argument, so a repository never\n" +
			"chooses where a token is kept. The token is typed at a hidden prompt, or\n" +
			"read from standard input where that is no terminal, one trailing line\n" +
			"break dropped. Nothing is printed on stdout; a note on stderr names the\n" +
			"item, never the token. --dry-run keeps nothing.",
		Example: cmdkit.Examples(
			`workflow secret set jira                                     # typed at a hidden prompt`,
			`pass show jira | workflow secret set jira https://jira.example.com`,
		),
		ValidArgs: []string{kindJira},
		Args:      cobra.MatchAll(cobra.RangeArgs(1, mostArguments), knownKind),
		RunE: func(cmd *cobra.Command, args []string) error {
			return set(cmd, prompt, args)
		},
	}
}

// newRemoveCmd is `workflow secret remove`.
func newRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove jira [<base_url>]",
		Short: "Remove the Jira token from the keychain",
		Long: "Remove the Jira token kept for <base_url> from the keychain; one it holds\n" +
			"none for is removed already. <base_url> defaults as `secret set`'s does.\n" +
			"--dry-run removes nothing.",
		Example: cmdkit.Examples(
			`workflow secret remove jira                              # the home file's jira.base_url`,
			`workflow secret remove jira https://jira.example.com`,
		),
		ValidArgs: []string{kindJira},
		Args:      cobra.MatchAll(cobra.RangeArgs(1, mostArguments), knownKind),
		RunE:      remove,
	}
}

// knownKind refuses a kind of credential workflow keeps none of.
func knownKind(_ *cobra.Command, args []string) error {
	if args[0] != kindJira {
		return fmt.Errorf("%w %q: the kind workflow keeps is %s", errUnknownKind, args[0], kindJira)
	}

	return nil
}

// set keeps the token read through prompt in the item for the address args
// name, or says what it would keep under --dry-run.
func set(cmd *cobra.Command, prompt cmdkit.Prompt, args []string) error {
	target, err := itemFor(cmd, args)
	if err != nil {
		return err
	}

	value, err := readValue(prompt, "Jira token for "+target.address+" ("+target.from+"), not shown: ")
	if err != nil {
		return err
	}

	notes := cmdkit.NotesOf(cmd)
	if cmdkit.DryRunRequested(cmd) {
		notes.Note("dry run: would keep the " + target.said())

		return nil
	}

	err = target.item.Store(cmd.Context(), value)
	if err != nil {
		return keptBadly(err)
	}

	notes.Note("kept the " + target.said())

	return nil
}

// remove removes the token from the item for the address args name, or says
// what it would remove under --dry-run.
func remove(cmd *cobra.Command, args []string) error {
	target, err := itemFor(cmd, args)
	if err != nil {
		return err
	}

	notes := cmdkit.NotesOf(cmd)
	if cmdkit.DryRunRequested(cmd) {
		notes.Note("dry run: would remove the " + target.said())

		return nil
	}

	err = target.item.Delete(cmd.Context())
	if err != nil {
		return fmt.Errorf("removing the Jira token from %s: %w", target.item.Where(), err)
	}

	notes.Note(target.item.Where() + " holds no Jira token for " + target.address + " (" + target.from + ") now")

	return nil
}

// keptBadly is why the keychain did not keep a value: one longer than
// security reads on its one line is a usage error, as a value the command
// refuses itself is.
func keptBadly(err error) error {
	if errors.Is(err, keychain.ErrSecretNotOneLine) {
		return fmt.Errorf("%w: %w", cmdkit.ErrUsage, err)
	}

	return fmt.Errorf("keeping the Jira token: %w", err)
}

// target is the item a run keeps a token in or removes it from, and the
// address it is for with where that address came from.
type target struct {
	item    keychain.Item
	address string
	from    string
}

// said is the target in a person's words.
func (t target) said() string {
	return "Jira token for " + t.address + " (" + t.from + ") in " + t.item.Where()
}

// itemFor is the item for the address args name, once the keychain here is
// found: an address given is checked first, a usage error found with nothing
// run; then where there is no keychain the run is refused before any address
// is looked for in the files, which would only lead to that refusal.
func itemFor(cmd *cobra.Command, args []string) (target, error) {
	given, err := givenAddress(args)
	if err != nil {
		return target{}, err
	}

	finding, err := keychainHere(cmd)
	if err != nil {
		return target{}, err
	}

	address, from, err := addressFor(cmd, given)
	if err != nil {
		return target{}, err
	}

	item, err := finding.Item(keychain.JiraToken(address))
	if err != nil {
		return target{}, fmt.Errorf("reaching the keychain: %w", err)
	}

	return target{item: item, address: address, from: from}, nil
}

// keychainHere is the keychain found on this machine, refused with
// ErrNoKeychain, saying why, where there is none. A keychain that refused
// is found all the same, and its item says so when it is reached.
func keychainHere(cmd *cobra.Command) (keychain.Finding, error) {
	finding, err := cmdkit.EnvironmentOf(cmd).Process.Keychain.Find(cmd.Context())
	if err != nil {
		return keychain.Finding{}, fmt.Errorf("finding the keychain: %w", err)
	}

	if finding.Stage() == keychain.StageAbsent {
		return keychain.Finding{}, fmt.Errorf("%w (%s): workflow reads credentials from %s, "+
			"the environment and programs on this system", ErrNoKeychain, finding.Outcome().Absent(), config.FileName)
	}

	return finding, nil
}

// givenAsArgument is where an address given on the command line came from.
const givenAsArgument = "given as an argument"

// givenAddress is the address args give, without a trailing slash, or ""
// where they give none; one that is no Jira address is a usage error.
func givenAddress(args []string) (string, error) {
	if len(args) < mostArguments {
		return "", nil
	}

	err := config.CheckBaseURL(args[1])
	if err != nil {
		return "", fmt.Errorf("%w: %w", cmdkit.ErrUsage, err)
	}

	return strings.TrimRight(args[1], "/"), nil
}

// addressFor is given, the address the arguments gave, or else the home
// file's jira.base_url, and where it came from. One a repository's file sets
// in its place is refused, so that file never chooses the item a token goes
// to.
func addressFor(cmd *cobra.Command, given string) (string, string, error) {
	if given != "" {
		return given, givenAsArgument, nil
	}

	workDir, err := cmdkit.WorkingDir(cmd)
	if err != nil {
		return "", "", err
	}

	return homeAddress(workDir, cmdkit.ConfigHome(cmd))
}

// homeAddress is the jira.base_url the home file in homeDir sets, with that
// file written from homeDir, refused where the configuration in effect from
// workDir takes another from a repository's file, or where there is none.
func homeAddress(workDir, homeDir string) (string, string, error) {
	files, err := config.Locate(workDir, homeDir)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w; give the address, as `workflow secret set jira <base_url>`", ErrNoAddress, err)
	}

	home, _, err := config.LoadLayersAt(config.Files{Home: files.Home})
	if err != nil {
		return "", "", err
	}

	inEffect, _, err := config.LoadLayersAt(files)
	if err != nil {
		return "", "", err
	}

	if inEffect.Jira.BaseURL != home.Jira.BaseURL {
		return "", "", fmt.Errorf("%w: jira.base_url is set in %s; give the address, as "+
			"`workflow secret set jira <base_url>`", ErrRepositoryAddress, sanitize.Line(files.Repo))
	}

	if home.Jira.BaseURL == "" {
		return "", "", fmt.Errorf("%w: jira.base_url is not set in the home %s; set it, or give the address, as "+
			"`workflow secret set jira <base_url>`", ErrNoAddress, config.FileName)
	}

	return strings.TrimRight(home.Jira.BaseURL, "/"), "from " + workdirs.Shown(files.Home, homeDir), nil
}
