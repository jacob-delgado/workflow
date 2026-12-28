---
title: "workflow"
type: docs
---

# workflow

The loop a developer runs all day — pick up a Jira issue, branch for it, open
the pull or merge request, tell the team once CI passes — in the terminal, or
in a browser with `workflow --web`. The
[README](https://github.com/jacob-delgado/workflow#readme) says more about what
workflow is; below is what works today, and where to read next.

{{< image src="images/terminal.gif" alt="The terminal interface running the loop: starting work on PROJ-412 creates branch fix/PROJ-412-redact-tokens-in-the-request-log and Change status moves it to In Progress, its three changes are staged, committed as fix(config): redact tokens in the request log and pushed, pull request #128 is opened with lee.chen, sam.ortiz and acme/platform proposed as reviewers, the announcement to Slack's #dev-workflow waits for CI and posts itself once all four checks pass, and the film ends back on PROJ-412 with every stage of the loop done." loading="lazy" >}}

{{< image src="images/web-walkthrough.webp" alt="The web interface running the loop for PROJ-412, Redact tokens in the request log. In the Issues section PROJ-412 is selected at To Do with its work not started; Start work creates fix/PROJ-412-redact-tokens-in-the-request-log, and Change status moves the issue from To Do to In Progress. In the Branch section its three changes are staged with Stage all, committed as 4f2c9e1 fix(config): redact tokens in the request log, and pushed. In the Review section pull request #128 is composed and opened with lee.chen, sam.ortiz and acme/platform proposed as reviewers, and the Slack section shows the announcement to #dev-workflow armed and waiting for CI. Once lint, build, test and e2e pass, the announcement posts itself. The film ends on PROJ-412's work story with every stage done: picked up, branch, working tree clean, #128 with CI passed, and announced" loading="lazy" >}}

## Status

The whole loop works, and is new: expect rough edges, and a configuration
format that may still change before 1.0.

- `workflow` opens the TUI. Pick up an assigned Jira issue, comment on it or
  change its status, branch for it, stage and commit through the repository's
  own hooks — opening a failure at its line in `$EDITOR` — push, open the pull
  or merge request from the repository's template, follow its CI, and announce
  it to your team. `?` lists the keys.
- `workflow --dry-run` does all of that with every write held back, saying what
  it would have done.
- `workflow --web` serves the same loop in a browser, on `127.0.0.1` alone —
  issues, the branch and its commits, the pull request and its announcement,
  your review queue, tasks, the summary, your repositories and the settings —
  pushed live as the repository changes.
- With no Jira configured, the Issues pane lists the issues assigned to you on
  your forge (GitHub or GitLab) instead — pick one up, branch for it, and the
  pull request closes it on merge.
- A repository with hooks in `.git/hooks` and no lefthook configuration is
  offered a `lefthook.yml` that runs them.
- `workflow doctor` reports the repository, tooling and configuration in effect;
  `workflow doctor --online` asks Jira and your forge whether their credentials
  work, and Slack whether your user token does, refreshing it if it is due; a
  webhook cannot be checked without posting, so it is reported unchecked.
- `workflow config init` sets up the configuration, answering the prompts
  (`--template` writes a blank file to edit) — or, with no file, the terminal
  interface and the web's Settings ask the same questions —
  and `workflow config show` prints the one in effect, credentials masked.
- `workflow summary` says what you did over a period — the commits you wrote,
  the tasks you touched, what you did to Jira issues and the pull requests you
  opened, had merged and reviewed — as the Summary pane reads it; `--json`
  prints it for a script, and `--post` posts it to your team after a preview.
- `workflow reviews` lists the pull requests on your forge that are waiting on
  your review — the longest-waiting first, with the author, how CI stands and
  how long each has waited.

## Where to go next

- **[Install]({{< relref "/docs/install" >}})** — Homebrew, `go install`,
  release binaries, or build from source.
- **[Using workflow]({{< relref "/docs/usage" >}})** — the panes, the keys,
  and the loop from issue to announcement.
- **[The web interface]({{< relref "/docs/web" >}})** — `workflow --web`: its
  sections, its live stream, and what it leaves to the terminal.
- **[Configuration]({{< relref "/docs/configuration" >}})** — every field of
  `.workflow.json`, and how to get the Jira token and a messaging webhook or
  Slack user token.
- **[Scripting]({{< relref "/docs/scripting" >}})** — the commands without the
  interface: exit codes, streams and what standard error says, `--json`,
  `--yes`, `--dry-run`, `--quiet`, `--verbose`, `--log-format` and
  `--request-log`.
- **[Coding agents]({{< relref "/docs/agents" >}})** — letting an agent such as
  Claude Code drive the commands: what it may run, the permissions that make
  it ask before every write, and what those do not protect.
- **[Questions and troubleshooting]({{< relref "/docs/faq" >}})** — what people
  ask most, and what to do when a setup step, a token or a post does not work.
- **[Command reference]({{< relref "/docs/reference" >}})** — every command and
  flag, generated from the code.
- **[Development]({{< relref "/docs/contributing" >}})** — the toolchain, the
  gates, and how a release happens.

workflow is [Apache 2.0](https://github.com/jacob-delgado/workflow/blob/main/LICENSE)
licensed, and the source lives at
[jacob-delgado/workflow](https://github.com/jacob-delgado/workflow).
