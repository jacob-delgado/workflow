# internal/cli

The scriptable contract and the output plumbing every command keeps, for a
change to a command, a flag, what a command prints or how it exits. The root
`CLAUDE.md` still applies; this adds what holds here alone. UX.md's Principles
and Vocabulary are binding here: an action keeps one name through its flow, and
a new word comes from that table.

## A published contract

- **`docs/content/docs/scripting.md` is the contract a script relies on**:
  the exit statuses, which stream carries what, the JSON shapes, and the flags
  that make a write safe unattended. Changing any of it is a breaking change:
  mark the commit `!` with a `BREAKING CHANGE:` footer, and change the page in
  the same commit. `scripting_docs_test.go` holds the page to the command
  tree.
- **A command or a flag added, removed or renamed runs `task docs:gen`**, which
  rewrites the generated reference under `docs/content/docs/reference/`;
  `task docs:check` fails when the two disagree.
- Shared output shapes — the Summary, the repositories, the review queue, a
  failure's words — come from `internal/report`, which the web server reads
  too, never from the server: only `web.go` imports `internal/webserver`, as
  depguard's `cli-serves-the-web-only-from-web-go` rule holds.

## One file per command, and when code may leave

The package is the Cobra command tree spelled one file per command, per family
of commands over one seam, or per section of a command that outgrew one, as
doctor's and status's did before each left. It answers to a ratcheted budget in
`scripts/package-size-budgets.txt`, the count its last split left it at: read
the number there, and `scripts/check-package-size.sh --list` for the count,
which a ratcheted budget always equals, so the next command file trips the
gate and is a decision. The package is not split to chase a number, but code
in it with a reason to change of its own may leave where no import cycle
follows, as doctor's checks, status and the issue commands have. A trip
means a bump, with the WHY above the entry rewritten and a history row, or
such an extraction, never a split for the count; each extraction ratchets the
budget down to the files left, and the entry goes once the package holds no
more than the default allows.

The pr and announce flow over the forge and messaging has left as
`internal/cli/pr`, one package for both, since `pr --announce` hands what it
opened to announce's wait and `pr --json`'s report carries fields only the two
read. It exports the two commands `cli.go` registers (`pr.NewCmd`,
`pr.NewAnnounceCmd`) and the sentinels the exit families name. Its tests,
`package pr_test`, drive the commands through `cli.Execute` and clitest as
this package's do, with a `TestMain` and hook-safety proof of their own, and
reach every condition it holds, since the condition gate measures a package
by its own tests alone.

What every command is built from has left already, as `internal/cli/cmdkit`
beneath the tree: the connection to where a command runs, the environment it
reads the process through, the flags every command shares, the prompt and the
scriptable output. It imports no command, and not the web server
(`.golangci.yml`'s `cmdkit-without-the-web-server`), so `cli.go` hands
`RootFlags.Declare` the port `--web` serves on by default. The exit statuses
and the families of errors that earn them stay at the root (`exitstatus.go`),
since the families name sentinels the commands declare, `internal/cli/pr`'s,
`internal/cli/doctor`'s and `internal/cli/issues`' among them, and so do the
two terminal reads `TerminalPrompt` builds for `cmd/workflow` (`LineReader`
and `SecretReader`, `prompt.go`).

`workflow doctor` has left as `internal/cli/doctor`, a command beside the
tree: `cli.go` registers its `NewCmd`, and `exitstatus.go`'s families name
the six sentinels it exports, so it imports neither the root nor any other
command.

`workflow status` has left as well, as `internal/cli/status`: the command,
the facts it gathers from each repository's services with the notes on those
that do not answer (`gather.go`), and the line and the JSON it prints
(`render.go`). `cli.go` registers its one export, `status.NewCmd`. Its tests
live beside it, driving the command through `cli.Execute`, with a `TestMain`
and a proof of their own, as pr's do.

The commands over the issue tracker have left the same way, as
`internal/cli/issues`: `issues` and `issue`, which read (`issues.go`), and
`transition`, `assign`, `worklog` (`write.go`) and `comment` (`comment.go`),
which write through the preview and confirmation they share. `cli.go`
registers its six commands, and `exitstatus.go`'s families name the six
sentinels it exports. Its tests live beside it as status's do, with the fake
Jira they alone need (`trackerfake_test.go`).

`workflow confluence` lives as `internal/cli/wiki` from the start, named
apart from the client it reads with, `internal/confluence`, as `cli/mcp` is
from `mcpserver`: `confluence search` and `confluence page`, which only
read, over `cmdkit.Connection`'s `Confluence` seam. `cli.go` registers its
one export, `wiki.NewCmd`, and `exitstatus.go`'s configuration family names
the client's sentinels. Its tests live beside it, through `cli.Execute`,
over `clitest.ConfluenceServer`, which doctor's tests share, with a
`TestMain` and a proof of their own.

`workflow mcp` lives as `internal/cli/mcp` from the start: the command, its
`--tier`, and the wiring from `cmdkit.Connect` to `internal/mcpserver`,
which holds every tool and is the one package that calls the protocol's SDK
(`.golangci.yml`'s `go-sdk-only-in-mcpserver`). `cli.go` registers its one
export, `mcp.NewCmd`; a `--tier` it refuses is a `cmdkit.ErrUsage`, so it
names no sentinel of its own. Its tests drive the command through
`cli.Execute` with standard input and output of their own
(`clitest.Place.Input` and `Output`), with a `TestMain` and a proof of
their own, as status's do; what each tool answers is `internal/mcpserver`'s
to test.

`workflow audit` lives as `internal/cli/audit` from the start: the command
and the line and the JSON it prints of the writes the store's audit
recorded, and the three commands over the writes an agent parked for its
owner, `approvals`, `approve` and `reject` (`approvals.go`, `approve.go`),
which read and decide them through the store's `seams.Parking` and run an
approved one through `internal/approval`, as the web does. `audit` reads
the store's directory through `cmdkit.Environment` alone, never a
configuration or a repository, so it lists every repository's writes; the
other three connect, since a parked write is decided in the repository it
was parked in. `cli.go` registers its four exports, `audit.NewCmd`,
`audit.NewApprovalsCmd`, `audit.NewApproveCmd` and `audit.NewRejectCmd`. Each write it
lists was recorded through `cmdkit.Connection.Recorder` (`cmdkit/writes.go`)
by the command that made it, after the write returned and never for one
declined or under `--dry-run`; a command that adds a write records it there
too, and names it in its annotations (`cmdkit.Makes`), which
`TestEveryWriteCommandNamesAKnownWrite` holds every command to. Its tests
live beside it, with a `TestMain` of their own, as secret's do.

## What a command prints

- **stdout is the artifact**, and nothing else. It is written through
  `cmdkit.CheckedOutput` (`cmdkit/scriptable.go`), checked once where
  `prepare` (`cli.go`) sets it up, so an artifact that went nowhere fails the
  command (exit 1) while each `fmt.Fprint` is left unchecked
  (`.golangci.yml`'s errcheck note).
- **stderr is `console.Notes`** (`console/console.go`): a note is the bare
  sentence, a warning and an error carry their tags, and `--log-format` says
  them as JSON or logfmt. A command writes stderr through it, never around
  it.
- **A wait with a person watching draws a live line** at the foot of stderr
  (`Notes.Watched`, `console/live.go`); everything said meanwhile prints above
  it, and when stdout is the same terminal the artifact does too
  (`artifactBeside`, `cmdkit/prompt.go`). Piped, the artifact goes to
  stdout untouched. The line follows the configuration the terminal interface
  draws by, through `console.Look` (`cmdkit.LiveLook`, `cmdkit/prompt.go`):
  `ui.ascii`, or `status --plain`, draws it in ASCII, and `ui.motion: reduce`
  holds its mark still on the in-flight glyph; its mark's frames are
  `progress.Turn`'s, the terminal's own.
- **fang renders the help, the usage and the errors** (`execute`, `cli.go`),
  in the terminal's own sixteen colors (`ansiScheme`). It capitalizes its
  titles and each flag's first word, and links mango and roff though the man
  page is off; it offers no option to change either.

## How a command exits

`ExitStatus` (`exitstatus.go`) is 0 for none, 130 when interrupted (checked
first), 1 when the output could not be written, and otherwise the first
family the error is in, in order: usage 2, configuration 3, a refused
precondition 4, unreachable 5; any other failure is 1. `interrupted`
(`cli.go`) puts the context's error back on a child's failure, so a Ctrl+C
still reads as 130, and puts it in front of `cmdkit.ErrInterrupted`, which a
prompt answers when Ctrl+C is typed at it as a key (`prompt.go`). A new
sentinel a script should tell apart joins its family's list
(`exitFamilies`, `configurationErrors`, `refusalErrors`, or, for a client's
unreachable service, `cmdkit.ServicesUnreachable` in
`cmdkit/scriptable.go`) and `scripting.md`'s table, in the same commit.

## The process, signals and the quit

- **A command reads the process only through `cmdkit.Environment`**
  (`cmdkit/environment.go`): the working directory, home, variables, store
  directory, programs and standard input, which `cmdkit.InputOf` hands a
  command that reads it, as `workflow mcp` does. `Execute`'s caller builds
  it from the operating system, so a test hands each run its own.
- `Execute`'s doc comment (`cli.go`) is the reference for signals: SIGINT and
  SIGTERM cancel every command's context; after the interface quits, workflow
  waits up to `timing.request_timeout` for the writes it left in flight
  (`finishwrites.go`), and names what detaches from its asker and why.

## Tests: red, green, refactor

- **Red first, through `cli.Execute`.** A change starts as a test that runs
  the command line a user or a script would type and asserts the stdout, the
  stderr and the exit status the contract promises; watch it fail, then make
  the change. Tests are black-box, in `package cli_test`, marked
  `// Arrange`, `// Act`, `// Assert` as the root asks.
- **The runners** (`internal/cli/clitest`, which only tests import):
  `clitest.Run(t, dir, args...)` executes in `dir` with an empty home of its
  own and none of the developer's environment, and returns everything
  printed; `clitest.RunStreams` keeps stdout and stderr apart, for a test
  that says which stream a line is on; `clitest.RunAtHome` makes `dir` the
  home too; `clitest.RunGuided` answers prompts through
  `clitest.Scripted` (`clitest/prompt.go`). `clitest.UnusedPrompt` fails a
  test whose command reads a prompt it was not meant to. What a run sees of
  the outside world is its test's own (`clitest.ProgramsOf`,
  `clitest.SetVariable`). A fixture the tests of more than one package of the
  tree need lives there; one only this package's tests need stays in its own
  `_test.go` files. `clitest` has no tests of its own, as `internal/ptytest`
  has none: depguard's `clitest-only-in-tests` keeps it out of the binary,
  gobco names it in `NO_TESTS` (`scripts/gobco-report.sh`), and
  `scripts/coverage-gate.sh` leaves it out of the statement total
  `COVERAGE_MIN` holds, as it leaves every package the root `CLAUDE.md`'s
  layout marks `(tests only)`.
- **Fakes for the services**: `clitest.FakeGh` and `clitest.FakeGlab`
  (`clitest/forge.go`, a fake `gh` or `glab` and its pull requests),
  `clitest.JiraServer` (`clitest/jira.go`) and `clitest.FakeSlack`
  (`clitest/messaging.go`) stand in for the forge, Jira and Slack, and
  `clitest.WorkingJira` is a Jira that accepts the credential;
  `clitest.RealKeychain` is the machine's own keychain, for the opt-in tests
  CONTRIBUTING.md's *Tests* names, and every other test's keychain is a fake
  runner it hands `clitest.Place`. The repositories
  they answer for are made with git itself (`clitest.PRRepo`,
  `clitest.GithubRepo` and their kin, `clitest/repo.go`), which
  `.golangci.yml`'s `gittest-only-in-tests` lets clitest alone do outside a test
  file; `runRoot` (`root_test.go`) runs the root command over a stand-in
  interface and web server.
- **`TestMain` (`main_test.go`) clears git's repository variables** before
  any test runs (`gittest.ClearLocalVariables`), so a hook's `GIT_DIR` never
  sends a test's git at the developer's repository; it then runs the tests
  through `clitest.Main`, which keeps every program a test starts out of the
  developer's home and git configuration, and every task program, `gh` and
  `glab` off PATH.
  `TestTheTestsLeaveTheRepositoryAHookNamesAlone` proves the scrub; a new
  package whose tests run git needs the same (CONTRIBUTING.md, *Tests*).
  Every git a test or a command under test starts reads the tests' own
  configuration (`gittest.Configure`, which `clitest.Main` hands the
  process), with git's automatic maintenance off, which git 2.47 and later
  leave running detached after a commit and could still be writing a test's
  repository as its TempDir is removed;
  `TestTheGitACommandStartsLeavesNoMaintenanceRunning` proves it.
- **doctor's own tests live beside it**, in `internal/cli/doctor`, through
  `cli.Execute` as a user or a script runs it, over the forge and Slack fakes
  in `clitest` (`clitest.FakeGh`, `clitest.FakeGlab`, `clitest.FakeSlack`).
  Its `TestMain` clears git's variables as this package's does, with a proof
  of its own, and every condition doctor holds is reached both ways there.
- **The kit's own tests live beside it**, in `internal/cli/cmdkit`: through
  `cli.Execute` where a command is how a script meets the kit, and otherwise
  over a small tree of their own (`probeTree`, `cmdkit/kit_test.go`) declared as
  the root declares workflow's. Its `TestMain` clears git's variables as this
  package's does, with a proof of its own. The kit's tests reach each of its
  conditions both ways, since the condition gate measures a package by its
  own tests alone.
- **A terminal** is a pseudo-terminal from `internal/ptytest`, as
  `help_terminal_test.go` and `prompt_terminal_test.go` use it.
- **Test files near the ceiling.** A test file fails past 700 lines, and
  `root_test.go` is at 600 or more (`scripts/check-file-length.sh --list`
  prints its count): a new case for it likely starts a sibling file named for
  its behavior.
