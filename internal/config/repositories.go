// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// RepoKey names a repository's section of the home file: the host and path
// of the repository's base remote, as github.com/acme/api. It carries no
// credential: a remote's userinfo, scheme and port never reach it.
type RepoKey string

// ErrRepositoryKey is a key of the home file's repositories that is no host
// and path, such as github.com/acme/api.
var ErrRepositoryKey = errors.New("a repository's key is a lowercase host and a path of two parts at least, " +
	"such as github.com/acme/api, with no scheme, port, login or .git")

// ErrTopLevelOnly is a repository's section setting what only the home
// file's top level may.
var ErrTopLevelOnly = errors.New("only the home file's top level may set it; a repository's section holds only " +
	"jira.project, jira.views, jira.review_status, messaging.channel, messaging.channels, messaging.webhook, " +
	"messaging.auto_announce, issues.forge, branch, commit and pull_request.title_source")

// repositoryKeyPattern matches a key of the home file's repositories: a
// lowercase host, then a path of two parts at least, none empty, holding no
// colon, at sign, question mark, hash, backslash or space.
var repositoryKeyPattern = regexp.MustCompile(`^[a-z0-9.-]+(/[^/\s:@?#\\]+){2,}$`)

// RepositoryKey is the key of the repository at host and path: the host
// lowercased, as a remote's host is matched whatever its case, then the
// path. It refuses a host or a path that makes no key, with ErrRepositoryKey.
func RepositoryKey(host, path string) (RepoKey, error) {
	key := RepoKey(strings.ToLower(host) + "/" + strings.Trim(path, "/"))

	err := checkRepositoryKey(key)
	if err != nil {
		return "", err
	}

	return key, nil
}

// checkRepositoryKey refuses key unless it is a host and a path, naming it
// only where it holds nothing a login could be read in.
func checkRepositoryKey(key RepoKey) error {
	if repositoryKeyPattern.MatchString(string(key)) && !strings.HasSuffix(string(key), ".git") {
		return nil
	}

	if strings.ContainsAny(string(key), "@:") {
		return ErrRepositoryKey
	}

	return fmt.Errorf("%w: %q", ErrRepositoryKey, string(key))
}

// RepositorySettings are the settings a repository's section of the home file
// may make, over the top level: what differs between repositories and is no
// credential, no address a credential is sent to, and no program. Each left
// empty, nil or zero takes the top level's.
type RepositorySettings struct {
	Jira        RepositoryJira        `json:"jira,omitzero"`
	Messaging   RepositoryMessaging   `json:"messaging,omitzero"`
	Issues      RepositoryIssues      `json:"issues,omitzero"`
	Branch      RepositoryBranch      `json:"branch,omitzero"`
	Commit      RepositoryCommit      `json:"commit,omitzero"`
	PullRequest RepositoryPullRequest `json:"pull_request,omitzero"`
}

// RepositoryJira is a section's Jira: the project its issues are in, the
// lists that name it, and the status a review moves an issue to in its
// workflow.
type RepositoryJira struct {
	Project      string     `json:"project,omitempty"`
	Views        []JiraView `json:"views,omitempty"`
	ReviewStatus string     `json:"review_status,omitempty"`
}

// RepositoryMessaging is a section's messaging: the channel the team that
// owns the repository reads, the alternates beside it, the webhook kept for
// it by name, and whether a pull request opened is announced once CI passes,
// which a false here turns off over a top level's true.
type RepositoryMessaging struct {
	Channel      string   `json:"channel,omitempty"`
	Channels     []string `json:"channels,omitempty"`
	Webhook      string   `json:"webhook,omitempty"`
	AutoAnnounce *bool    `json:"auto_announce,omitempty"`
}

// RepositoryIssues is a section's issues: whether the forge's issues back the
// Issues pane beside Jira, which a false here turns off over a top level's
// true.
type RepositoryIssues struct {
	Forge *bool `json:"forge,omitempty"`
}

// RepositoryBranch is a section's branch names, as Branch is the top level's.
type RepositoryBranch struct {
	Template      string            `json:"template,omitempty"`
	Prefixes      map[string]string `json:"prefixes,omitempty"`
	DefaultPrefix string            `json:"default_prefix,omitempty"`
	SlugLimit     int               `json:"slug_limit,omitempty"`
}

// RepositoryCommit is a section's commits, as Commit is the top level's.
type RepositoryCommit struct {
	DefaultScope string   `json:"default_scope,omitempty"`
	Types        []string `json:"types,omitempty"`
	SubjectLimit int      `json:"subject_limit,omitempty"`
	RefsTrailer  string   `json:"refs_trailer,omitempty"`
}

// RepositoryPullRequest is a section's pull requests, as PullRequest is the
// top level's.
type RepositoryPullRequest struct {
	TitleSource string `json:"title_source,omitempty"`
}

// File is the home file as it is written: its top level, which applies
// everywhere, and a section for each repository that differs from it. It
// embeds Config on purpose: the file's JSON is flat, the top level's keys
// beside repositories, and an embedded struct is read and written that way,
// unknown keys refused alike. Only a File is ever written, so a save never
// copies a section's values into the top level, as writing the Config in
// effect would.
type File struct {
	Config

	Repositories map[RepoKey]RepositorySettings `json:"repositories,omitempty"`
}

// Redacted is the file with every credential masked, as Config.Redacted masks
// the top level's; a section holds none.
func (f File) Redacted() File {
	return File{Config: f.Config.Redacted(), Repositories: f.Repositories}
}

// For is the configuration in effect in the repository key names: the top
// level, with that repository's section, where there is one, laid over it.
// An object merges key by key, and anything else the section sets replaces
// the top level's. A key matches a section's whatever the case of either.
// Path and Held are the top level's, since a section holds no credential.
func (f File) For(key RepoKey) Config {
	applied, section, found := f.section(key)
	if !found {
		return f.Config
	}

	cfg := configOf(mergeValues(configValue(f.Config), jsonValue(encodeValue(section))))
	cfg.Path, cfg.Held, cfg.Repository = f.Path, f.Held, applied

	return cfg
}

// section is the section key names, by the key the file spells it with, and
// whether there is one.
func (f File) section(key RepoKey) (RepoKey, RepositorySettings, bool) {
	if key == "" {
		return "", RepositorySettings{}, false
	}

	for spelled, section := range f.Repositories {
		if strings.EqualFold(string(spelled), string(key)) {
			return spelled, section, true
		}
	}

	return "", RepositorySettings{}, false
}

// pruned is the file without a section that sets nothing, so a save never
// fills the file with empty objects.
func (f File) pruned() File {
	kept := maps.Clone(f.Repositories)
	maps.DeleteFunc(kept, func(_ RepoKey, section RepositorySettings) bool {
		return string(encodeValue(section)) == "{}"
	})

	if len(kept) == 0 {
		kept = nil
	}

	f.Repositories = kept

	return f
}

// validateRepositories refuses a key that is no host and path, two keys
// equal but for case as section matches them, and a section the
// configuration in effect would refuse were it applied, naming the section's
// setting.
func (f File) validateRepositories() error {
	keys := slices.Sorted(maps.Keys(f.Repositories))
	refused := make([]error, 0, len(keys))

	for index, key := range keys {
		err := checkRepositoryKey(key)
		if err == nil && slices.ContainsFunc(keys[:index], func(before RepoKey) bool {
			return strings.EqualFold(string(before), string(key))
		}) {
			err = fmt.Errorf("%w: two repositories' keys are equal but for case", ErrSameName)
		}

		if err != nil {
			refused = append(refused, refusing("repositories", err))

			continue
		}

		refused = append(refused, inSection(key, f.For(key).validate()))
	}

	return errors.Join(refused...)
}

// inSection is err, a refusal of the configuration with key's section
// applied, as a refusal of that section's settings, each named under it.
func inSection(key RepoKey, err error) error {
	fields := FieldErrors(err)
	if len(fields) == 0 {
		return err
	}

	named := make([]error, 0, len(fields))
	for _, field := range fields {
		under := "repositories." + string(key) + "." + field.Key
		named = append(named, refusing(under, fmt.Errorf("%s: %w", under, field.Err)))
	}

	return errors.Join(named...)
}
