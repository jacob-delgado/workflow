# Contributing to workflow

Thank you for your interest in contributing to workflow! The
[README](README.md) says what it is and what it does.

Everyone participating in this project is expected to follow the
[Code of Conduct](CODE_OF_CONDUCT.md).

## Before you start

For anything significant (a new feature, a new integration, or a change in
existing behavior), please
[open an issue](https://github.com/jacob-delgado/workflow/issues) first so the
approach can be discussed before you invest time in a pull request.

Small changes such as typo fixes, documentation improvements, or obvious bug
fixes can go straight to a pull request.

## Development setup

The toolchain is pinned with [mise](https://mise.jdx.dev) and the build runner is
[go-task](https://taskfile.dev). Install mise, then:

```sh
git clone https://github.com/jacob-delgado/workflow.git
cd workflow
mise trust && mise install   # Go, task, every linter, pinned
task setup                   # modules, git hooks (lefthook)
```

`mise install` installs everything: Go, the task runner, every linter and
formatter, the coverage and security scanners, and the docs builder all come
from `mise.toml` at exact versions, so your local gate and CI agree. That file
is the list — naming each tool here only drifts from it. `task setup`
downloads the Go modules and installs the git hooks.

Two alternatives, if you would rather not install a toolchain:

- **Devcontainer** — `.devcontainer/` works with VS Code, GoLand/Gateway,
  GitHub Codespaces, and the devcontainer CLI.
- **Build container** — `task container:check` runs the whole gate inside a
  container built from the same pinned versions. Under podman or colima, give
  the VM about 8 GiB first (`podman machine set --memory 8192`, or
  `colima start --memory 8`): at their 2 GiB default, golangci-lint and knip
  run out of memory.

## Day to day

```sh
task --list        # every task, with a description
task run           # run the TUI from source
task test          # tests with the race detector
task fmt           # format everything in place
task check         # the full gate — run this before opening a pull request
task check:docs    # the gate for a change to the docs alone
```

`task check` is the gate, each part a task of its own:

| Gate | What it enforces |
| --- | --- |
| `task lint` | Every `lint:*` task — golangci-lint and each other linter and repository check — plus `docs:check` (the command reference still matches the code) and `gen:verify` (the generated Go API code still matches `api/openapi.yaml`); `task --list` names each |
| `task web:lint` | The web frontend's eslint (accessibility at strict), `tsc`, prettier, knip, and its import boundaries |
| `task web:gen:check` | The generated TypeScript client still matches `api/openapi.yaml` |
| `task web:dist:check` | The committed web bundle in `internal/web/dist` is what `task web:build` makes of `web/src`, and no chunk of it is past the `chunkSizeWarningLimit` in `web/vite.config.ts` |
| `task test:cover` | The Go tests with the race detector, above the statement coverage floor |
| `task test:scripts` | The gate scripts' own tests, every `scripts/*_test.sh` and `scripts/release/*_test.sh` |
| `task web:test` | The web frontend's unit tests, above their own coverage floor |
| `task cover:branch` | Condition coverage via gobco: was each condition seen both ways |
| `task vuln` | `govulncheck` against the dependency graph |
| `task secrets` | `gitleaks` over the working tree |

A change to the docs alone, which `scripts/docs-only.sh` decides (every file it
changes is Markdown outside `web/`, whose prettier check reads it, the site's
configuration and module files under `docs/`, or `.rumdl.toml` or
`_typos.toml`), runs `task check:docs` instead: `task lint:docs`, every lint
gate that reads a file such a change can touch plus `docs:check` and
`test:docs`, the Go tests that hold the contract pages to the code, and then
`task secrets`. CI does the same for such a pull request: its Changes job asks
the script, Lint runs `task lint:docs`, Scan its secret scans, and the Go, web,
end-to-end and keychain jobs are skipped, which ci-gate
(`scripts/ci-gate.sh`) accepts for that change alone. With nothing measured,
the pull request's coverage comment becomes a note that coverage was not
measured for that head, naming the head last measured. The base branch's copy
of the script decides, so a pull request that changes it gets every check. A
push to main runs everything.

The local gate needs Node, which `mise install` provisions, and installs the
frontend's dependencies when they are missing. CI runs the same gates, and adds
the Playwright end-to-end suites, which `task e2e` runs locally: the web
frontend alone, and then the page served by the binary `task build` makes,
staging, committing and pushing through it. Chromium, Firefox and WebKit each
run every spec, so they need all three browsers, installed once with
`yarn playwright install chromium firefox webkit` in `web/`; run them for a
change under `web/` or `internal/webserver`.

CI also proves credentials on real keychains, which nothing local does: its
Keychain (macOS) job on a throwaway default keychain, and its Keychain (GNOME
Keyring) job first with no D-Bus session, where the files and the environment
are read as before, then in a session of its own with GNOME Keyring unlocked.
Each runs the opt-in tests *Tests* describes and `scripts/keychain-canary.sh`
over the binary, which keeps a canary of each credential with `workflow secret
set`, plants one in every source the keychain stands in for, and fails where a
kept one is found anywhere but the keychain or a planted one is read; on Linux
both can be run as the job runs them.

The documentation's images, the terminal's recording and the web page's
screenshots, are made by `task docs:media`, on Linux with Chromium and ffmpeg,
and are left out of the gate and CI; a change to a screen they show runs it
and commits what it writes, once you have looked at it. The site's
[Development](https://jacob-delgado.github.io/workflow/docs/contributing/#images)
page says what it needs and how.

The frontend's production build lives in `internal/web/dist` and is committed,
because `go install` fetches committed files alone and cannot run the Node
build. A change under `web/` that changes that build commits the rebuilt bundle
with it: run `task web:build` and stage `internal/web/dist`. `task check` and CI
fail when the two disagree.

## Tests

New behavior and bug fixes must include tests. A bug fix should include a test
that fails without the fix and passes with it.

Tests are black-box: they live in the external test package (`package
config_test`) and drive code through its exported surface.

Each test marks its parts with `// Arrange`, `// Act` and `// Assert` comments,
and a table-driven test is preferred when cases differ only in data. `task lint`
and the pre-commit hook check the markers; CLAUDE.md's TDD process section has
the rules.

A test that runs git must first clear the variables git exports to a hook, the
names `git rev-parse --local-env-vars` prints. From a linked worktree, a hook's
or `git rebase --exec`'s `GIT_DIR` is an absolute path into the shared
repository, and a test's `git -C <temp dir>` would work on that repository
instead: one pre-push set `core.bare`, moved `main` and rewrote the config that
way. The gate is safe to run from a hook or a linked worktree only because of
this. The Go packages whose tests commit, fetch or push (`internal/cli`,
`internal/cli/doctor`, `internal/cli/issues`, `internal/cli/pr`,
`internal/cli/status`, `internal/gittest`, `internal/wiring`), and
`internal/cli/cmdkit`, which shares `internal/cli`'s `clitest.Main`, clear
them in `TestMain`, each proven by
`TestTheTestsLeaveTheRepositoryAHookNamesAlone`, and then have every git the
process starts read the tests' own configuration (`gittest.Configure`, which
`gittest.Run` calls for each git it runs, and `clitest.Main` and wiring's
`TestMain` for the whole process): the developer's is kept out, and so is git's
automatic maintenance, which since git 2.47 a commit, a fetch or a push's
receive-pack leaves running detached, still able to write into a test's
repository as it is removed. The other packages whose tests start git,
`internal/tui`, `internal/setup` and `internal/webserver`, run only `init`,
`rev-parse` and `check-ignore`, none of which starts maintenance, so they read
the developer's configuration. Every script test that runs git unsets those
variables, and each of its gits that keeps the test's environment reads a
configuration of the harness's own, maintenance off in it too
(`scripts/lib/testing.sh`), both of which `scripts/hook-environment_test.sh`
checks. A git run under `env -i` reads none of it:
`scripts/e2e-server_test.sh`'s own gits, which only read, and the ones
`scripts/e2e-server.sh` builds its fixture with, which read the
`home/.gitconfig` it writes, maintenance off, and which `e2e-server_test.sh`'s
`expect_no_maintenance` traces, since the runner cannot see them. The pre-push
hook, `task test`, `task test:cover`, `task cover:branch` and
`task test:summary` all unset those variables before running the Go tests as
well. A new package or script test that runs git needs the same, and the tests'
configuration too once it commits, fetches or pushes; one whose gits run under
`env -i` writes that configuration into the home it gives them and traces them
itself, as `e2e-server.sh` and its test do.

No test reaches the keychain of the machine it runs on unless it opts in.
Every other test reaches a keychain only through a platform it builds with a
fake runner, and `TestOnlyMainReachesTheSystemKeychain` fails any file that
names `keychain.System` but `cmd/workflow/main.go` and the two that opt in:
`internal/keychain/real_test.go`, and `clitest.RealKeychain`, which
`internal/cli/realkeychain_test.go` and `realkeychain_ignored_test.go` reach
it through. Their tests skip unless `WORKFLOW_REAL_KEYCHAIN=1`, which only
CI's keychain jobs set, each on a keychain it throws away, and their names
hold `RealKeychain`, for `go test -run RealKeychain`. They refuse to run,
failing and overwriting nothing, where an item they would touch already holds
a secret, `workflow-slack` among them, and on macOS where the default keychain
is not under `$RUNNER_TEMP`; and since `workflow-slack` is one item for every
package, they run one package at a time (`go test -p 1`). On Linux they run
under a Secret Service of their own, with `libsecret-tools`, `gnome-keyring`
and `dbus-daemon` installed:

```sh
dbus-run-session -- bash -c 'printf %s "$(openssl rand -hex 16)" |
  HOME="$(mktemp -d)" gnome-keyring-daemon --unlock --components=secrets >/dev/null &&
  WORKFLOW_REAL_KEYCHAIN=1 go test -p 1 -count=1 -run RealKeychain ./internal/keychain/... ./internal/cli/...'
```

Two Go coverage floors gate a change, both configured in `Taskfile.yml` and
both printing the available ratchet when you clear them; condition coverage
also holds each package `scripts/gobco-floors.txt` names to a floor of its
own:

- **Statements** (`task test:cover`) — did this line run. The total counts
  the product's code alone: `scripts/coverage-gate.sh` leaves out the
  generated trees (`cmd/docsgen`, `internal/api`) and every package whose
  line in `CLAUDE.md`'s layout block ends `(tests only)`, a helper that only
  tests may import. A new package of that kind takes the mark there, which
  the gate reads, and a depguard `*-only-in-tests` rule in `.golangci.yml`,
  which holds every other import of it to a test; `task lint:layout` fails a
  mark without that rule, or with depguard left off.
- **Conditions** (`task cover:branch`, via [gobco](https://github.com/rillig/gobco))
  — was each condition seen both ways, each operand of an `a && b` on its own.
  Its output names every condition observed only one way, which is a worklist of
  the tests still missing. A condition no test evaluated, or an error check
  whose error arm no test reached, fails it outright, and so does a condition
  observed only one way on a line the change adds or modifies, judged by
  `git diff` against the merge base with `GATE_BASE` (`origin/main` by
  default; CI names a pull request's base branch, and on a push to main names
  none, so the report says it skips that check, while a base `GATE_BASE`
  names that the clone cannot find fails the run), each unless
  `scripts/gobco-allowlist.txt` keeps that arm, under a comment saying why no
  test can reach it. An error check is a name ending in `err` or `Err`,
  perhaps with a capitalized or numbered rest (`err`, `readErr`, `closeErr`,
  `err2`, `errParse`, but not `errorHandler`), or a call of a method so named
  (`ctx.Err()`), reached through fields and calls, compared with `nil`; and an
  `errors.Is` or `!errors.Is` of such a name right after `<name> != nil &&`,
  which only an error reaches, is one whose error arm is its true one. gobco
  measures every package in this module that has tests, reading each whole
  whatever its build tags, and any package it cannot read fails the gate. Run
  it as a user, not as root: root reads any file, so the tests that make one
  unreadable skip under it, leave the arms they reach unseen, and fail the gate
  where it passes for a user. It says so when it runs as root.

The web frontend's unit tests (`task web:test`) hold their own floor, the
`thresholds` in `web/vitest.config.ts`.

On a pull request, both numbers are posted as a comment with their delta against
`main`, beneath how many tests each suite — Go unit, web unit, E2E and E2E
(server) — passed, skipped and failed, counted by the job that ran it
(`scripts/test-counts.sh`, rendered by `scripts/pr-comment.mjs`). The comment is
informational — the floors and the suites' own jobs are what fail the build.

## Code style

`task lint` is the arbiter, so the feedback is immediate and specific.
golangci-lint runs every linter it ships but five, which `.golangci.yml` turns
off with the reason beside each: `gomodguard_v2`, with no module list to hold;
`exhaustruct_v5`, unusable on third-party structs; and the deprecated
`exhaustruct`, `gomodguard` and `wsl`, each superseded by a `_v2` or `_v5`
linter of the same name. [CLAUDE.md](CLAUDE.md) explains the standards
behind those settings: function size, complexity limits, error handling, the
code smells worth watching, and the TDD process.

## License headers

Every `.go` file must begin with the following header:

```go
// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0
```

`scripts/check-license-headers.sh` checks this on commit and in CI.

The year is a fixed string — the project's first-publication year — not the
current one, which is common practice for a copyright line. A file created in a
later year still says 2026, and the check accepts only this exact line, so a
contributor's own copyright line is not added here; contributions are under the
Apache-2.0 license the header names.

## Commit messages

Commit messages follow the
[Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/)
specification, enforced by a `commit-msg` git hook and re-checked in CI:

```text
<type>[optional scope]: <description>

[optional body]

[optional footer(s)]
```

Types are `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `build`, `ci`,
`chore`, `revert`, and `style`. Keep the subject to at most 72 characters, in
the imperative, with no trailing period, and use the body to explain *why*,
wrapped at 72 characters (a URL, an indented or fenced block and the trailers
may run long), as here:

```text
feat(jira): add command to transition an issue

Moving an issue to In Progress is the first thing anyone does after
picking it up, and doing it in the browser costs the context the TUI
just gathered.

Refs #42
```

Make each commit one logical change: `main` merges by rebase, so every commit
lands as written.

Mark a breaking change with a `!` after the type or scope (`feat!: ...`). A
`BREAKING CHANGE:` footer can describe it, but only alongside the `!`.
release-please also finds a breaking change in the body on its own — in a line
that starts with `BREAKING CHANGE:` or looks like `feat!:`, even one a sentence
or an example happened to land on, and in `BREAKING-CHANGE:` anywhere — so the
hook refuses all of those unless the subject has the `!`.
`scripts/check-commit-message.sh` lists exactly what it checks.

One thing no hook can see: a `BEGIN_COMMIT_OVERRIDE` block in a pull request's
description replaces its commits' messages for release-please, even after the
pull request is merged. Write one as carefully as a commit.

## Pull requests

1. Fork the repository and create a branch from `main`, named for the change it
   carries: `feat/<slug>`, `fix/<slug>`, `docs/<slug>`.
2. Keep each pull request focused on a single change.
3. Reference the related issue in the description (for example, `Fixes #42`).
4. Make sure `task check` passes.
5. Be responsive to review feedback. Maintainers may ask for changes before
   merging.

If a git hook blocks you, fix what it found rather than bypassing it.
`LEFTHOOK=0` exists for genuine emergencies, and CI re-runs the same checks
regardless.

`main` is protected: it takes no direct pushes, requires the checks above to
pass, and **merges by rebase only** — merge commits and squash are disabled, so
history stays linear and each commit keeps the message it was written with. That
is also why commits should be individually meaningful: every one of them lands
on `main` as you wrote it.

## Reporting a security issue

Do not open a public issue for a security bug. Report it privately through a
[security advisory](https://github.com/jacob-delgado/workflow/security/advisories/new);
[SECURITY.md](SECURITY.md) explains what to include and what to expect.

## Releases

Releases are automated with
[release-please](https://github.com/googleapis/release-please) and driven by the
commit messages above, so a well-formed commit is also a changelog entry:

1. Commits land on `main`. release-please keeps a release pull request open,
   with the next version and the generated `CHANGELOG.md`, and moves the
   pinned `go install` version in `README.md` and the install page to it.
2. A maintainer merges that pull request when the release is ready. Nothing
   publishes until they do.
3. Merging tags `vX.Y.Z`, which runs `.github/workflows/release.yml`: it runs
   the gate, builds a binary for each platform `RELEASE_PLATFORMS` in
   `Taskfile.yml` names in a job of its own that installs only Go and task,
   from their pins, and embeds the committed web bundle, publishes the GitHub
   Release with everything
   [a release carries](https://jacob-delgado.github.io/workflow/docs/install/#from-a-release)
   attached, and then republishes the documentation site and dispatches
   `.github/workflows/packages.yml`, which points the Homebrew tap at the
   release. That workflow can also be run alone, for a release already out;
   either way it takes no tag and points the tap at whichever release is the
   latest when it runs, writing the formula with the generator on main at the
   time. CI publishes nothing: its Cross-compile job writes, as v0.0.0, the
   formula a release of each change would get, and runs `brew audit
   --strict`, style cops included, on it in developer mode. A failure there
   usually means Homebrew changed a rule or deprecated a call, and
   `scripts/release/package-manifests.sh` needs updating.

   `release.yml` starts for any `v*` tag, one pushed by hand too, so its first
   job, `scripts/release/check-release-tag.sh`, refuses a tag that is not a
   release of main: the tag must name a commit main holds, and
   `.release-please-manifest.json` at that commit must hold the tag's version.
   That job is the tagged commit's own, though, and a tag pushed at a commit
   from before it runs a `release.yml` with no such check, which builds and
   publishes all the same. `packages.yml` always runs main's copy, so it runs
   the same check on the latest release's tag and leaves the Homebrew tap
   where it is for one that is not a release of main. What keeps such a
   GitHub Release from being published at all is who may push a `v*` tag, a
   repository setting, a tag ruleset, which no commit can hold.

   A tag job in `release-please.yml` that pushed the tag and then failed, or
   was canceled, before `.github/workflows/release.yml` started is finished by
   rerunning it: the rerun finds the tag with no run of `release.yml` behind
   it, dispatches the build and flips the pull request's label.

**Before 1.0, the minor digit is reserved for breaking changes.** Both `feat`
and `fix` bump the patch; only a breaking change — marked with `!`, as in
`feat!` — bumps the minor:

| Commit | Version change |
| --- | --- |
| `fix:` | 0.1.0 → 0.1.1 |
| `feat:` | 0.1.0 → 0.1.1 |
| `feat!:` | 0.1.0 → 0.2.0 |

So a version bump you have to react to means something you depended on actually
changed, rather than merely that features were added. After 1.0 this becomes
ordinary semantic versioning: `feat` bumps the minor and a breaking change bumps
the major.

## License

workflow is licensed under the [Apache License, Version 2.0](LICENSE). As
described in section 5 of the license, any contribution you intentionally submit
for inclusion in the project is licensed under the same terms, without any
additional terms or conditions.
