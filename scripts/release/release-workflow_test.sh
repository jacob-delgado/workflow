#!/usr/bin/env bash
#
# Tests for how .github/workflows/release.yml is put together, read out of
# the workflow as Actions reads it: its jobs, what each one's steps run, and
# which jobs each needs. A release is something people download and cannot
# be taken back, so what the workflow checks before it publishes is held
# here: every job waits on the one that checks the tag is a release of main.
#
# Usage:
#   scripts/release/release-workflow_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly workflow="${here}/../../.github/workflows/release.yml"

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

finish_tests
