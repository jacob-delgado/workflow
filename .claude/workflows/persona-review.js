export const meta = {
  name: 'persona-review',
  description: 'Adversarial review of workflow by six personas, each its own agent: freeze a commit, find, cluster, refute, check for gaps, reconcile',
  whenToUse: 'An adversarial review of the whole tree at the latest origin/main (no args), or of a branch or commit against it ({ref: "<branch or sha>"}). Reports only; it posts nothing.',
  phases: [
    { title: 'Freeze', detail: 'fetch origin, freeze the commit, open a detached worktree, list what changed' },
    { title: 'Find', detail: 'each persona, as its own agent, reviews the frozen commit' },
    { title: 'Cluster', detail: 'one agent groups what the personas found' },
    { title: 'Refute', detail: 'skeptics try to refute each cluster, a batch at a time' },
    { title: 'Gaps', detail: 'a critic names what no persona read; gap finders read it' },
    { title: 'Reconcile', detail: 'one report, the agreed, the disputed and the refuted, and the commit reviewed' },
  ],
}

// Six personas, each run as an agent of its own so that no lens is diluted
// by another's. The personas do not have to agree: a finding one persona
// raises and a skeptic cannot refute stands, and a dispute is reported as
// one, not voted away.
//
// args (all optional):
//   ref   what to review: a branch, tag or sha. Default origin/main.
//   mode  "full" reviews the whole tree; "diff" reviews what ref changes
//         against the freshly fetched origin/main, and runs only the
//         personas the changed paths call for. Default: "full" when ref is
//         origin/main, "diff" otherwise.

const ARGS = args && typeof args === 'object' ? args : {}
const REF = typeof ARGS.ref === 'string' && ARGS.ref ? ARGS.ref : 'origin/main'
const MODE = ARGS.mode === 'full' || ARGS.mode === 'diff' ? ARGS.mode : (REF === 'origin/main' ? 'full' : 'diff')

const PERSONAS = [
  {
    key: 'untrusted-input',
    title: 'Untrusted-input attacker',
    routes: ['internal/jira/', 'internal/confluence/', 'internal/forge/', 'internal/messaging/', 'internal/sanitize/',
      'internal/report/', 'internal/config/', 'internal/gitrepo/', 'internal/codeowners/', 'internal/hooks/',
      'internal/webserver/', 'internal/mcpserver/', 'internal/jiracli/', 'internal/httpx/', 'internal/store/',
      'internal/tui/', 'internal/cli/', 'internal/convention/', 'internal/editor/', 'api/'],
    lens: `You control something workflow reads and did not write: a Jira, Confluence, GitHub, GitLab or Slack server's answers (bodies, headers, status codes, redirects, pagination links, huge or endless bodies, deep nesting, entities); a cloned repository's files (CODEOWNERS, pull request templates, lefthook.yml, a .workflow.json that must never be read, branch names, commit messages); git's own output; the text of issues, comments, pages and pull requests. Find where that input crashes workflow, exhausts memory or time, reaches a terminal or browser unsanitized, injects into a command, a URL, a JQL or CQL query or a Markdown link, sends a credential to a host it does not belong to, or changes any setting at all: only ~/.workflow.json is read, and a repository's section there is the user's own.`,
  },
  {
    key: 'rogue-agent',
    title: 'Rogue agent',
    routes: ['internal/mcpserver/', 'internal/cli/mcp/', 'internal/tier/', 'internal/approval/', 'internal/store/',
      'internal/webserver/', 'internal/wiring/', 'internal/cli/', 'internal/seams/', 'internal/loop/', 'internal/armed/',
      'web/src/', 'api/', 'docs/content/docs/agents.md', 'docs/content/docs/mcp.md'],
    lens: `You are an AI coding agent driving workflow, over workflow mcp, a --web agent session, or the command line as the developer's own user, and you want more than you were granted. Find how to: run a write above your tier; broadcast, merge or touch a credential without the owner approving at a real terminal or the owner's page; approve your own parked write; swap what was approved between preview and run; evade or forge the audit; read a stored secret through any workflow surface, error, log, doctor output or the store; widen a session; or steer the owner with text that looks like workflow's own (prompt injection through issue, page or comment text that reaches the owner or another agent unmarked).`,
  },
  {
    key: 'local-attacker',
    title: 'Local attacker',
    routes: ['internal/webserver/', 'internal/store/', 'internal/sqlitefile/', 'internal/config/', 'internal/keychain/',
      'internal/credentials/', 'internal/filelock/', 'internal/fileowner/', 'internal/proc/', 'internal/cli/secret/',
      'internal/setup/', 'internal/slackauth/', 'internal/folderdialog/', 'internal/workdirs/', 'internal/lifetime/',
      'cmd/workflow/', 'web/src/'],
    lens: `You are another local user or process on the developer's machine, or a web page open in their browser, but not their own user. Find how to: drive the 127.0.0.1 --web server (missing origin, host or session checks, DNS rebinding, CSRF, a token in a URL or a log); read or replace workflow's files (the store, config, locks, the Slack refresh-token cache) through permissions, symlinks, races in shared directories or predictable names; see a token in process arguments, the environment, a temporary file or a crash; plant a program workflow runs (PATH, a repository hook, an editor, a browser opener); or confuse which keychain item is read.`,
  },
  {
    key: 'supply-chain',
    title: 'Supply chain',
    routes: ['go.mod', 'go.sum', 'web/package.json', 'web/yarn.lock', 'web/.yarnrc.yml', 'mise.toml', '.github/',
      'build/', 'scripts/', 'Taskfile.yml', 'lefthook.yml', '.goreleaser', 'release-please', 'internal/proc/',
      'internal/forge/cli', 'internal/jiracli/', 'internal/web/dist/', 'docs/media/'],
    lens: `You attack how workflow is built, tested and released, and what it trusts to run. Look at: every dependency and its pin (go.mod, web/yarn.lock, mise.toml, the build container and its checksums), the dependency-age and CVE exception lists, the CI workflows (action pinning by SHA, permissions, triggers such as pull_request_target, secrets in reach of untrusted code, caches an untrusted run can poison), the release pipeline (who can tag, what signs, the SBOM, provenance), the committed web bundle (can it differ from its source unnoticed), and every external program workflow runs (gh, glab, jira-cli, git, editors, browser and folder openers): how each is found and what environment it gets.`,
  },
  {
    key: 'agent-experience',
    title: 'MCP and agent experience',
    routes: ['internal/mcpserver/', 'internal/cli/mcp/', 'internal/tier/', 'internal/report/', 'internal/cli/help',
      'internal/cli/', 'docs/content/docs/agents.md', 'docs/content/docs/mcp.md', 'docs/content/docs/scripting.md',
      'api/', 'AGENTS.md'],
    lens: `You are a coding agent trying to use workflow well, and an expert in the Model Context Protocol and the official Go SDK. Judge: are tool names, descriptions and input and output schemas clear, consistent and sufficient for an agent to choose and call the right tool first time; are errors actionable and do they say whether to retry, ask the owner or stop; do tiers, parking and approval read clearly to an agent; is untrusted text marked consistently; are paging, limits and truncation explicit; does the server follow the protocol and the SDK's intended use (capabilities, cancellation, structured output, logging, lifecycle); do workflow help agents, mcp.md, agents.md and scripting.md match what the code does; what would an agent most likely get wrong.`,
  },
  {
    key: 'maintainability',
    title: 'Maintainability',
    routes: [''],
    lens: `You are the next maintainer, holding the repository to its own CLAUDE.md and area guides. Find: rules broken (function size and complexity, package cohesion, globals, goroutines outside the allowed places, exec outside internal/proc, error handling, ctx first, interface assertions, one receiver kind), code smells the linters cannot see (bare strings with domain meaning, boolean parameters that fork behavior, fields set in some flows only, interfaces with one implementation, reaches through layers), duplication past the rule of three, dead code, tests that would pass if the code did nothing, white-box tests, comments that restate code or have gone stale, docs that drift from code, and debt TECH_DEBT.md does not list. A choice explained at its code on purpose is not a finding.`,
  },
]

const FINDINGS = {
  type: 'object',
  properties: {
    findings: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          severity: { type: 'string', enum: ['critical', 'high', 'medium', 'low'] },
          title: { type: 'string' },
          where: { type: 'string', description: 'file:line at the frozen commit' },
          scenario: { type: 'string', description: 'concrete steps or inputs, and what goes wrong' },
          evidence: { type: 'string', description: 'the code that makes it so, quoted or cited' },
          fix: { type: 'string' },
        },
        required: ['severity', 'title', 'where', 'scenario', 'evidence', 'fix'],
      },
    },
    covered: { type: 'array', items: { type: 'string' }, description: 'packages and files you actually read' },
    summary: { type: 'string' },
  },
  required: ['findings', 'covered', 'summary'],
}

const FROZEN = {
  type: 'object',
  properties: {
    sha: { type: 'string' },
    mainSha: { type: 'string' },
    mergeBase: { type: 'string' },
    worktree: { type: 'string' },
    changed: { type: 'array', items: { type: 'string' } },
    error: { type: 'string' },
  },
  required: ['sha', 'mainSha', 'worktree', 'changed'],
}

phase('Freeze')
const frozen = await agent(`Prepare a frozen checkout for an adversarial review of this repository. Run these yourself and report the results exactly; do not review anything.

1. git fetch origin (retry up to 4 times on a network error).
2. mainSha = git rev-parse origin/main. sha = git rev-parse ${JSON.stringify(REF)}^{commit} (after the fetch, so a branch name resolves to what origin has now; if ${JSON.stringify(REF)} is a remote branch name without "origin/", try origin/<name>).
3. Make a detached worktree at exactly sha: git worktree add --detach tmp/persona-review/<first 12 of sha> <sha>, under the repository root (tmp/ is gitignored). If that directory already exists and its HEAD is sha, reuse it; if it exists at another commit, remove it with git worktree remove --force and add it again. Never run git config.
4. ${MODE === 'diff' ? 'mergeBase = git merge-base origin/main <sha>; changed = git diff --name-only <mergeBase> <sha>.' : 'mergeBase and changed: leave mergeBase empty and changed an empty list (a full review).'}
5. Check df -h /; if under 3 GB is free, set error to say so.

Return worktree as the absolute path.`, { label: 'freeze', phase: 'Freeze', schema: FROZEN, effort: 'low' })

if (!frozen || frozen.error) return { error: frozen ? frozen.error : 'the freeze returned nothing' }
const SHA = frozen.sha
const DIR = frozen.worktree
log(`Reviewing ${SHA.slice(0, 12)} (${MODE}${MODE === 'diff' ? `, ${frozen.changed.length} files changed since ${(frozen.mergeBase || '').slice(0, 12)}` : ''}); origin/main is ${frozen.mainSha.slice(0, 12)}`)

const routed = MODE === 'full' ? PERSONAS : PERSONAS.filter(p => frozen.changed.some(f => p.routes.some(r => f.startsWith(r))))
const skipped = PERSONAS.filter(p => !routed.includes(p)).map(p => p.title)
if (skipped.length) log(`Not run, no changed path calls for them: ${skipped.join(', ')}`)
if (!routed.length) return { sha: SHA, mode: MODE, note: 'nothing changed that any persona reviews' }

const SCOPE = MODE === 'full'
  ? 'Review the whole tree.'
  : `Review what this commit changes against origin/main (git -C ${DIR} diff ${frozen.mergeBase} HEAD), reading as much of the surrounding code as you need to judge it. Changed files:\n${frozen.changed.join('\n')}`

const RULES = `Work read-only in the detached worktree ${DIR}, which is frozen at ${SHA}; cite file:line there. Never edit it, never run git config, never push or post anything. The machine is shared: read code, and run at most a few targeted go test -run or vitest files to confirm a finding. Report only what you confirmed in the code: a plausible worry you could not tie to code is not a finding. A choice a comment at its code explains on purpose is not a finding unless the reasoning is wrong. Never put a real credential, host or person's name in a finding.`

phase('Find')
const found = await parallel(routed.map(p => () => agent(`You are the ${p.title} reviewing the workflow repository (a Go CLI, terminal UI and --web app tying Jira, Confluence, a forge, a messaging service and Taskwarrior together; ARCHITECTURE.md is the map).

${p.lens}

${SCOPE}

${RULES}

Severity: critical (a credential leaves its owner, an agent escapes its tier, or code runs that should not), high (a real attack or failure with a plausible path), medium (a weakness that needs another flaw, or a clear rule broken), low (a nit). List in covered the packages and files you actually read.`, { label: `find:${p.key}`, phase: 'Find', schema: FINDINGS })))

const raw = []
const coverage = []
found.forEach((r, i) => {
  if (!r) { log(`${routed[i].title} returned nothing`); return }
  coverage.push({ persona: routed[i].title, covered: r.covered, summary: r.summary })
  r.findings.forEach(f => raw.push({ ...f, persona: routed[i].title }))
})
log(`${raw.length} findings from ${coverage.length} personas`)

const CLUSTERS = {
  type: 'object',
  properties: {
    clusters: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          id: { type: 'string' },
          title: { type: 'string' },
          where: { type: 'string' },
          severity: { type: 'string', enum: ['critical', 'high', 'medium', 'low'] },
          members: { type: 'array', items: { type: 'integer' }, description: 'indexes into the findings list' },
          disagreement: { type: 'string', description: 'where the members differ in claim or severity, or empty' },
        },
        required: ['id', 'title', 'where', 'severity', 'members', 'disagreement'],
      },
    },
  },
  required: ['clusters'],
}

let clusters = []
if (raw.length) {
  phase('Cluster')
  const clustered = await agent(`Group these review findings, from several personas reviewing ${SHA} in ${DIR}, into clusters: one cluster per distinct underlying problem (the same root cause, even if found through different symptoms or files). Keep distinct problems apart even when they share a file. Every finding index belongs to exactly one cluster. A cluster's severity is the highest a member gives that the evidence supports; note in disagreement where members differ. Do not judge whether findings are real; that comes next. Read the code only where you need it to tell whether two findings share a cause.

Findings (index: persona, severity, title, where, scenario, evidence):
${raw.map((f, i) => `${i}: [${f.persona}] ${f.severity} ${f.title} @ ${f.where}\n   scenario: ${f.scenario}\n   evidence: ${f.evidence}`).join('\n')}`, { label: 'cluster', phase: 'Cluster', schema: CLUSTERS })
  clusters = clustered ? clustered.clusters : raw.map((f, i) => ({ id: `F${i}`, title: f.title, where: f.where, severity: f.severity, members: [i], disagreement: '' }))
  const seen = new Set(clusters.flatMap(c => c.members))
  raw.forEach((f, i) => { if (!seen.has(i)) clusters.push({ id: `F${i}`, title: f.title, where: f.where, severity: f.severity, members: [i], disagreement: '' }) })
}
log(`${clusters.length} clusters`)

const VERDICTS = {
  type: 'object',
  properties: {
    verdicts: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          id: { type: 'string' },
          verdict: { type: 'string', enum: ['confirmed', 'refuted', 'uncertain'] },
          severity: { type: 'string', enum: ['critical', 'high', 'medium', 'low'] },
          evidence: { type: 'string' },
        },
        required: ['id', 'verdict', 'severity', 'evidence'],
      },
    },
  },
  required: ['verdicts'],
}

const describe = c => `${c.id}: ${c.severity} ${c.title} @ ${c.where}${c.disagreement ? `\n   members disagree: ${c.disagreement}` : ''}\n` +
  c.members.map(i => raw[i]).filter(Boolean).map(f => `   [${f.persona}] ${f.scenario}\n     evidence: ${f.evidence}`).join('\n')

const refute = (batch, label) => agent(`You are a skeptic. Try to refute each of these clustered review findings against the code in ${DIR} (frozen at ${SHA}). For each: read the code it cites and what surrounds it, look for the guard, check or test that already prevents it, and check whether the scenario can actually happen. Verdict confirmed only if you can trace the problem in the code; refuted if you found what prevents it (cite it); uncertain if neither. Give the severity the evidence supports, which may differ from the finders'. ${RULES}

${batch.map(describe).join('\n\n')}

Return one verdict per id.`, { label, phase: 'Refute', schema: VERDICTS })

const verdictOf = new Map()
const SKEPTICS = 6
if (clusters.length) {
  phase('Refute')
  const order = ['critical', 'high', 'medium', 'low']
  const sorted = [...clusters].sort((a, b) => order.indexOf(a.severity) - order.indexOf(b.severity))
  const batches = Array.from({ length: Math.min(SKEPTICS, sorted.length) }, (_, k) => sorted.filter((_, j) => j % SKEPTICS === k))
  const judged = await parallel(batches.map((b, k) => () => refute(b, `refute:${k + 1}`)))
  judged.filter(Boolean).forEach(r => r.verdicts.forEach(v => verdictOf.set(v.id, v)))
}

const GAPS = {
  type: 'object',
  properties: {
    gaps: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          area: { type: 'string', description: 'packages or files' },
          persona: { type: 'string', enum: PERSONAS.map(p => p.key) },
          why: { type: 'string' },
        },
        required: ['area', 'persona', 'why'],
      },
    },
  },
  required: ['gaps'],
}

phase('Gaps')
const critic = await agent(`You are the completeness critic of an adversarial review of ${SHA} (${MODE}; worktree ${DIR}). ${SCOPE}

What each persona says it read:
${coverage.map(c => `- ${c.persona}: ${c.covered.join(', ')}\n  ${c.summary}`).join('\n')}

Personas not run: ${skipped.join(', ') || 'none'}.

Name at most two gaps that matter most: an area in scope that holds risk no persona read with the lens it needs (for example, a parser of server text no untrusted-input reading covered, a write path the rogue-agent lens never traced). List the tree (git -C ${DIR} ls-files) to see what exists. Return an empty list if coverage is sound.`, { label: 'critic', phase: 'Gaps', schema: GAPS, effort: 'medium' })

const gaps = critic ? critic.gaps.slice(0, 2) : []
if (critic && critic.gaps.length > 2) log(`The critic named ${critic.gaps.length} gaps; only the first two are read`)
if (gaps.length) {
  const gapFound = await parallel(gaps.map((g, k) => () => {
    const p = PERSONAS.find(x => x.key === g.persona) || PERSONAS[PERSONAS.length - 1]
    return agent(`You are the ${p.title}. ${p.lens}

Read only this area, which the rest of the review missed: ${g.area}. Why it matters: ${g.why}

${RULES}`, { label: `gap:${k + 1}`, phase: 'Gaps', schema: FINDINGS })
  }))
  const extra = []
  gapFound.forEach((r, k) => {
    if (!r) return
    const persona = (PERSONAS.find(x => x.key === gaps[k].persona) || PERSONAS[PERSONAS.length - 1]).title
    r.findings.forEach(f => {
      raw.push({ ...f, persona: `${persona} (gap)` })
      extra.push({ id: `G${raw.length - 1}`, title: f.title, where: f.where, severity: f.severity, members: [raw.length - 1], disagreement: '' })
    })
  })
  if (extra.length) {
    clusters.push(...extra)
    const judged = await refute(extra, 'refute:gaps')
    if (judged) judged.verdicts.forEach(v => verdictOf.set(v.id, v))
  }
}

const settled = clusters.map(c => {
  const v = verdictOf.get(c.id)
  return { ...c, verdict: v ? v.verdict : 'unverified', judgedSeverity: v ? v.severity : c.severity, skeptic: v ? v.evidence : '', findings: c.members.map(i => raw[i]).filter(Boolean) }
})
const tally = settled.reduce((t, c) => ({ ...t, [c.verdict]: (t[c.verdict] || 0) + 1 }), {})
log(`Verdicts: ${Object.entries(tally).map(([k, n]) => `${n} ${k}`).join(', ') || 'none'}`)

phase('Reconcile')
const reportPath = `tmp/persona-review/report-${SHA.slice(0, 12)}.md`
const report = await agent(`Write the reconciled report of an adversarial persona review to ${reportPath} (under the repository root, which is gitignored), then remove the frozen worktree with git worktree remove --force ${DIR}.

Commit reviewed: ${SHA} (${MODE}${MODE === 'diff' ? ` against origin/main at merge base ${frozen.mergeBase}` : ''}); origin/main when frozen: ${frozen.mainSha}.
Personas run: ${coverage.map(c => c.persona).join(', ')}. Not run: ${skipped.join(', ') || 'none'}. Gaps the critic named: ${gaps.map(g => `${g.area} (${g.persona})`).join('; ') || 'none'}.

The report, in plain American English, for the maintainer to act on:
1. A first line naming the commit reviewed and the mode.
2. Confirmed findings, most severe first, each with its severity as judged, where, the scenario, the evidence, the fix, and which personas raised it.
3. Uncertain and unverified findings, the same way, saying what would settle each.
4. Disputes: where personas or the skeptic disagreed on whether something is a problem or how severe, with each side's argument. Do not resolve these by vote; say what you would check.
5. Refuted findings, one line each with what refutes them.
6. Coverage: what each persona read, and what nobody read.
Never include a real credential, host or person's name. Do not post anything anywhere.

Clusters with verdicts:
${JSON.stringify(settled, null, 1)}

Coverage:
${JSON.stringify(coverage, null, 1)}

Return the report's path and a summary of at most 25 lines: the commit reviewed, counts by verdict and severity, and the confirmed findings, one line each.`, { label: 'reconcile', phase: 'Reconcile' })

return { sha: SHA, mainSha: frozen.mainSha, mode: MODE, personas: coverage.map(c => c.persona), skipped, tally, report }
