// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"encoding/xml"
	"strconv"
	"strings"
)

// The names of the elements more than one handler looks for on the stack.
const (
	taskElement = "ac:task"
	linkElement = "ac:link"
)

// shownLink bounds a link's address as it is written beside its text: a
// data: URL can run to megabytes.
const shownLink = 500

// elements are the handlers of every element the walker knows, by name.
func elements() map[string]element {
	known := map[string]element{
		"p": {open: paragraph, close: closeParagraph}, "div": {open: paragraph, close: closeParagraph},
		"br": {open: lineBreak, close: closeNothing}, "hr": {open: paragraph, close: closeParagraph},
		"ul": {open: list, close: closeList}, "ol": {open: list, close: closeList},
		"li": {open: listItem, close: closeItem}, "table": {open: paragraph, close: closeParagraph},
		"tr": {open: row, close: closeItem}, "td": {open: cell, close: closeCell}, "th": {open: cell, close: closeCell},
		"a": {open: anchor, close: closeAnchor}, "pre": {open: preformatted, close: closeVerbatim},
		"blockquote": {open: quote, close: closeQuote}, "time": {open: timeElement, close: closeNothing},
		"script": {open: dropped, close: closeNothing}, "style": {open: dropped, close: closeNothing},
		"ac:task-list": {open: list, close: closeList}, taskElement: {open: passThrough, close: closeItem},
		"ac:task-id": {open: dropped, close: closeNothing}, "ac:task-status": {open: taskStatus, close: closeNothing},
		"ac:task-body": {open: taskBody, close: closeNothing}, "ac:placeholder": {open: dropped, close: closeNothing},
		linkElement: {open: dropped, close: closeLink}, "ac:image": {open: dropped, close: closeImage},
		"ac:link-body":            {open: linkBody, close: closeNothing},
		"ac:plain-text-link-body": {open: linkBody, close: closeNothing},
		"ac:structured-macro":     {open: openMacro, close: closeMacro}, "ac:macro": {open: openMacro, close: closeMacro},
		"ac:parameter": {open: parameter, close: closeNothing}, "ac:rich-text-body": {open: richBody, close: closeNothing},
		"ac:plain-text-body": {open: plainBody, close: closeNothing}, "ac:emoticon": {open: emoticon, close: closeNothing},
		"ac:layout": {open: paragraph, close: closeParagraph}, "ac:layout-section": {open: paragraph, close: closeParagraph},
		"ac:layout-cell": {open: paragraph, close: closeParagraph},
	}

	for level := 1; level <= 6; level++ {
		known["h"+strconv.Itoa(level)] = element{open: heading(level), close: closeParagraph}
	}

	for _, target := range []string{"ri:page", "ri:blog-post", "ri:attachment", "ri:url", "ri:user", "ri:space"} {
		known[target] = element{open: linkTarget, close: closeNothing}
	}

	return known
}

// closeNothing closes an element whose close writes nothing.
func closeNothing(*walker, frame) {}

// dropped opens an element none of whose text is the page's.
func dropped(_ *walker, _ xml.StartElement, opened *frame) {
	opened.sink = sinkDrop
}

// paragraphGap is how a block is set apart: by a blank line, or within a
// list by a line break, so an item's paragraphs stay with its bullet.
func (w *walker) paragraphGap() gap {
	if w.lists > 0 {
		return gapLine
	}

	return gapBlank
}

// paragraph opens a block.
func paragraph(w *walker, _ xml.StartElement, _ *frame) {
	w.block(w.paragraphGap())
}

// closeParagraph closes a block.
func closeParagraph(w *walker, _ frame) {
	w.block(w.paragraphGap())
}

// heading opens a heading of level, a line of its own marked with a # for
// each level.
func heading(level int) func(*walker, xml.StartElement, *frame) {
	return func(w *walker, _ xml.StartElement, _ *frame) {
		w.block(gapBlank)

		if w.cells == 0 {
			w.out.startWith(w.prefix()+strings.Repeat("#", level)+" ", gapBlank)
		}
	}
}

// lineBreak breaks the line, or in a cell spaces the text.
func lineBreak(w *walker, _ xml.StartElement, _ *frame) {
	if w.cells > 0 {
		w.write(" ")

		return
	}

	w.out.owe(gapLine)
}

// list opens a list, one deeper; an ordered one counts its items.
func list(w *walker, start xml.StartElement, opened *frame) {
	w.block(w.paragraphGap())
	w.lists++
	opened.done = nameOf(start.Name) == "ol"
}

// closeList closes a list.
func closeList(w *walker, _ frame) {
	w.lists--
	w.block(w.paragraphGap())
}

// listItem opens an item of the innermost list, under its bullet: its
// number in an ordered list, a dash in any other.
func listItem(w *walker, _ xml.StartElement, _ *frame) {
	w.item(func(ordered bool, count int) string {
		if ordered {
			return strconv.Itoa(count) + ". "
		}

		return "- "
	})
}

// item counts an item of the innermost list and opens its first line under
// the mark the function given makes of it, or in a cell sets it apart.
func (w *walker) item(bullet func(ordered bool, count int) string) {
	owner := w.nearest(func(open *frame) bool {
		return open.name == "ul" || open.name == "ol" || open.name == "ac:task-list"
	})
	owner.count++

	if w.cells > 0 {
		w.block(gapLine)
		w.out.write(bullet(owner.done, owner.count), w.prefix())

		return
	}

	w.out.startWith(w.itemPrefix(bullet(owner.done, owner.count)), gapLine)
}

// closeItem ends an item's, or a row's, last line.
func closeItem(w *walker, _ frame) {
	w.block(gapLine)
}

// taskStatus opens a task's status, which says whether its bullet is
// checked.
func taskStatus(_ *walker, _ xml.StartElement, opened *frame) {
	opened.sink = sinkStatus
}

// taskBody opens a task's body under its bullet, checked where the task is
// complete.
func taskBody(w *walker, _ xml.StartElement, _ *frame) {
	complete := w.nearest(func(open *frame) bool { return open.name == taskElement }).done

	w.item(func(bool, int) string {
		if complete {
			return "- [x] "
		}

		return "- [ ] "
	})
}

// row opens a table's row, a line of its own, opened now under the prefix
// of where the table is, so no list a cell holds indents it.
func row(w *walker, _ xml.StartElement, _ *frame) {
	w.block(gapLine)

	if w.cells == 0 {
		w.out.startWith(w.prefix(), gapLine)
	}
}

// cell opens a row's cell, after the separator where it is not the first.
func cell(w *walker, _ xml.StartElement, _ *frame) {
	owner := w.nearest(func(open *frame) bool { return open.name == "tr" })
	if owner.count > 0 {
		w.out.dropTrailing(cellBreak)
		w.out.write(cellSeparator, w.prefix())
	}

	owner.count++
	w.cells++
}

// closeCell closes a cell, dropping a break its last block left.
func closeCell(w *walker, _ frame) {
	w.out.dropTrailing(cellBreak)
	w.cells--
}

// quote opens a block quote, one deeper.
func quote(w *walker, _ xml.StartElement, _ *frame) {
	w.block(gapBlank)
	w.quotes++
}

// closeQuote closes a block quote.
func closeQuote(w *walker, _ frame) {
	w.quotes--
	w.block(gapBlank)
}

// timeElement writes the date a time element gives.
func timeElement(w *walker, start xml.StartElement, opened *frame) {
	w.writeInto(opened.outer, " "+attribute(start, "datetime"))
	opened.sink = sinkDrop
}

// emoticon writes the character an emoticon falls back to, where it names
// one.
func emoticon(w *walker, start xml.StartElement, opened *frame) {
	w.writeInto(opened.outer, " "+attribute(start, "emoji-fallback"))
	opened.sink = sinkDrop
}

// writeInto writes text where it is the page's, as into says.
func (w *walker) writeInto(into sink, text string) {
	if into == sinkText {
		w.write(text)
	}
}

// anchor opens a link, keeping where it points.
func anchor(_ *walker, start xml.StartElement, opened *frame) {
	opened.target = cut(attribute(start, "href"), shownLink)
}

// closeAnchor writes a link's address after its text, unless the text is
// the address.
func closeAnchor(w *walker, closed frame) {
	w.besideItsText(closed, closed.target)
}

// besideItsText writes address after the text written since closed opened,
// in parentheses, or alone where there is no text; nothing where the text is
// the address.
func (w *walker) besideItsText(closed frame, address string) {
	written, same := w.out.lineText(closed.markLine, closed.markAt)
	text := strings.TrimSpace(written)

	switch {
	case address == "" || text == address:
	case same && text == "":
		w.write(" " + address)
	default:
		w.write(" (" + address + ")")
	}
}

// linkBody opens the text a Confluence link is shown with, which goes
// where the link's own text would have.
func linkBody(w *walker, _ xml.StartElement, opened *frame) {
	opened.sink = w.nearest(func(open *frame) bool { return open.name == linkElement }).outer
}

// linkTarget keeps, on the innermost link or image, what a resource
// identifier names: a page's or a blog post's title, an attachment's file
// name, a space's key, a URL, or a user, whom Data Center names by an
// opaque key never shown.
func linkTarget(w *walker, start xml.StartElement, opened *frame) {
	opened.sink = sinkDrop

	owner := w.nearest(func(open *frame) bool { return open.name == linkElement || open.name == "ac:image" })

	switch nameOf(start.Name) {
	case "ri:attachment":
		owner.target = attribute(start, "filename")
	case "ri:url":
		owner.target, owner.url = cut(attribute(start, "value"), shownLink), true
	case "ri:user":
		owner.target = "[user]"
	case "ri:space":
		owner.target = attribute(start, "space-key")
	default:
		owner.target = attribute(start, "content-title")
	}
}

// closeLink writes a Confluence link: its body where it has one, with the
// URL beside it where it points at one, else what it points at.
func closeLink(w *walker, closed frame) {
	if closed.outer != sinkText {
		return
	}

	written, same := w.out.lineText(closed.markLine, closed.markAt)
	if same && strings.TrimSpace(written) == "" {
		w.write(" " + closed.target)

		return
	}

	if closed.url {
		w.besideItsText(closed, closed.target)
	}
}

// closeImage writes an image's marker, naming its file or address.
func closeImage(w *walker, closed frame) {
	if closed.outer != sinkText {
		return
	}

	if closed.target == "" {
		w.write(" [image]")

		return
	}

	w.write(" [image: " + closed.target + "]")
}
