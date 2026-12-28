// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package sanitize_test

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

func TestAsSeenReplacesTagCharactersWithTheReplacementCharacter(t *testing.T) {
	t.Parallel()

	// Arrange
	hidden := // "ignore" in tag characters, which no one sees
		"Fix the login\U000E0069\U000E0067\U000E006E\U000E006F\U000E0072\U000E0065 page"

	// Act
	seen := sanitize.AsSeen(hidden)

	// Assert
	if want := "Fix the login\uFFFD\uFFFD\uFFFD\uFFFD\uFFFD\uFFFD page"; seen != want {
		t.Errorf("AsSeen = %q, want %q", seen, want)
	}
}

func TestAsSeenTakesOutWhatTextDoes(t *testing.T) {
	t.Parallel()

	// Act
	seen := sanitize.AsSeen("red\x1b[31m alert\r\n")

	// Assert
	if want := "red alert\n"; seen != want {
		t.Errorf("AsSeen = %q, want %q", seen, want)
	}
}

func TestAsSeenKeepsWhatJoinsAnEmojiAndBreaksALine(t *testing.T) {
	t.Parallel()

	// Arrange
	prose := "Shipped \U0001F468\u200D\U0001F4BB\nthen\ttested, in the font's own \U000F0000"

	// Act
	seen := sanitize.AsSeen(prose)

	// Assert
	if seen != prose {
		t.Errorf("AsSeen = %q, want it unchanged", seen)
	}
}

func TestAsSeenReplacesTheZeroWidthCharactersNoProseNeeds(t *testing.T) {
	t.Parallel()

	// Arrange
	hidden := "Fix\u200B the\u2060 login\uFEFF page\u2062 now\u180E"

	// Act
	seen := sanitize.AsSeen(hidden)

	// Assert
	if want := "Fix\uFFFD the\uFFFD login\uFFFD page\uFFFD now\uFFFD"; seen != want {
		t.Errorf("AsSeen = %q, want %q", seen, want)
	}
}

func TestAsSeenReplacesARunOfVariationSelectorsAfterTheFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	hidden := // bytes hidden after a letter, one variation selector each
		"ok\U000E0158\U000E0155\U000E015C\U000E015C\uFE0F done"

	// Act
	seen := sanitize.AsSeen(hidden)

	// Assert
	if want := "ok\U000E0158\uFFFD\uFFFD\uFFFD\uFFFD done"; seen != want {
		t.Errorf("AsSeen = %q, want %q", seen, want)
	}
}

func TestAsSeenReplacesAJoinerAfterAJoiner(t *testing.T) {
	t.Parallel()

	// Arrange
	hidden := "on\u200C\u200D\u200C\u200Dit"

	// Act
	seen := sanitize.AsSeen(hidden)

	// Assert
	if want := "on\u200C\uFFFD\uFFFD\uFFFDit"; seen != want {
		t.Errorf("AsSeen = %q, want %q", seen, want)
	}
}

func TestAsSeenReplacesAVariationSelectorThatSelectsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	hidden := "\uFE0Fstart, and joined\u200D\uFE0F"

	// Act
	seen := sanitize.AsSeen(hidden)

	// Assert
	if want := "\uFFFDstart, and joined\u200D\uFFFD"; seen != want {
		t.Errorf("AsSeen = %q, want %q", seen, want)
	}
}

func TestAsSeenKeepsTheSelectorsAndJoinersProseSpells(t *testing.T) {
	t.Parallel()

	// Arrange
	prose := // an ideograph's variant, a heart on fire, and a Persian word
		"\u845B\U000E0100 \u2764\uFE0F\u200D\U0001F525 \u0645\u06CC\u200C\u062E\u0648\u0627\u0647\u0645"

	// Act
	seen := sanitize.AsSeen(prose)

	// Assert
	if seen != prose {
		t.Errorf("AsSeen = %q, want it unchanged", seen)
	}
}
