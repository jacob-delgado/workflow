// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"encoding/xml"
	"slices"
	"strings"
)

// deepest is the deepest a list or a quote is indented: a page nested deeper
// stays at this depth.
const deepest = 8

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
// the depth of the lists, quotes and cells it is in, the handler of each
// element it knows, and the text written.
type walker struct {
	stack    []frame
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
		elements: elements(), voids: voids(), styles: macroStyles(), sinks: sinks(), out: newTextOut(limit),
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
// otherwise. An element void in HTML is closed as it opens.
func (w *walker) open(start xml.StartElement) {
	name := nameOf(start.Name)
	handler := w.handlerOf(name)
	line, at := w.out.mark()
	opened := frame{name: name, sink: w.sink(), outer: w.sink(), markLine: line, markAt: at}

	handler.open(w, start, &opened)
	w.stack = append(w.stack, opened)

	if w.voids[name] {
		w.close(name)
	}
}

// close pops the frames down to the nearest one named, closing each; an end
// tag no open element matches is ignored, as a browser ignores it.
func (w *walker) close(name string) {
	for index, open := range slices.Backward(w.stack) {
		if open.name != name {
			continue
		}

		for len(w.stack) > index {
			closed := w.stack[len(w.stack)-1]
			w.stack = w.stack[:len(w.stack)-1]
			w.handlerOf(closed.name).close(w, closed)
		}

		return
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
// innermost macro.
func (w *walker) keepParameter(name, text string) {
	w.nearest(func(open frame) bool { return open.macro != nil }).macro.parameters[name] += text
}

// keepVerbatim adds text, as written, to the innermost element keeping
// text verbatim.
func (w *walker) keepVerbatim(text string) {
	w.nearest(func(open frame) bool { return open.verbatim != nil }).verbatim.WriteString(text)
}

// keepStatus marks the innermost task complete, or not, as text says.
func (w *walker) keepStatus(text string) {
	w.nearest(func(open frame) bool { return open.name == taskElement }).done = strings.TrimSpace(text) == "complete"
}

// nearest is the innermost open frame matching, or, where none does, a
// frame of no element, which nothing writes from: what a handler keeps
// there goes nowhere, so an element out of its place, as a cell outside a
// row, reads as text.
func (w *walker) nearest(matching func(frame) bool) *frame {
	for index, open := range slices.Backward(w.stack) {
		if matching(open) {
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
