#!/usr/bin/env bash
#
# Fail if a copy of the mise version differs from mise.toml's min_version.
#
# Usage:
#   scripts/check-mise-version.sh          # the gate
#   scripts/check-mise-version.sh --list   # each source and the version read
#
# mise cannot pin its own binary: it reads mise.toml only once it is installed.
# So wherever mise gets installed the version is stated again — the `version:`
# on every jdx/mise-action step under .github/workflows, and mise_version in
# .devcontainer/postCreate.sh — and min_version is the floor they all install.
# A floor raised alone fails every CI job at its mise-action step; a workflow
# bumped alone runs a mise nobody else does. So every copy must equal the floor,
# and a mise-action step with no version, installing whatever mise is newest,
# fails too.
#
# A version names a release, not the binary downloaded for it, which whoever
# can replace the release's assets can change. So every mise-action step also
# names, in `sha256:`, the binary it verifies before installing, and it must
# be the one scripts/mise-binary-checksums.txt pins for min_version on the
# step's runner: macOS (macos-arm64) for a job that runs on macos-*, and
# Linux (linux-x64) for any other.
#
# Paths are read from the current directory, so `task` runs it from the repo
# root and its own test runs it against a fixture tree.
set -euo pipefail

# A bracket expression matching either YAML quote, handed to awk as a variable
# because a single quote cannot sit inside the single-quoted programs below.
readonly quotes="[\"']"

fail() {
  echo "check-mise-version: $*" >&2
  exit 1
}

# assignment prints "<file>:<line><TAB><value>" for the first line of a file
# that matches a pattern, the value being what follows its `=`, unquoted. It
# fails rather than letting an empty match pass as agreement.
assignment() {
  local file="$1" pattern="$2" row
  [[ -f "${file}" ]] || fail "no ${file}"
  row="$(awk -v pattern="${pattern}" -v quotes="${quotes}" '
    $0 ~ pattern {
      value = $0
      sub(/^[^=]*=[ \t]*/, "", value)
      sub(/[ \t]+#.*$/, "", value)
      gsub(quotes, "", value)
      print FILENAME ":" FNR "\t" value
      exit
    }' "${file}")"
  [[ -n "${row}" ]] || fail "could not read the mise version from ${file}"
  echo "${row}"
}

# workflow_steps prints one "<file>:<line><TAB><version>" row per jdx/mise-action
# step in the workflows. A step's keys sit at the column of its `uses:`, so a
# line indented less ends the step, and a `version:` before that is the one the
# step installs. A step that names no version prints an empty value, pointing at
# its `uses:` line.
workflow_steps() {
  local workflows=() workflow
  for workflow in .github/workflows/*.yml .github/workflows/*.yaml; do
    if [[ -f "${workflow}" ]]; then
      workflows+=("${workflow}")
    fi
  done
  ((${#workflows[@]} > 0)) || return 0

  awk -v quotes="${quotes}" '
    function indent(line) {
      match(line, /[^ ]/)
      return RSTART - 1
    }
    function unquote(text) {
      sub(/^[ \t]+/, "", text)
      sub(/[ \t]+#.*$/, "", text)
      sub(/[ \t]+$/, "", text)
      gsub(quotes, "", text)
      return text
    }
    function close_step() {
      # A step with no sha256 prints "-" for it, since read takes runs of
      # tabs as one.
      if (open) print where "\t" version "\t" summed "\t" (sum == "" ? "-" : sum) "\t" runner
      open = 0
    }
    FNR == 1 { close_step(); runner = "" }
    $0 ~ /^  [A-Za-z0-9_-]+:[ \t]*$/ { close_step(); runner = "" }
    $0 ~ /^    runs-on:/ {
      value = $0
      sub(/^[ \t]*runs-on:/, "", value)
      runner = unquote(value)
    }
    open && $0 !~ /^[ \t]*(#.*)?$/ {
      if (indent($0) < key) {
        close_step()
      } else if ($0 ~ /^[ \t]*version:/) {
        value = $0
        sub(/^[ \t]*version:/, "", value)
        version = unquote(value)
        where = FILENAME ":" FNR
      } else if ($0 ~ /^[ \t]*sha256:/) {
        value = $0
        sub(/^[ \t]*sha256:/, "", value)
        sum = unquote(value)
        summed = FILENAME ":" FNR
      }
    }
    !open && $0 ~ "^[ \t]*(-[ \t]+)?uses:[ \t]*" quotes "?jdx/mise-action@" {
      open = 1
      version = ""
      sum = ""
      where = FILENAME ":" FNR
      summed = where
      key = index($0, "uses:") - 1
    }
    END { close_step() }
  ' "${workflows[@]}"
}

floor_row="$(assignment "mise.toml" '^min_version[ \t]*=')"
devcontainer_row="$(assignment ".devcontainer/postCreate.sh" '^readonly mise_version=')"
steps="$(workflow_steps)"
[[ -n "${steps}" ]] \
  || fail "read no jdx/mise-action step under .github/workflows, so nothing was held to min_version"

readonly floor="${floor_row#*$'\t'}"
step_versions="$(cut -f 1,2 <<<"${steps}")"
readonly copies="${step_versions}"$'\n'"${devcontainer_row}"

if [[ "${1:-}" == "--list" ]]; then
  while IFS=$'\t' read -r where version; do
    printf '%-40s %s\n' "${where}" "${version:-(none)}"
  done <<<"${floor_row}"$'\n'"${copies}"
  exit 0
fi

if [[ -n "${1:-}" ]]; then
  sed -n '3,7p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//' >&2
  exit 2
fi

drift=""
count=0
while IFS=$'\t' read -r where version; do
  count=$((count + 1))
  if [[ -z "${version}" ]]; then
    drift+="  ${where}: states no version"$'\n'
  elif [[ "${version}" != "${floor}" ]]; then
    drift+="  ${where}: ${version}"$'\n'
  fi
done <<<"${copies}"

if [[ -n "${drift}" ]]; then
  echo "check-mise-version: these copies differ from min_version, ${floor_row%%$'\t'*}: ${floor}" >&2
  printf '%s' "${drift}" >&2
  echo "Install one mise everywhere: move every copy with min_version, and the devcontainer's checksums with its copy." >&2
  exit 1
fi

readonly checksums="scripts/mise-binary-checksums.txt"
[[ -f "${checksums}" ]] || fail "no ${checksums}"

# pinned prints the SHA-256 the checksums file pins for min_version's binary
# on a platform, or nothing.
#   pinned <platform>
pinned() {
  awk -v version="${floor}" -v platform="$1" '$1 == version && $2 == platform { print $3; exit }' "${checksums}"
}

# platform_of prints the platform a job's runs-on downloads mise for.
#   platform_of <runs-on>
platform_of() {
  if [[ "$1" == macos-* ]]; then
    echo macos-arm64
  else
    echo linux-x64
  fi
}

unverified=""
while IFS=$'\t' read -r _ _ summed sum runner; do
  platform="$(platform_of "${runner}")"
  want="$(pinned "${platform}")"
  if [[ -z "${want}" ]]; then
    fail "no ${platform} checksum pinned for mise ${floor} in ${checksums}"
  elif [[ "${sum}" == - ]]; then
    unverified+="  ${summed}: verifies no binary"$'\n'
  elif [[ "${sum}" != "${want}" ]]; then
    unverified+="  ${summed}: verifies ${sum}, not ${platform}'s pinned ${want}"$'\n'
  fi
done <<<"${steps}"

if [[ -n "${unverified}" ]]; then
  echo "check-mise-version: these mise-action steps do not verify the binary ${checksums} pins:" >&2
  printf '%s' "${unverified}" >&2
  echo "Give each step the sha256 of mise ${floor}'s binary for its runner, as ${checksums} pins it." >&2
  exit 1
fi

echo "check-mise-version: all ${count} copies install mise ${floor}, mise.toml's min_version, each step its pinned binary."
