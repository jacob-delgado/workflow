// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// gap is how a block is set apart from what came before it: by nothing yet,
// by a line break, or by a blank line.
type gap int

const (
	gapNone gap = iota
	gapLine
	gapBlank
)

// cellSeparator joins the cells of a table's row, and cellBreak what a block
// would break in a cell, so a row stays one line.
const (
	cellSeparator = " | "
	cellBreak     = "; "
)

// textOut is the text a page is written as, a line at a time, up to a bound
// of runes: the lines finished, the one being written and the prefix it
// opened with, the break owed before the next, and how many runes are
// written.
type textOut struct {
	done   strings.Builder
	line   strings.Builder
	open   bool
	owed   gap
	opened int
	tight  bool
	runes  int
	limit  int
	lines  int
}

// newTextOut is no text yet, bounded at limit runes.
func newTextOut(limit int) *textOut {
	return &textOut{limit: limit}
}

// String is the text written.
func (o *textOut) String() string {
	if o.open {
		o.finishLine()
	}

	return strings.TrimRightFunc(o.done.String(), unicode.IsSpace)
}

// full reports the bound reached: nothing more is written.
func (o *textOut) full() bool {
	return o.runes >= o.limit
}

// owe ends the line being written, and owes at least wanted before the next.
// A line holding nothing but its prefix, as a list item's bullet, is left
// open, so what follows is written after it.
func (o *textOut) owe(wanted gap) {
	if o.open && o.bare() {
		return
	}

	if o.open {
		o.finishLine()
	}

	o.owed = max(o.owed, wanted)
}

// tighten owes no more than a line break before the next line, whatever a
// block owes it, so a marker's body follows it directly.
func (o *textOut) tighten() {
	o.tight = true
}

// bare reports the line being written holding nothing but its prefix.
func (o *textOut) bare() bool {
	return utf8.RuneCountInString(o.line.String()) == o.opened
}

// dropTrailing takes suffix off the end of the line being written.
func (o *textOut) dropTrailing(suffix string) {
	if !o.open || !strings.HasSuffix(o.line.String(), suffix) {
		return
	}

	kept := strings.TrimSuffix(o.line.String(), suffix)
	o.line.Reset()
	o.line.WriteString(kept)
	o.runes -= utf8.RuneCountInString(suffix)
}

// startWith ends the line being written and opens the next with prefix,
// whatever comes before its text, as a list's item opens with its bullet.
func (o *textOut) startWith(prefix string, wanted gap) {
	o.owe(wanted)
	o.openLine(prefix)
}

// write adds text to the line being written, opening one with prefix when
// none is, cut at the bound.
func (o *textOut) write(text, prefix string) {
	if text == "" || o.full() {
		return
	}

	if !o.open {
		o.openLine(prefix)
	}

	room := o.limit - o.runes
	if utf8.RuneCountInString(text) > room {
		text = string([]rune(text)[:room])
	}

	o.line.WriteString(text)
	o.runes += utf8.RuneCountInString(text)
}

// openLine opens a line with prefix, after the break owed, every rune
// counted against the bound.
func (o *textOut) openLine(prefix string) {
	if o.tight {
		o.owed = min(o.owed, gapLine)
	}

	if o.lines > 0 {
		o.done.WriteString("\n")
		o.runes++

		if o.owed == gapBlank {
			o.done.WriteString("\n")
			o.runes++
		}
	}

	o.line.WriteString(prefix)
	o.open, o.owed, o.tight, o.opened = true, gapNone, false, utf8.RuneCountInString(prefix)
	o.runes += o.opened
}

// finishLine ends the line being written, its trailing spaces dropped.
func (o *textOut) finishLine() {
	o.done.WriteString(strings.TrimRightFunc(o.line.String(), unicode.IsSpace))
	o.line.Reset()
	o.open = false
	o.lines++
}

// lineEnds reports whether the line being written ends with suffix, or is
// empty, so a separator is not written twice.
func (o *textOut) lineEnds(suffix string) bool {
	return !o.open || o.bare() ||
		strings.HasSuffix(strings.TrimRight(o.line.String(), " "), strings.TrimRight(suffix, " "))
}

// spaced reports the next text starting a line, or following a space, so
// a space it starts with is one too many.
func (o *textOut) spaced() bool {
	if !o.open {
		return true
	}

	line := []rune(o.line.String())

	return len(line) == o.opened || line[len(line)-1] == ' '
}

// lineText is what the line being written holds past offset runes, past
// its prefix where offset is none, and whether it is still the line that
// was being written at the mark that gave them.
func (o *textOut) lineText(lines, offset int) (string, bool) {
	if lines != o.lines {
		return "", false
	}

	if !o.open {
		return "", true
	}

	if offset < 0 {
		offset = o.opened
	}

	return string([]rune(o.line.String())[offset:]), true
}

// mark is where the next text goes: the line it is on and how far along it,
// none where no line is open yet, so the prefix it opens with is not text.
func (o *textOut) mark() (int, int) {
	if !o.open {
		return o.lines, -1
	}

	return o.lines, utf8.RuneCountInString(o.line.String())
}

// collapsed is text with each run of white space one space, as HTML reads
// it.
func collapsed(text string) string {
	var out strings.Builder

	spaced := false

	for _, character := range text {
		if unicode.IsSpace(character) {
			if !spaced {
				out.WriteByte(' ')
			}

			spaced = true

			continue
		}

		out.WriteRune(character)

		spaced = false
	}

	return out.String()
}
