// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package doctor is `workflow doctor`: it reports the build, the git repository
// a directory is in, the external programs workflow uses, where the store keeps
// its files and the configuration in effect, as prose or as JSON, and, asked
// to, puts each credential to its service. The command tree registers NewCmd,
// and its exit families name the sentinels doctor's findings wrap.
package doctor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/buildinfo"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/console"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/wiring"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// Errors doctor reports. Callers distinguish them with errors.Is.
var (
	// ErrIncomplete reports a configuration that loaded but is missing fields.
	ErrIncomplete = errors.New("configuration is incomplete")
	// ErrInvalid reports a configuration that loaded but holds a malformed value.
	ErrInvalid = errors.New("configuration has an invalid value")
	// ErrShared reports a configuration file that is not its owner's alone.
	ErrShared = errors.New("the configuration file can be reached by other users")
	// errMissingTooling reports a required external program that is absent.
	errMissingTooling = errors.New("required tooling is missing")
	// ErrCredentialRejected reports a credential refused by the service asked, as
	// distinct from a credential there was none of to ask with and from a
	// service that never answered.
	ErrCredentialRejected = errors.New("a credential was rejected")
	// ErrCredentialMissing reports a service doctor had no credential to ask
	// about: none is configured; Jira's keychain item, token_command or
	// token_env gave none, jira-cli's token was not sent in their place, or
	// the keychain keeps no item for a jira.headers value; Confluence's
	// keychain item or token source gave none; or the Slack user token was
	// never logged in.
	ErrCredentialMissing = errors.New("a credential is missing")
	// errRefreshHeldBack reports a Slack user token due a refresh that a dry
	// run holds back, since the refresh writes the new pair where it is kept.
	errRefreshHeldBack = errors.New("the Slack user token is due a refresh, which --dry-run holds back; " +
		"run doctor --online without it to check the token")
	// ErrUnreachable reports a service that never answered, as distinct from one
	// that answered by refusing the credential.
	ErrUnreachable = errors.New("the service could not be reached")
	// errUnchecked reports a credential doctor could not ask about: a webhook,
	// which only posting would test, a forge it cannot name, a Confluence
	// not configured, or a Jira that is not the tracker or sits at an address the client cannot use. It belongs to
	// no exit family, and credentialVerdict leaves it out of the run's verdict.
	errUnchecked = errors.New("the credential could not be checked")
)

// labelWidth keeps the report's values in one column so the eye can scan them.
const labelWidth = 14

// NewCmd builds `workflow doctor`. prompt says whether stderr is a terminal,
// where --online keeps a note of the service it is asking.
func NewCmd(prompt cmdkit.Prompt) *cobra.Command {
	var (
		online bool
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:         "doctor",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Report the repository, tooling, and configuration in effect",
		Long: "Report the git repository this session is in, which external\n" +
			"programs are installed, where the store keeps its files — or why it\n" +
			"keeps none — the home " + config.FileName + " and the section of it in\n" +
			"effect, any other " + config.FileName + " found here, which it never\n" +
			"reads, which required fields are still empty, and where credentials are kept,\n" +
			"with each source a keychain leaves ignored. It warns of a credential\n" +
			"helper git keeps the remote's passwords with outside the keychain.\n\n" +
			"Makes no network calls by default, so it is safe to run anywhere and\n" +
			"tells you only that a credential is present. Add --online to ask Jira,\n" +
			"Confluence, your forge and Slack whether each credential works; a webhook\n" +
			"is left unchecked. Add --json for the same facts as data, with the same masking.",
		Example: cmdkit.Examples(
			`workflow doctor --online                              # ask each service whether its credential works`,
			`workflow --request-log requests.log doctor --online   # a bug report's evidence`,
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDoctorCommand(cmd, prompt, online, asJSON)
		},
	}

	cmd.Flags().BoolVar(&online, "online", false,
		"ask Jira, Confluence, the forge and Slack if each credential works (not a webhook)")
	cmdkit.AddJSONFlag(cmd, &asJSON, "print the report as JSON")

	return cmd
}

// runDoctorCommand reports on where cmd runs, as text or, asJSON, as JSON,
// asking each service about its credential when online, with a live line of
// which it is asking while a person watches the terminal.
func runDoctorCommand(cmd *cobra.Command, prompt cmdkit.Prompt, online, asJSON bool) error {
	requestLog, closeLog, err := cmdkit.RequestLogFor(cmd)
	if err != nil {
		return err
	}
	defer closeLog()

	run := doctorRun{online: online, dryRun: cmdkit.DryRunRequested(cmd), log: requestLog, env: cmdkit.EnvironmentOf(cmd)}
	run.dir, run.dirErr = cmdkit.WorkingDir(cmd)
	run.loadErr = run.load(cmd.Context())

	report := func(out cmdkit.Output, live console.Wait) error {
		run.live, run.jira = live, lookUpJira(cmd.Context(), run)
		if asJSON {
			return runDoctorJSON(cmd.Context(), out.Artifact, run)
		}

		return runDoctor(cmd.Context(), out.Artifact, run)
	}

	if !online {
		return cmdkit.NotesOf(cmd).Unwatched(func(live console.Wait) error { return report(cmdkit.OutputOf(cmd), live) })
	}

	return cmdkit.Waiting(cmd, prompt, cmdkit.LiveLook(run.cfg.UI), report)
}

// doctorRun is what one doctor run reports on: the directory it was run from,
// or why that cannot be named; the configuration and why it did not load, if
// it did not; whether to check the credentials online; and the request log
// those checks are outlined in, nil for none.
type doctorRun struct {
	// dir is read once, so every section reports on the same directory.
	dir     string
	dirErr  error
	cfg     config.Config
	loadErr error
	// where is the workspace the directory is in, whose repository's root,
	// beside the directory itself, a leftover .workflow.json is looked for
	// in.
	where wiring.Workspace
	// store is where credentials are kept here, which the configuration is
	// read as, by what was found of the keychain; ignored is every source of
	// a credential the files name that the keychain leaves unread; onlookers
	// is everyone else who can see a credential here.
	store     config.CredentialStore
	keychain  keychain.Finding
	ignored   credentials.Ignored
	onlookers credentials.Onlookers
	online    bool
	// jira is Jira's token as every command finds it, where doctor looked.
	jira jiraLookup
	// dryRun holds back a refresh of the Slack user token, which writes.
	dryRun bool
	log    *wiring.RequestLog
	// live names the service --online is asking while it waits for the answer.
	live console.Wait
	// env is the process doctor reports on: where it was run from, and the
	// home, variables, store and programs it finds there.
	env cmdkit.Environment
}

// load reads the configuration that applies in the directory run was run
// from into run, as it is read where credentials are kept here, found under
// ctx, with the keychain found and the sources it leaves unread, or passes on
// why that directory cannot be named. Doctor says nothing on stderr of the
// sources a keychain ignores: its report lists them.
func (run *doctorRun) load(ctx context.Context) error {
	if run.dirErr != nil {
		return run.dirErr
	}

	run.where = run.env.Process.Locate(ctx, run.dir)
	loaded, err := cmdkit.LoadCredentialed(ctx, run.env.Process, run.where)
	run.cfg, run.store, run.keychain, run.ignored = loaded.Shown, loaded.Store(), loaded.Keychain, loaded.Ignored
	run.onlookers = loaded.Onlookers

	return err
}

// runDoctor writes the report. Every section runs even when an earlier one found
// a problem: someone running doctor wants the whole picture, not the first thing
// that went wrong.
func runDoctor(ctx context.Context, out io.Writer, run doctorRun) error {
	// The version leads the report because it is the first thing a bug report
	// needs, and doctor's output is what the bug report template invites people
	// to paste.
	field(out, "Version", buildinfo.Current())
	fmt.Fprintln(out)

	repository, remote := repositoryFactsFor(ctx, run)
	reportRepository(out, repository)
	reportCredentialHelpers(out, repository.CredentialHelpers)
	fmt.Fprintln(out)

	toolingErr := reportTooling(ctx, out, run, remote)
	fmt.Fprintln(out)

	reportStore(out, storeFactsFor(ctx, run))
	fmt.Fprintln(out)

	configErr := reportConfiguration(out, run, remote)
	if run.loadErr != nil {
		return errors.Join(toolingErr, configErr)
	}

	return errors.Join(toolingErr, configErr, reportCredentials(ctx, out, run, remote))
}

// repositoryFacts is the git repository the working directory is in, or why
// there is none, as both reports give it. A directory outside any work tree is
// a fact rather than an error: `workflow doctor` is exactly what someone runs
// to find that out.
type repositoryFacts struct {
	InsideWorkTree bool   `json:"inside_work_tree"`
	Root           string `json:"root,omitempty"`
	Branch         string `json:"branch,omitempty"`
	Detached       bool   `json:"detached"`
	// Operation is the git command that continues or aborts the operation
	// stopped part way in the work tree, as git names it, and Rebasing the
	// branch a stopped rebase replays; each is left out when there is none.
	Operation string `json:"operation,omitempty"`
	Rebasing  string `json:"rebasing,omitempty"`
	Remote    string `json:"remote,omitempty"`
	// BaseRemote and Base name the base remote and its masked address when it
	// is not origin, as in a fork's clone, and are left out otherwise.
	BaseRemote string `json:"base_remote,omitempty"`
	Base       string `json:"base,omitempty"`
	Forge      string `json:"forge,omitempty"`
	// CredentialHelpers are the helpers git asks for the base remote's
	// password, each held to the keychain macOS or Linux offers, whether or
	// not one answers; left out where git asks none, or on any other system.
	CredentialHelpers []helperFacts `json:"credential_helpers,omitempty"`
	Problem           string        `json:"problem,omitempty"`
}

// repositoryFactsFor gathers the git facts of the directory run was run from,
// returning the base remote's raw URL alongside — the forge, its tracker and
// its credential are the base's — so the other sections can parse it; the
// facts carry only the masked form, since a remote can carry a credential just
// as a base URL can.
func repositoryFactsFor(ctx context.Context, run doctorRun) (repositoryFacts, string) {
	if run.dirErr != nil {
		return repositoryFacts{Problem: run.dirErr.Error()}, ""
	}

	repository := gitrepo.At(run.env.Process.Run, run.dir)

	repo, err := repository.Describe(ctx)
	if err != nil {
		return repositoryFacts{Problem: noRepositoryReason(run.dir, err)}, ""
	}

	facts := repositoryFacts{
		InsideWorkTree: true, Root: repo.Root, Branch: repo.Branch, Detached: repo.Detached,
		Operation: repo.Operation.Command(), Rebasing: repo.Rebasing,
		Remote: config.DisplayURL(repo.Origin), Forge: forgeLabel(repo.Base.URL),
		CredentialHelpers: credentialHelperFacts(ctx, run.env.Process.Keychain, repository, repo.Base.URL),
	}

	if repo.Base.Name != gitrepo.DefaultRemote {
		facts.BaseRemote, facts.Base = repo.Base.Name, config.DisplayURL(repo.Base.URL)
	}

	return facts, repo.Base.URL
}

// noRepositoryReason says why dir has no repository to report: git is not
// installed, or dir is outside any work tree.
func noRepositoryReason(dir string, err error) string {
	if errors.Is(err, proc.ErrNotFound) {
		return "git is not on PATH"
	}

	return dir + " is not in a git work tree"
}

// reportRepository writes the repository section from facts, or why there is
// no repository to report.
func reportRepository(out io.Writer, facts repositoryFacts) {
	if !facts.InsideWorkTree {
		field(out, "Repository", "(none — "+facts.Problem+")")

		return
	}

	field(out, "Repository", facts.Root)
	field(out, "Branch", branchLabel(facts))
	field(out, "Remote", facts.Remote)

	if facts.BaseRemote != "" {
		field(out, "Base remote", facts.BaseRemote+" ("+facts.Base+")")
	}

	field(out, "Forge", facts.Forge)
}

// forgeLabel says which forge the remote points at, and where its API lives.
func forgeLabel(remote string) string {
	if remote == "" {
		return "(no remote)"
	}

	repo, err := forge.ParseRemote(remote)
	if err != nil {
		return "(the remote does not name a repository)"
	}

	base, err := repo.APIBase()
	if err != nil {
		// A GitHub Enterprise Server and a self-managed GitLab are
		// indistinguishable from the remote alone, and their API paths differ.
		return fmt.Sprintf("%s on %s (cannot tell GitHub Enterprise from self-managed GitLab)",
			repo.Path, repo.Host)
	}

	return fmt.Sprintf("%s %s at %s", repo.Kind, repo.Path, base)
}

// branchLabel names the checked-out branch, or says why there isn't one, and
// how to end a git operation stopped part way: a rebase by the branch it
// replays, which its detached HEAD hides, any other beside the branch.
func branchLabel(facts repositoryFacts) string {
	if facts.Operation == gitrepo.OperationRebase.Command() {
		return "(rebasing " + cmp.Or(facts.Rebasing, "a detached HEAD") + " — run git rebase --continue or --abort first)"
	}

	if facts.Operation != "" {
		return cmp.Or(facts.Branch, "detached HEAD") + " (" + facts.Operation + " stopped — run git " +
			facts.Operation + " --continue or --abort first)"
	}

	if facts.Detached {
		return "(detached HEAD — check out a branch before starting work)"
	}

	return facts.Branch
}

// reportConfiguration writes the configuration section. The remote names the
// forge whose issues are the tracker when there is no Jira. A load error is part
// of the report rather than a failure to produce one: "there is no
// configuration file" is exactly what someone running doctor is asking about.
func reportConfiguration(out io.Writer, run doctorRun, remote string) error {
	for _, leftover := range leftoverFiles(run) {
		field(out, "Not read", leftover+" (ignored: only ~/"+config.FileName+
			" is read; move its settings into the repositories section there)")
	}

	if run.loadErr != nil {
		return reportLoadError(out, run.loadErr)
	}

	cfg := run.cfg

	field(out, "Configuration", configurationLabel(cfg))
	field(out, "Tracker", trackerLabel(cfg, remote))
	field(out, "Jira", fmt.Sprintf("%s (%s)",
		config.DisplayURL(cfg.Jira.BaseURL), run.jira.authMode(cfg.Jira, run.store)))
	field(out, "Confluence", fmt.Sprintf("%s (%s)",
		config.DisplayURL(cfg.Confluence.BaseURL), cfg.Confluence.AuthModeUnder(run.store)))
	// The target, never the credential: a webhook URL is itself the secret, and
	// this output is what the bug report template invites people to paste.
	field(out, cfg.Messaging.Service(), fmt.Sprintf("%s (%s)", cfg.Messaging.Target(), cfg.Messaging.Mode()))
	reportKept(out, run)
	reportOnlookers(out, run)

	review := reviewConfiguration(cfg, run.store, run.jira)
	reportSharedMode(out, review.sharedPath, review)
	reportRequirements(out, cfg.Path, review)

	return review.err()
}

// configurationLabel names the home file cfg was read from, and the section
// of it laid over its top level here, where one is.
func configurationLabel(cfg config.Config) string {
	if cfg.Repository == "" {
		return cfg.Path
	}

	return cfg.Path + ", section " + string(cfg.Repository)
}

// leftoverFiles are the .workflow.json files in the directory run was run
// from, or in any directory above it up to the root of the repository it is
// in, which workflow never reads: only the home file is. Each is written from
// home. A file is looked for, never read; one at the home file's path is the
// home file.
func leftoverFiles(run doctorRun) []string {
	home := run.env.Process.Home
	leftovers := []string{}

	for _, dir := range upToRoot(run.where.Dir, run.where.Root) {
		path := filepath.Join(dir, config.FileName)

		_, err := os.Lstat(path)
		if err == nil && path != config.HomePath(home) {
			leftovers = append(leftovers, workdirs.Shown(path, home))
		}
	}

	return leftovers
}

// upToRoot is dir, then each directory above it up to root, the root of the
// repository dir is in; none where there is no dir, as a working directory
// that cannot be named leaves. Locate reads both with every link resolved,
// and root as dir outside a repository, so dir is root or within it; where
// it is not, dir and root alone are looked in, as no walk would end at root.
func upToRoot(dir, root string) []string {
	if dir == "" {
		return nil
	}

	dir, root = filepath.Clean(dir), filepath.Clean(root)

	within, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(within) {
		return []string{dir, root}
	}

	dirs := []string{dir}
	for dir != root {
		dir = filepath.Dir(dir)
		dirs = append(dirs, dir)
	}

	return dirs
}

// The trackers configuration.tracker names: Jira, or, with no jira.base_url,
// the forge's own issues.
const (
	trackerJira  = "jira"
	trackerForge = "forge"
)

// trackerOf names the tracker the Issues pane reads, as the JSON report carries
// it.
func trackerOf(settings config.Jira) string {
	if settings.Configured() {
		return trackerJira
	}

	return trackerForge
}

// trackerLabel says which tracker the Issues pane reads: Jira at its base URL,
// or, with no jira.base_url, the issues of the forge the remote points at.
func trackerLabel(cfg config.Config, remote string) string {
	if trackerOf(cfg.Jira) == trackerJira {
		return "Jira at " + config.DisplayURL(cfg.Jira.BaseURL)
	}

	return issuesForge(cfg.Forge, remote) + " issues (no jira.base_url)"
}

// issuesForge names the forge whose issues stand in for Jira, reading the
// remote as the Issues pane does, with forge.kind naming an on-premises host.
// A remote that names no forge leaves it unnamed.
func issuesForge(settings config.Forge, remote string) string {
	kind := wiring.ForgeKind(settings, remote)
	if kind == forge.KindUnknown {
		return "the forge's"
	}

	return kind.String()
}

// reportSharedMode says when anyone but its owner can read or write the
// configuration file, and the one command that puts it right.
func reportSharedMode(out io.Writer, path string, review configReview) {
	if !review.shared {
		return
	}

	field(out, "Permissions", fmt.Sprintf("%#o, so other users can reach this file", review.mode))
	fmt.Fprintf(out, "\nIt holds credentials. Make it yours alone with `chmod 600 %s`.\n", path)
}

// reportLoadError explains a configuration that could not be read, and says what
// to do about it.
func reportLoadError(out io.Writer, loadErr error) error {
	switch {
	case errors.Is(loadErr, config.ErrNotFound):
		fmt.Fprintf(out, "%s\n", config.NoConfigHeadline)
		fmt.Fprintf(out, "\n%s\n%s\n", config.InitStep, config.DoctorStep)
		fmt.Fprintf(out, "`workflow --help` explains how to create each token.\n")
	case errors.Is(loadErr, config.ErrInvalid):
		field(out, "Configuration", "cannot be parsed")
		fmt.Fprintf(out, "\n%v\n", loadErr)
	default:
		field(out, "Configuration", "cannot be read")
		fmt.Fprintf(out, "\n%v\n", loadErr)
	}

	return loadErr
}

// storeFacts is where the store keeps what a session can see again, as doctor
// reports it: its directory, or that the configuration turned it off, or why
// there is no directory for it, in which case it quietly keeps nothing; and,
// where it keeps something, what agents wrote (agentFacts).
type storeFacts struct {
	agentFacts

	Dir      string `json:"dir,omitempty"`
	Disabled bool   `json:"disabled"`
	Problem  string `json:"problem,omitempty"`
}

// storeFactsFor finds the store's directory as the store itself does, and
// reads under ctx what agents wrote there.
func storeFactsFor(ctx context.Context, run doctorRun) storeFacts {
	if run.cfg.Store.Disabled {
		return storeFacts{Disabled: true}
	}

	dir, err := run.env.Process.StateDir()
	if err != nil {
		return storeFacts{Problem: err.Error()}
	}

	return storeFacts{Dir: dir, agentFacts: agentFactsIn(ctx, dir, time.Now())}
}

// label is the store's row in the prose report.
func (facts storeFacts) label() string {
	switch {
	case facts.Disabled:
		return "off (store.disabled)"
	case facts.Problem != "":
		return "off (" + facts.Problem + ")"
	default:
		return facts.Dir
	}
}

// field writes one aligned "Label: value" line, its value drawn as one line
// that obeys no terminal control, since much of it comes from what a server
// or a file may set.
func field(out io.Writer, label, value string) {
	fmt.Fprintf(out, "%-*s %s\n", labelWidth, label+":", sanitize.Line(value))
}
