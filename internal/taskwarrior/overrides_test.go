// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package taskwarrior_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jacob-delgado/workflow/internal/taskwarrior"
)

// lineWrites are the writes that take a line in Taskwarrior's own grammar,
// each reduced to its error.
func lineWrites() map[string]func(context.Context, taskwarrior.Client, string) error {
	return map[string]func(context.Context, taskwarrior.Client, string) error{
		"add": func(ctx context.Context, client taskwarrior.Client, line string) error {
			_, err := client.Add(ctx, line)

			return err
		},
		"modify": func(ctx context.Context, client taskwarrior.Client, line string) error {
			return client.Modify(ctx, taskUUID, line)
		},
	}
}

func TestALineThatOverridesTaskwarriorsConfigurationIsRefused(t *testing.T) {
	t.Parallel()

	lines := map[string]string{
		"another taskrc":         "fix it rc:/tmp/x/taskrc",
		"another hooks location": "fix it rc.hooks.location=/tmp/x/hooks",
		"a setting by colon":     "rc.hooks:on fix it",
		"in capitals":            "fix it RC.data.location=/tmp/x",
		"a DOM reference":        "x project:rc.sync.encryption_secret",
		"a reference by equals":  "x pro=RC.data.location",
		"inside an expression":   "x due:(rc.x)",
		"after another word":     "x tag:y+rc.z",
	}

	for write, run := range lineWrites() {
		for name, line := range lines {
			t.Run(write+" "+name, func(t *testing.T) {
				t.Parallel()

				// Arrange
				fake := answering(write, "Created task "+taskUUID+".\n")

				// Act
				err := run(t.Context(), fake.client(), line)

				// Assert
				if !errors.Is(err, taskwarrior.ErrRefused) || len(fake.calls) != 0 {
					t.Errorf("%s(%q) ran %+v and returned %v, want ErrRefused and nothing run",
						write, line, fake.calls, err)
				}
			})
		}
	}
}

func TestAWordAfterTheEndOfOptionsMayReadAsAnOverride(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := answering(addWord, "Created task "+taskUUID+".\n")

	// Act
	_, err := fake.client().Add(t.Context(), "project:release -- ship rc.2")

	// Assert
	if err != nil || len(fake.calls) != 1 {
		t.Fatalf("Add ran %+v and returned %v, want one run", fake.calls, err)
	}

	want := append(writeOverrides(), "rc.verbose=new-uuid", addWord, "project:release", "--", "ship", "rc.2")
	if !slices.Equal(fake.calls[0].args, want) {
		t.Errorf("Add ran task %q, want %q", fake.calls[0].args, want)
	}
}

func TestAValueThatOnlyEndsInRcIsKept(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := answering(addWord, "Created task "+taskUUID+".\n")

	// Act
	_, err := fake.client().Add(t.Context(), "build project:src.main")

	// Assert
	if err != nil || len(fake.calls) != 1 {
		t.Errorf("Add ran %+v and returned %v, want one run", fake.calls, err)
	}
}
