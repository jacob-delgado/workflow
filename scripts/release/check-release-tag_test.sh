#!/usr/bin/env bash
#
# Tests for check-release-tag.sh. Each case builds a repository whose
# origin/main is where the case puts it, as release.yml's checkout leaves it,
# tags a commit, checks that commit out and runs the script with the ref
# GitHub would hand it. A release-please release on main passes; a tag on a
# commit main does not hold, a tag the manifest does not name, a tag on a
# commit with no manifest, a tag at a later commit than the one that released
# its version, a branch, a tag name that is no version and a tag that names
# another commit are refused, each naming why.
#
# Usage:
#   scripts/release/check-release-tag_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly script="${here}/check-release-tag.sh"

# shellcheck source=../lib/testing.sh
source "${here}/../lib/testing.sh"

# quiet_git runs git, keeping what it says out of the test's output.
quiet_git() {
  git "$@" >/dev/null 2>&1
}

# repository makes a repository whose main holds one commit with a manifest
# naming a version, origin/main at that commit.
#   repository <dir> <manifest version>
repository() {
  local dir="$1"
  quiet_git init --initial-branch=main "${dir}"
  quiet_git -C "${dir}" config user.name "Test"
  quiet_git -C "${dir}" config user.email "test@example.com"
  commit_manifest "${dir}" "$2"
  quiet_git -C "${dir}" update-ref refs/remotes/origin/main HEAD
}

# commit_manifest commits a manifest naming a version on the branch checked out.
#   commit_manifest <dir> <manifest version>
commit_manifest() {
  printf '{\n  ".": "%s"\n}\n' "$2" >"$1/.release-please-manifest.json"
  quiet_git -C "$1" add .release-please-manifest.json
  quiet_git -C "$1" commit --allow-empty -m "chore(main): release $2"
}

# check runs the script in a repository with the ref GitHub hands release.yml.
#   check <dir> <ref>
check() {
  cd "$1" && GITHUB_REF="$2" bash "${script}"
}

released="${workdir}/released"
repository "${released}" 1.4.0
quiet_git -C "${released}" tag v1.4.0
expect_output pass "a release-please release on main" "v1.4.0 is a release of main" \
  check "${released}" refs/tags/v1.4.0

moved_on="${workdir}/moved-on"
repository "${moved_on}" 1.4.0
quiet_git -C "${moved_on}" tag v1.4.0
commit_manifest "${moved_on}" 1.4.0
quiet_git -C "${moved_on}" update-ref refs/remotes/origin/main HEAD
quiet_git -C "${moved_on}" checkout --detach v1.4.0
expect_exit pass "a release main has moved on from" check "${moved_on}" refs/tags/v1.4.0

prerelease="${workdir}/prerelease"
repository "${prerelease}" 1.4.0-rc.1
quiet_git -C "${prerelease}" tag v1.4.0-rc.1
expect_exit pass "a prerelease on main" check "${prerelease}" refs/tags/v1.4.0-rc.1

side_branch="${workdir}/side-branch"
repository "${side_branch}" 1.3.0
quiet_git -C "${side_branch}" switch -c unreviewed
commit_manifest "${side_branch}" 1.4.0
quiet_git -C "${side_branch}" tag v1.4.0
expect_output 1 "a tag on a commit main does not hold" "is not on main" \
  check "${side_branch}" refs/tags/v1.4.0

unnamed="${workdir}/unnamed"
repository "${unnamed}" 1.4.0
quiet_git -C "${unnamed}" tag v9.9.9
expect_output 1 "a tag the manifest does not name" ".release-please-manifest.json holds 1.4.0" \
  check "${unnamed}" refs/tags/v9.9.9

branch="${workdir}/branch"
repository "${branch}" 1.4.0
expect_output 1 "a branch dispatched in place of a tag" "refs/heads/main is not a release tag" \
  check "${branch}" refs/heads/main

no_version="${workdir}/no-version"
repository "${no_version}" 1.4.0
quiet_git -C "${no_version}" tag vnext
expect_output 1 "a tag name that is no version" "refs/tags/vnext is not a release tag" \
  check "${no_version}" refs/tags/vnext

elsewhere="${workdir}/elsewhere"
repository "${elsewhere}" 1.4.0
quiet_git -C "${elsewhere}" tag v1.4.0
commit_manifest "${elsewhere}" 1.4.0
quiet_git -C "${elsewhere}" update-ref refs/remotes/origin/main HEAD
expect_output 1 "a tag that names another commit than the one checked out" "v1.4.0 names" \
  check "${elsewhere}" refs/tags/v1.4.0

no_manifest="${workdir}/no-manifest"
repository "${no_manifest}" 1.4.0
quiet_git -C "${no_manifest}" rm --quiet .release-please-manifest.json
quiet_git -C "${no_manifest}" commit -m "chore: drop the manifest"
quiet_git -C "${no_manifest}" update-ref refs/remotes/origin/main HEAD
quiet_git -C "${no_manifest}" tag v1.4.0
expect_output 1 "a tag on a commit with no manifest" "has no .release-please-manifest.json" \
  check "${no_manifest}" refs/tags/v1.4.0

# A tag at a later commit of main whose manifest still holds the version: the
# commit after the release's names its version too, but did not release it.
after_release="${workdir}/after-release"
repository "${after_release}" 1.4.0
quiet_git -C "${after_release}" commit --allow-empty -m "fix: after the release"
quiet_git -C "${after_release}" update-ref refs/remotes/origin/main HEAD
quiet_git -C "${after_release}" tag v1.4.0
expect_output 1 "a tag at a commit after the one that released its version" "did not release 1.4.0" \
  check "${after_release}" refs/tags/v1.4.0

no_main="${workdir}/no-main"
repository "${no_main}" 1.4.0
quiet_git -C "${no_main}" tag v1.4.0
quiet_git -C "${no_main}" update-ref -d refs/remotes/origin/main
expect_output 1 "a checkout without origin/main" "is not on main" \
  check "${no_main}" refs/tags/v1.4.0

finish_tests
