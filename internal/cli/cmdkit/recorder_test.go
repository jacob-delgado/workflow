// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/console"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// errAuditFull is an audit that keeps nothing more.
var errAuditFull = errors.New("the audit is full")

// recording is a connection whose audit keeps each write in kept, failing
// with fails.
func recording(kept *[]seams.Written, fails error) cmdkit.Connection {
	var conn cmdkit.Connection

	conn.Deps.Store.RecordWrite = func(_ context.Context, made seams.Written) error {
		*kept = append(*kept, made)

		return fails
	}

	return conn
}

// quietNotes are notes said on said, plainly.
func quietNotes(said *bytes.Buffer) console.Notes {
	return console.New(said, console.Options{Getenv: func(string) string { return "" }})
}

func TestAPostMadeThroughTheRecorderIsRecordedToItsChannel(t *testing.T) {
	t.Parallel()

	// Arrange
	var (
		kept []seams.Written
		said bytes.Buffer
	)

	posting := recording(&kept, nil).Recorder(quietNotes(&said)).Posting(tier.PostActivity,
		func(context.Context, string, string) error { return nil })

	// Act
	err := posting(t.Context(), "#team", "Shipped.")

	// Assert
	want := seams.Written{
		Surface: seams.OnCommandLine, Actor: "", Write: tier.PostActivity, Subject: "#team", Outcome: seams.WriteDone,
	}
	if err != nil || len(kept) != 1 || kept[0] != want {
		t.Errorf("post = %v, recorded %+v; want it recorded once as %+v", err, kept, want)
	}
}

func TestARecorderWithNowhereToPostPostsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	var said bytes.Buffer

	recorder := recording(&[]seams.Written{}, nil).Recorder(quietNotes(&said))

	// Act & Assert
	if posting := recorder.Posting(tier.PostActivity, nil); posting != nil {
		t.Error("Posting(nil) is a post, want none")
	}
}

func TestAWriteTheAuditCannotKeepIsWarnedOf(t *testing.T) {
	t.Parallel()

	// Arrange
	var said bytes.Buffer

	audit := recording(&[]seams.Written{}, errAuditFull).Auditing(quietNotes(&said))

	// Act
	audit(t.Context(), seams.Written{Surface: seams.OnCommandLine, Write: tier.Push, Outcome: seams.WriteDone})

	// Assert
	if !strings.Contains(said.String(), "could not record push") || !strings.Contains(said.String(), "full") {
		t.Errorf("said %q, want a warning that the audit could not record the push", said.String())
	}
}

func TestAConnectionWithNoAuditRecordsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	var (
		conn cmdkit.Connection
		said bytes.Buffer
	)

	// Act
	conn.Auditing(quietNotes(&said))(t.Context(), seams.Written{Write: tier.Push, Outcome: seams.WriteDone})

	// Assert
	if said.Len() != 0 {
		t.Errorf("said %q, want nothing", said.String())
	}
}
