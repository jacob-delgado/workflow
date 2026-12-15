#!/usr/bin/env bash
# ci-gate.sh — the verdict of CI's ci-gate job: pass only when every job it
# needs succeeded, but for the skips it allows. Commit messages may skip on a
# push, being pull-request-only by design, as GITHUB_EVENT_NAME, which Actions
# sets in every step, says; with no event named it may not. The Go, web,
# end-to-end and keychain jobs may skip when Changes found the pull request
# changes the docs alone. Any other skip is an `if:` added or mistyped on a
# job that then never ran, and fails as a failure or a cancellation does.
#
# Usage: RESULTS='<toJSON(needs)>' DOCS_ONLY='<true|false>' \
#   GITHUB_EVENT_NAME='<push|pull_request|...>' ci-gate.sh
#
# Prints each job's result. Exits 0 when the gate passes, 1 when it does not.
set -euo pipefail

readonly results="${RESULTS:?RESULTS must hold the needs context as JSON}"
readonly docs_only="${DOCS_ONLY:-}"
readonly event="${GITHUB_EVENT_NAME:-}"

jq -r 'to_entries[] | "  \(.key): \(.value.result)"' <<<"${results}"

blocking="$(jq -r --arg docs "${docs_only}" --arg event "${event}" '
  ["test", "scripts", "branch-coverage", "web", "e2e", "e2e-engines", "e2e-server", "keychain-macos",
    "keychain-linux", "cross"] as $code
  | to_entries[]
  | select(.value.result != "success"
      and (.value.result != "skipped"
        or (((.key == "commit-lint" and $event == "push")
          or ($docs == "true" and (.key | IN($code[])))) | not)))
  | "\(.key): \(.value.result)"' <<<"${results}")"

if [[ -n "${blocking}" ]]; then
  echo "::error::A required job did not succeed:"
  echo "${blocking}"
  exit 1
fi
echo "All required jobs succeeded."
