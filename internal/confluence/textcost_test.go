// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

// What reading a page costs: anyone who can edit a page can shape it, so no
// shape, however long or deep, costs more than its length.

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jacob-delgado/workflow/internal/confluence"
)

// shapedPage is how long each shaped page is: a quarter of the most of a
// page's answer the client reads, long enough that a cost growing with the
// square of the page's length is dozens of times a plain page's, and short
// enough to read quickly under the race detector.
const shapedPage = 2 << 20

// costRatio bounds how many times as long a shaped page may take as a plain
// page of flat elements as long, which leaves room for a busy machine.
const costRatio = 4

// filled is open, then unit repeated until the page is shapedPage long,
// then closing.
func filled(open, unit, closing string) string {
	return open + strings.Repeat(unit, (shapedPage-len(open)-len(closing))/len(unit)) + closing
}

// costOf is how long reading storage takes.
func costOf(storage string) time.Duration {
	began := time.Now()

	confluence.Text(storage)

	return time.Since(began)
}

func TestAPageOfAnyShapeCostsNoMoreThanItsLength(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"end tags matching nothing under open elements": strings.Repeat("<a>", shapedPage/6) +
			strings.Repeat("</b>", shapedPage/8),
		"elements nested as deep as the page goes": filled("", "<a>", ""),
		"a paragraph of short bold runs":           filled("<p>", "<strong>a</strong>", "</p>"),
		"a row of short cells":                     filled("<table><tr>", "<td>a</td>", "</tr></table>"),
		"a row of cells each ending a block":       filled("<table><tr>", "<td><p>a</p></td>", "</tr></table>"),
		"a paragraph of short links":               filled("<p>", `<a href="x">a</a>`, "</p>"),
		"a macro's title of short bold runs": filled(`<ac:structured-macro ac:name="info">`+
			`<ac:parameter ac:name="title">`, "<b>aaaa</b>", "</ac:parameter></ac:structured-macro>"),
		"a macro's title split by comments": filled(`<ac:structured-macro ac:name="info">`+
			`<ac:parameter ac:name="title">`, "aaaa<!---->", "</ac:parameter></ac:structured-macro>"),
	}

	plain := filled("", "<a></a>", "")

	for name, storage := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			baseline := costOf(plain)
			began := time.Now()

			// Act
			confluence.Text(storage)

			// Assert
			if took := time.Since(began); took > costRatio*baseline {
				t.Errorf("Text took %v, want at most %d times the %v a plain page as long takes",
					took, costRatio, baseline)
			}
		})
	}
}

func TestAMacrosLongTitleIsShownCut(t *testing.T) {
	t.Parallel()

	// Arrange
	storage := `<ac:structured-macro ac:name="info"><ac:parameter ac:name="title">` +
		"x" + strings.Repeat("é", 5000) + `</ac:parameter><ac:rich-text-body><p>body</p></ac:rich-text-body>` +
		`</ac:structured-macro>`

	// Act
	text, _ := confluence.Text(storage)

	// Assert
	marker, _, _ := strings.Cut(text, "\n")
	if len(marker) > 1100 || !utf8.ValidString(marker) || !strings.HasPrefix(marker, "[info: xéé") ||
		!strings.HasSuffix(text, "body") {
		t.Errorf("Text = %.80q…, its marker %d bytes; want the title cut short, then the body",
			text, len(marker))
	}
}

func TestTextPastTheDeepestKeptElementIsStillRead(t *testing.T) {
	t.Parallel()

	// Arrange
	storage := strings.Repeat("<div>", 500) + "<p>deep</p><br/>text" + strings.Repeat("</div>", 500) +
		"<p>after</p>"

	// Act
	text, cut := confluence.Text(storage)

	// Assert
	if cut || !strings.Contains(text, "deep") || !strings.Contains(text, "text") ||
		!strings.HasSuffix(text, "\n\nafter") {
		t.Errorf("Text = %q, cut %t; want the deep text, then what follows the nesting", text, cut)
	}
}
