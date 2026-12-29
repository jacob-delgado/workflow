// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

import (
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jacob-delgado/workflow/internal/confluence"
)

// The lines a cut page's text ends with.
const (
	cutPastBound = "[cut: the page goes on past 100000 characters]"
	cutUnread    = "[cut: the rest of the page's markup could not be read]"
)

func TestEachElementIsWrittenAsPlainText(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		storage, want string
	}{
		"headings and paragraphs": {
			storage: `<h1>Deploy</h1><p>Run   it
			now.</p><h3>Steps</h3><p>One <strong>bold</strong> word.</p>`,
			want: "# Deploy\n\nRun it now.\n\n### Steps\n\nOne bold word.",
		},
		"lists, indented by depth": {
			storage: `<ul><li>one<ul><li>inner</li></ul></li><li><p>two</p></li></ul><ol><li>first</li><li>second</li></ol>`,
			want:    "- one\n  - inner\n- two\n\n1. first\n2. second",
		},
		"a task list": {
			storage: `<ac:task-list><ac:task><ac:task-id>17</ac:task-id><ac:task-status>complete</ac:task-status>` +
				`<ac:task-body>ship it</ac:task-body></ac:task><ac:task><ac:task-id>18</ac:task-id>` +
				`<ac:task-status>incomplete</ac:task-status><ac:task-body>tell them</ac:task-body></ac:task></ac:task-list>`,
			want: "- [x] ship it\n- [ ] tell them",
		},
		"a table, a line a row": {
			storage: `<table><tbody><tr><th>Env</th><th>Host</th></tr><tr><td>prod</td><td>a | b</td></tr></tbody></table>`,
			want:    "Env | Host\nprod | a \\| b",
		},
		"a cell holding a list and code": {
			storage: `<table><tr><td><ul><li>one</li><li>two</li></ul></td><td><ac:structured-macro ac:name="code">` +
				`<ac:plain-text-body><![CDATA[make
deploy]]></ac:plain-text-body></ac:structured-macro></td></tr></table>`,
			want: "- one; - two | make deploy",
		},
		"a link, its text and its address": {
			storage: `<p>See <a href="https://example.com/docs">the docs</a>, or ` +
				`<a href="https://example.com/x">https://example.com/x</a>.</p>`,
			want: "See the docs (https://example.com/docs), or https://example.com/x.",
		},
		"a link to a page, its title": {
			storage: `<p>Read <ac:link><ri:page ri:content-title="Runbook" ri:space-key="DOCS"/></ac:link> first.</p>`,
			want:    "Read Runbook first.",
		},
		"a link with a body of its own": {
			storage: `<p><ac:link><ri:page ri:content-title="Runbook"/><ac:plain-text-link-body><![CDATA[the runbook]]>` +
				`</ac:plain-text-link-body></ac:link></p>`,
			want: "the runbook",
		},
		"a link to a URL with a body": {
			storage: `<p><ac:link><ri:url ri:value="https://example.com/status"/>` +
				`<ac:link-body>status</ac:link-body></ac:link></p>`,
			want: "status (https://example.com/status)",
		},
		"a link to a user, never the key": {
			storage: `<p>Ask <ac:link><ri:user ri:userkey="8a7f80828f2c1b2a018f2c1b2b1a0000"/></ac:link>.</p>`,
			want:    "Ask [user].",
		},
		"a code macro, its body in a fence": {
			storage: `<ac:structured-macro ac:name="code" ac:schema-version="1"><ac:parameter ac:name="language">bash` +
				`</ac:parameter><ac:plain-text-body><![CDATA[make deploy
  --env prod]]></ac:plain-text-body></ac:structured-macro>`,
			want: "```bash\nmake deploy\n  --env prod\n```",
		},
		"a note, its body under a marker": {
			storage: `<ac:structured-macro ac:name="info"><ac:parameter ac:name="title">Heads up</ac:parameter>` +
				`<ac:rich-text-body><p>Not on Fridays.</p></ac:rich-text-body></ac:structured-macro><p>After.</p>`,
			want: "[info: Heads up]\nNot on Fridays.\n\nAfter.",
		},
		"an image, a marker": {
			storage: `<p><ac:image ac:height="250"><ri:attachment ri:filename="arch.png"/></ac:image></p>` +
				`<p><ac:image><ri:url ri:value="https://example.com/a.png"/></ac:image></p>`,
			want: "[image: arch.png]\n\n[image: https://example.com/a.png]",
		},
		"an unknown macro, a marker": {
			storage: `<p>Contents:</p><ac:structured-macro ac:name="toc"><ac:parameter ac:name="maxLevel">2</ac:parameter>` +
				`</ac:structured-macro>`,
			want: "Contents:\n\n[macro: toc]",
		},
		"an unknown macro's body, under its marker": {
			storage: `<ac:structured-macro ac:name="details"><ac:rich-text-body><p>kept</p></ac:rich-text-body>` +
				`</ac:structured-macro>`,
			want: "[macro: details]\nkept",
		},
		"an unknown macro's plain body, dropped": {
			storage: `<ac:structured-macro ac:name="html"><ac:plain-text-body><![CDATA[<script>x()</script>]]>` +
				`</ac:plain-text-body></ac:structured-macro>`,
			want: "[macro: html]",
		},
		"a status, its title": {
			storage: `<p>State: <ac:structured-macro ac:name="status"><ac:parameter ac:name="title">DONE</ac:parameter>` +
				`<ac:parameter ac:name="subtle">true</ac:parameter></ac:structured-macro></p>`,
			want: "State: [DONE]",
		},
		"layouts, their bodies alone": {
			storage: `<ac:layout><ac:layout-section ac:type="two_equal"><ac:layout-cell><p>left</p></ac:layout-cell>` +
				`<ac:layout-cell><p>right</p></ac:layout-cell></ac:layout-section></ac:layout>`,
			want: "left\n\nright",
		},
		"entities, decoded": {
			storage: `<p>&eacute;t&eacute; &amp; bar&nbsp;baz &check; AT&T &#169;</p>`,
			want:    "été & bar baz &check; AT&T ©",
		},
		"unclosed tags": {
			storage: `<p>one<br>two<p>three`,
			want:    "one\ntwo\n\nthree",
		},
		"a quote": {
			storage: `<blockquote><p>quoted</p></blockquote><p>not</p>`,
			want:    "> quoted\n\nnot",
		},
		"a pre": {
			storage: `<pre>  two spaces
kept</pre>`,
			want: "```\n  two spaces\nkept\n```",
		},
		"an emoticon and a time": {
			storage: `<p>Due <time datetime="2026-12-31"/> <ac:emoticon ac:name="tick" ac:emoji-fallback="✅"/></p>`,
			want:    "Due 2026-12-31 ✅",
		},
		"comments, directives and placeholders": {
			storage: `<!-- hidden --><?php echo 1; ?><p>shown<ac:placeholder>type here</ac:placeholder></p>`,
			want:    "shown",
		},
		"a declared namespace, read by its prefix": {
			storage: `<ac:link xmlns:ac="http://atlassian.com/content" xmlns:ri="http://atlassian.com/resource/identifier">` +
				`<ri:page ri:content-title="Runbook"/></ac:link>`,
			want: "Runbook",
		},
		"a prefix in capitals": {
			storage: `<AC:LINK><RI:PAGE RI:CONTENT-TITLE="Runbook"/></AC:LINK>`,
			want:    "Runbook",
		},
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

func TestParametersAndIdentifiersNeverReachTheText(t *testing.T) {
	t.Parallel()

	// Arrange
	storage := `<ac:structured-macro ac:name="panel"><ac:parameter ac:name="borderColor">hidden-border</ac:parameter>` +
		`<ac:rich-text-body><p>body</p></ac:rich-text-body></ac:structured-macro>` +
		`<ac:task-list><ac:task><ac:task-id>99121</ac:task-id><ac:task-status>incomplete</ac:task-status>` +
		`<ac:task-body>do</ac:task-body></ac:task></ac:task-list><script>alert(1)</script>`

	// Act
	text, _ := confluence.Text(storage)

	// Assert
	for _, hidden := range []string{"hidden-border", "99121", "incomplete", "alert"} {
		if strings.Contains(text, hidden) {
			t.Errorf("Text = %q, want no %q in it", text, hidden)
		}
	}
}

func TestAControlCharacterReferenceDoesNotEndThePage(t *testing.T) {
	t.Parallel()

	// Act
	text, cut := confluence.Text(`<p>a&#x1b;[31mb&#0;c&#xD800;</p><p>after</p>`)

	// Assert
	if cut || !strings.Contains(text, "after") || strings.ContainsRune(text, 0x1b) || strings.ContainsRune(text, 0) {
		t.Errorf("Text = %q, cut %t; want the page read on, no control in it", text, cut)
	}
}

func TestAStrayLessThanDoesNotLoseThePage(t *testing.T) {
	t.Parallel()

	// Act
	text, cut := confluence.Text(`<p>a < b and c<3</p><p>after</p>`)

	// Assert
	if cut || text != "a < b and c<3\n\nafter" {
		t.Errorf("Text = %q, cut %t; want the less-than signs kept and the page read on", text, cut)
	}
}

func TestInvalidUTF8DoesNotEndThePage(t *testing.T) {
	t.Parallel()

	// Act
	text, cut := confluence.Text("<p>a\xff\xfeb\x01c</p><p>after</p>")

	// Assert
	if cut || !strings.Contains(text, "after") || !utf8.ValidString(text) {
		t.Errorf("Text = %q, cut %t; want the page read on as valid UTF-8", text, cut)
	}
}

func TestMarkupThatCannotBeReadIsCutAndSaysSo(t *testing.T) {
	t.Parallel()

	// Act
	text, cut := confluence.Text(`<p>read</p><p title="never closed`)

	// Assert
	if !cut || text != "read\n\n"+cutUnread {
		t.Errorf("Text = %q, cut %t; want what was read, then %q", text, cut, cutUnread)
	}
}

func TestTheTextIsCutAtTheBoundAndSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	storage := strings.Repeat("<p>"+strings.Repeat("word ", 200)+"</p>", 200)

	// Act
	text, cut := confluence.Text(storage)

	// Assert
	if !cut || !strings.HasSuffix(text, "\n\n"+cutPastBound) ||
		utf8.RuneCountInString(text) > confluence.MaxText+len(cutPastBound)+2 {
		t.Errorf("Text is %d characters, cut %t, ending %q; want it cut at the bound, saying so",
			utf8.RuneCountInString(text), cut, text[max(len(text)-80, 0):])
	}
}

func TestTenThousandNestedListsAreBoundedNotRecursed(t *testing.T) {
	t.Parallel()

	// Arrange
	storage := strings.Repeat("<ul><li>deeper", 10000) + strings.Repeat("</li></ul>", 10000)
	// A wall-clock bound fails on a busy machine or under the race detector,
	// so the nesting is measured against a flat page as long.
	baseline := costOf(strings.Repeat("<a></a>", len(storage)/len("<a></a>")))
	began := time.Now()

	// Act
	text, _ := confluence.Text(storage)

	// Assert
	lines := strings.Split(text, "\n")

	if took := time.Since(began); took > costRatio*baseline {
		t.Errorf("Text took %v, want at most %d times the %v a flat page as long takes", took, costRatio, baseline)
	}

	if last := lines[len(lines)-1]; len(last)-len(strings.TrimLeft(last, " ")) > 2*8 {
		t.Errorf("the deepest item is indented %q, want at most eight levels", last)
	}
}

func TestADoctypesEntitiesAreNeverExpanded(t *testing.T) {
	t.Parallel()

	// Arrange
	storage := `<!DOCTYPE lolz [<!ENTITY lol "lol"><!ENTITY lol2 "&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;">` +
		`<!ENTITY lol3 "&lol2;&lol2;&lol2;&lol2;&lol2;&lol2;&lol2;&lol2;">]><p>&lol3;</p>`

	// Act
	text, _ := confluence.Text(storage)

	// Assert
	if strings.Contains(text, "lollol") {
		t.Errorf("Text = %q, want the entity left as written", text)
	}
}

func TestControlCharactersNeverReachTheText(t *testing.T) {
	t.Parallel()

	// Act
	text, _ := confluence.Text("<p>a\x1b]52;c;eA==\x07b\u202ec\u0085d</p>")

	// Assert
	if !clean(text) {
		t.Errorf("Text = %q, want no control character but newline and tab", text)
	}
}

func FuzzText(f *testing.F) {
	for _, seed := range []string{
		`<p>a</p>`, `<ul><li>x<ul><li>y`, `<table><tr><td>a|b</td></tr></table>`, `<p>&#x1b;&#0;&lt;`,
		`<ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[x]]></ac:plain-text-body>`,
		"<p>\xff</p>", `<a href="x">`, `</workflow-storage><p>after</p>`, `<p title="`, `<<<>>>`,
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, storage string) {
		// Act
		text, cut := confluence.Text(storage)

		// Assert
		if !utf8.ValidString(text) || !clean(text) || utf8.RuneCountInString(text) > confluence.MaxText+len(cutUnread)+2 {
			t.Errorf("Text(%q) = %q, cut %t: want valid, clean and bounded text", storage, text, cut)
		}

		if cut != (strings.HasSuffix(text, cutPastBound) || strings.HasSuffix(text, cutUnread)) {
			t.Errorf("Text(%q) = %q, cut %t: want cut exactly when it says so", storage, text, cut)
		}
	})
}

// clean reports text holding no control character but a newline or a tab.
func clean(text string) bool {
	for _, character := range text {
		if character != '\n' && character != '\t' && (unicode.IsControl(character) ||
			character >= 0x202a && character <= 0x202e) {
			return false
		}
	}

	return true
}
