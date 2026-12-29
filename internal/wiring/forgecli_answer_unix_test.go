// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package wiring_test

// gh and glab hand their whole answer back on standard output. What either
// writes is held to the most the forge client reads of an answer over HTTP:
// past it the program is stopped there and then, and its answer refused,
// rather than held in memory whole first.

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/httpx"
)

// pastTheMostRead is more than the forge client reads of an answer.
const pastTheMostRead = 32 << 20

func TestAForgeCLIAnswerPastTheMostReadIsRefusedAsItArrives(t *testing.T) {
	// Arrange
	// gh writes more than is ever read, then holds its output open: a gh
	// whose answer is held whole is waited on to the request's timeout.
	dir := t.TempDir()
	write(t, filepath.Join(dir, "gh"), "#!/bin/sh\n"+
		"printf 'HTTP/1.1 200 OK\\r\\nContent-Type: application/json\\r\\n\\r\\n'\n"+
		"head -c "+strconv.Itoa(pastTheMostRead)+" /dev/zero\n"+
		"exec sleep 600\n", 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg, where := githubCLIWorkspace(t)
	cfg.Timing.RequestTimeout = "20s"
	forgeSeams := wired(t, cfg, where, nil).Forge
	start := time.Now()

	// Act
	_, _, err := forgeSeams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if !errors.Is(err, httpx.ErrAnswerTooLarge) {
		t.Errorf("FindPullRequest = %v, want %v", err, httpx.ErrAnswerTooLarge)
	}

	if waited := time.Since(start); waited > 10*time.Second {
		t.Errorf("FindPullRequest waited %s, want gh stopped once it wrote past the most read", waited)
	}
}
