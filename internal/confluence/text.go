// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// MaxText is the most of a page's text given, in characters; the rest is cut,
// and says so.
const MaxText = 100_000

// The lines a page's text ends with where it was cut: past MaxText, and
// where its markup could not be read on.
const (
	cutPastBound = "[cut: the page goes on past 100000 characters]"
	cutUnread    = "[cut: the rest of the page's markup could not be read]"
)

// storageRoot wraps a page's storage format, which is a run of elements with
// no one root, so the decoder reads it as one document.
const storageRoot = "workflow-storage"

// The characters past the C0 controls XML does not allow, or a terminal
// would obey: DEL, the C1 controls ending at lastC1, and the two
// noncharacters ending the Basic Multilingual Plane.
const (
	deleteControl     = 0x7f
	lastC1            = 0x9f
	notACharacter     = 0xfffe
	lastNotACharacter = 0xffff
)

// characterReference matches a numeric character reference, decimal or hex.
var characterReference = regexp.MustCompile(`&#([xX][0-9a-fA-F]{1,8}|[0-9]{1,10});`)

// strayLessThan matches a less-than sign that opens no tag, as "a < b" in
// text a page holds unescaped, which the decoder would stop at.
var strayLessThan = regexp.MustCompile(`<(/?)([^A-Za-z/!?]|$)`)

// Text is a page's storage format, Confluence's XHTML with its ac: and ri:
// elements, as plain text, and whether it was cut. Headings are lines of
// their own marked with #, paragraphs are set apart by a blank line, lists
// are indented by depth, a table is a line a row with its cells joined by
// " | ", a link is its text and its address, a code macro keeps its body in a
// fence, a panel its body under a marker, and an image or a macro workflow
// does not know is a short marker. A DOCTYPE's entities are never expanded.
// The text is cut at MaxText characters, and where the markup cannot be read
// on, each saying so on a last line, and holds no control character but a
// newline or a tab.
//
// The markup is read a token at a time with a stack of its own, never by
// recursion and never deeper than deepestKept elements, and no more is read
// once the bound is reached. No token costs more than a bounded amount of
// work, so whoever writes the page, no shape of it, however deep or long,
// costs more than its length.
func Text(storage string) (string, bool) {
	decoder := xml.NewDecoder(strings.NewReader("<" + storageRoot + ">" + readable(storage) + "</" + storageRoot + ">"))
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity

	walker := newWalker(MaxText)
	ending := walker.walk(decoder)
	text := sanitize.Text(walker.out.String())

	if ending == "" {
		return text, false
	}

	return strings.TrimLeft(text+"\n\n"+ending, "\n"), true
}

// walk reads the decoder's tokens until the markup ends, the text is full or
// the markup cannot be read on, and says which of the last two cut it.
func (w *walker) walk(decoder *xml.Decoder) string {
	for !w.out.full() {
		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			return ""
		}

		if err != nil {
			return cutUnread
		}

		w.take(token)
	}

	return cutPastBound
}

// readable is storage as the decoder can read it on: invalid UTF-8, and
// every character XML does not allow, made U+FFFD, written or referenced,
// and a less-than sign that opens no tag escaped.
func readable(storage string) string {
	valid := strings.Map(xmlCharacter, strings.ToValidUTF8(storage, string(utf8.RuneError)))
	referenced := characterReference.ReplaceAllStringFunc(valid, allowedReference)

	return strayLessThan.ReplaceAllString(referenced, "&lt;$1$2")
}

// xmlCharacter is character where XML allows it and a terminal shows it
// harmlessly, U+FFFD where not: a control but tab, newline and carriage
// return, DEL, a C1 control, and U+FFFE and U+FFFF.
func xmlCharacter(character rune) rune {
	switch {
	case character == '\t', character == '\n', character == '\r':
		return character
	case character < ' ', character >= deleteControl && character <= lastC1, character == notACharacter,
		character == lastNotACharacter:
		return utf8.RuneError
	default:
		return character
	}
}

// allowedReference is a numeric character reference as the decoder reads it
// on, written in hex with a lowercase x: one naming a character xmlCharacter
// would replace, or none at all, made U+FFFD's.
func allowedReference(reference string) string {
	digits := strings.TrimSuffix(strings.TrimPrefix(reference, "&#"), ";")
	base := 10

	if strings.HasPrefix(digits, "x") || strings.HasPrefix(digits, "X") {
		digits, base = digits[1:], 16
	}

	code, err := strconv.ParseUint(digits, base, 32)
	if err != nil || code > utf8.MaxRune || !utf8.ValidRune(rune(code)) || xmlCharacter(rune(code)) != rune(code) {
		return "&#xFFFD;"
	}

	// The decoder reads a hex reference by its lowercase x alone.
	return "&#x" + strconv.FormatUint(code, 16) + ";"
}
