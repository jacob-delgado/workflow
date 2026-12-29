// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

func TestTheStoreNeverHoldsARemotesCredential(t *testing.T) {
	// Arrange
	// A credential embedded in an HTTPS remote must never reach the store: it is
	// keyed by the remote's parsed host and path, not the raw URL.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	const token = "ghp_SECRETTOKEN123"

	where := wiring.Workspace{
		Root:   t.TempDir(),
		Remote: "https://alice:" + token + "@github.com/org/repo.git",
	}
	deps := wired(t, config.Default(), where, nil)

	// Act
	err := deps.Store.RecordScope(t.Context(), "api")
	if err != nil {
		t.Fatalf("recording the scope: %v", err)
	}

	// Assert
	dir, err := store.DefaultDir()
	if err != nil {
		t.Fatalf("resolving the store directory: %v", err)
	}

	if storeHoldsToken(t, dir, token) {
		t.Errorf("the store holds the remote's credential %q", token)
	}
}

func TestCachedIssuesReadBackAreSanitized(t *testing.T) {
	// Arrange
	// A hostile field written straight to the store — as a tampered or corrupt
	// file could hold — must be neutralized when the interface reads it back,
	// because the store on disk is untrusted.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	sum := sha256.Sum256([]byte(jiraAddress))
	instance := hex.EncodeToString(sum[:])

	dir, err := store.DefaultDir()
	if err != nil {
		t.Fatalf("resolving the store directory: %v", err)
	}

	// Every text field carries its own escape, so dropping sanitize.Line from
	// any one of the five on read-back fails this test rather than only the
	// Summary; the category is parsed, so its escape reads as a key unknown.
	hostile := store.CachedIssue{
		Key:            "PROJ-1\x1b[2Jkey",
		Summary:        "clear\x1b[2Jsummary",
		Status:         "To\x1b[2JDo",
		StatusCategory: "ne\x1b[2Jw",
		Type:           "Ta\x1b[2Jsk",
		Priority:       "Hi\x1b[2Jgh",
	}

	err = store.New(dir, store.ModeWrites).
		CacheIssues(t.Context(), instance, "assigned", []store.CachedIssue{hostile}, time.Now())
	if err != nil {
		t.Fatalf("seeding the store: %v", err)
	}

	cfg := config.Default()
	cfg.Jira.BaseURL = jiraAddress
	deps := wired(t, cfg, wiring.Workspace{Root: t.TempDir()}, nil)

	// Act
	issues, found := deps.Store.CachedIssues(t.Context(), "assigned")

	// Assert
	if !found || len(issues) != 1 {
		t.Fatalf("CachedIssues = %v, %v; want the one seeded issue", issues, found)
	}

	got := issues[0]
	fields := map[string]string{
		"key":      string(got.Key),
		"summary":  got.Summary,
		"status":   got.Status,
		"type":     got.Type,
		"priority": got.Priority,
	}

	for name, value := range fields {
		if strings.ContainsRune(value, '\x1b') {
			t.Errorf("the %s read back still holds a terminal escape: %q", name, value)
		}
	}

	if got.StatusCategory != jira.CategoryUnknown {
		t.Errorf("the status category read back = %v, want unknown", got.StatusCategory.Word())
	}
}

func TestADryRunReadsWhatALiveSessionAnnounced(t *testing.T) {
	// Arrange
	// Both are keyed by the same repository, so what the live store recorded is
	// what the read-only one finds.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")

	where := onOrigin(t.TempDir(), "https://github.com/org/repo.git")
	merged := loop.Announced{Pull: 7, Moment: messaging.MomentMerged}

	announce(t, wired(t, config.Default(), where, nil).Store, merged)

	// Act
	posts, err := processEnvironment().ReadOnlyStore(config.Default(), where).Announced(t.Context())

	// Assert
	if err != nil || len(posts) != 1 || posts[0].Made != merged || !posts[0].Posted {
		t.Errorf("the dry run read %+v, %v; want the one announcement the live session posted", posts, err)
	}
}

func TestAnOriginNamingNoRepositoryKeysTheStoreByTheWorkingTree(t *testing.T) {
	// Arrange
	// The origin carries a credential but names no owner and repository, so it
	// cannot key the store: the working tree does, as with no origin at all.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")

	const token = "ghp_SECRETTOKEN123"

	root := t.TempDir()
	noRepository := onOrigin(root, "https://alice:"+token+"@github.com/repo.git")
	merged := loop.Announced{Pull: 7, Moment: messaging.MomentMerged}

	announce(t, wired(t, config.Default(), noRepository, nil).Store, merged)

	// Act
	process := processEnvironment()

	posts, err := process.ReadOnlyStore(config.Default(), onOrigin(root, "")).Announced(t.Context())

	// Assert
	if err != nil || len(posts) != 1 || posts[0].Made != merged {
		t.Errorf("the working tree read %+v, %v; want the one announcement recorded under it", posts, err)
	}

	dir, err := store.DefaultDir()
	if err != nil {
		t.Fatalf("resolving the store directory: %v", err)
	}

	if storeHoldsToken(t, dir, token) {
		t.Errorf("the store holds the origin's credential %q", token)
	}
}

// storeHoldsToken reports whether any file in the store directory — the database
// or its write-ahead log — contains token.
func storeHoldsToken(t *testing.T, dir, token string) bool {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err == nil && bytes.Contains(data, []byte(token)) {
			return true
		}
	}

	return false
}

func TestNoCredentialReachesTheAuditFile(t *testing.T) {
	// Arrange
	// A credential embedded in an HTTPS remote must never reach the audit
	// either: a write is recorded under the repository's parsed host and path.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	const token = "ghp_AUDITSECRET456"

	where := wiring.Workspace{Root: t.TempDir(), Remote: "https://alice:" + token + "@github.com/org/repo.git"}
	deps := wired(t, config.Default(), where, nil)

	// Act
	err := deps.Store.RecordWrite(t.Context(), seams.Written{
		Surface: seams.OnCommandLine, Write: tier.ChangeStatus, Subject: "PROJ-7", Outcome: seams.WriteDone,
	})
	// Assert
	if err != nil {
		t.Fatalf("recording the write: %v", err)
	}

	dir, err := store.DefaultDir()
	if err != nil {
		t.Fatalf("resolving the store directory: %v", err)
	}

	written, err := store.New(dir, store.ModeWrites).WritesSince(t.Context(), time.Time{})
	if err != nil || len(written) != 1 || written[0].Repo != "github.com/org/repo" {
		t.Errorf("the audit holds %+v (%v), want the write keyed by github.com/org/repo", written, err)
	}

	if storeHoldsToken(t, dir, token) {
		t.Errorf("the audit holds the remote's credential %q", token)
	}
}

func TestAWriteRecordedIsSanitizedOnTheWayIn(t *testing.T) {
	// Arrange
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")

	deps := wired(t, config.Default(), onOrigin(t.TempDir(), "git@github.com:org/repo.git"), nil)

	// Act
	err := deps.Store.RecordWrite(t.Context(), seams.Written{
		Surface: seams.OnWeb, Actor: "agent session \x1b[2Jbot", Write: tier.AddComment,
		Subject: "/api/issues/PROJ-7\x1b[2J/comments", Outcome: seams.WriteRefused,
	})
	// Assert
	if err != nil {
		t.Fatalf("recording the write: %v", err)
	}

	dir, _ := store.DefaultDir()

	written, err := store.New(dir, store.ModeWrites).WritesSince(t.Context(), time.Time{})
	if err != nil || len(written) != 1 || strings.Contains(written[0].Actor+written[0].Subject, "\x1b") ||
		written[0].Outcome != store.AuditRefused || written[0].Surface != "web" {
		t.Errorf("the audit holds %+v (%v), want the write refused on the web, its text sanitized", written, err)
	}
}
