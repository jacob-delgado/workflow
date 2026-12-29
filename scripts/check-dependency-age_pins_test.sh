#!/usr/bin/env bash
#
# Tests for the pins check-dependency-age.sh dates beyond the package files:
# the Yarn web/package.json's packageManager names, dated as npm's
# @yarnpkg/cli-dist; each action a workflow pins by commit, dated by the
# GitHub release of the tag its comment names, or that tag's commit, and
# refused when the tag is not the commit pinned; and each image from
# mcr.microsoft.com the devcontainer or a workflow pins by digest, dated by
# the created date of the image's linux/amd64 configuration. Each passes once
# it is seven days old, and fails, by name, when it is younger, or cannot be
# dated, unless the exceptions file lists it.
#
# The stand-in curl lib/check-dependency-age-fixtures.sh writes answers each
# URL from a fixture file named for it, so no case reaches the network.
#
# Usage:
#   scripts/check-dependency-age_pins_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# shellcheck source=lib/testing.sh
source "${here}/lib/testing.sh"
# shellcheck source=lib/check-dependency-age-fixtures.sh
source "${here}/lib/check-dependency-age-fixtures.sh"

# The commits the fixtures' action tags name.
readonly old_sha="1111111111111111111111111111111111111111"
readonly young_sha="2222222222222222222222222222222222222222"
readonly other_sha="3333333333333333333333333333333333333333"

answer "https://registry.npmjs.org/@yarnpkg%2Fcli-dist" "{\"time\":{\"4.18.1\":\"${old}\",\"4.19.0\":\"${young}\"}}"
answer "https://api.github.com/repos/example/action/commits/v1.0.0" \
  "{\"sha\":\"${old_sha}\",\"commit\":{\"committer\":{\"date\":\"${old}\"}}}"
answer "https://api.github.com/repos/example/action/releases/tags/v1.0.0" "{\"published_at\":\"${old}\"}"
answer "https://api.github.com/repos/example/action/commits/v2.0.0" \
  "{\"sha\":\"${young_sha}\",\"commit\":{\"committer\":{\"date\":\"${young}\"}}}"
answer "https://api.github.com/repos/example/untagged/commits/v1.1.0" \
  "{\"sha\":\"${young_sha}\",\"commit\":{\"committer\":{\"date\":\"${young}\"}}}"

readonly index_digest="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
readonly amd64_digest="sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
readonly config_digest="sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
readonly young_digest="sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
readonly young_config="sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
readonly registry="https://mcr.microsoft.com/v2/devcontainers/base"
answer "${registry}/manifests/${index_digest}" \
  "{\"manifests\":[{\"digest\":\"${amd64_digest}\",\"platform\":{\"os\":\"linux\",\"architecture\":\"amd64\"}}]}"
answer "${registry}/manifests/${amd64_digest}" "{\"config\":{\"digest\":\"${config_digest}\"}}"
answer "${registry}/blobs/${config_digest}" "{\"created\":\"${old}\"}"
answer "${registry}/manifests/${young_digest}" "{\"config\":{\"digest\":\"${young_config}\"}}"
answer "${registry}/blobs/${young_config}" "{\"created\":\"${young}\"}"

# package_manager pins web/package.json's packageManager to a Yarn version,
# as corepack spells it, with its hash.
#   package_manager <version>
package_manager() {
  printf '{\n  "name": "web",\n  "packageManager": "yarn@%s+sha512.0123abcd"\n}\n' "$1" >web/package.json
}

# use_action pins an action in a workflow by commit, the tag it is in a
# comment after it.
#   use_action <owner/repo[/path]> <sha> <tag>
use_action() {
  mkdir -p .github/workflows
  printf 'jobs:\n  lint:\n    steps:\n      - uses: %s@%s # %s\n' "$1" "$2" "$3" >.github/workflows/ci.yml
}

# use_image pins the devcontainer's image by digest.
#   use_image <digest>
use_image() {
  mkdir -p .devcontainer
  printf '{\n  "image": "mcr.microsoft.com/devcontainers/base:2.2.3-trixie@%s"\n}\n' "$1" \
    >.devcontainer/devcontainer.json
}

old_yarn="$(repo old-yarn package_manager 4.18.1)"
expect_output pass "a Yarn a week old" "ok    @yarnpkg/cli-dist 4.18.1: published 2026-09-20" age "${old_yarn}"

young_yarn="$(repo young-yarn package_manager 4.19.0)"
expect_output fail "a Yarn two days old" "@yarnpkg/cli-dist 4.19.0 was published 1 day(s) ago" \
  age "${young_yarn}"

old_action="$(repo old-action use_action example/action/init "${old_sha}" v1.0.0)"
expect_output pass "an action a week old" "ok    example/action v1.0.0: published 2026-09-20" age "${old_action}"

young_action="$(repo young-action use_action example/action "${young_sha}" v2.0.0)"
expect_output fail "an action two days old, dated by its tag's commit" \
  "example/action v2.0.0 was published 1 day(s) ago" age "${young_action}"

moved_tag="$(repo moved-tag use_action example/action "${other_sha}" v1.0.0)"
expect_output fail "an action whose comment names a tag of another commit" \
  "example/action@${other_sha}: its comment names v1.0.0, which is ${old_sha}, not the commit pinned" \
  age "${moved_tag}"

undated_action="$(repo undated-action use_action example/gone "${old_sha}" v1.0.0)"
expect_output fail "an action whose tag GitHub does not know" "its comment names v1.0.0, which is no commit GitHub knows" \
  age "${undated_action}"

old_image="$(repo old-image use_image "${index_digest}")"
expect_output pass "an image a week old" "ok    mcr.microsoft.com/devcontainers/base ${index_digest}: published 2026-09-20" \
  age "${old_image}"

young_image="$(repo young-image use_image "${young_digest}")"
expect_output fail "an image two days old" \
  "mcr.microsoft.com/devcontainers/base ${young_digest} was published 1 day(s) ago" age "${young_image}"

# young_image_waived pins the young image and lists it as waived.
young_image_waived() {
  use_image "${young_digest}"
  except mcr.microsoft.com/devcontainers/base "${young_digest}" waived-2026-10-07
}
waived_image="$(repo waived-image young_image_waived)"
expect_exit pass "an image two days old, waived" age "${waived_image}"

finish_tests
