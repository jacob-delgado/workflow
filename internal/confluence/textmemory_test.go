// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/confluence"
)

// largestPage is the most of a page's answer the client reads, which a
// page's storage can fill.
const largestPage = 8 << 20

// deepPageBudget bounds what reading largestPage of nested elements may
// allocate in all: the decoder's own tokens, a few dozen bytes for each
// three bytes of markup, and no frame for each element open.
const deepPageBudget = 512 << 20

func TestADeepPageAllocatesLittleMoreThanItsTokens(t *testing.T) {
	// Arrange
	storage := strings.Repeat("<a>", largestPage/3)

	var before, after runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&before)

	// Act
	confluence.Text(storage)

	// Assert
	runtime.ReadMemStats(&after)

	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > deepPageBudget {
		t.Errorf("Text allocated %d MiB for %d MiB of nested elements, want at most %d MiB",
			allocated>>20, largestPage>>20, deepPageBudget>>20)
	}
}
