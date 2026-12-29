// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"time"
)

// PageID is the number Confluence knows a piece of content by.
type PageID string

// SpaceKey is the key of a Confluence space, such as DOCS, or ~ana for a
// personal one.
type SpaceKey string

// Kind is what a piece of content is, as workflow names it.
type Kind string

// The kinds of content workflow names. Any type Confluence gives that is
// none of the first four, a plugin's own content among them, is KindOther.
const (
	KindPage       Kind = "page"
	KindBlogPost   Kind = "blogpost"
	KindComment    Kind = "comment"
	KindAttachment Kind = "attachment"
	KindOther      Kind = "other"
)

// kindOf is the Kind Confluence's type names.
func kindOf(confluenceType string) Kind {
	for _, kind := range []Kind{KindPage, KindBlogPost, KindComment, KindAttachment} {
		if confluenceType == string(kind) {
			return kind
		}
	}

	return KindOther
}

// Hit is a piece of content a search found: its id and kind, its title, its
// space's key and name, the path under the configured address it is shown
// at, its version and when that was made. The title and the space's name
// are Confluence's, other people's text, neutralized of control characters
// but drawn by each surface as untrusted.
type Hit struct {
	ID        PageID
	Kind      Kind
	Title     string
	Space     SpaceKey
	SpaceName string
	WebPath   string
	Version   int
	When      time.Time
}

// content is a piece of content as Confluence describes it.
type content struct {
	ID      string       `json:"id"`
	Type    string       `json:"type"`
	Title   string       `json:"title"`
	Space   contentSpace `json:"space"`
	Version struct {
		Number int    `json:"number"`
		When   string `json:"when"`
	} `json:"version"`
	Body struct {
		Storage struct {
			Value string `json:"value"`
		} `json:"storage"`
	} `json:"body"`
	Links struct {
		WebUI string `json:"webui"`
	} `json:"_links"`
}

// contentSpace is the space a piece of content is in.
type contentSpace struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// hit is the content as a search found it. A time Confluence gave that is
// not RFC 3339 is none.
func (c content) hit() Hit {
	when, err := time.Parse(time.RFC3339, c.Version.When)
	if err != nil {
		when = time.Time{}
	}

	return Hit{
		ID: PageID(c.ID), Kind: kindOf(c.Type), Title: c.Title, Space: SpaceKey(c.Space.Key),
		SpaceName: c.Space.Name, WebPath: c.Links.WebUI, Version: c.Version.Number, When: when.UTC(),
	}
}
