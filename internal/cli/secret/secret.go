// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package secret is `workflow secret`: keeping a credential in the keychain,
// typed at a hidden prompt and never piped in or given as an argument, and
// removing it again once confirmed. Both need the person at a terminal, and
// neither takes --yes, so no program keeps or removes a credential for them.
// Each is a one-shot flow — find the keychain, name the item, keep or remove
// it — so it has no stage of its own to remember.
package secret

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/tier"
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

// errNoHost is a host given that names none.
var errNoHost = errors.New("not a host")

// mostArguments are the kind and the address it is kept for.
const mostArguments = 2

// NewCmd is `workflow secret`, which groups set and remove.
func NewCmd(prompt cmdkit.Prompt) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "secret",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Keep a credential in the keychain, or remove it",
		Long: "Keep a credential in the keychain, or remove it, where there is one: macOS,\n" +
			"or Linux with secret-tool and a Secret Service. There workflow reads\n" +
			"credentials from the keychain alone. Its address stays in " + config.FileName + ";\n" +
			"the value is typed at a hidden prompt, never piped in or given as an argument.\n" +
			"Both commands need a terminal and take no --yes: a credential is kept or\n" +
			"removed by the person at one, never by a program.",
		Args: cobra.NoArgs,
		// Runnable, so NoArgs refuses an unknown subcommand as misuse; declared
		// here, not left to cmdkit.MarkMisuse, so the generated reference shows
		// it too.
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newSetCmd(prompt), newRemoveCmd(prompt))

	return cmd
}

// kindsHelp is the help each command gives of the kinds and their addresses.
const kindsHelp = "The kinds, and the address each is kept for:\n" +
	"  jira  [<base_url>]  the Jira token; the home " + config.FileName + "'s jira.base_url\n" +
	"  forge [<host>]      the forge token; the base remote's host, or else the\n" +
	"                      home " + config.FileName + "'s forge.host\n" +
	"  webhook [<name>]    a webhook's URL; the home " + config.FileName + "'s messaging.webhook\n" +
	"  jira-header <Name>  a jira.headers value, for the home " + config.FileName + "'s\n" +
	"                      jira.base_url\n" +
	"  confluence [<base_url>]\n" +
	"                      the Confluence token; the home " + config.FileName + "'s\n" +
	"                      confluence.base_url\n" +
	"A default a repository's file overrides is refused: the address is then\n" +
	"given as the argument, so a repository never chooses where a credential is\n" +
	"kept."

// newSetCmd is `workflow secret set`.
func newSetCmd(prompt cmdkit.Prompt) *cobra.Command {
	return &cobra.Command{
		Use:         "set <kind> [<address>]",
		Annotations: cmdkit.Makes(tier.SecretSet),
		Short:       "Keep a credential in the keychain",
		Long: "Keep a credential of <kind> for <address> in the keychain, replacing any kept\n" +
			"for it. The value is typed at a hidden prompt; with no terminal to type it at\n" +
			"it is refused, exit 2, and nothing piped in is read. Nothing is printed on\n" +
			"stdout; a note on stderr names the item, never the value. --dry-run keeps\n" +
			"nothing.\n\n" + kindsHelp,
		Example: cmdkit.Examples(
			`workflow secret set jira                                 # the home file's jira.base_url`,
			`workflow secret set jira https://jira.example.com`,
			`workflow secret set forge github.com`,
			`workflow secret set webhook releases                     # then set messaging.webhook`,
			`workflow secret set jira-header X-Gateway`,
			`workflow secret set confluence https://wiki.example.com`,
		),
		ValidArgs: words(),
		Args:      cobra.MatchAll(cobra.RangeArgs(1, mostArguments), knownKind),
		RunE: func(cmd *cobra.Command, args []string) error {
			return set(cmd, prompt, args)
		},
	}
}

// newRemoveCmd is `workflow secret remove`.
func newRemoveCmd(prompt cmdkit.Prompt) *cobra.Command {
	return &cobra.Command{
		Use:         "remove <kind> [<address>]",
		Annotations: cmdkit.Makes(tier.SecretRemove),
		Short:       "Remove a credential from the keychain",
		Long: "Remove the credential of <kind> kept for <address> from the keychain, once you\n" +
			"confirm it at the terminal; one it holds none for is removed already. With no\n" +
			"terminal to answer the question it is refused, exit 2. <address> defaults as\n" +
			"`secret set`'s does. --dry-run removes nothing and asks nothing.\n\n" + kindsHelp,
		Example: cmdkit.Examples(
			`workflow secret remove jira                              # the home file's jira.base_url`,
			`workflow secret remove forge github.com`,
		),
		ValidArgs: words(),
		Args:      cobra.MatchAll(cobra.RangeArgs(1, mostArguments), knownKind),
		RunE: func(cmd *cobra.Command, args []string) error {
			return remove(cmd, prompt, args)
		},
	}
}

// knownKind refuses a kind of credential workflow keeps none of.
func knownKind(_ *cobra.Command, args []string) error {
	if _, known := kinds()[args[0]]; !known {
		return fmt.Errorf("%w %q: the kinds workflow keeps are %s", errUnknownKind, args[0],
			strings.Join(words(), ", "))
	}

	return nil
}

// set keeps the value read through prompt in the item for the kind and
// address args name, or says what it would keep under --dry-run.
func set(cmd *cobra.Command, prompt cmdkit.Prompt, args []string) error {
	target, err := itemFor(cmd, args)
	if err != nil {
		return err
	}

	value, err := readValue(prompt, target.question())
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
		return keptBadly(target.kind, err)
	}

	notes.Note("kept the " + target.said())

	return nil
}

// remove removes the value from the item for the kind and address args
// name once the person at the terminal confirms it through prompt, or says
// what it would remove under --dry-run.
func remove(cmd *cobra.Command, prompt cmdkit.Prompt, args []string) error {
	target, err := itemFor(cmd, args)
	if err != nil {
		return err
	}

	notes := cmdkit.NotesOf(cmd)
	if cmdkit.DryRunRequested(cmd) {
		notes.Note("dry run: would remove the " + target.said())

		return nil
	}

	confirmed, err := cmdkit.Confirm(prompt, "Remove the "+target.said()+"?")
	if errors.Is(err, cmdkit.ErrNoTerminal) {
		return atATerminal()
	}

	if err != nil || !confirmed {
		notes.Note("Nothing removed.")

		return err
	}

	err = target.item.Delete(cmd.Context())
	if err != nil {
		return fmt.Errorf("removing the %s from %s: %w", target.kind.noun, target.item.Where(), err)
	}

	notes.Note(target.item.Where() + " holds no " + target.kind.noun + " for " + target.address + " (" +
		target.from + ") now")

	return nil
}

// keptBadly is why the keychain did not keep a value of kind: one longer
// than security reads on its one line is a usage error, as a value the
// command refuses itself is.
func keptBadly(kind kind, err error) error {
	if errors.Is(err, keychain.ErrSecretNotOneLine) {
		return fmt.Errorf("%w: %w", cmdkit.ErrUsage, err)
	}

	return fmt.Errorf("keeping the %s: %w", kind.noun, err)
}

// target is the item a run keeps a value in or removes it from, its kind,
// and the address it is for with where that address came from.
type target struct {
	item    keychain.Item
	kind    kind
	address string
	from    string
}

// said is the target in a person's words.
func (t target) said() string {
	return t.kind.noun + " for " + t.address + " (" + t.from + ") in " + t.item.Where()
}

// question is the hidden prompt's question for the target's value.
func (t target) question() string {
	return strings.ToUpper(t.kind.noun[:1]) + t.kind.noun[1:] + " for " + t.address + " (" + t.from + "), not shown: "
}

// itemFor is the item for the kind and address args name, once the keychain
// here is found: an address given is checked first, a usage error found with
// nothing run; then where there is no keychain the run is refused before any
// address is looked for, which would only lead to that refusal.
func itemFor(cmd *cobra.Command, args []string) (target, error) {
	kind := kinds()[args[0]]

	given, err := givenAddress(kind, args)
	if err != nil {
		return target{}, err
	}

	finding, err := keychainHere(cmd)
	if err != nil {
		return target{}, err
	}

	located, err := kind.locate(cmd, given)
	if err != nil {
		return target{}, err
	}

	item, err := finding.Item(located.service)
	if err != nil {
		return target{}, fmt.Errorf("reaching the keychain: %w", err)
	}

	return target{item: item, kind: kind, address: located.address, from: located.from}, nil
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

// givenAddress is the address args give, as kind names it, or "" where they
// give none and kind has a default; one that is no address of kind, or none
// where kind has no default, is a usage error. A default a repository's file
// sets in its place is refused where it is located, so that file never
// chooses the item a credential goes to.
func givenAddress(kind kind, args []string) (string, error) {
	if len(args) < mostArguments {
		return "", kind.missing()
	}

	return kind.given(args[1])
}
