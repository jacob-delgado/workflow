#!/usr/bin/env bash
# Fail unless the tag GITHUB_REF names is a release of main.
#
# Usage:
#   check-release-tag.sh
#
# Runs in a checkout of the tag with main's history beside it (fetch-depth: 0):
# first in .github/workflows/release.yml, which every other job there waits
# on, and in .github/workflows/packages.yml, in a worktree of the latest
# release's tag, before the Homebrew tap moves to it. release.yml starts for
# any v* tag, pushed by hand or dispatched by push-release-tag.sh, so whatever
# push-release-tag.sh checks of a release commit on its own path proves
# nothing of a tag pushed by hand. And release.yml runs the tagged commit's
# own copy of itself, so a tag pushed at a commit from before this check runs
# none: packages.yml, which always runs main's, is what keeps such a release
# off the tap, and who may push a v* tag at all is the repository's tag
# ruleset. This holds every tag to what a release is:
#
#   - the ref is a tag named v and a version, as release-please writes one;
#   - the tag names the commit checked out;
#   - main holds that commit, so it went through review and CI to get there;
#   - .release-please-manifest.json at that commit holds the tag's version,
#     and at its parent does not, so the commit is the one that released that
#     version, release-please's merge, and not a later commit of main whose
#     manifest still holds it.
#
# A published release cannot be taken back, so anything less stops the run.
#
# Environment:
#   GITHUB_REF  the ref to check: the one release.yml was started for, as
#               Actions sets it, or the latest release's tag, as packages.yml
#               sets it.
#
# Exits 0 for a release of main, and 1 for any other ref.
set -euo pipefail

readonly manifest=".release-please-manifest.json"
readonly main_ref="refs/remotes/origin/main"
readonly ref="${GITHUB_REF:?GITHUB_REF is required}"

# version_in prints the version a manifest's JSON holds for the repository,
# or nothing.
#   version_in <manifest json>
version_in() {
  sed -n -E 's/.*"\."[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' <<<"$1"
}

# refuse says why the ref is no release, and stops the run.
refuse() {
  echo "check-release-tag: $*; not releasing." >&2
  exit 1
}

# The version pattern push-release-tag.sh reads from release-please's subject.
if [[ ! "${ref}" =~ ^refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]]; then
  refuse "${ref} is not a release tag"
fi
readonly tag="${ref#refs/tags/}"

head="$(git rev-parse HEAD)"
tagged="$(git rev-parse --verify --quiet "${ref}^{commit}" || true)"
if [[ "${tagged}" != "${head}" ]]; then
  refuse "${tag} names ${tagged:-no commit}, not the commit checked out, ${head}"
fi

if ! git merge-base --is-ancestor "${head}" "${main_ref}" 2>/dev/null; then
  refuse "${tag} names ${head}, which is not on main"
fi

if ! manifest_json="$(git show "${head}:${manifest}" 2>/dev/null)"; then
  refuse "${head} has no ${manifest}, so ${tag} is no release-please release"
fi
manifest_version="$(version_in "${manifest_json}")"
if [[ "v${manifest_version}" != "${tag}" ]]; then
  refuse "${manifest} holds ${manifest_version:-no version} at ${head}, not ${tag#v}"
fi

# Every commit after the release's holds its version too, until the next
# release, so the version is set by the commit itself: its parent's manifest,
# where it has a parent and one, holds another.
parent_json="$(git show "${head}^:${manifest}" 2>/dev/null || true)"
parent_version="$(version_in "${parent_json}")"
if [[ "v${parent_version}" == "${tag}" ]]; then
  refuse "${head} did not release ${tag#v}: ${manifest} held it already at its parent"
fi

echo "check-release-tag: ${tag} is a release of main, at ${head}."
