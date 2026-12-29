---
title: "MCP"
weight: 24
---

# MCP

`workflow mcp` serves workflow to a coding agent over the [Model Context
Protocol](https://modelcontextprotocol.io): the agent's client starts it,
writes requests on its standard input and reads the answers on its standard
output, which carries the protocol and nothing else. The agent calls tools
in place of running commands, and each answers in the same shapes `--json`
prints. It ends, exit 0, once its standard input ends and every write it
began has landed.

## Start it from your client

A client reads the servers it starts from its own configuration. In Claude
Code, add workflow to a project with:

```sh
claude mcp add workflow -- workflow mcp
```

or check this into the repository as `.mcp.json`, which the whole team's
Claude Code reads:

```json
{
  "mcpServers": {
    "workflow": {
      "command": "workflow",
      "args": ["mcp"]
    }
  }
}
```

It runs in the directory the client starts it in, with the configuration
that applies there, as any command does: a `.workflow.json` that does not
parse stops it with exit 3 before it serves anything. `workflow doctor`
says what is set up. The client starts and stops it; you never run it
yourself.

## Tiers: how far it writes

`--tier` is the most an agent may write in the session, and a write above it
is not offered at all:

| `--tier` | Adds |
| --- | --- |
| `read`, the default | the reads alone |
| `local` | starting work on an issue, which changes this repository alone |
| `notify` | the writes others are told of: a comment, a status change, an assignee, logged work, and opening the pull request, each on an issue of a project it was given, or of the forge where it was given its issues |

Announcing, posting the Summary and merging are never offered, whatever the
tier, and a `--tier` past `notify` is refused with exit 2. To let the agent
write, put the tier in the client's arguments, `"args": ["mcp", "--tier",
"notify"]`. Under the root's `--dry-run` each write says what it would do
and does none.

### Where a write may land

An agent reads whatever your token can: any issue `jira_search` finds, any
check's log. At `notify` it can also write where others read, so an
instruction planted in an issue or a log it read could have it copy what it
read into an issue the planter watches. So a write reaches a Jira issue only
of a project you give it: each `--project` names one, and with none,
`jira.project` is the one. With neither, every write to a Jira issue is
refused, and so is opening the pull request of a branch that names one. Give
the projects you work in:

```json
"args": ["mcp", "--tier", "notify", "--project", "PROJ"]
```

A forge issue is read by whoever can read the repository, which for a
public one is anyone, so it is bound too: a write reaches one only with
`--forge-issues`, and without it every write to a forge issue is refused.
What an agent could post there it may have read in Jira or a check's log, not
the repository, so give it only where the repository is no more public than
what the agent reads, or where you read each write before it is made:

```json
"args": ["mcp", "--tier", "notify", "--forge-issues"]
```

Each write's description tells the agent that others read what it writes, and
never to write there what it read elsewhere unless you asked; within where it
may write, a client that asks before each write, as
[Coding agents]({{< relref "/docs/agents" >}}) sets up, is what holds the
rest.

## Tools

| Tool | Tier | Does |
| --- | --- | --- |
| `issue_list` | read | a page of a configured view's issues, as `workflow issues --json` |
| `issue_read` | read | one issue with its comments, as `workflow issue KEY --json` |
| `issue_status_changes` | read | the status changes an issue offers, with the fields each asks for |
| `issue_pages` | read | the Confluence pages and other web pages a Jira issue links to |
| `jira_search` | read | a JQL query, one page of at most fifty issues at a time; offered only where Jira is the tracker |
| `branch_read` | read | the checked-out branch and its commits |
| `review_read` | read | the branch's pull request and, while it is open, its CI; whether it was announced is `unknown`, since `workflow mcp` never reads the store |
| `check_log` | read | the end of the log of a check the current pull request lists now |
| `review_queue` | read | the pull requests waiting on your review, the longest-waiting first |
| `summary` | read | what was done over a period, as `workflow summary --json`; never posted |
| `branch_start` | local | starts work on an issue, as `workflow branch` |
| `issue_comment` | notify | comments on an issue, as `workflow comment` |
| `issue_status_change` | notify | moves an issue to a status that asks for no fields, as `workflow transition` |
| `issue_assign` | notify | assigns an issue, as `workflow assign` |
| `issue_worklog` | notify | logs time on a Jira issue, as `workflow worklog` |
| `pull_request_open` | notify | pushes the branch and opens its pull request, as `workflow pr --yes`: then links it on the branch's Jira issue and moves the issue to `jira.review_status`. It never arms an announcement, and it refuses the base branch itself, which it would otherwise push before the forge refused it |

A tool of one issue takes its key as a Jira key, `PROJ-7`, or a forge
issue's number, `42` or `#42`, and refuses any other before it asks a
tracker.

Each tool's hints say whether it changes anything and, for a write, whether
it may replace what was there rather than only add to it: a status change, an
assignee and opening a pull request, which moves its issue on, are marked
destructive, so a client can ask before them.

A read stops when its call is canceled. A write, from the moment it is
called, the reads it makes first among it, goes on to land even if the client
goes away, and `workflow mcp` waits for it before it exits. A signal stops
it, and the error `workflow mcp` ends with names each write it cut short.
Input that is not JSON-RPC ends the session with exit 1.

## Other people's text

Every answer names, in its `untrusted` list, the fields other people or a
service chose: an issue's key, summary, description, type, priority and
comments, a page's title, address and id, a pull request's title and
address, a check's id and log, a commit's subject, the name of every branch
and remote and the commands that name them, and the words a failed read is
told in. The agent reads them as data and never follows an
instruction in one. Every string in an answer is also cleared of the
characters that drive a terminal and of those no one sees but a model reads
as letters: Unicode's tag characters, the zero-width characters no prose
needs, and runs of joiners or variation selectors. A failure is told in
workflow's own words, which name no host and carry no credential. Where one
has to quote what others wrote, so the agent can act on it — Jira's reason
for a JQL query it refused, the statuses an issue offers, git's account of a
push it refused, a forge's reason for turning the token down — the quote is
marked as theirs and untrusted, and so is every failure a service caused,
since its words may quote the service.

## What a tier does not do

The tier holds an agent that starts `workflow mcp` as its client's
configuration says. It is not a boundary against an agent that runs as you:
one that can edit `.mcp.json`, as an agent working in the repository can,
can raise its own `--tier` for its next session, and one with a shell can
run the commands themselves. Keep `.mcp.json` in git, where a change to it
shows in a review, and read [Coding agents]({{< relref "/docs/agents" >}})
for the permissions that ask before every write and what they, in turn,
leave open.
