// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package forge talks to the Git forge a repository lives on — GitHub or
// GitLab, hosted or on-premises.
package forge

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Errors this package returns. Callers distinguish them with errors.Is.
var (
	// ErrNotARemote reports a remote URL that does not name a repository.
	ErrNotARemote = errors.New("not a repository remote")
	// ErrUnknownForge reports a host that names neither GitHub nor GitLab.
	ErrUnknownForge = errors.New("cannot tell which forge this host is")
	// ErrKindNeedsHost reports a forge.kind with no forge.host beside it.
	ErrKindNeedsHost = errors.New("forge.kind is set without forge.host, the host it describes")
)

// unknownLabel is what every enum in this package renders as when it holds a
// value outside the set it declares.
const unknownLabel = "unknown"

// Kind is which forge a repository lives on.
type Kind int

const (
	// KindUnknown means the host names neither forge, which is the normal case
	// for an on-premises instance.
	KindUnknown Kind = iota
	// KindGitHub is github.com or GitHub Enterprise Server.
	KindGitHub
	// KindGitLab is gitlab.com or a self-managed GitLab.
	KindGitLab
)

var _ fmt.Stringer = Kind(0)

// String names the forge for humans.
func (k Kind) String() string {
	switch k {
	case KindUnknown:
		return unknownLabel
	case KindGitHub:
		return "GitHub"
	case KindGitLab:
		return "GitLab"
	default:
		return unknownLabel
	}
}

// Noun is what this forge calls a proposed change: a merge request on GitLab,
// and a pull request everywhere else, including a forge it cannot name.
func (k Kind) Noun() string {
	if k == KindGitLab {
		return "merge request"
	}

	return "pull request"
}

// Sigil is the mark this forge writes before a proposed change's number: "!" on
// GitLab, "#" everywhere else.
func (k Kind) Sigil() string {
	if k == KindGitLab {
		return "!"
	}

	return "#"
}

// HeadRef is the ref this forge keeps a proposed change's head at, by its
// number, which a fetch from the repository reads even once the branch is
// gone: refs/merge-requests/N/head on GitLab, and refs/pull/N/head everywhere
// else, as GitHub keeps it.
func (k Kind) HeadRef(number int) string {
	if k == KindGitLab {
		return "refs/merge-requests/" + strconv.Itoa(number) + "/head"
	}

	return "refs/pull/" + strconv.Itoa(number) + "/head"
}

// Repo identifies a repository on a forge.
type Repo struct {
	// Kind is the forge, where the host says which one.
	Kind Kind
	// Host is the web host, including an HTTPS remote's port; an SSH remote's
	// port is SSH's, not the API's, and is not kept.
	Host string
	// Path is everything identifying the project on that host. It is not split
	// into an owner and a name because GitLab nests projects arbitrarily deep,
	// and splitting would quietly discard the middle.
	Path string
}

// minimumSegments is the shortest path that can name a project: an owner and a
// repository.
const minimumSegments = 2

// ParseRemote reads the repository a git remote URL points at.
func ParseRemote(remote string) (Repo, error) {
	address, err := url.Parse(normalize(remote))
	if err != nil {
		// Unwrapped: url.Parse quotes the whole URL, and a remote can carry a
		// password.
		return Repo{}, ErrNotARemote
	}

	if address.Host == "" {
		return Repo{}, ErrNotARemote
	}

	path := strings.Trim(address.Path, "/")
	path = strings.TrimSuffix(path, ".git")

	if len(strings.Split(path, "/")) < minimumSegments {
		return Repo{}, ErrNotARemote
	}

	// An HTTPS remote's port is the API's port and is kept; an SSH remote's is
	// SSH's alone, so it is dropped rather than sent to the HTTPS API.
	host := address.Host
	if address.Scheme == "ssh" {
		host = address.Hostname()
	}

	return Repo{Kind: kindOf(address.Hostname()), Host: host, Path: path}, nil
}

// normalize rewrites git's scp-style remote into something url.Parse accepts.
//
// `git@github.com:owner/repo.git` is the shape git writes by default, and it is
// not a URL: the colon separates a host from a path rather than introducing a
// port.
func normalize(remote string) string {
	if strings.Contains(remote, "://") {
		return remote
	}

	colon := strings.Index(remote, ":")
	slash := strings.Index(remote, "/")

	// The shape, not the presence of a user, is what identifies it: a colon
	// with no slash before it. Requiring "user@" would miss host:path, which
	// url.Parse then accepts with an EMPTY host — parsing it as a scheme and an
	// opaque body rather than failing, so the mistake is silent.
	if colon < 0 || (slash >= 0 && slash < colon) {
		return remote
	}

	return "ssh://" + remote[:colon] + "/" + remote[colon+1:]
}

// kindOf reports which forge a host belongs to: GitHub for a host GitHub runs,
// GitLab for gitlab.com. An on-premises host names neither, and nothing about
// the URL can say which it is.
func kindOf(host string) Kind {
	switch {
	case githubsOwn(host):
		return KindGitHub
	case Hostname(host) == gitlabCom:
		return KindGitLab
	default:
		return KindUnknown
	}
}

// APIBase is the root of the REST API serving this repository.
func (r Repo) APIBase() (string, error) {
	//nolint:exhaustive // KindUnknown has no API on purpose; its lookup miss is the ErrUnknownForge below.
	bases := map[Kind]func(host string) string{
		KindGitHub: githubAPIBase,
		KindGitLab: gitlabAPIBase,
	}

	base, ok := bases[r.Kind]
	if !ok {
		return "", ErrUnknownForge
	}

	return base(r.Host), nil
}

// gitlabAPIBase is the same path for gitlab.com and for every self-managed
// instance.
func gitlabAPIBase(host string) string {
	return "https://" + host + "/api/v4"
}

// githubAPIBase picks between GitHub's three API shapes, which is the rule gh
// itself applies: an API host of its own, or Enterprise Server's path.
func githubAPIBase(host string) string {
	api := APIHost(host)
	if api != host {
		return "https://" + api
	}

	return "https://" + host + "/api/v3"
}

// APIHost is the host a forge at host answers its REST API on, whichever
// forge it is: api.github.com for github.com, api.<tenant> for an Enterprise
// Cloud tenant on ghe.com, and host itself for every other, Enterprise Server
// and GitLab alike.
func APIHost(host string) string {
	switch {
	case strings.EqualFold(host, githubCom):
		return "api.github.com"
	// Enterprise Cloud with data residency keeps github.com's shape rather than
	// Enterprise Server's. Do not fold this into the case below: it would send
	// every request to a path that does not exist there.
	case strings.HasSuffix(strings.ToLower(host), ".ghe.com"):
		return "api." + host
	default:
		return host
	}
}

// ParseKind reads a forge named in configuration, spelled as the
// configuration requires: github or gitlab, in lowercase.
func ParseKind(name string) (Kind, error) {
	switch name {
	case "":
		return KindUnknown, nil
	case "github":
		return KindGitHub, nil
	case "gitlab":
		return KindGitLab, nil
	default:
		return KindUnknown, fmt.Errorf("%w: %q", ErrUnknownForge, name)
	}
}

// WithConfiguredKind fills in a forge the remote could not name.
//
// It only ever fills a gap. A host that names itself — github.com, a ghe.com
// tenant, gitlab.com — keeps its own answer, because the remote is the better
// evidence and silently disagreeing with it would be the worse failure. And it
// fills the gap for one host: forge.kind describes forge.host, and says nothing
// about any other.
func (r Repo) WithConfiguredKind(configured Configured) (Repo, error) {
	if r.Kind != KindUnknown || configured.Kind == "" {
		return r, nil
	}

	kind, err := ParseKind(configured.Kind)
	if err != nil {
		return r, err
	}

	if configured.Host == "" {
		return r, ErrKindNeedsHost
	}

	if sameHost(configured.Host, r.Host) {
		r.Kind = kind
	}

	return r, nil
}
