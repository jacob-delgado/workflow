#!/usr/bin/env bash
#
# Tests for how .github/workflows/release.yml is put together, read out of
# the workflow as Actions reads it: its jobs, what each one's steps run, and
# which jobs each needs. A release is something people download and cannot
# be taken back, so what the workflow checks before it publishes is held
# here: every job waits on the one that checks the tag is a release of main,
# and the job that compiles what people download runs none of the gate's
# tools, no node and no SBOM generator: it installs Go and task from their
# pins and embeds the web bundle the repository holds, which the gate's own
# job proves the frontend's source rebuilds. The SBOM is written in a job of
# its own from a copy of the binaries, the binaries are checksummed where
# they were built, and the job that attests and publishes waits on the gate,
# the build and the SBOM and checks those checksums first. Only then does it
# let the SBOM into dist/, from a download of its own beside it, and only as
# one regular file: the step that does is read out of the workflow and run
# under bash against an SBOM, a directory, a link and a file beside it.
# So is how a downloader is told to check a release's provenance: every
# `gh attestation verify` the workflow's release notes or the docs show names
# release.yml as the signer, a release tag as the source and refuses a
# self-hosted runner, since --repo alone accepts any workflow of the
# repository, on any branch.
#
# Usage:
#   scripts/release/release-workflow_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly root="${here}/../.."
readonly workflow="${root}/.github/workflows/release.yml"
readonly taskfile="${root}/Taskfile.yml"

# shellcheck source=../lib/testing.sh
source "${here}/../lib/testing.sh"

# jobs prints the name of each job, in the order the workflow lists them.
jobs() {
  awk '
    /^jobs:$/ { in_jobs = 1; next }
    in_jobs && /^  [A-Za-z0-9_-]+:/ { sub(/^  /, ""); sub(/:.*/, ""); print }
  ' "${workflow}"
}

# job prints a job's lines, its comments left out, so a step's words count
# only where the job runs them.
#   job <name>
job() {
  awk -v name="$1" '
    /^jobs:$/ { in_jobs = 1; next }
    !in_jobs || /^ *#/ { next }
    /^  [A-Za-z0-9_-]+:/ { current = $0; sub(/^  /, "", current); sub(/:.*/, "", current); next }
    current == name { print }
  ' "${workflow}"
}

# needs prints the jobs a job names in its needs, one a line.
#   needs <name>
needs() {
  job "$1" | sed -n -E 's/^    needs: *\[?([^]]*)\]?$/\1/p' | tr ',' '\n' | tr -d ' '
}

# waits_on prints every job a job waits on, directly or through the jobs it
# needs, one a line.
#   waits_on <name>
waits_on() {
  local -a pending=("$1")
  local current needed seen=" "
  while ((${#pending[@]} > 0)); do
    current="${pending[0]}"
    pending=("${pending[@]:1}")
    for needed in $(needs "${current}"); do
      if [[ "${seen}" != *" ${needed} "* ]]; then
        seen+="${needed} "
        pending+=("${needed}")
        printf '%s\n' "${needed}"
      fi
    done
  done
}

# job_running prints the job whose steps run a text, or nothing.
#   job_running <text>
job_running() {
  local name body
  for name in $(jobs); do
    body="$(job "${name}")"
    if grep -qF -- "$1" <<<"${body}"; then
      printf '%s\n' "${name}"
      return
    fi
  done
}

all_jobs="$(jobs)"
count_case
if [[ -z "${all_jobs}" ]]; then
  fail_case "the workflow's jobs" "none was read out of ${workflow}"
fi

# A tag pushed by hand starts release.yml as a dispatch from release-please
# does, so the workflow itself refuses a tag that is not a release of main
# before any job builds, attests or publishes.
tag_job="$(job_running scripts/release/check-release-tag.sh)"
count_case
if [[ -z "${tag_job}" ]]; then
  fail_case "the tag checked first" "no job of release.yml runs scripts/release/check-release-tag.sh"
else
  unchecked=""
  for name in ${all_jobs}; do
    waited="$(waits_on "${name}")"
    if [[ "${name}" != "${tag_job}" ]] && ! grep -qxF "${tag_job}" <<<"${waited}"; then
      unchecked+=" ${name}"
    fi
  done
  if [[ -n "${unchecked}" ]]; then
    fail_case "the tag checked first" "these jobs run without waiting on ${tag_job}:${unchecked}"
  fi
fi

build_job="$(job_running "task release:binaries")"
gate_job="$(job_running "task check")"
sbom_job="$(job_running anchore/sbom-action)"
release_job="$(job_running actions/attest-build-provenance)"
count_case
if [[ -z "${build_job}" || -z "${gate_job}" || -z "${sbom_job}" || -z "${release_job}" ]]; then
  found="'${build_job}', '${gate_job}', '${sbom_job}' and '${release_job}'"
  fail_case "the release's jobs" "want a build, a gate, an SBOM and a release job, got ${found}"
fi

build_body="$(job "${build_job}")"
count_case
if [[ "${build_job}" == "${gate_job}" ]] \
  || grep -nE 'mise-action|task check|corepack|yarn|npm|setup-node|sbom-action' <<<"${build_body}"; then
  fail_case "the binaries built apart from the gate's tools" \
    "job ${build_job} builds the binaries and also runs the gate's tools, node or the SBOM generator"
fi
count_case
if ! grep -qF scripts/release/install-build-tools.sh <<<"${build_body}"; then
  fail_case "the binaries built from pinned tools" \
    "job ${build_job} does not install its tools with scripts/release/install-build-tools.sh"
fi

# release:binaries embeds internal/web/dist as committed, which web:dist:check
# in the gate proves a rebuild of the frontend matches.
binaries_task="$(awk '
  /^  release:binaries:$/ { in_task = 1; next }
  in_task && /^  [A-Za-z0-9:_-]+:$/ { exit }
  in_task && !/^ *#/ { print }
' "${taskfile}")"
count_case
if [[ -z "${binaries_task}" ]] || grep -n 'web:' <<<"${binaries_task}"; then
  fail_case "the committed web bundle embedded" "Taskfile.yml's release:binaries is missing or rebuilds the web bundle"
fi

# The SBOM is of what people download: the sbom job takes the build's dist/
# artifact, a copy of its own, and syft reads it, so the SBOM lists the Go
# modules and the Go each binary was built from. Only the SBOM leaves the job:
# the release job takes dist/ from the build and checks it against the
# build's checksums, never from here.
sbom_body="$(job "${sbom_job}")"
sbom_needs="$(needs "${sbom_job}")"
count_case
if [[ "${sbom_job}" == "${build_job}" ]] || ! grep -qxF "${build_job}" <<<"${sbom_needs}"; then
  fail_case "the SBOM written from the binaries" "job ${sbom_job} does not wait on ${build_job}"
fi
count_case
if ! grep -qE '^ +name: dist$' <<<"${sbom_body}" || ! grep -qE '^ +path: binaries$' <<<"${sbom_body}" \
  || [[ "$(grep -cE '^ +path: binaries$' <<<"${sbom_body}")" != 2 ]]; then
  fail_case "the SBOM written from the binaries" \
    "want ${sbom_job} to take the dist artifact into binaries/ and scan it, got:"$'\n'"${sbom_body}"
fi
count_case
if grep -nE '^ +path: \.$' <<<"${sbom_body}" \
  || [[ "$(grep -cE '^ +path: workflow\.spdx\.json$' <<<"${sbom_body}")" != 1 ]]; then
  fail_case "the SBOM alone handed on" "want ${sbom_job} to scan no checkout and upload workflow.spdx.json alone"
fi

gate_body="$(job "${gate_job}")"
count_case
if grep -n 'upload-artifact' <<<"${gate_body}"; then
  fail_case "the gate hands nothing on" "job ${gate_job} uploads an artifact the release could take"
fi

release_body="$(job "${release_job}")"
count_case
if ! grep -q 'SHA256SUMS' <<<"${build_body}" || ! grep -q 'sha256sum -c SHA256SUMS' <<<"${release_body}"; then
  fail_case "the binaries checksummed where they were built" \
    "want SHA256SUMS written by ${build_job} and checked by ${release_job} before it attests"
fi

# The sbom job's artifact is whatever its runner uploaded, after syft ran
# there: a directory in place of the SBOM would unpack its own binaries and
# checksums over the build's. So it lands beside dist/, never in it, and one
# step lets the SBOM alone in, once dist/ has matched the build's checksums.
count_case
if [[ "$(grep -cE '^ +path: dist/?$' <<<"${release_body}")" != 1 ]]; then
  paths="$(grep -nE '^ +path:' <<<"${release_body}")"
  fail_case "the SBOM kept out of dist/" \
    "want only dist/'s own download in ${release_job} to land in dist/, got:"$'\n'"${paths}"
fi

# line_of prints the number of the first line of the release job that holds a
# text, or nothing.
#   line_of <text>
line_of() {
  awk -v text="$1" 'index($0, text) { print NR; exit }' <<<"${release_body}"
}
checked_at="$(line_of 'sha256sum -c SHA256SUMS')"
admitted_at="$(line_of '- name: Add the SBOM to dist/')"
count_case
if [[ -z "${checked_at}" || -z "${admitted_at}" ]] || ((admitted_at < checked_at)); then
  fail_case "the SBOM let in once dist/ is checked" \
    "want ${release_job}'s step 'Add the SBOM to dist/' after its sha256sum -c, got lines '${admitted_at}' and '${checked_at}'"
fi

# step_script prints a step's `run: |` script, as the job runs it.
#   step_script <step name>
step_script() {
  awk -v name="$1" '
    $0 ~ "^ *- name: " && substr($0, index($0, ": ") + 2) == name { step = 1; next }
    step && !indent && /^ *run: \|$/ { match($0, /^ */); indent = RLENGTH; next }
    indent && /[^ ]/ { match($0, /^ */); if (RLENGTH <= indent) exit }
    indent { print substr($0, indent + 3) }
  ' "${workflow}"
}
readonly admit_script="${workdir}/admit-sbom.sh"
step_script "Add the SBOM to dist/" >"${admit_script}"

# release_dir makes a directory as the release job's would be once both
# artifacts are down: dist/ as the build left it and sbom/ as the case has it.
#   release_dir <dir>
release_dir() {
  mkdir -p "$1/dist" "$1/sbom"
  printf 'built\n' >"$1/dist/workflow_linux_amd64"
  printf 'sums\n' >"$1/dist/SHA256SUMS"
}

# admit runs the step from a release directory, as Actions runs a bash step.
#   admit <dir>
admit() {
  cd "$1" && bash --noprofile --norc -eo pipefail "${admit_script}"
}

sbom_file="${workdir}/sbom-file"
release_dir "${sbom_file}"
printf '{"spdxVersion": "SPDX-2.3"}\n' >"${sbom_file}/sbom/workflow.spdx.json"
expect_exit pass "an SBOM let into dist/" admit "${sbom_file}"
count_case
if ! cmp -s "${sbom_file}/sbom/workflow.spdx.json" "${sbom_file}/dist/workflow.spdx.json"; then
  fail_case "an SBOM let into dist/" "dist/workflow.spdx.json is not the sbom job's SBOM"
fi

sbom_dir="${workdir}/sbom-dir"
release_dir "${sbom_dir}"
mkdir "${sbom_dir}/sbom/workflow.spdx.json"
printf 'planted\n' >"${sbom_dir}/sbom/workflow.spdx.json/workflow_linux_amd64"
printf 'planted\n' >"${sbom_dir}/sbom/workflow.spdx.json/SHA256SUMS"
expect_output 1 "an SBOM that is a directory" "workflow.spdx.json alone" admit "${sbom_dir}"
count_case
if [[ "$(cat "${sbom_dir}/dist/workflow_linux_amd64" "${sbom_dir}/dist/SHA256SUMS")" != $'built\nsums' ]] \
  || [[ -e "${sbom_dir}/dist/workflow.spdx.json" ]]; then
  fail_case "an SBOM that is a directory" "dist/ changed: $(find "${sbom_dir}/dist")"
fi

sbom_link="${workdir}/sbom-link"
release_dir "${sbom_link}"
ln -s ../dist/SHA256SUMS "${sbom_link}/sbom/workflow.spdx.json"
expect_output 1 "an SBOM that is a link" "workflow.spdx.json alone" admit "${sbom_link}"

sbom_beside="${workdir}/sbom-beside"
release_dir "${sbom_beside}"
printf '{}\n' >"${sbom_beside}/sbom/workflow.spdx.json"
printf 'planted\n' >"${sbom_beside}/sbom/workflow_linux_amd64"
expect_output 1 "an SBOM with a file beside it" "workflow_linux_amd64" admit "${sbom_beside}"

release_waits="$(waits_on "${release_job}")"
count_case
for needed in "${gate_job}" "${build_job}" "${sbom_job}"; do
  if ! grep -qxF "${needed}" <<<"${release_waits}"; then
    fail_case "the release waits on the gate, the build and the SBOM" "job ${release_job} does not wait on ${needed}"
  fi
done

# verify_commands prints every `gh attestation verify` command in the files
# given, a command continued over lines with a backslash joined into one, each
# as "<file>: <command>".
#   verify_commands <file>...
verify_commands() {
  awk '
    FNR == 1 { joined = "" }
    { line = $0 }
    joined != "" { line = joined " " line; joined = "" }
    line ~ /\\$/ { sub(/\\$/, "", line); joined = line; next }
    line ~ /^[ \t]*gh attestation verify / { print FILENAME ": " line }
  ' "$@"
}

verify_files=("${workflow}" "${root}"/*.md "${root}"/docs/content/docs/*.md)
commands="$(verify_commands "${verify_files[@]}")"
count_case
if [[ -z "${commands}" ]]; then
  fail_case "provenance checked against release.yml" "no gh attestation verify was found to check"
fi
unpinned="$(awk '!/--signer-workflow ([^ ]+|\$\{\{ github\.repository \}\})\/\.github\/workflows\/release\.yml( |$)/ \
  || !/--source-ref [^ ]*refs\/tags\// || !/--deny-self-hosted-runners/' <<<"${commands}")"
if [[ -n "${unpinned}" ]]; then
  fail_case "provenance checked against release.yml" \
    "a gh attestation verify leaves the signer, the tag or the runner open:"$'\n'"${unpinned}"
fi

finish_tests
