#!/usr/bin/env bash
#
# Tests for which release .github/workflows/packages.yml points the Homebrew
# tap at: whichever is latest when the run starts, never one a dispatch names.
# GitHub keeps one run of the packages concurrency group pending and cancels
# the one it held, so a run for a release named by hand could take the place
# of the latest release's, and the tap would never move to it. The workflow
# takes no input, then, and its first step finds the latest release; every
# later step reads the tag from that step. The step's script is read out of
# packages.yml as the job runs it and run under bash with a stand-in for gh
# that answers the latest release's tag. The next step, run the same way in a
# repository built for each case, holds that release to main's
# check-release-tag.sh before the tap can move to it, since the check in
# release.yml is the tagged commit's own and a tag pushed by hand can name a
# commit whose release.yml has none. The release's checksums are then held to
# release.yml's attestation before the formula is written from them.
#
# Usage:
#   scripts/release/packages-workflow_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly workflow="${here}/../../.github/workflows/packages.yml"

# shellcheck source=../lib/testing.sh
source "${here}/../lib/testing.sh"

# step_script prints a step's script, every line under its `run: |` indented
# past the key, with that indentation taken off.
#   step_script <step name>
step_script() {
  awk -v name="$1" '
    $0 ~ "^ *- name: " && substr($0, index($0, ": ") + 2) == name { step = 1; next }
    step && !indent && /^ *run: \|$/ { match($0, /^ */); indent = RLENGTH; next }
    indent && /[^ ]/ { match($0, /^ */); if (RLENGTH <= indent) exit }
    indent { print substr($0, indent + 3) }
  ' "${workflow}"
}

readonly script="${workdir}/latest.sh"
step_script "Find the latest release" >"${script}"

# A gh that answers the latest release's tag with GH_STUB_LATEST, or as
# GitHub does when a repository has no release, with "missing".
mkdir -p "${workdir}/bin"
cat >"${workdir}/bin/gh" <<'STUB'
#!/usr/bin/env bash
case "$*" in
  "release view --repo o/workflow --json tagName --jq .tagName")
    if [[ "${GH_STUB_LATEST}" == missing ]]; then
      echo "release not found" >&2
      exit 1
    fi
    printf '%s\n' "${GH_STUB_LATEST}"
    ;;
  *)
    echo "gh stub: nothing answers '$*'" >&2
    exit 1
    ;;
esac
STUB
chmod +x "${workdir}/bin/gh"

count_case
if ! grep -q 'gh release view' "${script}"; then
  fail_case "the step that finds the latest release" "it was not found in packages.yml: $(cat "${script}")"
fi

# find_latest runs the step as Actions runs a bash step, with the latest
# release given, writing its outputs to a file of its own.
#   find_latest <latest tag>
find_latest() {
  : >"${workdir}/output"
  env PATH="${workdir}/bin:${PATH}" GH_STUB_LATEST="$1" GITHUB_REPOSITORY=o/workflow \
    GITHUB_OUTPUT="${workdir}/output" bash --noprofile --norc -eo pipefail "${script}"
}

expect_exit pass "the latest release" find_latest v1.6.0
count_case
if [[ "$(cat "${workdir}/output")" != "tag=v1.6.0" ]]; then
  fail_case "the latest release" "the step's output is not its tag: $(cat "${workdir}/output")"
fi

expect_exit fail "no release to read" find_latest missing
count_case
if grep -q '^tag=' "${workdir}/output"; then
  fail_case "no release to read" "the step named a tag: $(cat "${workdir}/output")"
fi

count_case
if grep -nE '^ *inputs:|inputs\.' "${workflow}"; then
  fail_case "a release named by hand" "packages.yml takes an input, which a run could publish in place of the latest"
fi

# release.yml's tag job is the tagged commit's own, so a tag pushed by hand
# at a commit whose release.yml has none publishes a release nothing checked.
# packages.yml always runs main's, so before the tap moves it runs main's
# check-release-tag.sh on the latest release's tag, read out of the workflow
# and run here in a repository whose origin/main is where the case puts it.
readonly check_script="${workdir}/check.sh"
step_script "Check the latest release is a release of main" >"${check_script}"

# Every line the workflow names a step on, after the jobs begin.
steps="$(grep -nE '^ *- (name|uses):' "${workflow}")"
check_at="$(awk -F: '/Check the latest release is a release of main$/ { print $1; exit }' <<<"${steps}")"
write_at="$(awk -F: '/Download the release.s checksums$/ { print $1; exit }' <<<"${steps}")"
count_case
if [[ -z "${check_at}" || -z "${write_at}" ]] || ((check_at > write_at)); then
  fail_case "the release checked before the tap moves" \
    "want the check before the release's checksums are downloaded, got lines '${check_at}' and '${write_at}'"
fi
count_case
if ! grep -qE '^ +fetch-depth: 0$' "${workflow}"; then
  fail_case "the release checked before the tap moves" "packages.yml's checkout leaves out main's history and its tags"
fi

# The checksums the formula is written from are downloaded from the release
# page, which anyone who can edit the release can replace. release.yml attests
# SHA256SUMS, so before the formula is written, the attestation is verified as
# release.yml's, built from the release's own tag on GitHub's runners: read out
# of the workflow and run under bash with a stand-in gh that verifies only
# that exact ask.
readonly verify_script="${workdir}/verify.sh"
step_script "Verify the release's checksums were attested by release.yml" >"${verify_script}"

download_at="$(awk -F: '/Download the release.s checksums$/ { print $1; exit }' <<<"${steps}")"
verify_at="$(awk -F: '/Verify the release.s checksums were attested by release.yml$/ { print $1; exit }' <<<"${steps}")"
formula_at="$(awk -F: '/Write the Homebrew formula$/ { print $1; exit }' <<<"${steps}")"
count_case
if [[ -z "${verify_at}" ]] || ((verify_at < download_at || verify_at > formula_at)); then
  fail_case "the checksums verified before the formula is written" \
    "want the verify step between the download and the formula, got lines '${download_at}', '${verify_at}', '${formula_at}'"
fi
count_case
if ! grep -qE '^ +attestations: read$' "${workflow}"; then
  fail_case "the checksums verified before the formula is written" "the job is not given attestations: read"
fi

mkdir -p "${workdir}/verify-bin"
cat >"${workdir}/verify-bin/gh" <<'STUB'
#!/usr/bin/env bash
want="attestation verify ${RUNNER_TEMP}/release/SHA256SUMS --repo o/workflow"
want+=" --signer-workflow o/workflow/.github/workflows/release.yml --source-ref refs/tags/v1.6.0"
want+=" --deny-self-hosted-runners"
if [[ "$*" == "${want}" && "${GH_STUB_ATTESTED}" == yes ]]; then
  exit 0
fi
echo "gh stub: no attestation verifies '$*'" >&2
exit 1
STUB
chmod +x "${workdir}/verify-bin/gh"

# verify_latest runs the verify step as Actions runs a bash step, the stand-in
# gh finding the checksums attested or not.
#   verify_latest <yes|no>
verify_latest() {
  env PATH="${workdir}/verify-bin:${PATH}" GH_STUB_ATTESTED="$1" GITHUB_REPOSITORY=o/workflow \
    TAG=v1.6.0 RUNNER_TEMP="${workdir}/runner" bash --noprofile --norc -eo pipefail "${verify_script}"
}

expect_exit pass "checksums release.yml attested" verify_latest yes
expect_exit fail "checksums no attestation verifies" verify_latest no

# quiet_git runs git, keeping what it says out of the test's output.
quiet_git() {
  git "$@" >/dev/null 2>&1
}

# main_checkout makes a repository as packages.yml's checkout of main leaves
# it: main holds one commit whose manifest names a version, origin/main at it,
# and scripts/release/check-release-tag.sh beside it, untracked.
#   main_checkout <dir> <manifest version>
main_checkout() {
  quiet_git init --initial-branch=main "$1"
  quiet_git -C "$1" config user.name "Test"
  quiet_git -C "$1" config user.email "test@example.com"
  printf '{\n  ".": "%s"\n}\n' "$2" >"$1/.release-please-manifest.json"
  quiet_git -C "$1" add .release-please-manifest.json
  quiet_git -C "$1" commit -m "chore(main): release $2"
  quiet_git -C "$1" update-ref refs/remotes/origin/main HEAD
  mkdir -p "$1/scripts/release"
  cp "${here}/check-release-tag.sh" "$1/scripts/release/"
}

# check_latest runs the step from a checkout, as Actions runs a bash step,
# for the latest release's tag.
#   check_latest <checkout> <tag>
check_latest() {
  mkdir -p "$1-runner"
  cd "$1" && env TAG="$2" GITHUB_WORKSPACE="$1" RUNNER_TEMP="$1-runner" \
    bash --noprofile --norc -eo pipefail "${check_script}"
}

released="${workdir}/released"
main_checkout "${released}" 1.6.0
quiet_git -C "${released}" tag v1.6.0
expect_output pass "a release of main" "v1.6.0 is a release of main" check_latest "${released}" v1.6.0

by_hand="${workdir}/by-hand"
main_checkout "${by_hand}" 1.6.0
quiet_git -C "${by_hand}" tag v99.0.0
expect_output 1 "a tag pushed by hand at a commit of main" ".release-please-manifest.json holds 1.6.0" \
  check_latest "${by_hand}" v99.0.0

off_main="${workdir}/off-main"
main_checkout "${off_main}" 1.6.0
quiet_git -C "${off_main}" switch -c unreviewed
quiet_git -C "${off_main}" commit --allow-empty -m "feat: never reviewed"
quiet_git -C "${off_main}" tag v1.6.0
quiet_git -C "${off_main}" switch main
expect_output 1 "a tag pushed by hand at a commit off main" "is not on main" \
  check_latest "${off_main}" v1.6.0

finish_tests
