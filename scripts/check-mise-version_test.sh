#!/usr/bin/env bash
#
# Tests for check-mise-version.sh: it passes when every workflow's mise-action
# step and the devcontainer install mise.toml's min_version, each step
# verifying the binary its runner's platform downloads against the checksum
# pinned for that version, and fails on any copy that differs, on a
# mise-action step with no version, no sha256 or another platform's, on a
# version with no checksum pinned, on a source it cannot read, and when it
# read no mise-action at all.
#
# Usage:
#   scripts/check-mise-version_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly check="${here}/check-mise-version.sh"

# shellcheck source=lib/testing.sh
source "${here}/lib/testing.sh"

# expect runs the gate in a directory and compares its exit to pass or fail.
#   expect <pass|fail> <name> <dir>
expect() {
  expect_exit "$1" "$2" run_in "$3" "${check}"
}

# expect_named runs the gate in a directory, wants it to fail, and wants its
# output to carry the given text.
#   expect_named <name> <dir> <text>
expect_named() {
  expect_output fail "$1" "$3" run_in "$2" "${check}"
}

# The SHA-256 of each platform's mise binary the fixtures pin.
readonly linux_sum="1111111111111111111111111111111111111111111111111111111111111111"
readonly macos_sum="2222222222222222222222222222222222222222222222222222222222222222"

# tree writes mise.toml, two workflows holding three mise-action steps between
# them, two on Linux runners and one on macOS, each with the binary's SHA-256
# for its runner, the checksums pinned for min_version, and the devcontainer's
# install script into a fresh directory. Each workflow also sets a `version:`
# on another action, which is not mise's.
#   tree <dir> <min_version> <ci lint> <ci test> <release> <devcontainer>
tree() {
  local dir="$1" floor="$2" lint="$3" test="$4" release="$5" devcontainer="$6"
  mkdir -p "${dir}/.github/workflows" "${dir}/.devcontainer" "${dir}/scripts"
  printf 'min_version = "%s"\n\n[tools]\ngo = "1.27.1"\n' "${floor}" >"${dir}/mise.toml"
  printf '# the pins\n%s linux-x64 %s\n%s macos-arm64 %s\n' "${floor}" "${linux_sum}" "${floor}" "${macos_sum}" \
    >"${dir}/scripts/mise-binary-checksums.txt"
  cat >"${dir}/.github/workflows/ci.yml" <<EOF
jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: jdx/mise-action@c2a87611a18de5b3828c5652fe268e992400cb5c # v4.3.0
        with:
          version: ${lint} # the mise binary itself
          sha256: ${linux_sum}
      - uses: example/other-action@v1
        with:
          version: 0.0.1
      - run: task lint
  test:
    runs-on: macos-26
    steps:
      - uses: jdx/mise-action@c2a87611a18de5b3828c5652fe268e992400cb5c # v4.3.0
        with:
          cache: false
          sha256: "${macos_sum}"
          version: "${test}"
      - run: task test
EOF
  cat >"${dir}/.github/workflows/release.yml" <<EOF
jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - name: Provision the toolchain
        if: always()
        uses: jdx/mise-action@c2a87611a18de5b3828c5652fe268e992400cb5c # v4.3.0
        with:
          version: '${release}'
          sha256: '${linux_sum}'
          cache: false
  docs:
    runs-on: ubuntu-latest
    steps:
      - uses: example/other-action@v1
        with:
          version: 9.9.9
EOF
  printf '#!/usr/bin/env bash\nset -euo pipefail\n\nreadonly mise_version="%s"\n' \
    "${devcontainer}" >"${dir}/.devcontainer/postCreate.sh"
}

# Every copy installs the floor, whatever the other actions' versions say.
agree="${workdir}/agree"
tree "${agree}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
expect pass "every copy agrees" "${agree}"

# One workflow's step is edited alone; the gate names the line and the value.
workflow="${workdir}/workflow"
tree "${workflow}" 2026.9.3 2026.9.3 2026.9.3 2026.9.4 2026.9.3
expect_named "one workflow edited alone" "${workflow}" \
  ".github/workflows/release.yml:9: 2026.9.4"

# A version in quotes is still a version, and still has to match.
quoted="${workdir}/quoted"
tree "${quoted}" 2026.9.3 2026.9.3 2026.9.2 2026.9.3 2026.9.3
expect_named "a quoted version that differs" "${quoted}" \
  ".github/workflows/ci.yml:20: 2026.9.2"

# The devcontainer downloads a different mise than the floor.
devcontainer="${workdir}/devcontainer"
tree "${devcontainer}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.8.0
expect_named "the devcontainer differs" "${devcontainer}" \
  ".devcontainer/postCreate.sh:4: 2026.8.0"

# The floor is raised without the copies following it.
floor="${workdir}/floor"
tree "${floor}" 2026.9.4 2026.9.3 2026.9.3 2026.9.3 2026.9.3
expect_named "the floor raised alone" "${floor}" "mise.toml:1: 2026.9.4"

# A mise-action step with no version installs whatever mise is newest.
unpinned="${workdir}/unpinned"
tree "${unpinned}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
cat >"${unpinned}/.github/workflows/pages.yml" <<'EOF'
jobs:
  pages:
    steps:
      - uses: jdx/mise-action@c2a87611a18de5b3828c5652fe268e992400cb5c # v4.3.0
        with:
          cache: false
      - uses: example/other-action@v1
        with:
          version: 2026.9.3
EOF
expect_named "a mise-action step with no version" "${unpinned}" \
  ".github/workflows/pages.yml:4"

# A mise-action step that names no checksum installs whatever binary it
# downloads.
unsummed="${workdir}/unsummed"
tree "${unsummed}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
sed -i "/sha256: '${linux_sum}'/d" "${unsummed}/.github/workflows/release.yml"
expect_named "a mise-action step with no sha256" "${unsummed}" \
  ".github/workflows/release.yml:7: verifies no binary"

# The Linux binary's checksum on a macOS runner verifies nothing it installs.
crossed="${workdir}/crossed"
tree "${crossed}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
sed -i "s/sha256: \"${macos_sum}\"/sha256: \"${linux_sum}\"/" "${crossed}/.github/workflows/ci.yml"
expect_named "another platform's checksum" "${crossed}" \
  "verifies ${linux_sum}, not macos-arm64's pinned ${macos_sum}"

# A floor raised without the binary's checksums pinned for it.
unpinned_sums="${workdir}/unpinned-sums"
tree "${unpinned_sums}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
sed -i 's/^2026.9.3 /2026.9.2 /' "${unpinned_sums}/scripts/mise-binary-checksums.txt"
expect_named "no checksums pinned for min_version" "${unpinned_sums}" "no linux-x64 checksum pinned for mise 2026.9.3"

# Workflows that use no mise-action leave nothing to compare: refuse to pass.
none="${workdir}/none"
tree "${none}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
rm "${none}/.github/workflows/ci.yml" "${none}/.github/workflows/release.yml"
printf 'jobs:\n  lint:\n    steps:\n      - run: task lint\n' >"${none}/.github/workflows/ci.yml"
expect fail "no mise-action read" "${none}"

# A source the gate cannot read must stop it, not pass on what it did read.
missing="${workdir}/missing"
tree "${missing}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
rm "${missing}/.devcontainer/postCreate.sh"
expect fail "a source that cannot be read" "${missing}"

# A mise.toml with no floor leaves nothing to hold the copies to.
nofloor="${workdir}/nofloor"
tree "${nofloor}" 2026.9.3 2026.9.3 2026.9.3 2026.9.3 2026.9.3
printf '[tools]\ngo = "1.27.1"\n' >"${nofloor}/mise.toml"
expect fail "a mise.toml with no min_version" "${nofloor}"

finish_tests
