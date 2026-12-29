#!/usr/bin/env bash
# Install the release build's two tools, Go and task, at mise.toml's pins.
#
# Usage:
#   scripts/release/install-build-tools.sh <prefix>
#
# .github/workflows/release.yml's build job runs this, and installs nothing
# else: that job compiles what people download, so it runs no linter, no
# node and none of the gate's other tools, whose job runs apart. Go is
# downloaded from where go.dev/dl sends its downloads and must match the
# SHA-256 build/tool-checksums.txt pins for its version and architecture
# (scripts/verify-download.sh), checked before anything is unpacked: a hash
# fetched beside the download proves the file was not truncated, not that it
# was not replaced. task is built from source by that Go with `go install`,
# whose module Go's checksum database verifies, as build/Dockerfile builds it.
# Go lands in <prefix>/go/bin and task in <prefix>/bin.
#
# Environment, the seams its test sets:
#   BUILD_TOOLS_ROOT  the checkout whose mise.toml and build/tool-checksums.txt
#                     it reads; this script's own by default.
#   GO_DOWNLOAD_BASE  where Go's archives are downloaded from;
#                     https://dl.google.com/go by default.
#
# Exits 0 once both are in; 1 when a download fails or does not match its
# pin, or task does not build; and 2 without a prefix, when mise.toml pins no
# Go or no task, or on a machine other than Linux on amd64 or arm64.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly here
root="${BUILD_TOOLS_ROOT:-$(cd "${here}/../.." && pwd)}"
readonly root
readonly download_base="${GO_DOWNLOAD_BASE:-https://dl.google.com/go}"

# shellcheck source=../lib/toolchain-pins.sh
source "${here}/../lib/toolchain-pins.sh"

if (($# != 1)); then
  sed -n '4,5p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//' >&2
  exit 2
fi
readonly prefix="$1"

# pin prints mise.toml's pin for a tool, or stops the run when it has none.
#   pin <tool>
pin() {
  local version
  version="$(mise_pin "$1" <"${root}/mise.toml")"
  if [[ -z "${version}" ]]; then
    echo "install-build-tools: ${root}/mise.toml pins no $1" >&2
    exit 2
  fi
  printf '%s' "${version}"
}

# go_arch prints the architecture Go's archives name this machine by, or stops
# the run on a machine the release build does not run on.
go_arch() {
  if [[ "$(uname -s)" != Linux ]]; then
    echo "install-build-tools: the release build runs on Linux, not $(uname -s)" >&2
    exit 2
  fi
  case "$(uname -m)" in
    x86_64 | amd64) printf 'amd64' ;;
    aarch64 | arm64) printf 'arm64' ;;
    *)
      echo "install-build-tools: no Go archive is pinned for a $(uname -m) machine" >&2
      exit 2
      ;;
  esac
}

go_version="$(pin go)"
task_version="$(pin task)"
arch="$(go_arch)"
readonly go_version task_version arch

archive="$(mktemp)"
readonly archive
trap 'rm -f "${archive}"' EXIT

readonly url="${download_base}/go${go_version}.linux-${arch}.tar.gz"
if ! curl -fsSL --retry 3 -o "${archive}" "${url}"; then
  echo "install-build-tools: could not download ${url}" >&2
  exit 1
fi
"${here}/../verify-download.sh" "${root}/build/tool-checksums.txt" "${archive}" go "${go_version}" "${arch}"

mkdir -p "${prefix}"
tar -xzf "${archive}" -C "${prefix}"

# GOTOOLCHAIN=local: the Go just verified builds task, never one go.mod or
# the environment would have it download in its place.
if ! GOTOOLCHAIN=local GOBIN="${prefix}/bin" \
  "${prefix}/go/bin/go" install "github.com/go-task/task/v3/cmd/task@v${task_version}"; then
  echo "install-build-tools: could not build task ${task_version} with Go ${go_version}" >&2
  exit 1
fi

echo "install-build-tools: Go ${go_version} in ${prefix}/go/bin, task ${task_version} in ${prefix}/bin"
