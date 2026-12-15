// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// DefaultRemote is the remote a clone names for where it came from, and the
// answer to each remote question here that git's own configuration leaves
// open.
const DefaultRemote = "origin"

// upstreamRemote is the name a fork's clone conventionally gives the
// repository it was forked from, and ghBase the value gh writes to
// remote.<name>.gh-resolved on the remote it chose as the base.
const (
	upstreamRemote = "upstream"
	ghBase         = "base"
)

// thisRepository is the remote git records for a branch that tracks another
// branch of the same repository.
const thisRepository = "."

// remoteBranch is a branch on remote, "origin/main".
func remoteBranch(remote, name string) string {
	return remote + "/" + name
}

// BaseRemote is the remote pull requests merge into, as git's own
// configuration says: the one gh marked as the base (remote.<name>.gh-resolved
// set to base), else a remote named upstream — a fork's clone — else
// DefaultRemote. A configuration git cannot read answers DefaultRemote, as a
// repository with no remote does.
func (r Repository) BaseRemote(ctx context.Context) string {
	return parseRemotes(optional(ctx, r.run, "-C", r.dir, "config", "-z", "--get-regexp", `^remote\.`)).base()
}

// remotes is what the repository's configuration says of its remotes: their
// names, and the one gh marked as the base, if any.
type remotes struct {
	names  []string
	ghBase string
}

// parseRemotes reads git config -z --get-regexp: records of a key, a newline
// and a value, each ended by a NUL. A key is remote.<name>.<variable>, and a
// name may itself hold dots, so it is cut at the last one.
func parseRemotes(config string) remotes {
	var found remotes

	for record := range strings.SplitSeq(config, "\x00") {
		key, value, _ := strings.Cut(record, "\n")

		dot := strings.LastIndex(key, ".")
		if !strings.HasPrefix(key, "remote.") || dot <= len("remote.") {
			continue
		}

		name, variable := key[len("remote."):dot], key[dot+1:]

		switch {
		case variable == "url":
			found.names = append(found.names, name)
		case variable == "gh-resolved" && value == ghBase:
			found.ghBase = name
		}
	}

	return found
}

// base picks the base remote from what the configuration says: gh's base when
// it names a remote that exists, else upstream when it exists, else
// DefaultRemote.
func (found remotes) base() string {
	if found.ghBase != "" && slices.Contains(found.names, found.ghBase) {
		return found.ghBase
	}

	if slices.Contains(found.names, upstreamRemote) {
		return upstreamRemote
	}

	return DefaultRemote
}

// PushRemote is the remote a push of branch goes to, as git itself decides
// it: the branch's own branch.<name>.pushRemote, then the repository's
// remote.pushDefault — a fork's clone pushes to its own remote — then the
// remote the branch tracks, branch.<name>.remote, then DefaultRemote. Each
// unset key falls through, and so does one naming thisRepository, as a branch
// started from a local one with --track records: a push there publishes
// nothing. A key git could not read is an error, not a fall-through: the
// remote it would have named is unknown, and guessing DefaultRemote would push
// there. A detached HEAD, with no branch to keep a key under, asks only for
// the default.
func (r Repository) PushRemote(ctx context.Context, branch string) (string, error) {
	keys := []string{"remote.pushDefault"}
	if branch != "" {
		keys = []string{"branch." + branch + ".pushRemote", "remote.pushDefault", "branch." + branch + ".remote"}
	}

	for _, key := range keys {
		remote, set, err := r.configValue(ctx, key)
		if err != nil {
			return "", err
		}

		if set && remote != "" && remote != thisRepository {
			return remote, nil
		}
	}

	return DefaultRemote, nil
}

// configValue reads key from the repository's configuration: its value and
// true, or false when it is unset, which git config --get says by exiting 1.
// Any other failure — a read that stalled, a configuration git cannot parse —
// is an error, since it says nothing of whether the key is set.
func (r Repository) configValue(ctx context.Context, key string) (string, bool, error) {
	out, err := r.run(ctx, gitProgram, "-C", r.dir, "config", "--get", key)
	if err == nil {
		return text(out), true, nil
	}

	exit, ok := errors.AsType[*proc.ExitError](err)
	if ok && exit.Code == configUnset {
		return "", false, nil
	}

	return "", false, fmt.Errorf("reading %s in %s: %w", key, r.dir, err)
}

// configUnset is the status git config --get exits with for a key that is not
// set.
const configUnset = 1

// CredentialHelper is a credential helper as git's configuration names it: a
// name git runs as git-credential-<name>, a path to a program, or a shell
// command after "!", any of them perhaps with arguments.
type CredentialHelper string

// CredentialHelpers are the helpers git asks for a password to remoteURL, in
// the order it asks them: each credential.helper, and each
// credential.<url>.helper whose URL names the remote as urlMatches reads it,
// in the order git reads its configuration, an empty value dropping every
// helper set before it, as git's does. git asks a helper only over http and
// https, so a remote reached any other way, over SSH say, has none, and a
// configuration git cannot read has none, as BaseRemote reads one.
func (r Repository) CredentialHelpers(ctx context.Context, remoteURL string) []CredentialHelper {
	remote, err := url.Parse(remoteURL)
	if err != nil || !slices.Contains([]string{"http", "https"}, remote.Scheme) {
		return nil
	}

	config := optional(ctx, r.run, "-C", r.dir, "config", "-z", "--get-regexp", `^credential(\..+)?\.helper$`)

	var helpers []CredentialHelper

	for record := range strings.SplitSeq(config, "\x00") {
		key, value, _ := strings.Cut(record, "\n")

		switch {
		case !helperFor(key, remote):
			continue
		case value == "":
			helpers = helpers[:0]
		default:
			helpers = append(helpers, CredentialHelper(value))
		}
	}

	return helpers
}

// helperFor reports whether key, a record's key from git config -z, sets a
// helper git asks for remote: credential.helper, or credential.<url>.helper
// for a URL that matches it. The empty key after the last record sets none.
func helperFor(key string, remote *url.URL) bool {
	section, ok := strings.CutSuffix(key, ".helper")
	if !ok {
		return false
	}

	if section == "credential" {
		return true
	}

	return urlMatches(strings.TrimPrefix(section, "credential."), remote)
}

// urlMatches reports whether pattern, the URL of a credential.<url> section,
// names remote, as git matches one: by the same scheme where pattern names
// one, a section with none being a bare host for any scheme; by the same host
// and port, whatever their case, the scheme's default port named or not; by
// the same user where pattern names one; and, where pattern names a path, by
// one remote's path is, or starts with, a whole segment at a time. A pattern
// git cannot read as a URL names nothing. It approximates git's own match: no
// wildcard host, a bare host compared whatever its case where git compares it
// exactly, and a bare host with a path, which git compares only under
// credential.useHttpPath, read as naming nothing.
func urlMatches(pattern string, remote *url.URL) bool {
	want, ok := patternURL(pattern)
	if !ok {
		return false
	}

	return (want.Scheme == "" || want.Scheme == remote.Scheme) &&
		strings.EqualFold(portless(want.Host, remote.Scheme), portless(remote.Host, remote.Scheme)) &&
		(want.User == nil || want.User.Username() == remote.User.Username()) &&
		pathWithin(strings.TrimSuffix(want.Path, "/"), remote.Path)
}

// patternURL reads pattern as a URL, a bare host one with no scheme, and
// false where git would match it to nothing: a URL it cannot parse, or a bare
// host with a path.
func patternURL(pattern string) (*url.URL, bool) {
	if !strings.Contains(pattern, "://") {
		if strings.Contains(pattern, "/") {
			return nil, false
		}

		pattern = "//" + pattern
	}

	want, err := url.Parse(pattern)

	return want, err == nil
}

// portless is host without the port scheme reaches by default, as git
// normalizes a URL before it compares one: github.com:443 is github.com over
// https.
func portless(host, scheme string) string {
	return strings.TrimSuffix(host, ":"+map[string]string{"http": "80", "https": "443"}[scheme])
}

// pathWithin reports whether path is prefix, or lies under it, prefix being
// a path with no trailing slash, and the empty prefix every path's.
func pathWithin(prefix, path string) bool {
	return prefix == "" || path == prefix || strings.HasPrefix(path, prefix+"/")
}
