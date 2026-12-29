// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The ports an address names by naming none.
const (
	httpsPort = "443"
	httpPort  = "80"
)

// Errors naming a page is refused with. Neither quotes what was given.
var (
	// ErrNotAPageLink is neither a page's id nor a link to a page workflow
	// reads.
	ErrNotAPageLink = errors.New("not a page's id or a link to one: give its id, or a link of the form " +
		".../pages/viewpage.action?pageId=ID, .../spaces/KEY/pages/ID/... or .../display/KEY/Title")
	// ErrBlogPostLink is a link to a blog post, which workflow does not
	// read; it is returned wrapped with ErrNotAPageLink.
	ErrBlogPostLink = errors.New("a link to a blog post, which workflow does not read")
	// ErrOtherHost is a link to another host than confluence.base_url's, or
	// to it by another scheme or port: one no token is sent to.
	ErrOtherHost = errors.New("the link is not on confluence.base_url's host")
)

// spaceKey matches a space's key: a global space's letters and digits, or a
// personal space's ~ and its owner's name.
var spaceKey = regexp.MustCompile(`^[A-Za-z0-9_~-]+$`)

// PageRef names a page: by its id, or by its space and its title.
type PageRef struct {
	ID    PageID
	Space SpaceKey
	Title string
}

// Reference is the page given names, against the Confluence at base: its
// id, as digits, or a link to it on base's scheme, host and port, under
// base's path, of one of three forms: .../pages/viewpage.action?pageId=ID
// (or ?spaceKey=KEY&title=Title), .../spaces/KEY/pages/ID/..., or
// .../display/KEY/Title. The link is never fetched: only an id, or a space
// and a title, is taken from it.
func Reference(base, given string) (PageRef, error) {
	given = strings.TrimSpace(given)
	if given != "" && strings.Trim(given, "0123456789") == "" {
		id, err := pageID(given)

		return PageRef{ID: id}, err
	}

	if base == "" {
		return PageRef{}, ErrNotConfigured
	}

	configured, err := url.Parse(base)
	if err != nil {
		return PageRef{}, ErrBadAddress
	}

	link, err := url.Parse(given)
	if err != nil || link.Scheme == "" {
		return PageRef{}, ErrNotAPageLink
	}

	rest, err := under(configured, link)
	if err != nil {
		return PageRef{}, err
	}

	return pageOf(rest, link.Query())
}

// Within reports link a link on base's scheme, host and port, under base's
// path, carrying no login: one whose page, whatever form the link takes, is
// on the Confluence at base, so an id given beside it names a page there.
func Within(base, link string) bool {
	configured, err := url.Parse(base)
	if err != nil {
		return false
	}

	parsed, err := url.Parse(strings.TrimSpace(link))
	if err != nil || parsed.Scheme == "" {
		return false
	}

	_, err = under(configured, parsed)

	return err == nil
}

// pageID is the id digits give, its leading zeros dropped, refused past
// int63.
func pageID(digits string) (PageID, error) {
	number, err := strconv.ParseUint(digits, 10, 63)
	if err != nil {
		return "", ErrNotAPageLink
	}

	return PageID(strconv.FormatUint(number, 10)), nil
}

// under is link's path past configured's, by its escaped segments, refused
// where link is on another origin, carries a login, or lies outside it.
func under(configured, link *url.URL) ([]string, error) {
	if !sameOrigin(configured, link) {
		return nil, ErrOtherHost
	}

	if link.User != nil {
		return nil, ErrNotAPageLink
	}

	prefix := segments(configured.EscapedPath())
	path := segments(link.EscapedPath())

	if len(path) < len(prefix) || !equalSegments(path[:len(prefix)], prefix) {
		return nil, ErrNotAPageLink
	}

	return path[len(prefix):], nil
}

// sameOrigin reports link on configured's scheme, host and port, the host
// read whatever its case and a trailing dot, a port left out read as its
// scheme's.
func sameOrigin(configured, link *url.URL) bool {
	return strings.EqualFold(configured.Scheme, link.Scheme) && hostOf(configured) == hostOf(link) &&
		portOf(configured) == portOf(link)
}

// hostOf is address's host, in lowercase, without a trailing dot.
func hostOf(address *url.URL) string {
	return strings.TrimSuffix(strings.ToLower(address.Hostname()), ".")
}

// portOf is address's port, its scheme's where it names none.
func portOf(address *url.URL) string {
	if port := address.Port(); port != "" {
		return port
	}

	if strings.EqualFold(address.Scheme, "http") {
		return httpPort
	}

	return httpsPort
}

// segments is an escaped path's segments, empty ones dropped.
func segments(path string) []string {
	return strings.FieldsFunc(path, func(character rune) bool { return character == '/' })
}

// equalSegments reports a and b the same segments, each as written.
func equalSegments(a, b []string) bool {
	return strings.Join(a, "/") == strings.Join(b, "/")
}

// pageOf is the page the path past the configured address, and the link's
// query, name.
func pageOf(rest []string, query url.Values) (PageRef, error) {
	switch {
	case len(rest) == 2 && rest[0] == "pages" && rest[1] == "viewpage.action":
		return viewPage(query)
	case len(rest) >= 4 && rest[0] == "spaces" && rest[2] == "pages":
		id, err := pageID(rest[3])

		return PageRef{ID: id}, err
	case len(rest) >= 3 && rest[0] == "display":
		return displayed(rest[1:])
	default:
		return PageRef{}, ErrNotAPageLink
	}
}

// The segments of a display link past /display/: a page's, its space's key
// and its title, and a blog post's, which name the day it was posted
// between them.
const (
	pageSegments = 2
	blogSegments = 5
)

// displayed is the page a display link's segments past /display/ name: a
// space's key and a page's title. A blog post's, its space's key, the day
// it was posted and its title, is refused naming it.
func displayed(segments []string) (PageRef, error) {
	switch {
	case len(segments) == pageSegments:
		return titled(segments[0], segments[1])
	case len(segments) == blogSegments && dated(segments[1:4]):
		return PageRef{}, fmt.Errorf("%w: %w", ErrBlogPostLink, ErrNotAPageLink)
	default:
		return PageRef{}, ErrNotAPageLink
	}
}

// dated reports segments a year, a month and a day, as a blog post's
// display link names the day it was posted.
func dated(segments []string) bool {
	_, err := time.Parse("2006/01/02", strings.Join(segments, "/"))

	return err == nil
}

// viewPage is the page a viewpage.action link's query names: by its one
// pageId, or by its one spaceKey and title.
func viewPage(query url.Values) (PageRef, error) {
	if ids := query["pageId"]; len(ids) == 1 {
		id, err := pageID(ids[0])

		return PageRef{ID: id}, err
	}

	if len(query["pageId"]) > 0 || len(query["spaceKey"]) != 1 || len(query["title"]) != 1 {
		return PageRef{}, ErrNotAPageLink
	}

	return named(query.Get("spaceKey"), query.Get("title"))
}

// titled is the page a display link's escaped space and title segments
// name, a + in the title a space, as Confluence writes one.
func titled(space, title string) (PageRef, error) {
	key, keyErr := url.PathUnescape(space)
	unescaped, titleErr := url.PathUnescape(strings.ReplaceAll(title, "+", " "))

	if keyErr != nil || titleErr != nil {
		return PageRef{}, ErrNotAPageLink
	}

	return named(key, unescaped)
}

// named is the page titled title in the space keyed, refused where the key
// is no space's or the title is blank.
func named(key, title string) (PageRef, error) {
	if !spaceKey.MatchString(key) || strings.TrimSpace(title) == "" {
		return PageRef{}, ErrNotAPageLink
	}

	return PageRef{Space: SpaceKey(key), Title: title}, nil
}
