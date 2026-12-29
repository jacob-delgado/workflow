// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Ctrl+C typed at a prompt ends the command as an interrupt ends it. The keys
// go through a pseudo-terminal that is the controlling terminal of a child,
// this test binary run as `workflow config init` is, so a Ctrl+C typed there
// takes the path a person's does: while the terminal's signals are on, the
// kernel turns it into SIGINT for the child.

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/ptytest"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// promptChildMode is the environment variable that turns this test binary
// into the child startAtThePrompt starts: `workflow config init`, run in the
// directory it names, at the terminal that is its standard streams.
const promptChildMode = "WORKFLOW_CLI_PROMPT_CHILD"

// promptPatience bounds each wait on the child, so a prompt that never ends
// fails the test rather than hanging it. It is long: the error a child ends
// with is said only once the terminal has not answered two questions about
// its colors, which takes some seconds on a pseudo-terminal no one answers
// for, more on a loaded machine.
const promptPatience = 30 * time.Second

// Ctrl+C, as a terminal sends it.
const ctrlC = "\x03"

// configInit is the command line these tests run: the guided setup, which
// asks a visible question, then a hidden one.
func configInit() []string { return strings.Fields("config init") }

// initAtTheTerminal is the child: config init, wired as main wires it, over
// the process's own standard streams, in dir with dir as its home. It exits
// with the status main would.
func initAtTheTerminal(dir string) {
	env := cmdkit.Environment{
		WorkingDir: func() (string, error) { return dir, nil },
		Chdir:      os.Chdir,
		Process: wiring.Environment{
			Home: dir, Getenv: os.Getenv, LookPath: proc.LookPath,
			StateDir: func() (string, error) { return filepath.Join(dir, "state"), nil },
		},
		Input: os.Stdin,
	}
	prompt := cli.TerminalPrompt(os.Stdin, os.Stderr, os.Getenv)

	os.Exit(cli.ExitStatus(cli.Execute(configInit(), os.Stdout, os.Stderr, prompt, env)))
}

// shownText is everything the terminal showed, as it arrives.
type shownText struct {
	lock sync.Mutex
	text bytes.Buffer
}

// String is what the terminal has shown so far.
func (s *shownText) String() string {
	s.lock.Lock()
	defer s.lock.Unlock()

	return s.text.String()
}

// keep keeps what the terminal showed.
func (s *shownText) keep(shown []byte) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.text.Write(shown)
}

// atThePrompt is config init running at a pseudo-terminal: the side keys are
// typed into, the terminal itself, what it has shown, the directory config
// init runs in, and its end once it has one.
type atThePrompt struct {
	typing   *os.File
	terminal *os.File
	shown    *shownText
	dir      string
	ended    chan error
}

// startAtThePrompt starts config init in a child whose controlling terminal
// is a pseudo-terminal of its own, and keeps what the terminal shows.
func startAtThePrompt(t *testing.T) atThePrompt {
	t.Helper()

	typing, terminal := ptytest.Open(t)
	run := atThePrompt{
		typing: typing, terminal: terminal, shown: new(shownText), dir: t.TempDir(), ended: make(chan error, 1),
	}

	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")

	child.Env = append(os.Environ(), promptChildMode+"="+run.dir, "TERM=xterm-256color", "NO_COLOR=1")
	child.Stdin, child.Stdout, child.Stderr = terminal, terminal, terminal
	// A session of its own, with the pseudo-terminal its controlling
	// terminal and its process group the terminal's foreground one, as a
	// shell runs a command.
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}

	err := child.Start()
	if err != nil {
		t.Fatalf("starting config init at a terminal: %v", err)
	}

	go run.shown.keepAll(typing)
	go func() { run.ended <- child.Wait() }()

	t.Cleanup(func() { _ = child.Process.Kill() })

	return run
}

// keepAll keeps what reader shows until it ends.
func (s *shownText) keepAll(reader *os.File) {
	chunk := make([]byte, 1024)

	for {
		read, err := reader.Read(chunk)
		s.keep(chunk[:read])

		if err != nil {
			return
		}
	}
}

// waitToSee waits until the terminal has shown text, and fails the test if
// it never does.
func (r atThePrompt) waitToSee(t *testing.T, text string) {
	t.Helper()

	deadline := time.Now().Add(promptPatience)
	for !strings.Contains(r.shown.String(), text) {
		if time.Now().After(deadline) {
			t.Fatalf("the terminal never showed %q; it showed %q", text, r.shown.String())
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// typeKeys types keys at the terminal.
func (r atThePrompt) typeKeys(t *testing.T, keys string) {
	t.Helper()

	_, err := r.typing.WriteString(keys)
	if err != nil {
		t.Fatalf("typing %q: %v", keys, err)
	}
}

// exitStatus waits for the child to end and is the status it exited with,
// failing the test if it is still running once promptPatience has passed.
func (r atThePrompt) exitStatus(t *testing.T) int {
	t.Helper()

	select {
	case err := <-r.ended:
		if exited, ok := errors.AsType[*exec.ExitError](err); ok {
			return exited.ExitCode()
		}

		if err != nil {
			t.Fatalf("waiting for config init: %v", err)
		}

		return 0
	case <-time.After(promptPatience):
		t.Fatalf("config init still ran %v after Ctrl+C; the terminal showed %q", promptPatience, r.shown.String())

		return -1
	}
}

// echoes reports whether the terminal echoes what is typed at it again,
// waiting a while for the echo.
func (r atThePrompt) echoes(t *testing.T) bool {
	t.Helper()

	const probe = "echo-probe"

	r.typeKeys(t, probe)

	deadline := time.Now().Add(promptPatience)
	for !strings.Contains(r.shown.String(), probe) {
		if time.Now().After(deadline) {
			return false
		}

		time.Sleep(10 * time.Millisecond)
	}

	return true
}

// interruptsAgain reports whether Ctrl+C is the terminal's interrupt again
// once config init has ended: whether it discards the line it is typed on,
// as a prompt's hold, where Ctrl+C ends the line, would not. It reads the
// terminal itself, which no one else reads once the child has gone.
func (r atThePrompt) interruptsAgain(t *testing.T) bool {
	t.Helper()

	r.typeKeys(t, "half"+ctrlC+"whole\r")

	line := make([]byte, 256)

	read, err := r.terminal.Read(line)
	if err != nil {
		t.Fatalf("reading the terminal: %v", err)
	}

	return string(line[:read]) == "whole\n"
}

// lineAfter is what the terminal showed after the last place it showed
// shown, to the end of that line, without the carriage return before it.
func (r atThePrompt) lineAfter(shown string) string {
	text := r.shown.String()

	_, after, _ := strings.Cut(text[strings.LastIndex(text, shown):], shown)
	line, _, _ := strings.Cut(after, "\n")

	return strings.TrimSuffix(line, "\r")
}

// wroteNoFile reports whether config init left its directory without a
// configuration.
func (r atThePrompt) wroteNoFile(t *testing.T) bool {
	t.Helper()

	_, err := os.Stat(filepath.Join(r.dir, ".workflow.json"))

	return errors.Is(err, os.ErrNotExist)
}

const (
	addressPrompt = "Jira base URL (e.g. https://jira.example.com), blank to skip: "
	tokenPrompt   = "Jira personal access token: "
)

func TestCtrlCAtASecretPromptEndsTheCommandAsInterrupted(t *testing.T) {
	t.Parallel()

	// Arrange
	run := startAtThePrompt(t)
	run.waitToSee(t, addressPrompt)
	run.typeKeys(t, "https://jira.example.com\r")
	run.waitToSee(t, tokenPrompt)
	run.typeKeys(t, "half-a-token")

	// Act
	run.typeKeys(t, ctrlC)
	status := run.exitStatus(t)

	// Assert
	if status != 130 {
		t.Errorf("config init exited %d after Ctrl+C at the token's prompt, want 130; the terminal showed %q",
			status, run.shown.String())
	}

	if line := run.lineAfter(tokenPrompt); line != "" {
		t.Errorf("the token's prompt was followed by %q, want nothing echoed and a fresh line", line)
	}

	if strings.Contains(run.shown.String(), "half-a-token") {
		t.Errorf("the terminal showed what was typed at the token's prompt: %q", run.shown.String())
	}

	if !run.wroteNoFile(t) {
		t.Error("config init wrote a configuration after Ctrl+C, want nothing typed used")
	}

	if !run.echoes(t) {
		t.Error("the terminal no longer echoes what is typed after Ctrl+C at the token's prompt")
	}
}

func TestCtrlCAtALinePromptEndsTheCommandAsInterrupted(t *testing.T) {
	t.Parallel()

	// Arrange
	run := startAtThePrompt(t)
	run.waitToSee(t, addressPrompt)
	run.typeKeys(t, "https://ji")
	// Echoed after the prompt, which names an address of its own.
	run.waitToSee(t, addressPrompt+"https://ji")

	// Act
	run.typeKeys(t, ctrlC)
	status := run.exitStatus(t)

	// Assert
	if status != 130 {
		t.Errorf("config init exited %d after Ctrl+C at the address's prompt, want 130; the terminal showed %q",
			status, run.shown.String())
	}

	if line := strings.TrimPrefix(run.lineAfter("https://ji"), "^C"); line != "" {
		t.Errorf("what was typed at the address's prompt was followed by %q, want a fresh line", line)
	}

	if !run.wroteNoFile(t) {
		t.Error("config init wrote a configuration after Ctrl+C, want nothing typed used")
	}

	if !run.interruptsAgain(t) {
		t.Error("Ctrl+C is not the terminal's interrupt again after Ctrl+C at the address's prompt")
	}
}

func TestAnAnswerInterruptedAtThePromptExitsAsInterrupted(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	interrupted := func(string) (string, error) { return "", cmdkit.ErrInterrupted }

	// Act
	output, err := clitest.RunGuided(t, dir, cmdkit.Prompt{Line: interrupted, Secret: interrupted}, configInit()...)

	// Assert
	wantExit(t, err, 130)

	if !strings.Contains(output, "ERROR context canceled: interrupted at the prompt") {
		t.Errorf("config init said %q, want the interrupt said as every interrupt is", output)
	}
}
