// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"encoding/xml"
	"strings"
)

// fence opens and closes a verbatim block, as Markdown does.
const fence = "```"

// openMacro opens a macro by its name, keeping its plain body where it is
// written verbatim.
func openMacro(_ *walker, start xml.StartElement, opened *frame) {
	opened.macro = &macro{name: strings.ToLower(attribute(start, "name")), parameters: map[string]string{}}

	if kindOfMacro(opened.macro.name) == macroVerbatim {
		opened.verbatim = &strings.Builder{}
	}
}

// parameter opens a macro's parameter, whose text is the parameter's value,
// never the page's.
func parameter(_ *walker, start xml.StartElement, opened *frame) {
	opened.sink, opened.parameter = sinkParameter, strings.ToLower(attribute(start, "name"))
}

// plainBody opens a macro's plain body: kept verbatim for a code macro,
// dropped for any other, whose plain body may be markup of its own.
func plainBody(w *walker, _ xml.StartElement, opened *frame) {
	owner := w.nearest(func(open frame) bool { return open.macro != nil })
	if owner != nil && owner.verbatim != nil && opened.outer == sinkText {
		opened.sink = sinkVerbatim

		return
	}

	opened.sink = sinkDrop
}

// richBody opens a macro's rich body, which is the page's text, under the
// macro's marker.
func richBody(w *walker, _ xml.StartElement, opened *frame) {
	owner := w.nearest(func(open frame) bool { return open.macro != nil })
	if owner == nil || opened.outer != sinkText {
		return
	}

	w.showMacro(owner.macro)
}

// showMacro writes the marker a macro's body is shown under, once: a
// panel's name and title, an unknown macro's name, or none for a layout.
func (w *walker) showMacro(shown *macro) {
	if shown.shown {
		return
	}

	shown.shown = true

	w.block(gapBlank)

	switch kindOfMacro(shown.name) {
	case macroPanel:
		w.write(panelMarker(shown))
	case macroUnknown:
		w.write("[macro: " + shown.name + "]")
	case macroVerbatim, macroLayout, macroStatus:
		return
	}

	w.block(gapLine)
	w.out.tighten()
}

// panelMarker is the marker a panel's body is shown under: its name, and
// its title where it has one.
func panelMarker(panel *macro) string {
	title := strings.TrimSpace(panel.parameters["title"])
	if title == "" {
		return "[" + panel.name + "]"
	}

	return "[" + panel.name + ": " + title + "]"
}

// closeMacro writes what a macro closes with: a code macro's fence, a
// status's title, or the marker of a macro that had no body to show it
// above; after a body, the block it was ends.
func closeMacro(w *walker, closed frame) {
	if closed.outer != sinkText {
		return
	}

	switch {
	case closed.verbatim != nil:
		w.fence(closed.macro.parameters["language"], closed.verbatim.String())
	case closed.macro.shown:
		w.block(gapBlank)
	default:
		w.write(" " + bodylessMarker(closed.macro))
	}
}

// bodylessMarker is what a macro with no body is written as, inline: a
// status's title, a panel's marker, or an unknown macro's name.
func bodylessMarker(bodyless *macro) string {
	switch kindOfMacro(bodyless.name) {
	case macroStatus:
		return "[" + strings.TrimSpace(bodyless.parameters["title"]) + "]"
	case macroPanel:
		return panelMarker(bodyless)
	case macroLayout, macroVerbatim:
		return ""
	case macroUnknown:
	}

	return "[macro: " + bodyless.name + "]"
}

// preformatted opens a pre, whose text is kept as written.
func preformatted(_ *walker, _ xml.StartElement, opened *frame) {
	if opened.outer == sinkText {
		opened.sink, opened.verbatim = sinkVerbatim, &strings.Builder{}
	}
}

// closeVerbatim writes a pre's text in a fence.
func closeVerbatim(w *walker, closed frame) {
	if closed.verbatim != nil {
		w.fence("", closed.verbatim.String())
	}
}

// fence writes body as written, between fences naming language, each line
// under the prefix of where it is; in a cell, where a row is one line, its
// words alone.
func (w *walker) fence(language, body string) {
	body = strings.Trim(strings.ReplaceAll(body, "\r", ""), "\n")

	if w.cells > 0 {
		w.write(" " + strings.Join(strings.Fields(body), " "))

		return
	}

	w.out.owe(gapBlank)

	lines := append(append([]string{fence + strings.TrimSpace(language)}, strings.Split(body, "\n")...), fence)
	for _, line := range lines {
		w.out.startWith(w.prefix(), gapLine)
		w.out.write(line, "")
	}

	w.out.owe(gapBlank)
}
