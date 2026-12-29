// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// readyNow is an announcement of #7 an agent asked for now, at the head
// the fake forge answers.
func readyNow() store.PendingWrite {
	return store.PendingWrite{
		Surface: "web", Actor: "agent session codex", Write: tier.Announce, Text: "PROJ-7 is ready for review",
		Via: hookVia, Pull: 7, Head: clitest.PullHead, Moment: "ready",
	}
}

// storeGoneOnPost is a webhook that takes every post, counting each, and
// first puts a file where the store under home goes, so the claim the
// approval took before the post cannot be confirmed after it.
func storeGoneOnPost(t *testing.T, home string, posts *atomic.Int32) string {
	t.Helper()

	storeDir, err := clitest.StoreDir(home)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(io.Discard, request.Body)

		posts.Add(1)

		err := os.RemoveAll(storeDir)
		if err == nil {
			err = os.WriteFile(storeDir, nil, 0o600)
		}

		if err != nil {
			t.Errorf("putting a file where the store goes: %v", err)
		}

		_, _ = writer.Write([]byte("ok"))
	}))
	t.Cleanup(server.Close)

	return server.URL + "/services/x"
}

func TestApproveWarnsOfAnAnnouncementTheStoreCouldNotConfirm(t *testing.T) {
	t.Parallel()

	// Arrange
	var posts atomic.Int32

	clitest.FakeGh(t, clitest.GhResponses{Pulls: clitest.OpenPull("Add login"), Status: clitest.PassingStatus()})
	repo := clitest.RepoWithRemote(t, "https://github.com/owner/repo.git")
	home := t.TempDir()
	clitest.WriteFile(t, home, `{"forge":{"cli":true,"kind":"github","host":"github.com"},`+
		`"messaging":{"webhook_url":"`+storeGoneOnPost(t, home, &posts)+`"}}`)
	parked := parkedUnder(t, home, ownerRepo, readyNow())

	var asked []string

	// Act
	printed, err := clitest.RunStreamsAt(t, clitest.Place{Dir: repo, Home: home}, clitest.Answering("y", &asked),
		"approve", parked.ID)

	// Assert
	if err != nil || posts.Load() != 1 {
		t.Fatalf("approve = %v, posted %d (%+v); want it announced once", err, posts.Load(), printed)
	}

	if !strings.Contains(printed.Stderr, "Approved "+parked.ID) ||
		!strings.Contains(printed.Stderr, loop.UnconfirmedWarning) {
		t.Errorf("stderr = %q, want it approved, then %q", printed.Stderr, loop.UnconfirmedWarning)
	}
}
