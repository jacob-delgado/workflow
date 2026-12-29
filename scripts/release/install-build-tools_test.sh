#!/usr/bin/env bash
#
# Tests for install-build-tools.sh. Each case builds a checkout whose
# mise.toml pins Go and task and whose build/tool-checksums.txt pins Go's
# archive, serves a stand-in Go archive from a directory, and runs the script
# with a stand-in uname naming the machine. A Go archive that matches its pin
# is unpacked and builds task at its pin; one that does not, or has no pin,
# is refused before anything is unpacked, and a task that does not build fails
# the run; a machine or a mise.toml the script cannot install for stops it with
# a usage error.
#
# Usage:
#   scripts/release/install-build-tools_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly script="${here}/install-build-tools.sh"

# shellcheck source=../lib/testing.sh
source "${here}/../lib/testing.sh"
# shellcheck source=../lib/toolchain-pins.sh
source "${here}/../lib/toolchain-pins.sh"

readonly downloads="${workdir}/downloads"
readonly go_log="${workdir}/go.log"

# The stand-in Go: it logs what it was asked, and the GOTOOLCHAIN and GOBIN
# it ran under, and `go install` leaves a task in GOBIN as the real one would,
# or fails with GO_STUB_INSTALL_STATUS when that is set.
mkdir -p "${workdir}/archive/go/bin" "${downloads}"
cat >"${workdir}/archive/go/bin/go" <<'STUB'
#!/usr/bin/env bash
printf 'GOTOOLCHAIN=%s GOBIN=%s %s\n' "${GOTOOLCHAIN:-}" "${GOBIN:-}" "$*" >>"${GO_STUB_LOG}"
if [[ "$1" == install && -n "${GO_STUB_INSTALL_STATUS:-}" ]]; then
  exit "${GO_STUB_INSTALL_STATUS}"
fi
if [[ "$1" == install ]]; then
  mkdir -p "${GOBIN}"
  printf '#!/bin/sh\n' >"${GOBIN}/task"
  chmod +x "${GOBIN}/task"
fi
STUB
chmod +x "${workdir}/archive/go/bin/go"
for arch in amd64 arm64; do
  tar -czf "${downloads}/go1.27.5.linux-${arch}.tar.gz" -C "${workdir}/archive" go
done
archive_sha="$(sha256_hex <"${downloads}/go1.27.5.linux-amd64.tar.gz")"
readonly archive_sha
readonly other_sha="0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

# checkout writes a mise.toml pinning a Go and task 3.54.0, and a checksums
# file pinning Go 1.27.5's archive for both architectures to a SHA-256.
#   checkout <dir> <go pin> <sha256>
checkout() {
  mkdir -p "$1/build"
  printf 'go = "%s"\ntask = "3.54.0"\n' "$2" >"$1/mise.toml"
  printf 'go 1.27.5 amd64 %s\ngo 1.27.5 arm64 %s\n' "$3" "$3" >"$1/build/tool-checksums.txt"
}

# machine writes a uname that names a kernel and a machine.
#   machine <dir> <kernel> <machine>
machine() {
  mkdir -p "$1"
  cat >"$1/uname" <<STUB
#!/usr/bin/env bash
case "\$1" in
  -s) echo $2 ;;
  -m) echo $3 ;;
esac
STUB
  chmod +x "$1/uname"
}
machine "${workdir}/linux-amd64" Linux x86_64
machine "${workdir}/linux-arm64" Linux aarch64
machine "${workdir}/darwin" Darwin arm64
machine "${workdir}/linux-riscv64" Linux riscv64

# install runs the script for a checkout on a machine, into a prefix.
#   install <checkout> <machine> <prefix>
install() {
  : >"${go_log}"
  env PATH="$2:${PATH}" BUILD_TOOLS_ROOT="$1" GO_DOWNLOAD_BASE="file://${downloads}" \
    GO_STUB_LOG="${go_log}" GOTOOLCHAIN=auto bash "${script}" "$3"
}

# install_failing_task runs install with a Go whose `go install` fails as a
# build that cannot fetch or compile task does, with a status of go's own.
#   install_failing_task <checkout> <machine> <prefix>
install_failing_task() {
  GO_STUB_INSTALL_STATUS=3 install "$@"
}

pinned="${workdir}/pinned"
checkout "${pinned}" 1.27.5 "${archive_sha}"
expect_exit pass "Go that matches its pin" install "${pinned}" "${workdir}/linux-amd64" "${workdir}/tools"
count_case
if [[ ! -x "${workdir}/tools/go/bin/go" || ! -x "${workdir}/tools/bin/task" ]]; then
  fail_case "Go that matches its pin" "want go in tools/go/bin and task in tools/bin, got: $(find "${workdir}/tools" -type f)"
fi
count_case
if ! grep -qxF "GOTOOLCHAIN=local GOBIN=${workdir}/tools/bin install github.com/go-task/task/v3/cmd/task@v3.54.0" "${go_log}"; then
  fail_case "task built at its pin" "want task@v3.54.0 built by the Go unpacked, and no other, got: $(cat "${go_log}")"
fi

expect_exit pass "an arm64 runner" install "${pinned}" "${workdir}/linux-arm64" "${workdir}/arm64-tools"

tampered="${workdir}/tampered"
checkout "${tampered}" 1.27.5 "${other_sha}"
expect_output 1 "Go that does not match its pin" "does not match the SHA-256 pinned for go 1.27.5 amd64" \
  install "${tampered}" "${workdir}/linux-amd64" "${workdir}/tampered-tools"
count_case
if [[ -e "${workdir}/tampered-tools/go" ]]; then
  fail_case "Go that does not match its pin" "it was unpacked all the same"
fi

unpinned="${workdir}/unpinned"
checkout "${unpinned}" 1.27.6 "${archive_sha}"
cp "${downloads}/go1.27.5.linux-amd64.tar.gz" "${downloads}/go1.27.6.linux-amd64.tar.gz"
expect_output 1 "a Go with no pin" "no pinned SHA-256 for go 1.27.6 amd64" \
  install "${unpinned}" "${workdir}/linux-amd64" "${workdir}/unpinned-tools"

expect_output 1 "a Go with no archive to download" "go1.27.6.linux-arm64.tar.gz" \
  install "${unpinned}" "${workdir}/linux-arm64" "${workdir}/missing-tools"

expect_output 2 "a machine that is not Linux" "Linux" \
  install "${pinned}" "${workdir}/darwin" "${workdir}/darwin-tools"

expect_output 2 "a Linux machine with no Go archive pinned" "riscv64" \
  install "${pinned}" "${workdir}/linux-riscv64" "${workdir}/riscv64-tools"

expect_output 1 "task that does not build" "could not build task 3.54.0" \
  install_failing_task "${pinned}" "${workdir}/linux-amd64" "${workdir}/failing-tools"

no_go="${workdir}/no-go"
checkout "${no_go}" 1.27.5 "${archive_sha}"
printf 'task = "3.54.0"\n' >"${no_go}/mise.toml"
expect_output 2 "a mise.toml that pins no Go" "pins no go" \
  install "${no_go}" "${workdir}/linux-amd64" "${workdir}/no-go-tools"

no_task="${workdir}/no-task"
checkout "${no_task}" 1.27.5 "${archive_sha}"
printf 'go = "1.27.5"\n' >"${no_task}/mise.toml"
expect_output 2 "a mise.toml that pins no task" "pins no task" \
  install "${no_task}" "${workdir}/linux-amd64" "${workdir}/no-task-tools"

expect_exit 2 "no prefix" bash "${script}"

finish_tests
