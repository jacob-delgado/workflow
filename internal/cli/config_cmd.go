// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/console"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// newConfigCmd builds the `workflow config` subtree.
func newConfigCmd(prompt cmdkit.Prompt) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "config",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Create and inspect the configuration file",
		Args:        cobra.NoArgs,
		// Runnable, so NoArgs refuses an unknown subcommand as misuse; declared
		// here, not left to cmdkit.MarkMisuse, so the generated reference shows
		// it too.
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newConfigInitCmd(prompt), newConfigShowCmd())

	return cmd
}

// initOptions are config init's flags, and where the file goes: the home
// file.
type initOptions struct {
	force    bool
	template bool
	dryRun   bool
	where    setup.Where
}

// write writes cfg to the home file: replacing it where --force says to,
// and otherwise only as a new file, so a file or link that appears after the
// refusal was checked is still never written through. Its Undo gives back
// what the file held before, or removes the file it made.
func (opts initOptions) write(cfg config.Config) (setup.Undo, error) {
	if opts.force {
		return opts.where.Save(cfg)
	}

	return opts.where.Create(cfg)
}

// newConfigInitCmd builds `workflow config init`. It asks for each credential
// and checks the Jira token, saving a webhook unchecked, unless --template is
// given, which writes a blank file to edit by hand.
func newConfigInitCmd(prompt cmdkit.Prompt) *cobra.Command {
	var opts initOptions

	cmd := &cobra.Command{
		Use: "init",
		Short: "Set up the configuration file, asking for the Jira and Confluence tokens and a Slack webhook and " +
			"checking the tokens",
		Long: "Ask for the Jira address and token, Confluence's, and a Slack incoming webhook,\n" +
			"check each token with its service, and write a " + config.FileName + " with what\n" +
			"passed. Confluence is optional: leave its address blank to skip it. The webhook\n" +
			"is saved unchecked, since a webhook cannot be checked without posting. Where\n" +
			"there is a keychain (macOS, or Linux with secret-tool and a Secret Service)\n" +
			"the tokens are kept in it, and the file holds none; elsewhere the file holds\n" +
			"them.\n\n" +
			"It writes ~/" + config.FileName + ", the one configuration file workflow reads,\n" +
			"wherever it is run from. Use --template to write a blank file to fill in by\n" +
			"hand rather than being asked. With --dry-run it runs the same checks, writes\n" +
			"nothing and stores nothing in the keychain, and prints the file it would\n" +
			"write, masked.",
		Example: cmdkit.Examples(
			`workflow config init              # answer the prompts, each token checked`,
			`workflow config init --template   # a blank file to fill in by hand`,
		),
		Annotations: cmdkit.Makes(tier.SetUp),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts.dryRun = cmdkit.DryRunRequested(cmd)

			where, err := whereInit(cmd)
			if err != nil {
				return err
			}

			opts.where = where
			path := where.Path()

			if opts.template {
				return runConfigInit(cmd, path, opts)
			}

			return runGuidedInit(cmd, path, opts, prompt)
		},
	}

	cmd.Flags().BoolVar(&opts.force, "force", false, "overwrite an existing file")
	cmd.Flags().BoolVar(&opts.template, "template", false, "write a blank file to edit by hand instead of being asked")

	return cmd
}

// showLoadError fails a config show whose configuration did not load, as
// doctor does. One that found no file is also guided to the command that
// creates one, on stderr, where a script reading the JSON will not take it
// for any.
func showLoadError(cmd *cobra.Command, err error) error {
	if errors.Is(err, config.ErrNotFound) {
		cmdkit.NotesOf(cmd).Note(config.NoConfigHeadline + "\n\n" + config.InitStep + "\n" + config.DoctorStep)
	}

	return err
}

// newConfigShowCmd builds `workflow config show`.
func newConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "show",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Print the configuration in effect, with tokens masked",
		Long: "Print the configuration in effect as JSON, with every credential masked.\n" +
			"The JSON alone goes to stdout, so it pipes into jq; the file it came from is\n" +
			"named on stderr. With no configuration file it says how to create one and\n" +
			"exits 3, as doctor does.",
		Example: cmdkit.Examples(
			`workflow config show | jq -r .jira.base_url   # one setting in effect, as data`,
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := cmdkit.LoadFromEnvironment(cmd)
			if err != nil {
				return showLoadError(cmd, err)
			}

			return runConfigShow(cmd, cfg)
		},
	}
}

// errNoHome is config init with no home directory to write the file to.
var errNoHome = errors.New("determining the home directory: none is set")

// whereInit is where `config init` writes from cmd: the home directory,
// which it needs.
func whereInit(cmd *cobra.Command) (setup.Where, error) {
	home := cmdkit.ConfigHome(cmd)
	if home == "" {
		return setup.Where{}, errNoHome
	}

	return setup.Where{HomeDir: home, Locks: cmdkit.EnvironmentOf(cmd).Process.SaveLocks()}, nil
}

// refuseOverwrite refuses to clobber an existing file unless --force says
// otherwise: that file holds credentials that are not recoverable once
// overwritten. A dry run is refused the same way, since it previews what
// would happen. The home file may be a link, as a dotfiles checkout makes
// it, which --force writes through.
func (opts initOptions) refuseOverwrite(path string) error {
	if opts.force {
		return nil
	}

	err := setup.RefuseExisting(path)
	if err != nil {
		return fmt.Errorf("%w; pass --force to overwrite", err)
	}

	return nil
}

// previewConfig is what a dry run of config init prints instead of writing: the
// file, with every credential masked, as the artifact on stdout, and where it
// would have gone on stderr.
func previewConfig(cmd *cobra.Command, path string, cfg config.Config) error {
	cmdkit.NotesOf(cmd).Note(fmt.Sprintf("dry run: would write %s (mode %#o)", path, config.FileMode))

	return cmdkit.EncodeJSON(cmd.OutOrStdout(), cfg.Redacted())
}

// runConfigInit writes the template, unless the file is already there.
func runConfigInit(cmd *cobra.Command, path string, opts initOptions) error {
	err := opts.refuseOverwrite(path)
	if err != nil {
		return err
	}

	if opts.dryRun {
		return previewConfig(cmd, path, config.Template())
	}

	_, err = opts.write(config.Template())
	if err != nil {
		return err
	}

	// The file is what config init makes; everything it says is about the file.
	notes := cmdkit.NotesOf(cmd)
	notes.Note(fmt.Sprintf("Wrote %s (mode %#o).", path, config.FileMode))
	notes.Note("\nNext: set your Jira address and Slack, keep your Jira token in the keychain\n" +
		"with `workflow secret set jira` where there is one, or add it to the file\n" +
		"where there is none, then run `workflow doctor`. `workflow --help` explains\n" +
		"how to create each token.")
	warnIfNotIgnored(cmd, notes, path)

	return nil
}

// runGuidedInit asks for each credential, checks the Jira token, saves a
// webhook unchecked, and writes what it kept, unless the file is already
// there, the token kept in the keychain where there is one. A dry run asks
// and checks the same, but stores nothing, and prints the file rather than
// writing it.
func runGuidedInit(cmd *cobra.Command, path string, opts initOptions, prompt cmdkit.Prompt) error {
	err := opts.refuseOverwrite(path)
	if err != nil {
		return err
	}

	guided, err := guidedAnswers(cmd, path, opts, prompt)
	if err != nil {
		return err
	}

	if opts.dryRun {
		return previewConfig(cmd, path, guided.cfg)
	}

	return writeGuided(cmd, path, opts, guided)
}

// guidedFile is the configuration the guided setup's answers make, and what
// was asked, whose Jira token the keychain keeps, through store, once the
// file is written, when that was chosen.
type guidedFile struct {
	cfg   config.Config
	asked guidedAsked
	store func(ctx context.Context, service keychain.Service, secret string) error
}

// guidedAnswers asks setup's questions for the file at path, checking the Jira
// token over the request log, and lays the answers over the defaults,
// without the token where the keychain is to keep it. With nothing to
// answer them, it says to write the template instead.
func guidedAnswers(cmd *cobra.Command, path string, opts initOptions, prompt cmdkit.Prompt) (guidedFile, error) {
	requestLog, closeLog, err := cmdkit.RequestLogFor(cmd)
	if err != nil {
		return guidedFile{}, err
	}
	defer closeLog()

	out := cmd.ErrOrStderr()
	fmt.Fprintf(out, "Setting up %s. Leave a prompt blank to skip it.\n\n", path)

	keep := guidedKeeper(cmd, opts.dryRun)
	asking := guidedAsking{
		prompt: prompt, keep: keep,
		jira:       requestLog.Wrap("jira", cmdkit.OnlineDoer(config.Config{})),
		confluence: requestLog.Wrap("confluence", cmdkit.OnlineDoer(config.Config{})),
	}

	asked, err := askAnswers(cmd.Context(), out, asking)
	if errors.Is(err, io.EOF) || errors.Is(err, cmdkit.ErrNoTerminal) {
		return guidedFile{}, fmt.Errorf("%w; pass --template to write a file to edit by hand", cmdkit.ErrNoTerminal)
	}

	return guidedFile{cfg: asked.over(config.Default()), asked: asked, store: keep}, err
}

// keeper keeps a secret in the keychain under the item named, under ctx.
type keeper = func(ctx context.Context, service keychain.Service, secret string) error

// guidedAsking is what the guided setup asks with: the prompt, the keychain
// that keeps the tokens, nil where there is none, and what Jira and
// Confluence are asked over to check their tokens.
type guidedAsking struct {
	prompt     cmdkit.Prompt
	keep       keeper
	jira       jira.Doer
	confluence confluence.Doer
}

// guidedKeeper is the keychain found where cmd runs, as the guided setup
// keeps the token in it: none under a dry run, which would store the token.
func guidedKeeper(cmd *cobra.Command, dryRun bool) keeper {
	if dryRun {
		return nil
	}

	return cmdkit.EnvironmentOf(cmd).Process.Keeper(cmd.Context())
}

// writeGuided writes the file the guided setup made at path, then keeps the
// token in the keychain where there is one, so a setup refused before the
// file is written leaves the keychain as it was, and one the keychain refuses
// leaves the file as it was before the setup, or none where there was none.
// It says what to do next.
func writeGuided(cmd *cobra.Command, path string, opts initOptions, guided guidedFile) error {
	undo, err := opts.write(guided.cfg)
	if err != nil {
		return err
	}

	notes := cmdkit.NotesOf(cmd)

	if guided.asked.keychain {
		err = setup.KeepFor(cmd.Context(), guided.store, undo, guided.asked.answers.Jira)
		if err != nil {
			return err
		}

		notes.Note(fmt.Sprintf("Stored the Jira token in the keychain as %q; the file holds none.",
			keychain.JiraToken(guided.cfg.Jira.BaseURL)))
	}

	if guided.asked.confluenceKept {
		err = setup.KeepConfluenceFor(cmd.Context(), guided.store, undo, guided.asked.answers.Confluence)
		if err != nil {
			return err
		}

		notes.Note(fmt.Sprintf("Stored the Confluence token in the keychain as %q; the file holds none.",
			keychain.ConfluenceToken(guided.cfg.Confluence.BaseURL)))
	}

	if guided.asked.webhookKept {
		err = setup.KeepWebhookFor(cmd.Context(), guided.store, undo, guided.asked.answers.Webhook)
		if err != nil {
			return err
		}

		notes.Note(fmt.Sprintf("Stored the webhook in the keychain as %q; the file names it.",
			keychain.Webhook(guided.cfg.Messaging.Webhook)))
	}

	notes.Note(fmt.Sprintf("\nWrote %s (mode %#o). Run `workflow doctor` to check it again.", path, config.FileMode))
	warnIfNotIgnored(cmd, notes, path)

	return nil
}

// guidedAsked is what the guided setup's questions answered: the answers,
// and whether the keychain is to keep the Jira token, the Confluence token
// and the webhook once the file is written.
type guidedAsked struct {
	answers        setup.Answers
	keychain       bool
	confluenceKept bool
	webhookKept    bool
}

// over is cfg with the answers in place of its own, without the Jira token
// or the webhook's URL where the keychain is to keep them.
func (a guidedAsked) over(cfg config.Config) config.Config {
	cfg = a.answers.Over(cfg)
	if a.keychain {
		cfg.Jira = setup.InKeychain(cfg.Jira)
	}

	if a.confluenceKept {
		cfg.Confluence = setup.ConfluenceInKeychain(cfg.Confluence)
	}

	if a.webhookKept {
		cfg.Messaging = setup.WebhookInKeychain(cfg.Messaging)
	}

	return cfg
}

// askAnswers asks setup's questions in turn: Jira's, Confluence's, then
// messaging's.
func askAnswers(ctx context.Context, out io.Writer, asking guidedAsking) (guidedAsked, error) {
	asked, keychain, err := collectJira(ctx, out, asking)
	if err != nil {
		return guidedAsked{}, err
	}

	wiki, err := collectConfluence(ctx, out, asking)
	if err != nil {
		return guidedAsked{}, err
	}

	webhook, err := collectMessaging(out, asking)
	if err != nil {
		return guidedAsked{}, err
	}

	return guidedAsked{
		answers: setup.Answers{Jira: asked, Confluence: wiki, Webhook: webhook}, keychain: keychain,
		confluenceKept: asking.keep != nil && wiki.Token != "",
		webhookKept:    asking.keep != nil && webhook != "",
	}, nil
}

// collectJira asks for the Jira address and token, checks them over doer, and
// keeps them only if the check passed or the user chose to save them
// regardless, and whether the keychain is to keep the token: wherever there is
// one, with a token to keep.
func collectJira(ctx context.Context, out io.Writer, asking guidedAsking) (config.Jira, bool, error) {
	prompt := asking.prompt

	baseURL, err := prompt.Line("Jira base URL (e.g. https://jira.example.com), blank to skip: ")
	if err != nil {
		return config.Jira{}, false, err
	}

	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return config.Jira{}, false, nil
	}

	token, err := prompt.Secret("Jira personal access token: ")
	if err != nil {
		return config.Jira{}, false, err
	}

	settings := config.Jira{BaseURL: baseURL, Token: config.Secret(strings.TrimSpace(token))}

	kept, err := keepIfChecked(prompt, "Jira", checkTyped(ctx, out, asking.jira, settings))
	if err != nil || !kept {
		return config.Jira{}, false, err
	}

	return settings, asking.keep != nil && settings.Token != "", nil
}

// collectConfluence asks for the Confluence address and token, checks them
// over asking's Confluence, and keeps them as collectJira keeps Jira's: none
// where the address is left blank.
func collectConfluence(ctx context.Context, out io.Writer, asking guidedAsking) (config.Confluence, error) {
	baseURL, err := asking.prompt.Line("Confluence base URL (e.g. https://wiki.example.com), blank to skip: ")
	if err != nil {
		return config.Confluence{}, err
	}

	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return config.Confluence{}, nil
	}

	token, err := asking.prompt.Secret("Confluence personal access token: ")
	if err != nil {
		return config.Confluence{}, err
	}

	settings := config.Confluence{BaseURL: baseURL, Token: config.Secret(strings.TrimSpace(token))}

	kept, err := keepIfChecked(asking.prompt, "Confluence", saidOf(out, "confluence")(
		setup.CheckConfluence(ctx, asking.confluence, settings)))
	if err != nil || !kept {
		return config.Confluence{}, err
	}

	return settings, nil
}

// checkTyped checks the Jira address and token typed, saying how it went.
func checkTyped(ctx context.Context, out io.Writer, doer jira.Doer, settings config.Jira) error {
	return saidOf(out, "jira")(setup.Check(ctx, doer, settings))
}

// saidOf says on out, under service's name, how a check went: whom the
// token authenticates as, or why it did not; and gives back its error.
func saidOf(out io.Writer, service string) func(who string, err error) error {
	return func(who string, err error) error {
		if err != nil {
			fmt.Fprintf(out, "  %-10s %v\n", service, err)

			return err
		}

		fmt.Fprintf(out, "  %-10s authenticates as %s\n", service, sanitize.Line(who))

		return nil
	}
}

// collectMessaging asks for a Slack incoming webhook, the setup with nothing to
// check. A blank answer leaves Slack to a user token, which `workflow slack
// login` sets up, since it needs the app's client ID and a refresh token; the
// other services' webhooks are left to the docs and a later hand edit of the
// messaging block.
func collectMessaging(out io.Writer, asking guidedAsking) (config.Secret, error) {
	webhook, err := asking.prompt.Secret("Slack incoming webhook URL, blank to post with your user token instead: ")
	if err != nil {
		return "", err
	}

	webhook = strings.TrimSpace(webhook)
	if webhook == "" {
		fmt.Fprintf(out, "  %-10s run `workflow slack login` to post with your Slack user token\n", "slack")

		return "", nil
	}

	fmt.Fprintf(out, "  %-10s saved (a webhook cannot be checked without posting)\n", "slack")

	return config.Secret(webhook), nil
}

// keepIfChecked decides whether to keep the address and token of service: a
// passing check keeps them, and a failing one asks, so a service that is
// merely unreachable right now can still be saved. An address that is no
// address is never kept, so it is not asked about: the setup stops on it.
func keepIfChecked(prompt cmdkit.Prompt, service string, checkErr error) (bool, error) {
	if checkErr == nil {
		return true, nil
	}

	if !setup.Keepable(checkErr) {
		return false, checkErr
	}

	return cmdkit.Confirm(prompt, "The "+service+" check did not pass. Save it anyway?")
}

// warnIfNotIgnored says so when the file is inside a repository but not ignored
// by git, as a home directory kept under git for its dotfiles is, since
// credentials go in it, typed into the guided setup or pasted into the
// template by hand. Outside a repository there
// is nothing to warn about. git is the one the command's environment runs.
func warnIfNotIgnored(cmd *cobra.Command, notes console.Notes, path string) {
	if !setup.NotIgnored(cmd.Context(), cmdkit.EnvironmentOf(cmd).Process.Run, path) {
		return
	}

	notes.Warn(filepath.Base(path) + " is not ignored by git, and credentials go in it — " +
		"add it to .gitignore so it is never committed.")
}

// runConfigShow prints the loaded configuration with every credential masked:
// the JSON alone on stdout, so it pipes into jq, and on stderr the file it came
// from and the section of it in effect here, if any.
func runConfigShow(cmd *cobra.Command, cfg config.Config) error {
	cmdkit.NotesOf(cmd).Note("# " + sectionInEffect(cfg))

	return cmdkit.EncodeJSON(cmd.OutOrStdout(), cfg.Redacted())
}

// sectionInEffect names the file cfg was read from and the section of it laid
// over its top level, or says that none applies.
func sectionInEffect(cfg config.Config) string {
	if cfg.Repository == "" {
		return cfg.Path + ", no section applies here"
	}

	return cfg.Path + ", with its section for " + sanitize.Line(string(cfg.Repository))
}
