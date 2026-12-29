// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"encoding/xml"
	"strings"
	"unicode/utf8"
)

// deepest is the deepest a list or a quote is indented: a page nested deeper
// stays at this depth.
const deepest = 8

// deepestKept is the most elements the walker keeps open at once. A page
// nested deeper reads on with no frame for each element past it, so its
// cost is its length, not its depth times its length; no page written to be
// read nests near so deep.
const deepestKept = 100

// parameterKept is the most of a macro parameter's value kept, in bytes: a
// parameter is shown only as a title or a code block's language, and its
// text is never counted against the bound on the page's.
const parameterKept = 1000

// sink is where the text inside an element goes.
type sink int

const (
	// sinkText writes it into the page's text.
	sinkText sink = iota
	// sinkDrop drops it: an identifier, a placeholder, a script.
	sinkDrop
	// sinkParameter keeps it as the value of the macro parameter its frame
	// names.
	sinkParameter
	// sinkVerbatim keeps it as written, for a code body or a pre.
	sinkVerbatim
	// sinkStatus reads it as a task's status, complete or not.
	sinkStatus
)

// frame is an element open on the walker's stack, with what its handler
// keeps of it: where its text goes, where the text stood when it opened,
// and a macro's, a list's, a row's, a link's or a parameter's own state.
type frame struct {
	name      string
	sink      sink
	outer     sink
	markLine  int
	markAt    int
	target    string
	url       bool
	parameter string
	macro     *macro
	count     int
	done      bool
	verbatim  *strings.Builder
}

// macro is a Confluence macro being read: its name, the parameters read so
// far, and whether its marker has been written.
type macro struct {
	name       string
	parameters map[string]string
	shown      bool
}

// element is how the walker opens and closes an element of one name.
type element struct {
	open  func(w *walker, start xml.StartElement, opened *frame)
	close func(w *walker, closed frame)
}

// walker turns a page's markup into its text: the stack of elements open,
// how many of each name, and how many opened past deepestKept; the depth of
// the lists, quotes and cells it is in, the handler of each element it
// knows, and the text written.
type walker struct {
	stack    []frame
	named    map[string]int
	unkept   int
	lists    int
	quotes   int
	cells    int
	elements map[string]element
	voids    map[string]bool
	styles   map[string]macroStyle
	sinks    map[sink]func(w *walker, top *frame, text string)
	out      *textOut
}

// newWalker is a walker writing text up to limit runes.
func newWalker(limit int) *walker {
	return &walker{
		named: map[string]int{}, elements: elements(), voids: voids(), styles: macroStyles(), sinks: sinks(),
		out: newTextOut(limit),
	}
}

// sinks are what each sink does with the text an element holds.
func sinks() map[sink]func(w *walker, top *frame, text string) {
	return map[sink]func(w *walker, top *frame, text string){
		sinkText:      func(w *walker, _ *frame, text string) { w.write(text) },
		sinkDrop:      func(*walker, *frame, string) {},
		sinkParameter: func(w *walker, top *frame, text string) { w.keepParameter(top.parameter, text) },
		sinkVerbatim:  func(w *walker, _ *frame, text string) { w.keepVerbatim(text) },
		sinkStatus:    func(w *walker, _ *frame, text string) { w.keepStatus(text) },
	}
}

// voids are the elements HTML closes as they open, which a page may leave
// unclosed.
func voids() map[string]bool {
	voids := map[string]bool{}
	for _, name := range []string{"br", "hr", "img", "col", "wbr", "input", "meta", "link", "area", "source"} {
		voids[name] = true
	}

	return voids
}

// take reads one token of the markup.
func (w *walker) take(token xml.Token) {
	switch read := token.(type) {
	case xml.StartElement:
		w.open(read)
	case xml.EndElement:
		w.close(nameOf(read.Name))
	case xml.CharData:
		w.text(string(read))
	}
}

// open pushes start's frame, its sink its parent's unless its handler says
// otherwise. An element void in HTML is closed as it opens. Past
// deepestKept, an element is read as a space between its text and what is
// around it, and counted, unless void, so its end tag is too.
func (w *walker) open(start xml.StartElement) {
	name := nameOf(start.Name)
	if len(w.stack) == deepestKept {
		w.passOver(name)

		return
	}

	handler := w.handlerOf(name)
	line, at := w.out.mark()
	opened := frame{name: name, sink: w.sink(), outer: w.sink(), markLine: line, markAt: at}

	handler.open(w, start, &opened)
	w.stack = append(w.stack, opened)
	w.named[name]++

	if w.voids[name] {
		w.close(name)
	}
}

// passOver reads an element opened past deepestKept as a space, counting
// it where an end tag will close it.
func (w *walker) passOver(name string) {
	if !w.voids[name] {
		w.unkept++
	}

	w.text(" ")
}

// close pops the frames down to the nearest one named, closing each; an end
// tag no open element matches is ignored, as a browser ignores it. While
// elements opened past deepestKept are open, an end tag closes one of them,
// whatever it names, but a void element's, which none of them counted.
func (w *walker) close(name string) {
	if w.unkept > 0 {
		if !w.voids[name] {
			w.unkept--
		}

		w.text(" ")

		return
	}

	if w.named[name] == 0 {
		return
	}

	for {
		closed := w.stack[len(w.stack)-1]
		w.stack = w.stack[:len(w.stack)-1]
		w.named[closed.name]--
		w.handlerOf(closed.name).close(w, closed)

		if closed.name == name {
			return
		}
	}
}

// handlerOf is the handler of the element named, or one that passes its
// text through for an element workflow does not know.
func (w *walker) handlerOf(name string) element {
	handler, known := w.elements[name]
	if !known {
		return element{open: passThrough, close: func(*walker, frame) {}}
	}

	return handler
}

// sink is where text goes now: into the innermost open element's sink.
func (w *walker) sink() sink {
	if len(w.stack) == 0 {
		return sinkText
	}

	return w.stack[len(w.stack)-1].sink
}

// text sends text to where the innermost open element says.
func (w *walker) text(text string) {
	if len(w.stack) == 0 {
		w.write(text)

		return
	}

	top := &w.stack[len(w.stack)-1]
	w.sinks[top.sink](w, top, text)
}

// write adds text to the page, its white space collapsed, a pipe in a cell
// escaped.
func (w *walker) write(text string) {
	text = collapsed(text)
	if w.cells > 0 {
		text = strings.ReplaceAll(text, "|", `\|`)
	}

	if w.out.spaced() {
		text = strings.TrimLeft(text, " ")
	}

	w.out.write(text, w.prefix())
}

// keepParameter adds text to the value of the parameter named of the
// innermost macro, up to parameterKept bytes.
func (w *walker) keepParameter(name, text string) {
	parameters := w.nearest(func(open *frame) bool { return open.macro != nil }).macro.parameters
	kept := parameters[name]

	if room := parameterKept - len(kept); room > 0 {
		parameters[name] = kept + headOf(text, room)
	}
}

// headOf is as much of text as fits in size bytes, cut where a character
// starts.
func headOf(text string, size int) string {
	if len(text) <= size {
		return text
	}

	for !utf8.RuneStart(text[size]) {
		size--
	}

	return text[:size]
}

// keepVerbatim adds text, as written, to the innermost element keeping
// text verbatim.
func (w *walker) keepVerbatim(text string) {
	w.nearest(func(open *frame) bool { return open.verbatim != nil }).verbatim.WriteString(text)
}

// keepStatus marks the innermost task complete, or not, as text says.
func (w *walker) keepStatus(text string) {
	w.nearest(func(open *frame) bool { return open.name == taskElement }).done = strings.TrimSpace(text) == "complete"
}

// nearest is the innermost open frame matching, or, where none does, a
// frame of no element, which nothing writes from: what a handler keeps
// there goes nowhere, so an element out of its place, as a cell outside a
// row, reads as text.
func (w *walker) nearest(matching func(*frame) bool) *frame {
	for index := len(w.stack) - 1; index >= 0; index-- {
		if matching(&w.stack[index]) {
			return &w.stack[index]
		}
	}

	return &frame{
		sink: sinkDrop, outer: sinkDrop, macro: &macro{parameters: map[string]string{}, shown: true},
		verbatim: &strings.Builder{},
	}
}

// prefix is what a line opens with where it continues no list item: a
// quote's mark for each quote it is in, and two spaces for each list.
func (w *walker) prefix() string {
	return strings.Repeat("> ", min(w.quotes, deepest)) + strings.Repeat("  ", min(w.lists, deepest))
}

// itemPrefix is what a list item's first line opens with: the prefix of the
// list it is in, the list's own indent left out, then its bullet.
func (w *walker) itemPrefix(bullet string) string {
	return strings.Repeat("> ", min(w.quotes, deepest)) + strings.Repeat("  ", min(max(w.lists-1, 0), deepest)) +
		bullet
}

// block sets the element opening or closing apart by wanted, or in a cell,
// where a row is one line, by a semicolon.
func (w *walker) block(wanted gap) {
	if w.cells == 0 {
		w.out.owe(wanted)

		return
	}

	if !w.out.lineEnds(cellBreak) && !w.out.lineEnds(cellSeparator) {
		w.out.write(cellBreak, w.prefix())
	}
}

// nameOf is an element's name as the handlers know it: its prefix, a colon
// and its local name, both in lowercase, or its local name alone where it
// has no prefix.
func nameOf(name xml.Name) string {
	if name.Space == "" {
		return strings.ToLower(name.Local)
	}

	return strings.ToLower(name.Space) + ":" + strings.ToLower(name.Local)
}

// attribute is the value of start's attribute whose local name is local,
// whatever its prefix.
func attribute(start xml.StartElement, local string) string {
	for _, attr := range start.Attr {
		if strings.EqualFold(attr.Name.Local, local) {
			return attr.Value
		}
	}

	return ""
}

// passThrough opens an element whose text is the page's, its sink its
// parent's.
func passThrough(*walker, xml.StartElement, *frame) {}
