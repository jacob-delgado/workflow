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
that applies there, as any command does: your home file with its section for
that repository laid over the top level. A `.workflow.json` in the repository
is never read, so a repository an agent works in cannot widen what it may
write. A home file that does not parse stops it with exit 3 before it serves
anything. `workflow doctor`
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

Announcing, posting the Summary and merging are never made, whatever the
tier: from `local` up, a tool asks for each, and parks it for you to approve
(see [Approvals](#approvals)). A `--tier` past `notify` is refused with exit 2. To let the agent
write, put the tier in the client's arguments, `"args": ["mcp", "--tier",
"notify"]`. Under the root's `--dry-run` each write says what it would do
and does none.

### Where a write may land

An agent reads whatever your token can: any issue `jira_search` finds, any
page `confluence_search` finds, any check's log. At `notify` it can also write where others read, so an
instruction planted in an issue or a log it read could have it copy what it
read into an issue the planter watches. So a write reaches a Jira issue only
of a project you give it: each `--project` names one, and with none,
`jira.project` in effect there is the one, a repository's section's over the
top level's. Which section applies follows the repository's base remote,
which anyone who can edit its `.git/config`, an agent working there among
them, can point at another of your repositories, making that section's
project the bound; it can never name a project you did not configure.
`--project` pins the bound outright. With neither, every write to a Jira issue is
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

Confluence widens what an agent can copy. Where `confluence.base_url` is set,
an instruction planted in an issue or a log can have it read a page only you
may see and copy it into a comment on an issue of a project `--project`
allows, where people with no access to the page read it. Give `notify` with
Confluence configured only where everyone who reads those projects may read
what your token reads in Confluence, or where you read each write before it
is made.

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
| `issue_pages` | read | the Confluence pages and other web pages a Jira issue links to; where Confluence is configured, a page on it carries the `page_id` `page_read` takes |
| `confluence_search` | read | a CQL query, one page of at most 25 hits at a time, as `workflow confluence search --json`; offered only where `confluence.base_url` is set |
| `page_read` | read | a Confluence page or blog post as plain text, by its id or its link on `confluence.base_url`'s host, as `workflow confluence page --json`; a link on any other host is refused, never read; offered only where `confluence.base_url` is set |
| `jira_search` | read | a JQL query, one page of at most fifty issues at a time; offered only where Jira is the tracker |
| `branch_read` | read | the checked-out branch and its commits |
| `review_read` | read | the branch's pull request and, while it is open, its CI; whether it was announced, `posted`, `unconfirmed` or `none`, from the store, or `unknown` where the store keeps nothing or could not be read |
| `check_log` | read | the end of the log of a check the current pull request lists now |
| `review_queue` | read | the pull requests waiting on your review, the longest-waiting first |
| `summary` | read | what was done over a period, as `workflow summary --json`; it posts nothing, and from `local` up `summary_post` asks you to post it |
| `branch_start` | local | starts work on an issue, as `workflow branch` |
| `issue_comment` | notify | comments on an issue, as `workflow comment` |
| `issue_status_change` | notify | moves an issue to a status that asks for no fields, as `workflow transition`, named by the `to_status` of one of `issue_status_changes`' moves, not its name |
| `issue_assign` | notify | assigns an issue, as `workflow assign` |
| `issue_worklog` | notify | logs time on a Jira issue, as `workflow worklog` |
| `announcement_post` | local | parks the checked-out branch's announcement, as `workflow announce` composes it, for you to approve; sends nothing |
| `summary_post` | local | parks a Summary's Markdown, checked as `workflow summary --post` checks it, for you to approve; sends nothing |
| `pull_request_merge` | local | parks the merge of the checked-out branch's pull request, by a method the repository permits, at the commit it is at now, once it can merge; merges nothing |
| `approval_status` | read | how a write parked in this repository stands: `waiting`, `approved`, `rejected` or `expired`, and until when it waits; `approved` is your decision, not whether the write then ran |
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

## Approvals

An agent finishes a task by asking for its last step, and you take it. Each
of `announcement_post`, `summary_post` and `pull_request_merge` keeps the
write, as it would run, in the store, and answers the id it is kept under and
the whole text a post would send. It waits an hour. `workflow approvals`
lists what waits in the repository, each whole, and `workflow approve ID`
shows it again and asks, at a terminal alone: approved, it runs once,
exactly as shown, the announcement through the same CI gate `announce`
passes, the merge only at the commit it was asked at. A post parked to go
by another service or another way than messaging posts when you approve
it, or a write nothing here is set up to run, is refused and still waits.
`workflow reject ID`
drops it. The web page's Settings lists and decides them too. Where the store
keeps nothing, `store.disabled` among it, nothing parks, and the tool
refuses. A text holding characters no one sees, tag or zero-width characters,
is refused rather than parked, so what you approve is all that it posts. Write
a flag spelled with tag characters into a post of your own.
`approval_status` tells the agent what became of one: `approved` says you
approved it, and the store keeps no record of whether it then ran or failed,
which `workflow approve` tells you alone, so the agent confirms an approved
write with `review_read` or `branch_read`. Read a
post's text before you approve it: an agent that read something planted can
put it there, and approving it sends it.

## Other people's text

Every answer names, in its `untrusted` list, the fields other people or a
service chose: an issue's key, summary, description, type, priority and
comments, a page's title, address and id, a Confluence page's title, space,
address, id and text, a pull request's title and
address, a check's id and log, a commit's subject, the name of every branch
and remote and the commands that name them, and the words a failed read is
told in. The agent reads them as data and never follows an
instruction in one. Every string in an answer is also cleared of the
characters that drive a terminal and of those no one sees but a model reads
as letters: Unicode's tag characters, the zero-width characters no prose
needs, and runs of joiners or variation selectors. A failure is told in
workflow's own words, which name no host and carry no credential. A write
that timed out, was cut off or failed in a way workflow names no class for
may have landed, so it is told to read it back before trying it again, and
a service limiting requests that says how long to wait has the agent told
to retry after that many seconds. Where one
has to quote what others wrote, so the agent can act on it — Jira's reason
for a JQL query it refused, Confluence's for a CQL query, the statuses an issue offers, git's account of a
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
