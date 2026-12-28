// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// forgeConnection is the forge client and the repository it serves, found once,
// on first use, and shared by every seam that reaches the forge: resolving a
// token can run `gh auth token`, which is not worth doing for a session that
// never touches the forge, nor worth doing twice for one that does.
type forgeConnection struct {
	client forge.Client
	repo   forge.Repo
}

// forgeSetup is what connecting to the forge reads: the configuration's say, the
// workspace whose origin names the repository, how its requests travel, and
// the log that records each request.
type forgeSetup struct {
	// settings are the forge settings in effect now, which the web's Settings
	// may have replaced since workflow started.
	settings func() config.Forge
	where    Workspace
	requests Requests
	log      *RequestLog
	env      Environment
}

// forgeDeps is what a surface asks of GitHub or GitLab, each seam reaching
// the forge through connect under the context it is asked under. Kind is the
// forge under the settings workflow started with; the group seams ask which
// forge it is under the settings in effect at each call, as connect does.
func forgeDeps(setup forgeSetup, connect func(context.Context) (forgeConnection, error)) seams.Forge {
	return seams.Forge{
		FindPullRequest: findSeam(setup, connect),
		ReadPullRequest: func(ctx context.Context, number int) (forge.PullRequest, error) {
			return ask(ctx, connect, func(on forgeConnection) (forge.PullRequest, error) {
				return on.client.ReadPullRequest(ctx, on.repo, number)
			})
		},
		CreatePullRequest: createSeam(setup, connect),
		Activity: func(ctx context.Context, start, end time.Time) (forge.Activity, error) {
			return ask(ctx, connect, func(on forgeConnection) (forge.Activity, error) {
				return on.client.Activity(ctx, on.repo.Kind, start, end)
			})
		},
		EditPullRequest: func(
			ctx context.Context, pull forge.PullRequest, edit forge.PullRequestEdit,
		) (forge.PullRequest, error) {
			return ask(ctx, connect, func(on forgeConnection) (forge.PullRequest, error) {
				return on.client.EditPullRequest(ctx, on.repo, pull, edit)
			})
		},
		RewriteDescription: rewriteSeam(connect),
		CheckStatus: func(ctx context.Context, pull forge.PullRequest, head string) (forge.CI, error) {
			return ask(ctx, connect, func(on forgeConnection) (forge.CI, error) {
				return on.client.CheckStatus(ctx, on.repo, pull, head)
			})
		},
		JobLog: func(ctx context.Context, check forge.Check) (forge.JobLog, error) {
			return ask(ctx, connect, func(on forgeConnection) (forge.JobLog, error) {
				return on.client.JobLog(ctx, on.repo, check)
			})
		},
		Rerun: func(ctx context.Context, pull forge.PullRequest, head string) (bool, error) {
			return ask(ctx, connect, func(on forgeConnection) (bool, error) {
				return on.client.RerunChecks(ctx, on.repo, pull, head)
			})
		},
		Merge: func(ctx context.Context, pull forge.PullRequest, method forge.MergeMethod) error {
			return tell(ctx, connect, func(on forgeConnection) error { return on.client.Merge(ctx, on.repo, pull, method) })
		},
		MergeMethods: func(ctx context.Context) ([]forge.MergeMethod, error) {
			return ask(ctx, connect, func(on forgeConnection) ([]forge.MergeMethod, error) {
				return on.client.MergeMethods(ctx, on.repo)
			})
		},
		ReviewRequests: func(ctx context.Context) (forge.ReviewQueue, error) {
			return ask(ctx, connect, func(on forgeConnection) (forge.ReviewQueue, error) {
				return on.client.ReviewRequests(ctx, on.repo.Kind)
			})
		},
		Templates: func() []forge.Template { return templatesFor(setup.settings(), setup.where) },
		Author:    func(ctx context.Context) (string, error) { return ask(ctx, connect, authorName(ctx)) },
		IsGroup:   isGroupSeam(setup, connect),
		Kind:      ForgeKind(setup.settings(), setup.where.Base.URL),
	}
}

// onGitLab reports that settings put the remote on GitLab, read without a
// network call.
func (s forgeSetup) onGitLab(settings config.Forge) bool {
	repo, err := resolveRepo(settings, s.where.Base.URL)

	return err == nil && repo.Kind == forge.KindGitLab
}

// repo is the forge repository the remote points at under the settings in
// effect now, read without a network call.
func (s forgeSetup) repo() (forge.Repo, error) {
	return resolveRepo(s.settings(), s.where.Base.URL)
}

// findSeam is the find-a-pull-request seam: the branch's pull request, from
// where its push remote put it, on the forge the base remote names.
func findSeam(
	setup forgeSetup, connect func(context.Context) (forgeConnection, error),
) func(context.Context, string) (forge.PullRequest, bool, error) {
	return func(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
		connection, err := connect(ctx)
		if err != nil {
			return forge.PullRequest{}, false, err
		}

		head, err := setup.env.headOf(ctx, setup.where, branch)
		if err != nil {
			return forge.PullRequest{}, false, err
		}

		return connection.client.FindPullRequest(ctx, connection.repo, head)
	}
}

// createSeam is the open-a-pull-request seam: the request's branch is opened
// from where its push remote put it, into the repository the base remote names.
func createSeam(
	setup forgeSetup, connect func(context.Context) (forgeConnection, error),
) func(context.Context, forge.NewPullRequest) (forge.Created, error) {
	return func(ctx context.Context, request forge.NewPullRequest) (forge.Created, error) {
		return ask(ctx, connect, func(connection forgeConnection) (forge.Created, error) {
			head, err := setup.env.headOf(ctx, setup.where, request.Head.Branch)
			if err != nil {
				return forge.Created{}, err
			}

			opened := request
			opened.Head = head

			return connection.client.CreatePullRequest(ctx, connection.repo, opened)
		})
	}
}

// rewriteSeam is the rewrite-a-description seam, split out to keep forgeDeps
// within its length: it asks the client to rewrite the description as the
// forge holds it.
func rewriteSeam(
	connect func(context.Context) (forgeConnection, error),
) func(context.Context, forge.PullRequest, func(string) (string, bool)) (bool, error) {
	return func(ctx context.Context, pull forge.PullRequest, rewrite func(string) (string, bool)) (bool, error) {
		return ask(ctx, connect, func(on forgeConnection) (bool, error) {
			return on.client.RewriteDescription(ctx, on.repo, pull, rewrite)
		})
	}
}

// authorName asks the forge whom the credential its requests carry belongs to,
// by the name the forge shows them by.
func authorName(ctx context.Context) func(forgeConnection) (string, error) {
	return func(on forgeConnection) (string, error) {
		identity, err := on.client.Whoami(ctx)

		return identity.Name(), err
	}
}

// isGroupSeam is the is-this-name-a-group seam. Only GitLab's CODEOWNERS
// spells a top-level group as it spells a user; on GitHub, whose teams are
// org/team, and with no forge, every bare name is a person, and nothing is
// asked. What GitLab answered is kept while the settings it was asked under
// stay in effect: the web reads the owners at its preview and again at its
// post, and a lookup failing only the second time must not turn a group into
// a person between them. The web puts the settings in effect again on every
// save, changed or not, and an unchanged save keeps the answers; a changed
// token, host or kind may see other groups, so the next ask under it asks
// GitLab again, and an answer to an ask made under settings replaced since is
// not kept.
func isGroupSeam(
	setup forgeSetup, connect func(context.Context) (forgeConnection, error),
) func(context.Context, string) (bool, error) {
	known := &groupsKnown{mutex: sync.Mutex{}, under: config.Forge{}, answers: map[string]bool{}}

	return func(ctx context.Context, name string) (bool, error) {
		settings := setup.settings()
		if !setup.onGitLab(settings) {
			return false, nil
		}

		asked := strings.ToLower(name)

		group, found := known.answer(settings, asked)
		if found {
			return group, nil
		}

		group, err := ask(ctx, connect, func(on forgeConnection) (bool, error) { return on.client.IsGroup(ctx, name) })
		if err == nil {
			known.keep(settings, asked, group)
		}

		return group, err
	}
}

// groupsKnown is what GitLab answered of each bare name under the settings
// under, kept in lower case, since GitLab reads names without regard to case.
type groupsKnown struct {
	mutex   sync.Mutex
	under   config.Forge
	answers map[string]bool
}

// answer is what the forge answered of name under settings, and whether it
// was asked under them. Asked under other settings, it drops every answer
// kept under the ones before, which no ask under these may read.
func (k *groupsKnown) answer(settings config.Forge, name string) (bool, bool) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	if settings != k.under {
		k.under, k.answers = settings, map[string]bool{}
	}

	group, found := k.answers[name]

	return group, found
}

// keep records what the forge answered of name when asked under askedUnder,
// unless an ask under other settings has come since: that answer is theirs
// no longer.
func (k *groupsKnown) keep(askedUnder config.Forge, name string, group bool) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	if askedUnder == k.under {
		k.answers[name] = group
	}
}

// resolveRepo reads the forge repository the remote points at and applies the
// configured kind — the parse-then-kind pair the connect, the kind lookup and
// the template lookup all repeat.
func resolveRepo(settings config.Forge, remote string) (forge.Repo, error) {
	repo, err := forge.ParseRemote(remote)
	if err != nil {
		return forge.Repo{}, err
	}

	return repo.WithConfiguredKind(ForgeSettings(settings))
}

// ForgeKind is which forge the remote points at, read without a network call so
// the interface can name a change correctly from the start. An unparsable remote
// is simply unknown. doctor names the tracker's forge through it too, so the two
// cannot come to read the remote differently.
func ForgeKind(settings config.Forge, remote string) forge.Kind {
	repo, err := resolveRepo(settings, remote)
	if err != nil {
		return forge.KindUnknown
	}

	return repo.Kind
}

// ForgeSettings is the configuration file's say about the forge, as the forge
// package takes it. doctor reads it through here too, so the two cannot come
// to read the file differently.
func ForgeSettings(settings config.Forge) forge.Configured {
	return forge.Configured{Kind: settings.Kind, Host: settings.Host, Token: forge.Token(settings.Token.Reveal())}
}

// ForgeResolver builds the resolver that finds a forge token, in the
// environment's variables and through the forge's CLI on its PATH. The
// interface and doctor both go through it, so the two cannot come to look for
// a credential in different places.
func (e Environment) ForgeResolver(settings config.Forge) forge.Resolver {
	return forge.Resolver{Getenv: e.Getenv, Look: e.LookPath, Run: e.runForgeCLI, Configured: ForgeSettings(settings)}
}

// liveForge is the forge settings every forge call reads: those workflow
// started with, until the web's Settings saves others.
type liveForge struct {
	lock     sync.Mutex
	settings config.Forge
}

// current is the settings in effect now.
func (l *liveForge) current() config.Forge {
	l.lock.Lock()
	defer l.lock.Unlock()

	return l.settings
}

// replace puts settings in effect for every call after it.
func (l *liveForge) replace(settings config.Forge) {
	l.lock.Lock()
	defer l.lock.Unlock()

	l.settings = settings
}

// useForgeSettings is Controls.UseForgeSettings over live and the workspace.
func useForgeSettings(live *liveForge, where Workspace) func(config.Forge) forge.Kind {
	return func(settings config.Forge) forge.Kind {
		live.replace(settings)

		return ForgeKind(settings, where.Base.URL)
	}
}

// connectedWith caches a connection made with the settings in effect, and makes
// a new one once they change — a token, host or kind saved in the web's
// Settings reaches the next call rather than the next start. Like
// onceConnected, it retries after a failure rather than remembering it, and
// lets an asker stop waiting on another's connect when its context ends.
func connectedWith[T any](
	current func() config.Forge, connect func(context.Context, config.Forge) (T, error),
) func(context.Context) (T, error) {
	var (
		turn      = newConnecting()
		cached    T
		ok        bool
		cachedFor config.Forge
	)

	return func(ctx context.Context) (T, error) {
		err := turn.take(ctx)
		if err != nil {
			var none T

			return none, err
		}
		defer turn.give()

		settings := current()
		if ok && settings == cachedFor {
			return cached, nil
		}

		connection, err := connect(ctx, settings)
		if err != nil {
			var none T

			ok = false

			return none, err
		}

		cached, cachedFor, ok = connection, settings, true

		return cached, nil
	}
}

// connectForge finds the forge the workspace's base remote points at and the
// token for it, the same way doctor --online does.
func connectForge(ctx context.Context, setup forgeSetup, settings config.Forge) (forgeConnection, error) {
	repo, err := resolveRepo(settings, setup.where.Base.URL)
	if err != nil {
		return forgeConnection{}, fmt.Errorf("reading the base remote: %w", err)
	}

	base, err := repo.APIBase()
	if err != nil {
		return forgeConnection{}, fmt.Errorf("%s — set forge.kind and forge.host: %w", repo.Host, err)
	}

	access, err := setup.env.ReachForge(ctx, settings, repo, base, setup.requests)
	if err != nil {
		return forgeConnection{}, err
	}

	//nolint:bodyclose // Wrap only relays the response; the forge client reads and closes its body.
	client := forge.New(setup.log.Wrap("forge", access.Doer), base, access.Token).On(repo.Kind)

	return forgeConnection{client: client, repo: repo}, nil
}

// ForgeAccess is how requests reach a forge: the transport they travel over,
// the token the client carries, and where the credential came from.
type ForgeAccess struct {
	// Doer carries each request: the forge's own CLI when forge.cli routes it
	// there or no token was found, otherwise the redirect-refusing HTTP
	// client.
	Doer forge.Doer
	// Token is the resolved credential, or a placeholder the CLI never reads.
	Token forge.Token
	// Via names the credential's source for a report — "through gh's own
	// login", or "token from the environment" — and never the credential
	// itself.
	Via string
	// Through is the forge's CLI whose own login carries every request, gh or
	// glab, or empty where a token does.
	Through string
}

// Requests is how a forge's requests travel and how long each may take: over
// HTTP, the redirect-refusing client the caller built with
// httpx.Client(Timeout), unless the forge's CLI carries them, when Timeout
// bounds each run of it. A Timeout that is not positive leaves a run of the
// CLI unbounded, as proc.CaptureWithin does.
type Requests struct {
	HTTP    httpx.Doer
	Timeout time.Duration
}

// ReachForge chooses how requests reach repo's forge at base, and finds the
// credential they carry. With forge.cli on, the forge's own CLI carries them,
// signing each with the login it already holds, where it is installed, and no
// token is looked for. Otherwise they travel over requests' HTTP client with
// a token: where a keychain keeps credentials, the keychain item for repo's
// host alone, no variable or program read; where there is none, the
// resolver's. With no token found, the CLI carries them all the same where
// it is installed. The commands and doctor --online both reach the forge
// through here, so the two cannot come to reach it differently.
func (e Environment) ReachForge(
	ctx context.Context, settings config.Forge, repo forge.Repo, base string, requests Requests,
) (ForgeAccess, error) {
	if settings.CLI {
		access, installed := e.throughCLI(repo, base, requests)
		if installed {
			return access, nil
		}
	}

	access, err := e.tokenAccess(ctx, settings, repo, requests)
	if !errors.Is(err, forge.ErrNoToken) {
		return access, err
	}

	through, installed := e.throughCLI(repo, base, requests)
	if !installed {
		return access, err
	}

	return through, nil
}

// tokenAccess is how requests reach repo's forge over requests' HTTP client,
// with the token the keychain keeps for repo's host where a keychain keeps
// credentials, and otherwise the one the resolver finds.
func (e Environment) tokenAccess(
	ctx context.Context, settings config.Forge, repo forge.Repo, requests Requests,
) (ForgeAccess, error) {
	if e.keychainKeeps(ctx) {
		return e.keptForgeAccess(ctx, repo, requests)
	}

	token, source, err := e.ForgeResolver(settings).Resolve(ctx, repo.Kind, repo.Host)
	if err != nil {
		return ForgeAccess{}, err
	}

	return ForgeAccess{Doer: requests.HTTP, Token: token, Via: "token from " + source.String()}, nil
}

// keptForgeAccess is how requests reach repo's forge where a keychain keeps
// credentials: over requests' HTTP client, with the token the keychain item
// for repo's host keeps. None kept there is forge.ErrNoToken, saying how to
// keep one, or to sign in the forge's CLI.
func (e Environment) keptForgeAccess(ctx context.Context, repo forge.Repo, requests Requests) (ForgeAccess, error) {
	service := keychain.ForgeToken(forge.Hostname(repo.Host))

	token, err := e.readKept(ctx, service, forge.KeychainSource(repo.Kind, repo.Host))
	if errors.Is(err, keychain.ErrNotStored) {
		return ForgeAccess{}, fmt.Errorf("%w: %w", forge.ErrNoToken, err)
	}

	if err != nil {
		return ForgeAccess{}, fmt.Errorf("reading the forge token from the keychain item %s: %w", service, err)
	}

	via := "token from the keychain item " + string(service)

	return ForgeAccess{Doer: requests.HTTP, Token: forge.Token(strings.TrimSpace(token)), Via: via}, nil
}

// templatesFor reads the repository's pull request templates, where its forge
// looks for them.
func templatesFor(settings config.Forge, where Workspace) []forge.Template {
	repo, err := resolveRepo(settings, where.Base.URL)
	if err != nil {
		return nil
	}

	// A Root follows no link out of the repository: a cloned one could link a
	// template to a file of the user's, which would then fill in a description
	// they may post.
	root, err := os.OpenRoot(where.Root)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()

	return forge.FindTemplates(root.FS(), repo.Kind)
}
