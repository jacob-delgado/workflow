// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"net/http"
)

// githubMergeBody is the body that merges a pull request: the method to use.
type githubMergeBody struct {
	MergeMethod string `json:"merge_method"`
}

// githubMergePull merges a pull request by the given method.
func githubMergePull(ctx context.Context, client Client, repo Repo, pull PullRequest, method MergeMethod) error {
	path := githubPullPath(repo, pull.Number) + "/merge"

	return send(ctx, client, http.MethodPut, path, githubMergeBody{MergeMethod: string(method)})
}

// githubRepoSettings is the repository object's merge-method allow flags.
type githubRepoSettings struct {
	AllowMergeCommit bool `json:"allow_merge_commit"`
	AllowSquashMerge bool `json:"allow_squash_merge"`
	AllowRebaseMerge bool `json:"allow_rebase_merge"`
}

// githubMergeMethods reads which merge methods the repository permits, in the
// order a merge commit, a squash, then a rebase.
func githubMergeMethods(ctx context.Context, client Client, repo Repo) ([]MergeMethod, error) {
	settings, err := repoCall[githubRepoSettings](ctx, client, repo, http.MethodGet, githubRepoPath(repo), nil)
	if err != nil {
		return nil, err
	}

	allowed := []struct {
		ok     bool
		method MergeMethod
	}{
		{settings.AllowMergeCommit, MergeCommit},
		{settings.AllowSquashMerge, MergeSquash},
		{settings.AllowRebaseMerge, MergeRebase},
	}

	methods := make([]MergeMethod, 0, len(allowed))

	for _, each := range allowed {
		if each.ok {
			methods = append(methods, each.method)
		}
	}

	return methods, nil
}

// gitlabMergeBody is the body that merges a merge request: whether to squash.
type gitlabMergeBody struct {
	Squash bool `json:"squash"`
}

// gitlabMergePull merges a merge request. Whether it lands as a merge commit or
// a rebase is the project's own setting, not chosen per merge, so the method
// matters here only in whether it squashes.
func gitlabMergePull(ctx context.Context, client Client, repo Repo, pull PullRequest, method MergeMethod) error {
	path := gitlabMergePath(repo, pull.Number) + "/merge"

	return send(ctx, client, http.MethodPut, path, gitlabMergeBody{Squash: method == MergeSquash})
}

// gitlabProjectSettings is the project object's merge configuration: how it
// merges, and whether squashing is offered.
type gitlabProjectSettings struct {
	MergeMethod  string `json:"merge_method"`
	SquashOption string `json:"squash_option"`
}

// gitlabMergeMethods reads which merge methods the project permits. GitLab
// fixes the base method — a merge commit or a rebase — in project settings
// rather than offering it per merge, so at most one base method is returned,
// with a squash alongside it where the project allows one.
func gitlabMergeMethods(ctx context.Context, client Client, repo Repo) ([]MergeMethod, error) {
	settings, err := repoCall[gitlabProjectSettings](ctx, client, repo, http.MethodGet, gitlabProjectPath(repo), nil)
	if err != nil {
		return nil, err
	}

	base := MergeCommit
	if settings.MergeMethod != string(MergeCommit) {
		base = MergeRebase
	}

	switch settings.SquashOption {
	case "always":
		return []MergeMethod{MergeSquash}, nil
	case "never":
		return []MergeMethod{base}, nil
	default:
		return []MergeMethod{base, MergeSquash}, nil
	}
}
