// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/confluence"
)

func TestAPageIsNamedByItsIDOrALinkToIt(t *testing.T) {
	t.Parallel()

	byID := func(id confluence.PageID) confluence.PageRef { return confluence.PageRef{ID: id} }
	byTitle := func(space confluence.SpaceKey, title string) confluence.PageRef {
		return confluence.PageRef{Space: space, Title: title}
	}

	const view = wikiBase + "/pages/viewpage.action?"

	cases := map[string]struct {
		given string
		want  confluence.PageRef
	}{
		"digits":                 {given: " 98305 ", want: byID("98305")},
		"digits, leading zeros":  {given: "00098305", want: byID("98305")},
		"viewpage.action":        {given: view + "pageId=98305", want: byID("98305")},
		"a spaces link":          {given: wikiBase + "/spaces/DOCS/pages/98305/Deploy+runbook", want: byID("98305")},
		"a spaces link, bare":    {given: wikiBase + "/spaces/DOCS/pages/98305", want: byID("98305")},
		"a display link":         {given: wikiBase + "/display/DOCS/Deploy+runbook", want: byTitle(docsSpace, runbook)},
		"a personal space":       {given: wikiBase + "/display/~ana/Notes", want: byTitle("~ana", "Notes")},
		"an escaped plus, kept":  {given: wikiBase + "/display/DOCS/C%2B%2B+tips", want: byTitle(docsSpace, "C++ tips")},
		"an escaped slash, kept": {given: wikiBase + "/display/DOCS/In%2FOut", want: byTitle(docsSpace, "In/Out")},
		"viewpage by space and title": {
			given: view + "spaceKey=DOCS&title=Odd+%26+awkward", want: byTitle(docsSpace, "Odd & awkward"),
		},
		"the host in capitals": {
			given: "https://WIKI.Example.COM./confluence/pages/viewpage.action?pageId=7", want: byID("7"),
		},
		"the https port named": {
			given: "https://wiki.example.com:443/confluence/pages/viewpage.action?pageId=7", want: byID("7"),
		},
		"a fragment":             {given: wikiBase + "/display/DOCS/Runbook#Steps", want: byTitle(docsSpace, "Runbook")},
		"a path and query added": {given: view + "pageId=5&x=/../admin", want: byID("5")},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			ref, err := confluence.Reference(wikiBase+"/", tt.given)

			// Assert
			if err != nil || ref != tt.want {
				t.Errorf("Reference(%q) = %+v, %v; want %+v", tt.given, ref, err, tt.want)
			}
		})
	}
}

func TestALinkOnAnotherHostIsRefused(t *testing.T) {
	t.Parallel()

	for name, given := range map[string]string{
		"another host":          "https://evil.example/confluence/pages/viewpage.action?pageId=1",
		"a host ending like it": "https://wiki.example.com.evil.example/confluence/pages/viewpage.action?pageId=1",
		"another port":          "https://wiki.example.com:8443/confluence/pages/viewpage.action?pageId=1",
		"http to an https base": "http://wiki.example.com/confluence/pages/viewpage.action?pageId=1",
		"a login before it":     "https://wiki.example.com@evil.example/confluence/pages/viewpage.action?pageId=1",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := confluence.Reference(wikiBase, given)

			// Assert
			if !errors.Is(err, confluence.ErrOtherHost) || strings.Contains(err.Error(), "evil") {
				t.Errorf("Reference(%q) = %v, want ErrOtherHost naming no host", given, err)
			}
		})
	}
}

func TestALinkThatNamesNoPageIsRefusedNamingWhatIsTaken(t *testing.T) {
	t.Parallel()

	for name, given := range map[string]string{
		"a tiny link":                  wikiBase + "/x/AYAB",
		"outside the context path":     "https://wiki.example.com/confluence-evil/pages/viewpage.action?pageId=1",
		"above the context path":       "https://wiki.example.com/pages/viewpage.action?pageId=1",
		"two page ids":                 wikiBase + "/pages/viewpage.action?pageId=1&pageId=2",
		"a page id past int63":         wikiBase + "/pages/viewpage.action?pageId=9999999999999999999",
		"digits past int63":            "9999999999999999999",
		"a page id that is no number":  wikiBase + "/spaces/DOCS/pages/abc",
		"a space key with a quote":     wikiBase + "/display/DO%22CS/Runbook",
		"an empty title":               wikiBase + "/display/DOCS/",
		"neither id nor link":          runbook,
		"a viewpage with nothing":      wikiBase + "/pages/viewpage.action",
		"a login on the same host":     "https://ana:sekret@wiki.example.com/confluence/pages/viewpage.action?pageId=1",
		"a link with no host":          "https:///confluence/pages/viewpage.action?pageId=1",
		"a display link with no title": wikiBase + "/display/DOCS",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := confluence.Reference(wikiBase, given)

			// Assert
			if !errors.Is(err, confluence.ErrNotAPageLink) && !errors.Is(err, confluence.ErrOtherHost) {
				t.Errorf("Reference(%q) = %v, want it refused", given, err)
			}

			if err != nil && strings.Contains(err.Error(), "sekret") {
				t.Errorf("Reference(%q) = %v, quoting the login", given, err)
			}
		})
	}
}

func TestARefusedLinkSaysWhatIsTaken(t *testing.T) {
	t.Parallel()

	// Act
	_, err := confluence.Reference(wikiBase, wikiBase+"/x/AYAB")

	// Assert
	if !errors.Is(err, confluence.ErrNotAPageLink) || !strings.Contains(err.Error(), "viewpage.action?pageId=") {
		t.Errorf("Reference = %v, want ErrNotAPageLink saying which links are taken", err)
	}
}

func TestAReferenceWithNoConfluenceIsNotConfigured(t *testing.T) {
	t.Parallel()

	// Act
	_, err := confluence.Reference("", wikiBase+"/display/DOCS/Runbook")

	// Assert
	if !errors.Is(err, confluence.ErrNotConfigured) {
		t.Errorf("Reference = %v, want ErrNotConfigured", err)
	}
}

func FuzzReference(f *testing.F) {
	for _, seed := range []string{
		"98305", wikiBase + "/display/DOCS/Runbook", wikiBase + "/pages/viewpage.action?pageId=1",
		"https://evil.example/confluence/display/DOCS/x", "//wiki.example.com/confluence/display/DOCS/x", "%",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, given string) {
		// Act
		ref, err := confluence.Reference(wikiBase, given)

		// Assert
		parsed, parseErr := url.Parse(strings.TrimSpace(given))
		if err == nil && parseErr == nil && parsed.Host != "" &&
			strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".") != "wiki.example.com" {
			t.Errorf("Reference(%q) = %+v, a link on another host taken", given, ref)
		}
	})
}

func TestMoreLinksThatNameNoPage(t *testing.T) {
	t.Parallel()

	for name, given := range map[string]string{
		"nothing":                  "",
		"the host's root":          "https://wiki.example.com/",
		"another action":           wikiBase + "/pages/editpage.action?pageId=1",
		"a space's blog":           wikiBase + "/spaces/DOCS/blog/1",
		"three other segments":     wikiBase + "/foo/bar/baz",
		"a viewpage with a space":  wikiBase + "/pages/viewpage.action?spaceKey=DOCS",
		"a blank title":            wikiBase + "/display/DOCS/+",
		"six other segments":       wikiBase + "/foo/DOCS/2026/11/02/x",
		"a display link six deep":  wikiBase + "/display/DOCS/a/b/c/d",
		"a display link four deep": wikiBase + "/display/DOCS/a/b",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := confluence.Reference(wikiBase, given)

			// Assert
			if !errors.Is(err, confluence.ErrNotAPageLink) {
				t.Errorf("Reference(%q) = %v, want ErrNotAPageLink", given, err)
			}
		})
	}
}

func TestWithinIsALinkUnderTheConfiguredAddress(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		base, link string
		want       bool
	}{
		"a page link":                  {base: wikiBase, link: wikiBase + "/pages/viewpage.action?pageId=1", want: true},
		"a tiny link":                  {base: wikiBase, link: wikiBase + "/x/AYAB", want: true},
		"another host":                 {base: wikiBase, link: "https://evil.example/confluence/x/AYAB"},
		"outside the context path":     {base: wikiBase, link: "https://wiki.example.com/pages/viewpage.action?pageId=1"},
		"a link with no scheme":        {base: wikiBase, link: "wiki.example.com/confluence/x/AYAB"},
		"a link that cannot be parsed": {base: wikiBase, link: "https://wiki.example.com/confluence/%zz"},
		"an address that cannot be parsed": {
			base: "https://wiki.example.com/%zz", link: wikiBase + "/x/AYAB",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := confluence.Within(tt.base, tt.link); got != tt.want {
				t.Errorf("Within(%q, %q) = %t, want %t", tt.base, tt.link, got, tt.want)
			}
		})
	}
}

func TestABlogPostsDisplayLinkIsRefusedNamingIt(t *testing.T) {
	t.Parallel()

	// Act
	_, err := confluence.Reference(wikiBase, wikiBase+"/display/DOCS/2026/11/02/We+moved")

	// Assert
	if !errors.Is(err, confluence.ErrBlogPostLink) || !errors.Is(err, confluence.ErrNotAPageLink) {
		t.Errorf("Reference = %v, want ErrBlogPostLink, a kind of ErrNotAPageLink", err)
	}
}

func TestALinkToAConfluenceOverHTTPHereIsTaken(t *testing.T) {
	t.Parallel()

	// Act
	ref, err := confluence.Reference("http://127.0.0.1:8090", "http://127.0.0.1:8090/pages/viewpage.action?pageId=3")

	// Assert
	if err != nil || ref.ID != "3" {
		t.Errorf("Reference = %+v, %v; want page 3", ref, err)
	}
}

func TestPortEightyIsHTTPsOwn(t *testing.T) {
	t.Parallel()

	// Act
	ref, err := confluence.Reference("http://localhost", "http://localhost:80/pages/viewpage.action?pageId=4")

	// Assert
	if err != nil || ref.ID != "4" {
		t.Errorf("Reference = %+v, %v; want page 4", ref, err)
	}
}

func TestAReferenceAgainstAnAddressThatCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()

	// Act
	_, err := confluence.Reference("https://wiki.example.com/%zz", wikiBase+"/display/DOCS/Runbook")

	// Assert
	if !errors.Is(err, confluence.ErrBadAddress) {
		t.Errorf("Reference = %v, want ErrBadAddress", err)
	}
}
