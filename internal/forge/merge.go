// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"net/http"

	"github.com/jacob-delgado/workflow/internal/httpx"
)

// ErrHeadMoved refuses a merge of a pull request whose branch moved on from
// the commit it was read at, so what merges is only ever what was shown.
var ErrHeadMoved = errors.New("the pull request's branch moved since it was read, so it was not merged")

// githubMergeBody is the body that merges a pull request: the method to use,
// and the head it must still be at.
type githubMergeBody struct {
	MergeMethod string `json:"merge_method"`
	SHA         string `json:"sha,omitempty"`
}

// githubMergePull merges a pull request by the given method, only while it
// is still at the head it was read at.
func githubMergePull(ctx context.Context, client Client, repo Repo, pull PullRequest, method MergeMethod) error {
	path := githubPullPath(repo, pull.Number) + "/merge"

	return mergeAt(ctx, client, path, pull.HeadCommit,
		githubMergeBody{MergeMethod: string(method), SHA: pull.HeadCommit})
}

// mergeAt asks the forge to merge at path, sending payload, which names
// head where the pull request was read with one: both forges answer 409 to a
// merge whose head is no longer the branch's, which is ErrHeadMoved. Any
// other answer is read as send reads it.
func mergeAt(ctx context.Context, client Client, path, head string, payload any) error {
	if client.token == "" {
		return ErrNoToken
	}

	request, err := client.newRequest(ctx, http.MethodPut, path, payload)
	if err != nil {
		return err
	}

	response, err := client.do(request)
	if err != nil {
		return httpx.Unreachable(ErrUnreachable, client.base, err)
	}
	defer func() { _ = response.Body.Close() }()

	if head != "" && response.StatusCode == http.StatusConflict {
		return ErrHeadMoved
	}

	return client.answerError(response)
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

// gitlabMergeBody is the body that merges a merge request: whether to
// squash, and the head it must still be at.
type gitlabMergeBody struct {
	Squash bool   `json:"squash"`
	SHA    string `json:"sha,omitempty"`
}

// gitlabMergePull merges a merge request. Whether it lands as a merge commit or
// a rebase is the project's own setting, not chosen per merge, so the method
// matters here only in whether it squashes. It merges only while the merge
// request is still at the head it was read at.
func gitlabMergePull(ctx context.Context, client Client, repo Repo, pull PullRequest, method MergeMethod) error {
	path := gitlabMergePath(repo, pull.Number) + "/merge"

	return mergeAt(ctx, client, path, pull.HeadCommit,
		gitlabMergeBody{Squash: method == MergeSquash, SHA: pull.HeadCommit})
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
