// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

// Markup out of its place, in a cell, or where its text is no one's: each is
// read on, never stopping the page.

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jacob-delgado/workflow/internal/confluence"
)

func TestMarkupOutOfPlaceIsReadOn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		storage, want string
	}{
		"an item outside a list":       {storage: `<li>alone</li>`, want: "- alone"},
		"an empty cell outside a row":  {storage: `<td></td><p>after</p>`, want: "after"},
		"a task's body outside a task": {storage: `<ac:task-body>loose</ac:task-body>`, want: "- [ ] loose"},
		"a cell outside a row":         {storage: `<td><p>x</p></td><td>y</td>`, want: "xy"},
		"a cell inside other markup":   {storage: `<tr><span><td>a</td><td>b</td></span></tr>`, want: "a | b"},
		"a link's body outside a link": {storage: `<p>a<ac:link-body>hidden</ac:link-body>b</p>`, want: "ab"},
		"a target outside a link":      {storage: `<p>a<ri:page ri:content-title="T"/>b</p>`, want: "ab"},
		"a parameter outside a macro": {
			storage: `<p>a<ac:parameter ac:name="x">hidden</ac:parameter>b</p>`,
			want:    "ab",
		},
		"a plain body outside a macro": {
			storage: `<p>a<ac:plain-text-body>hidden</ac:plain-text-body>b</p>`,
			want:    "ab",
		},
		"a rich body outside a macro":    {storage: `<ac:rich-text-body><p>kept</p></ac:rich-text-body>`, want: "kept"},
		"a status outside a task":        {storage: `<p>a<ac:task-status>complete</ac:task-status>b</p>`, want: "ab"},
		"text past a stray close of all": {storage: `<p>in</p></workflow-storage>after`, want: "in\n\nafter"},
		"a task with two statuses": {
			storage: `<ac:task><ac:task-status>complete</ac:task-status>` +
				`<ac:task-status>incomplete</ac:task-status><ac:task-body>t</ac:task-body>` +
				`</ac:task>`,
			want: "- [ ] t",
		},
		"a heading in a cell": {
			storage: `<table><tr><td><h2>Title</h2>text</td></tr></table>`,
			want:    "Title; text",
		},
		"a break in a cell": {storage: `<table><tr><td>a<br/>b</td></tr></table>`, want: "a b"},
		"a paragraph in a second cell": {
			storage: `<table><tr><td>a</td><td><p>b</p></td></tr></table>`,
			want:    "a | b",
		},
		"a table in a cell": {
			storage: `<table><tr><td><table><tr><td>in</td></tr></table></td><td>b</td></tr></table>`,
			want:    "in | b",
		},
		"a link with no address": {storage: `<p><a>bare</a></p>`, want: "bare"},
		"a link's text over two lines": {
			storage: `<p><a href="https://example.com/u">one<br/>two</a></p>`,
			want:    "one\ntwo (https://example.com/u)",
		},
		"a link to a space": {
			storage: `<p><ac:link><ri:space ri:space-key="DOCS"/></ac:link></p>`,
			want:    "DOCS",
		},
		"a page link over two lines": {
			storage: `<p><ac:link><ri:page ri:content-title="T"/><ac:link-body>a<br/>b</ac:link-body>` +
				`</ac:link></p>`,
			want: "a\nb",
		},
		"an image naming nothing":  {storage: `<p><ac:image></ac:image></p>`, want: "[image]"},
		"a void element left open": {storage: `<p>a<hr>b<img src="x.png">c</p>`, want: "a\n\nbc"},
		"an empty time":            {storage: `<p><time/>b</p>`, want: "b"},
		"a macro's body shown twice": {
			storage: `<ac:structured-macro ac:name="tip"><ac:rich-text-body>a</ac:rich-text-body>` +
				`<ac:rich-text-body>b</ac:rich-text-body></ac:structured-macro>`,
			want: "[tip]\nab",
		},
		"a section's body alone": {
			storage: `<ac:structured-macro ac:name="section"><ac:rich-text-body><p>s</p>` +
				`</ac:rich-text-body></ac:structured-macro>`,
			want: "s",
		},
		"a bodyless note": {
			storage: `<p>x<ac:structured-macro ac:name="note">` +
				`<ac:parameter ac:name="title">T</ac:parameter></ac:structured-macro></p>`,
			want: "x [note: T]",
		},
		"a status with no title": {
			storage: `<p>State:<ac:structured-macro ac:name="status">` +
				`<ac:parameter ac:name="subtle">true</ac:parameter></ac:structured-macro></p>`,
			want: "State: [status]",
		},
		"a bodyless column": {storage: `<p>x<ac:structured-macro ac:name="column"/>y</p>`, want: "x y"},
		"a noformat macro": {
			storage: `<ac:structured-macro ac:name="noformat"><ac:plain-text-body>` +
				`<![CDATA[raw  text]]></ac:plain-text-body></ac:structured-macro>`,
			want: "```\nraw  text\n```",
		},
		"a carriage return":              {storage: "<p>a\r\nb</p>", want: "a b"},
		"noncharacters":                  {storage: "<p>a\ufffe\uffffb</p>", want: "a\ufffd\ufffdb"},
		"a capital X reference":          {storage: `<p>&#X41;</p>`, want: "A"},
		"a reference past the last rune": {storage: `<p>&#x110000;</p>`, want: "\ufffd"},
		"a reference past 32 bits":       {storage: `<p>&#4294967296;</p>`, want: "\ufffd"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			text, cut := confluence.Text(tt.storage)

			// Assert
			if text != tt.want || cut {
				t.Errorf("Text = %q, cut %t\nwant %q", text, cut, tt.want)
			}
		})
	}
}

func TestWhatIsNoOnesTextWritesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	storage := `<p>a<ac:placeholder><time datetime="2026-01-01"/><ac:emoticon ac:emoji-fallback="X"/>` +
		`<ac:link><ri:page ri:content-title="Hidden"/></ac:link><ac:image><ri:attachment ri:filename="h.png"/></ac:image>` +
		`<ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[hidden code]]></ac:plain-text-body>` +
		`</ac:structured-macro><ac:structured-macro ac:name="info"><ac:rich-text-body>hidden</ac:rich-text-body>` +
		`</ac:structured-macro><pre>hidden pre</pre></ac:placeholder>b</p>`

	// Act
	text, cut := confluence.Text(storage)

	// Assert
	if text != "ab" || cut {
		t.Errorf("Text = %q, cut %t; want ab, nothing of the placeholder", text, cut)
	}
}

func TestWhatAnEndTagClosesPastTheBoundIsNotWritten(t *testing.T) {
	t.Parallel()

	// Arrange
	image := `<ac:image><ri:attachment ri:filename="` + strings.Repeat("f", 400) + `"/>`
	storage := "<table><tr><td><ul><li>" + strings.Repeat("w", confluence.MaxText-300) + image + "</table>"

	// Act
	text, cut := confluence.Text(storage)

	// Assert
	if !cut || utf8.RuneCountInString(text) > confluence.MaxText+len(cutPastBound)+2 {
		t.Errorf("Text is %d characters, cut %t; want it held to the bound", utf8.RuneCountInString(text), cut)
	}
}
