// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"encoding/xml"
	"strings"
)

// fence opens and closes a verbatim block, as Markdown does.
const fence = "```"

// macroStyle is how a macro is written: whether its plain body is kept in a
// fence; the marker its rich body is shown under, none for a body shown
// alone; and what it is written as where it has no body.
type macroStyle struct {
	verbatim bool
	above    func(*macro) string
	bodyless func(*macro) string
}

// macroStyles are the styles of the macros workflow knows, by name: code
// and noformat keep their plain bodies in a fence; info, note, tip,
// warning, panel and expand their rich bodies under a marker naming them
// and their title; section and column their bodies alone; and a status
// lozenge is its title, or its name where it has none.
func macroStyles() map[string]macroStyle {
	none := func(*macro) string { return "" }
	verbatim := macroStyle{verbatim: true, above: none, bodyless: none}
	panel := macroStyle{verbatim: false, above: panelMarker, bodyless: panelMarker}
	layout := macroStyle{verbatim: false, above: none, bodyless: none}
	styles := map[string]macroStyle{
		"code": verbatim, "noformat": verbatim, "section": layout, "column": layout,
		"status": {verbatim: false, above: none, bodyless: statusMarker},
	}

	for _, name := range []string{"info", "note", "tip", "warning", "panel", "expand"} {
		styles[name] = panel
	}

	return styles
}

// styleOf is the style of the macro named: its own where workflow knows it,
// else a marker naming it, above its body where it has one.
func (w *walker) styleOf(name string) macroStyle {
	style, known := w.styles[name]
	if !known {
		named := func(unknown *macro) string { return "[macro: " + unknown.name + "]" }

		return macroStyle{verbatim: false, above: named, bodyless: named}
	}

	return style
}

// openMacro opens a macro by its name, keeping its plain body where it is
// written verbatim.
func openMacro(w *walker, start xml.StartElement, opened *frame) {
	opened.macro = &macro{name: strings.ToLower(attribute(start, "name")), parameters: map[string]string{}}

	if w.styleOf(opened.macro.name).verbatim {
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
	opened.sink = sinkDrop

	if w.nearest(func(open *frame) bool { return open.macro != nil }).verbatim != nil && opened.outer == sinkText {
		opened.sink = sinkVerbatim
	}
}

// richBody opens a macro's rich body, which is the page's text, under the
// macro's marker.
func richBody(w *walker, _ xml.StartElement, opened *frame) {
	if opened.outer == sinkText {
		w.showMacro(w.nearest(func(open *frame) bool { return open.macro != nil }).macro)
	}
}

// showMacro writes the marker a macro's body is shown under, once, on a
// line of its own; a body shown alone is set apart.
func (w *walker) showMacro(shown *macro) {
	if shown.shown {
		return
	}

	shown.shown = true

	w.block(gapBlank)

	marker := w.styleOf(shown.name).above(shown)
	if marker == "" {
		return
	}

	w.write(marker)

	w.block(gapLine)
	w.out.tighten()
}

// statusMarker is what a status lozenge is written as: its title, or its
// name where it has only a color.
func statusMarker(status *macro) string {
	title := strings.TrimSpace(status.parameters["title"])
	if title == "" {
		return "[status]"
	}

	return "[" + title + "]"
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

// closeMacro writes what a macro closes with: a code macro's fence, or the
// marker of one that had no body to show it above; after a body, the block
// it was ends.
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
		w.write(" " + w.styleOf(closed.macro.name).bodyless(closed.macro))
	}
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
