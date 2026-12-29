# internal/webserver

How a request to `workflow --web` becomes a seam call and a problem or a DTO,
for a change to an API operation, the guards or the event stream. The root
`CLAUDE.md` still applies; this adds what holds here alone. UX.md's Principles
and Vocabulary are binding here: an action keeps one name through its flow, and
a new word comes from that table.

## Spec first

- `api/openapi.yaml` is the source. Change it first, then `task gen` (two
  oapi-codegen configs, `api/oapi-codegen-models.yaml` and
  `api/oapi-codegen-server.yaml`, into `internal/api`) and
  `corepack yarn gen` in `web/`. `task gen:verify` and `task web:gen:check`
  fail when either generated side drifts from the spec.
- `server` implements `api.StrictServerInterface` (`webserver.go`); every
  operation the spec names is a method on it, its own or one of the
  `tasks.Handlers` or the `runs.Runner` it embeds, but `getContract`, the
  contract itself, which the boundary answers (`edge/contract.go`). An operation whose
  `x-switch` extension is set wires the directory again (`switchExtension`,
  `edge/validator.go`): a switch, a setup, and a configuration save, which
  reopens the server with the file it wrote. An operation whose
  `x-ends-with-its-page` extension is set is a write that ends with its page
  rather than outlast it (`edge.Operation`): the folder dialog, which the page
  waits on and which its leaving closes.

## One file per operation, and when code may leave

The package is the loopback REST surface spelled one file per operation, or
per pair of writes that share their checks, beside the shared faults, wire
shapes, stream and server. It answers to a ratcheted budget in
`scripts/package-size-budgets.txt`, at the count its splits left it: read the
number there, and `scripts/check-package-size.sh --list` for the count. A new
operation is a new file, and a bump: raise the number, rewrite the WHY above
it, and append a row to `scripts/package-size-budget-history.md`. The package
is not split to chase a number, but code in it with a reason to change of its
own may leave where no import cycle follows. Four have left already: the
RFC 9457 problem details, to `internal/webserver/problem`, which changes only
with the error format; the Taskwarrior handlers, to `internal/webserver/tasks`,
which change with Taskwarrior; the git runs and lefthook's hooks, to
`internal/webserver/runs`, which change with git and lefthook; and the request
boundary (the guards, the policy headers, the session, the contract validator
and the app's fallback), to `internal/webserver/edge`, which changes for
security's reasons. `tasks.New` builds the Taskwarrior handlers over
`tasks.Seams`, bound with the taskwarrior settings the server started with,
and takes what they need of the server through a `tasks.Kit`: `fault`, the
settings in effect, the clock, the tracker's issue links, `worlds.outliving`
and your home directory. `runs.New` builds the server's `runs.Runner`, which
holds the run going, over `runs.Seams`, and takes the server's `unexpected`
and its `indexWrites` lock, since a run holds the index the server's own
writes queue for.

## A request, outside in

`Handler` (`webserver.go`) hands `worlds.serve` (`world.go`) to
`edge.Handler` (`internal/webserver/edge`, `edge.go`), which wraps, from the
outside:

1. `withPolicyHeaders` (`edge/guard.go`): the content policy,
   `default-src 'self'` with no nonce, so the page keeps off the Base UI
   parts that write a `<style>`, and one inline style attribute allowed by
   its hash, the one WebKit writes on a slot of each native `<select>`, and
   `X-Frame-Options: DENY`.
2. `guardLoopback`: a non-loopback Host, or a cross-origin write, is refused.
3. `refuseWritesInDryRun`: every write is refused under `--dry-run`, one
   gate over every write rather than a simulation of each.
4. Under `/api/`, the contract validator (`edge/validator.go`), admitting
   only a request that presents the owner's session or a live agent session
   (`edge.Sessions`, `edge/agents.go`), and an agent session's write only up
   to the tier it was granted, by `tier.Write` of the operationId, checked
   with the session, before the request's parameters and body, but for a
   write that parks (`tier.Write.Parks`: an announcement, a Summary post, a
   merge), which, to a session granted the tier parking takes
   (`tier.ParkWrite`'s, local, as workflow mcp offers its parking tools), it
   hands on for its handler to park for the owner (`approvals.go`:
   `agentAsking`, `park`) rather than make; then the
   `edge.OperationServer` it was handed, `worlds.serve`, under a context
   carrying who asked (`edge.CallerOf`), which for an agent session ends
   when the session does. Every other path is the embedded app
   (`edge/static.go`), which answers GET and HEAD alone.

The guards in 2 and 3, and the app's refusal of any other method, answer in
plain text; that boundary stays. The validator answers as problem details,
through `problem.Write`: `unauthorized` without the session or with an
agent session that has ended, `not_granted` for a write past an agent
session's tier that does not park, or one that parks asked by a session
granted read, `not_found` and
`method_not_allowed` for a route the spec lacks, `bad_request` for a request
that does not match it. The session (`edge.Session`, `edge/session.go`) rides
the fragment of the address the server prints, which no browser sends to a
server; the page keeps it and presents it where the contract's security
schemes say, a bearer token or, for the event stream, a query parameter.

`worlds.serve` gives each request the server's lifetime; runs every write
but one marked `x-ends-with-its-page` under a context that outlasts its page
and ends only when the server stops (`outlivingItsPage`), so a closed tab
never cuts a write in half; holds the
write gate shared for every write but an `x-switch` one, which takes the gate
itself: a switch or a setup alone, refused while a write is in flight, and a
configuration save shared for the save, then alone for the reopen after it,
which a write in flight leaves for later; and refuses, as `conflict`, a write
whose `Workflow-Here` header (`HereHeader`) names another directory than the
one served. Once it is answered, every write it served is recorded in the
audit (`server.audit`), by its operationId, its caller and its path, as done,
refused or failed from its status, so an operation added later is recorded
with no handler of its own saying so. A write the boundary refused a caller
it admitted — an agent session's past its tier, or one that does not match
the contract — never reaches `serve`, so the boundary tells `worlds.refused`
of it (`edge.Server`'s `Refused`), which records it as refused under that
caller; one that presented no session of this run is no one's, and is not
recorded.

## Errors are RFC 9457 problem details

- Every error a handler returns is an `application/problem+json` object —
  `type`, `title`, `status`, `detail`, and a stable machine `code` from the
  spec's enum — built through `problem.New`, `problem.Answer` and
  `problem.Write` (`internal/webserver/problem`), or `fault` (`faults.go`),
  never an ad-hoc envelope.
- **`fault` classifies** a seam's error (a missing resource → `not_found` 404,
  an unreachable upstream → `unreachable` 502) rather than flattening it to a
  generic 500. A new class of failure gets a new class, not a bare 500: one
  every surface tells alike in `internal/report/classes.go`, one only the
  server tells in `faults.go`.
- **The `detail` never leaks a secret or an internal host.** Tokens are
  redacted before an error forms, and an unreachable upstream is genericized
  through `fault` precisely because its error carries the host. A write's
  refusal may still carry git's or the forge's own reason, so the user can
  act; a bare host name git prints in it is kept, since it names the user's
  own remote, shown only to the page that pushed. The test that an
  unreachable service's detail omits its host is part of the change, as
  `TestUnreachableJiraDetailOmitsItsHost`
  (`issuewrite_test.go`) is.
- `codeMeaning` (`problem/problem.go`) is a map, not a switch, so gobco sees
  no arm it can never reach, and `exhaustive` keeps it complete.
- The `type` URI points at a section of `docs/content/docs/errors.md`
  (`problemBase`, beside it), one `##` heading per code: add the heading with
  the code.
  `errorsdoc_test.go` fails on a code with no heading, or none in
  `scripting.md`'s families.
- The server does not sanitize on the way out: the web app renders its text as
  React text only (`web/CLAUDE.md` says why, and what ends that exemption).

## Deps, lifetimes and boundaries

- `Deps` holds the seam bundles of `internal/seams` whole. A nil function
  means the service is not configured: a list or snapshot read answers empty,
  the issue read and a write whose own seam is nil answer `unprocessable`
  (422), and the announcement and pull request drafts answer `conflict` (409)
  when the branch read or the pull request find is missing (the `Deps` doc
  comment says each case).
- `Access` (`webserver.go`) is the run's, not a directory's, so a switch
  keeps it: who it admits (`edge.Sessions`), where the API is served, and
  the `handover.Run` an agent session's file is written to, only its
  owner's to read, which the command line empties as the run stops. No
  answer, log or frame carries an agent session's token; the file alone
  does (`agentsessions.go`).
- A read others share — the Slack directory, the stream's caches, the
  store's read of what was announced — detaches from its page through
  `worlds.outliving` (`world.go`) and ends with the server. The announcement
  held for CI (`heldSlot`, `announcequeue.go`) is one `armed.Hold` the server
  steps on its own reads, set on a timer and made under the server's
  lifetime; a frame only shows it, and a switch or a stop retires it. `Serve` drains requests in flight for
  `shutdownGrace`, five seconds, on a stop; the stream re-pushes a snapshot
  every `defaultStreamInterval`, five seconds, unless `Info` sets another.
- A write's answer wakes the stream: `worlds.serve` hands every write a
  `landingWriter` (`world.go`) that lands it on `worlds.landed` as its answer
  begins and numbers the answer in its `WriteNumberHeader`, and a git run
  lands again as its program ends, before its last event, which carries that
  number. `pushSnapshots` then pushes at once, and reads again rather than
  sends a frame a write landed during; a write that lands after that check,
  as a frame goes out, is followed at once by a fresh frame, so the last
  frame sent after a write's answer shows it. Each frame counts the writes
  landed before its read began (`Snapshot.writes`), so the page tells the
  frame that shows a write by its count rather than by its arrival. The
  count is the worlds', so it goes on across a switch, and a server switched
  from sends no frame once retired, so a frame counting the switch is of the
  directory switched to. A write whose answer the
  forge or the tracker would lag behind puts what it made into the stream's
  cache, or drops the cache, so the frame it wakes is right.
- depguard (`.golangci.yml`) keeps the direction: this package imports neither
  `internal/tui` nor `internal/wiring` (`webserver-not-terminal`), and only
  `internal/cli/web.go` imports it (`cli-serves-the-web-only-from-web-go`);
  what the command line shares with it lives in `internal/report`.
- `gochecknoglobals` forbids a package-level value, with one exception
  written beside it: the parsed contract (`routedContract`,
  `edge/validator.go`) is a package-level `sync.OnceValues` with a
  `//nolint:gochecknoglobals` and its reason, since every parse of the
  embedded spec gives the same contract and parsing it for each `Handler`
  cost the race suite minutes.

## Tests: red, green, refactor

- **Red first, through the handler.** A new operation, or a change to one,
  starts as a test that sends the request and asserts the status and body the
  spec promises, or the problem the refusal is; watch it fail, then write the
  method. Tests are black-box, in `package webserver_test` (and
  `package problem_test`, `package runs_test`, `package tasks_test` and
  `package edge_test` in theirs), marked `// Arrange`, `// Act`, `// Assert`.
- **The boundary is tested at the boundary.** `edge_test` drives
  `edge.Handler` around a stand-in `OperationServer` (`edge/edge_test.go`),
  so a guard, the session, the validator and the app are each checked with no
  server behind them; `edgewiring_test.go` holds only `Handler`'s wiring of
  it, that the run's dry-run, session and app reach it.
- **The harness** (`internal/webserver/webtest`, which only tests import):
  `webtest.Serve`, `ServeWith` and `ServeWorld` build the handler under a
  session `Presenting` sends on every request, and `ServeAgent` under an
  agent session of the grant it is given; `Bare` builds it under the
  `Access` a test gives, presenting nothing, for `PresentingToken` to
  present a token the test holds; `Get` and `Send` make a
  loopback request; `Decode[T]` reads the answer. `FilledDeps()` is every seam
  with a canned answer, so a test nils or replaces only the one it exercises;
  `ErrSeam` fails a seam with no class, which the opaque 500 answers; the
  fixture constants (`TestKey`, `RepoPath`, `LoopbackHost` and the rest) sit
  beside them. `assertProblem` (`problemcheck_test.go`) checks a refusal's
  status, media type and detail.
- **Helpers that cross a line sit in `webtest`.** A helper the tests of code
  that has left (the Taskwarrior handlers, the git runs) or may leave share
  with the tests of the rest is exported from `internal/webserver/webtest`,
  with what it needs, in a file named for what it holds: the harness
  (`harness.go`) and fixtures (`fixtures.go`) above, the event stream's
  reader (`streamclient.go`), a seam call held on its context
  (`heldcall.go`), the configuration's edits (`configedits.go`), the
  Taskwarrior fake (`taskwarriorfake.go`) and lefthook's fixtures
  (`hookfixtures.go`). A package that leaves keeps its own black-box tests,
  which import `webtest` as these do and drive the server through
  `webserver.Handler`, or the package itself through its exported API, as
  `tasks`' `handlers_test.go` and `runs`' `runner_test.go` do. One that serves
  on its own, as `edge` does, is tested through its own handler instead, with
  helpers of its own (`edge/edge_test.go`), since importing `webtest` would
  link the whole server into its tests. A helper only one side's tests use
  stays in a test file of that side, unless a shared helper needs it or it
  belongs to a grouped declaration that moved whole.
  `webtest` has no tests of its own, as `internal/ptytest` has none: depguard's
  `webtest-only-in-tests` keeps it out of the binary, and its two goroutines
  are written exceptions in `scripts/check-goroutines.sh`. Neither coverage
  gate measures it, as neither measures ptytest: gobco names it in
  `NO_TESTS`, and `scripts/coverage-gate.sh` leaves it out of the statement
  total `COVERAGE_MIN` holds, because its line in the root `CLAUDE.md`'s
  layout ends `(tests only)`.
  A helper that fails the test for an Assert stays a test helper of each
  package whose tests call it, as `assertProblem` (`problemcheck_test.go`,
  in the server's tests and in `runs`') does, with only what it reads, as
  `ProblemJSON` (`harness.go`), in `webtest`: `cmd/testshape` reads the
  helpers in a test package's own files alone, so an Assert whose only check
  is a call into `webtest` reaches no failure it can see.
- **What else holds a change.** `contract_test.go` checks the contract refuses
  what the server cannot use; a stream or a cache that waits is tested inside
  `synctest.Test`, on its fake clock (`stream_test.go`,
  `announcequeue_test.go`).
- **End to end.** `task e2e` runs the web's Playwright suites, which
  `task check` leaves out; run it for a change here. Its server half
  (`web/e2e/server`, `scripts/e2e-server.sh`) drives
  `workflow --web --port 13580` from the binary `task build` makes, so nothing
  else may listen on that port.
- **Test files near the ceiling.** A test file fails past 700 lines, and
  `setup_test.go` and `reviewwrites_test.go` are at 600 or more
  (`scripts/check-file-length.sh --list` prints each count): a new case for
  one of them likely starts a sibling file named for its behavior, as the
  issue writes' comments (`issuecomment_test.go`) and the directory switch
  (`repositoryswitch_test.go`) did, with what they share in a fixtures file
  beside them (`issuewritefixtures_test.go`,
  `repositoriesfixtures_test.go`).
