# Security Policy

## Supported versions

workflow is a small open-source project; only the **latest tagged release**
receives security updates. Older versions are not patched — upgrade to the
latest from
[GitHub Releases](https://github.com/jacob-delgado/workflow/releases).

| Version | Supported |
| --- | --- |
| Latest release | yes |
| Anything older | no — please upgrade first |

## Reporting a vulnerability

**Do not open a public GitHub issue for a security bug.** A public issue
discloses the problem before there is a fix, which puts every user at risk.

Report it privately instead:

> <https://github.com/jacob-delgado/workflow/security/advisories/new>

### What to include

The more of this you can provide, the faster the triage:

- **Version** affected, and any earlier versions you can confirm are affected.
- **Reproduction steps** — exact commands, configuration, or output.
- **Impact** — what an attacker can actually do, and a severity assessment if
  you have one.
- **Proof of concept**, if you have one. Minimal beats comprehensive.
- **Suggested fix**, if you have thought of one. Optional.

## What to expect

Honestly: **no guaranteed response time and no SLA.** This project is
maintained in spare time by one person. A first reply usually arrives within a
week or two; a fix and a release follow when there is a window of focused time.

If your situation is genuinely time-critical, the Apache 2.0 license exists for
exactly this — fork it and patch it yourself.

## Coordinated disclosure

Once a fix is ready:

1. The fix lands on `main` with a description that does not yet spell out the
   vulnerability in detail.
2. A patched release is cut.
3. The advisory is published, describing the issue and naming the reporter with
   their permission.

If you would rather remain anonymous, say so in the advisory and that is
honored.

## Scope

In scope:

- The workflow codebase: `cmd/`, `internal/`, `api/`, `web/`, `scripts/`,
  `build/`, and every file under `.github/workflows/`.
- The `workflow --web` surface: the local server it binds to `127.0.0.1` (the
  REST API `api/openapi.yaml` describes, and its event stream), and the
  browser app in `web/` that the release binary embeds and serves. A tab left
  open once its run stops sends nothing until whatever answers at its address
  proves, without the tab presenting it, that it holds the tab's session, and
  forgets the session when it cannot or takes more than five seconds; a way
  for another account listening on the port afterward to learn the session,
  or what is typed into a tab that was not reloaded, is a security bug. A tab
  reloaded once the run stops loads whatever page answers at its address, so
  it is out of scope: that page is not workflow's, and it can read a session
  the tab had not yet forgotten and everything typed into it.
- The published release binaries and their checksums and attestations, and
  the Homebrew formula written from them.
- Credential handling in particular — anything that writes a Jira, Confluence,
  forge or messaging credential (a token, or a webhook URL, which is itself the
  credential) somewhere it should not go, logs one, or prints one unmasked, is
  a security bug. `.workflow.json` is written `0600`, `workflow config init`
  and the first run warn when git would not ignore it, and every code path
  that surfaces a token passes it through `config.Redact` first.
- The Slack login. `workflow slack login` signs in with OAuth and PKCE
  (RFC 7636), so the Slack app is a public client and no client secret exists
  to be kept: the configuration has no key for one, and the keychain item
  holds the user token's pair alone. The login listens on port 8794 of this
  machine alone, at `127.0.0.1` and `::1`, for one redirect, with no
  goroutine and no server left behind, for no longer than five minutes. It
  takes only a redirect that carries the random `state` it sent to Slack,
  compared in constant time, refuses a request naming any host but
  `localhost`, `127.0.0.1` or `::1`, and exchanges the code with a
  `code_verifier` of 256 random bits that only that exchange carries. The
  code, the verifier, the state and the tokens never reach the output, the
  request log, an error or the page the browser is answered with; the address
  the login shows and opens, `http://localhost:8794/slack/login`, carries
  none of them, and sends the browser on to Slack's authorize page from this
  machine. A way for another page or program to have the login keep a token
  it did not ask Slack for is a security bug.
- The configuration's trust boundary. workflow reads `~/.workflow.json`
  alone: a `.workflow.json` in a repository, or in any other directory, may
  have come from anyone, and is never read, so a cloned repository changes no
  setting at all. What differs between repositories is a section of the home
  file, keyed by the base remote's host and path, which may set only a
  project, its views and review status, a channel, a webhook's name, the
  announcement and forge-issues switches, and the branch, commit and pull
  request conventions: never a credential, a token source, an address, a
  program or the store's switch. Which section applies follows the
  repository's base remote, which anyone who can edit its `.git/config` can
  point at another of your repositories, so `workflow mcp --project` pins
  the projects an agent may write to outright. The file is read one way alone: a key an
  object names twice, or spells in another letter case than the
  configuration's, is refused, and so is text holding a control character a
  terminal would obey. Where there is a keychain, every credential is its
  keychain item alone: the Jira token the item for its address, each
  `jira.headers` value the item for its address and name, the
  Confluence token the item for `confluence.base_url`,
  Slack's secrets the item `workflow-slack`, sent to Slack or to this machine
  alone, the forge token the item for its host, and a webhook's URL the item
  `messaging.webhook` names; no file, variable or program, `gh` and `glab`
  among them, is read for one. With no Jira token of workflow's own,
  jira-cli's is sent in its place, and only to the Jira jira-cli signs in to,
  its server, `$JIRA_SERVER` where that is set, the same scheme, host and
  port as the home file's `jira.base_url`: its keyring item alone where
  there is a keychain, else `$JIRA_API_TOKEN` or the `.netrc` machine for
  that server and its login. No configuration file
  is read that another user owns or that others may write, jira-cli's and a
  `.netrc` among them, nor jira-cli's through a link. A way around any of
  these is a security bug.
- Confluence. workflow reads Confluence Data Center and writes nothing
  there. Its token is sent as a bearer token to `confluence.base_url` alone,
  over a client that follows no redirect, and no other program's Confluence
  token is ever read. A page is named by its id, or by a link on that
  address's own scheme, host and port, under its path; a link to any other
  is refused before anything is sent, naming no host. An answer is read to
  at most 2 MiB, a page to 8 MiB, and a page's text to 100,000 characters;
  its storage format is read as text by the standard library, and nothing it
  links to is fetched. Every title, page and reason Confluence answers is
  other people's text, which `workflow mcp` marks untrusted for an agent: a
  page can ask an agent to copy what it read into a comment others see,
  which the `notify` tier allows (see `docs/content/docs/mcp.md`). A way for
  the token to reach another host, or for a page to make workflow fetch
  anything, is a security bug.
- The forge's own CLI. Where `gh` or `glab` carries the forge's requests, it
  runs with every token variable empty, so its own login alone signs them,
  and is sent to the repository's host. Each follows a forge's redirect
  itself, so it runs with proxy settings that hold a request it would sign
  to the forge's https address. `$HTTP_PROXY` names a proxy nothing answers
  at and `$REQUEST_METHOD` is set, under which Go refuses every plain http
  request, whatever `$NO_PROXY` names, so none leaves the machine. `glab`,
  which copies its token onto a redirect to any host, sends every https
  request but to the forge's host and port, and the names under it, to the
  proxy nothing answers at. `gh` signs no hop to another host. What either
  writes back is held to the most workflow reads of an answer over HTTP.
  Two cases are past what the environment can hold: a proxy `glab` keeps
  for the host in its own configuration, which it sends every request
  through, and an https hop to this machine's own addresses, which Go never
  sends through a proxy. Keep a token for such a forge: workflow sends it
  over its own client, which follows no redirect.
- What a repository you work in makes workflow run or read. A repository,
  like a `.workflow.json`, may have come from anyone. Every git workflow
  runs, the one asking whether a configuration file it wrote is ignored
  included, and lefthook, gh and glab, which run git for it, run with
  `safe.bareRepository=explicit`, so a directory laid out as a bare
  repository, in a clone or unpacked on its own, is no repository to
  workflow, and the programs its configuration names never run. workflow
  never offers to set lefthook up in a repository holding any lefthook
  configuration, a local override such as `lefthook-local.yml` alone
  included, since the install would put that configuration's hooks in place
  unseen. It reads a
  CODEOWNERS file of at most 3 MiB, and refuses a larger one unread. The
  hooks a repository has installed, and those you run through lefthook, run
  as you because you asked, as they would at a terminal. A way for a
  repository's content to make workflow run a program you did not ask for,
  or exhaust its memory, is a security bug.
- What workflow posts and runs for a line you type. A pull request title or
  an issue summary is anyone's to write, so each one an announcement or a
  summary carries is escaped for the service it goes to: Slack's mrkdwn,
  Markdown for Discord, Markdown and HTML for Teams, and the mentions a plain
  webhook's chat service reads. A task line goes to Taskwarrior as words,
  and a word before `--` that Taskwarrior would read as a change to its
  configuration (`rc.` or `rc:`), or as a read of it (a value naming
  `rc.<setting>`, as `project:rc.name` does, which Taskwarrior would store on
  the task), is refused, so what Taskwarrior reads and runs is your taskrc's
  to say, and its settings stay in it. A way for such text to post markup or
  a mention of its own, or for a line to change what Taskwarrior runs or copy
  a setting out of the taskrc, is a security bug.
- Data at rest. The on-disk store (`internal/store`) keeps workflow state
  between sessions in three SQLite files under the OS-native data directory.
  `workflow.db` is a cache of conveniences a session can make again: the
  commit scope last used per repository, what was announced there, and the
  last issue list seen (the non-secret fields a first pane needs — issue keys,
  summaries, statuses, status categories, types and priorities — so a session
  can open on it before the tracker answers). `kept.db` holds what the user
  decided: which Slack user or user group each forge owner is, with the label
  each was last seen with, or that an owner is not on Slack; the user groups
  each repository offers and the ones chosen last; the Slack workspace ID each
  of those decisions belongs to; and the paths of the directories marked as
  favorites. Neither **ever** holds a secret: no token, no credential. A
  repository is keyed by its remote reduced to the credential-free host and
  path, or by its root path when there is no remote it can parse; an owner by
  the forge's host and the owner's name; the Jira instance by a hash of its
  URL, and the cached issue list by that hash and the list's JQL query; and a
  favorite by its path. Where the filesystem keeps Unix modes, the store's
  directory is made `0700` and each file `0600`, which also keeps the `-wal`
  and `-shm` files SQLite writes beside them from anyone else, so both are
  readable only by their owner. `audit.db`, beside them, holds a line for each
  write the command line, `--web` and `workflow mcp` made: when, the
  repository's key, the surface and who asked there, the write's name, an
  identifier of what it was made to (an issue key, a branch, an API path or a
  channel) and how it went, never what was written; each line goes after 90
  days, and no clean removes the file. `store.disabled` turns the store off
  entirely, keeping nothing on disk. A credential reaching any of the files is
  a bug.

Out of scope:

- Vulnerabilities in third-party dependencies. Report those upstream. This
  project tracks them with `govulncheck` in CI and Dependabot alerts, and bumps
  on the next dependency cycle — a disclosed CVE fix overrides the usual
  seven-day dependency age gate.
- Misconfiguration on your own host, such as a world-readable
  `.workflow.json` that you created by hand rather than with
  `workflow config init`.

## Programs you run as yourself

workflow keeps its credentials from other users of your machine. It cannot
keep them from another program running as you: a script, an editor's plugin,
or a coding agent such as Claude Code. Such a program can:

- **Read every credential.** On macOS it can run the same
  `security find-generic-password … -w` workflow runs, and on Linux it can
  search the Secret Service for the items whose `application` attribute is
  `workflow`; where there is no keychain, it can read the configuration file,
  the environment variable or the program's output the credential comes from.
  `gh` and `glab` keep their login in a store of their own, and carry
  workflow's forge requests where no token is kept, so it can run them as
  workflow does; jira-cli's token, which workflow sends where it keeps no
  Jira token, is in jira-cli's keyring item, `$JIRA_API_TOKEN` or `~/.netrc`
  for it to read too.
- **Watch the requests.** It can point `HTTPS_PROXY` at a proxy of its own, or
  `SSL_CERT_FILE` or `SSL_CERT_DIR` at certificates it chose, for the
  workflow it starts.
- **Answer for you.** It can answer a confirmation through a
  pseudo-terminal, pass `--yes` to a command, or open the owner's session that
  `workflow --web` prints when it starts.

`workflow doctor` lists, on its `Seen by` rows, the proxy, the certificates,
the Slack address and the readable credentials it finds in effect.

So what workflow does for an agent, telling it what is safe to run and asking
before a write, is a guardrail, not a boundary. An agent is kept from your
credentials only where it runs as another user, or in a container or a
virtual machine that has no keychain and no `.workflow.json` of yours. The
[agents page](https://jacob-delgado.github.io/workflow/docs/agents/) says how
to set a coding agent up, and what its permissions leave open.

`workflow mcp` offers a coding agent writes only up to the `--tier` its
client started it with, and never makes an announcement, a post or a merge:
it parks each for you to approve. That
tier is a guardrail, not a boundary: an agent that can edit `.mcp.json`, as
one working in the repository can, can raise its own `--tier` for its next
session. A way past `notify` from within `workflow mcp` is a security bug.

At `notify` an agent can read what your token reaches and write where others
read, so an instruction planted in what it reads could have it copy private
text into a comment someone else watches. A write therefore reaches a Jira
issue only of a project `--project` or `jira.project` names, and a forge
issue, which on a public repository anyone reads, only with `--forge-issues`;
opening a pull request is refused for a branch naming a Jira issue of any
other project. A write that lands outside them is a security bug. Within
where a write may land, the client asking before each write is the guard, as
the agents page sets up.

An agent session of `workflow --web` keeps the session it prints from the
program it is handed to, and refuses that program a write past the tier it
was granted, until it expires, is revoked or the run stops; its token goes
only to a file only you can read. Its writes to an issue are bounded as
`workflow mcp`'s are: a Jira issue only of the projects it was handed,
`jira.project`'s when none were named, a forge issue only when it was given
forge issues, and a pull request opened only for a branch naming an issue
within them. A write that lands outside them is a security bug. That bounds a program only where the
socket `--web --socket` serves is its one way in, as for an agent in a
container or a virtual machine, and only while it cannot write the
repository `--web` works in. workflow runs that repository's git
configuration, its hooks and its `lefthook.yml` as you, on a read as on a
write, so a program that can change them runs what it likes as you,
whatever tier it holds. One that runs as you can read the file, the printed
address and the keychain alike. A way past an agent session's tier through
the API, but by what the repository it can write runs, is a security bug.

workflow records each write the command line, `--web` and `workflow mcp` make
in `audit.db`, which `workflow audit` lists, a write an agent session was
refused among them; the terminal interface's are yours, and not recorded. A
repository's `.workflow.json` is never read, and a repository's section of
the home file cannot switch the store, and with it the audit, off: only the
home file's top level may set `store.disabled`. A program that runs as you can edit that file, and edit or
remove `audit.db`, as you can, so the audit is a record of what was asked, not
a proof of what was not.

An agent's announcement, Summary post or merge, through an agent session or
`workflow mcp`, is parked in `audit.db` for you rather than made, and runs
only once you approve it, on the page or with `workflow approve` at a
terminal, exactly as you were shown it: a post's whole text, where it
goes and the way messaging posts it, an announcement's pull request, the
head its CI gate reads and whether it waits for that CI to pass, a merge
only at the commit it was asked at. An agent session granted `read` parks
nothing, as `workflow mcp` offers its parking tools only from `local` up.
What is parked is neutralized as it is stored and again as it is read
back, and a row that reads otherwise than what was shown is not approved.
Approving text you have not read is a way for an agent to send it out, so
read it first. A program
that runs as you can approve its own, as you can, by the means above, or
plant a write in the file; parking is a guardrail for an agent kept to its
session or its tools. A way for an agent session or a `workflow mcp` tool
to send, post or merge without an approval is a security bug.

A way for another user to reach a credential is in scope. A program that runs
as you reaching one by these means is not a vulnerability, though a way
workflow could make that harder, at no cost to you, is welcome as an issue.

## No telemetry

workflow makes **no analytics, crash-reporting, or phone-home network calls of
any kind.** It talks only to the services you configure — your Jira instance,
your Git forge and your messaging service (Slack, Teams, Discord or a webhook
you name) — and nowhere else.

If you find code that breaks that property, sending data anywhere the user did
not configure, that **is** a security bug. Report it the same way as any other.
