// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// contentPath is Confluence's content, a piece of which is asked by its id
// under it, and pages by their space and title at it.
const contentPath = "/rest/api/content"

// Errors reading a page is refused with.
var (
	// ErrNotAPageID is an id that is no number Confluence could know a page
	// by, refused before anything is sent.
	ErrNotAPageID = errors.New("a page's id is a number")
	// ErrNotAPage is content that is neither a page nor a blog post: an
	// attachment or a comment.
	ErrNotAPage = errors.New("that content is not a page or a blog post")
	// ErrNoSuchPage is no page of the title asked in the space asked.
	ErrNoSuchPage = errors.New("no page of that title in that space, or none the token can see")
	// ErrAmbiguousTitle is more than one page of the title asked.
	ErrAmbiguousTitle = errors.New("more than one page has that title in that space")
	// ErrNotAWebPath is a path Confluence gave that is no path under its
	// address, as one naming another host would be.
	ErrNotAWebPath = errors.New("not a path under confluence.base_url")
)

// Page is a page or a blog post, as Hit describes one, with its text, and
// whether that was cut. The text is other people's, neutralized of control
// characters but drawn by each surface as untrusted.
type Page struct {
	ID        PageID
	Kind      Kind
	Title     string
	Space     SpaceKey
	SpaceName string
	WebPath   string
	Version   int
	When      time.Time
	Text      string
	Cut       bool
}

// Page reads the page or blog post id names, its storage format given as
// text, refusing an id that is no number before anything is sent and
// content that is neither.
func (c Client) Page(ctx context.Context, id PageID) (Page, error) {
	number, err := strconv.ParseUint(string(id), 10, 63)
	if err != nil {
		return Page{}, ErrNotAPageID
	}

	var answer content

	path := contentPath + "/" + strconv.FormatUint(number, 10)

	err = c.get(ctx, path, url.Values{expandKey: {"body.storage,space,version"}}, pageLimit, &answer)
	if err != nil {
		return Page{}, err
	}

	hit := answer.hit()
	if hit.Kind != KindPage && hit.Kind != KindBlogPost {
		return Page{}, fmt.Errorf("%w: it is %s", ErrNotAPage, hit.Kind)
	}

	text, cut := Text(answer.Body.Storage.Value)

	return Page{
		ID: hit.ID, Kind: hit.Kind, Title: hit.Title, Space: hit.Space, SpaceName: hit.SpaceName,
		WebPath: hit.WebPath, Version: hit.Version, When: hit.When, Text: text, Cut: cut,
	}, nil
}

// titledAnswer is Confluence's answer to pages asked by space and title.
type titledAnswer struct {
	Results []content `json:"results"`
}

// PageTitled is the id of the one page titled title in space, refusing none
// and more than one. The title is sent as a query's value, never written
// into CQL, which a title could break out of.
func (c Client) PageTitled(ctx context.Context, space SpaceKey, title string) (PageID, error) {
	query := url.Values{"type": {"page"}, "spaceKey": {string(space)}, "title": {title}, "limit": {"2"}}

	var answer titledAnswer

	err := c.get(ctx, contentPath, query, answerLimit, &answer)
	if err != nil {
		return "", err
	}

	switch len(answer.Results) {
	case 0:
		return "", ErrNoSuchPage
	case 1:
		return PageID(answer.Results[0].ID), nil
	default:
		return "", ErrAmbiguousTitle
	}
}

// Address is the link a person opens a piece of content at: the web path
// Confluence gave, its query kept, under the configured address. A path
// that is no path under it, one naming a scheme or a host, or one a browser
// reads as another host's, is refused, never quoted. The path is joined as
// written, so a slash it escapes stays escaped.
func (c Client) Address(webPath string) (string, error) {
	base, err := c.base()
	if err != nil {
		return "", err
	}

	// A path naming a host, a login among it, or one a browser would read
	// as another host's, is refused; one that only begins with two slashes
	// once unescaped stays under the configured host, which builds it.
	path, err := url.Parse(webPath)
	if err != nil || path.Scheme != "" || path.Host != "" || !strings.HasPrefix(path.Path, "/") ||
		strings.Contains(webPath, `\`) {
		return "", ErrNotAWebPath
	}

	address := *base
	address.Path, address.RawPath = base.Path+path.Path, base.EscapedPath()+path.EscapedPath()
	address.RawQuery, address.Fragment = path.RawQuery, ""

	return address.String(), nil
}
