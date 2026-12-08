#!/usr/bin/env bash
#
# Run the gate as the non-root gate user against one commit of a worktree, in
# a checkout that user owns, with the toolchain scripts/cloud-session-setup.sh
# installs.
#
# Usage:
#   scripts/gate-as-dev.sh <worktree> [task...]
#   GATE_BASE=<ref> scripts/gate-as-dev.sh <worktree>
#
# A Claude Code cloud session runs as root, and root reads any file: the tests
# that make one unreadable skip under it, and gobco's verdict does not hold
# (CLAUDE.md, Testing). So the run is handed to the gate user (GATE_USER, dev),
# which fetches the worktree's HEAD into ~/gate and runs task there, one task
# at a time; given no task, the steps of `task check`, or `task check:docs`
# when scripts/docs-only.sh, as GATE_BASE holds it, finds the worktree changes
# the docs alone since GATE_BASE (origin/main by default). The gate checks what
# is committed: uncommitted changes are left out, and it says so. The gate
# user's checkout keeps only the origin/main it was cloned with, so the commit
# GATE_BASE names in the worktree is named for it to fetch as refs/gate/base,
# and handed on as GATE_BASE, which scripts/gobco-report.sh judges a change's
# lines against; a worktree that holds no such base hands on none, and the
# gate says so. One run goes at a time, since every run shares that checkout,
# and refs/gate/base and refs/gate/head with it; a second waits for the first
# (GATE_LOCK_WAIT seconds, an hour by default). Two locks say a run is going:
# GATE_LOCK, which root's half holds, and GATE_RUN_LOCK, which root's half
# holds until it hands over and the gate user's half from then on, through
# flock, so a gate user's half that outlives root's, killed, still holds the
# run off its checkout. scripts/cloud-session-setup.sh waits for both before it
# changes the toolchain. The gate user's half runs a copy of the text root's
# half started with, written under the lock into ${GATE_TOOLS}/run, so a setup
# that installs another gate-as-dev while a run waits changes only the runs
# that start after it.
#
# The toolchain is one, installed from the pins of whichever checkout ran the
# setup last, so before a run the gate checks the commit's pins are the ones
# it was installed from: the setup stamps the toolchain with the digest of its
# checkout's pins, which lib/toolchain-pins.sh reads from the commit for both,
# and a commit that moves nothing the setup installs from is gated as it is.
#
# The gate user gets an environment of named variables alone, so none of
# root's credentials reach the code under test, and not the descriptors the
# locks are held on, so nothing it leaves running holds a lock past the run.
# It gets a temporary directory of its own too, made fresh under ~/.cache, so
# the fixed names tools keep in /tmp are never root's, and starts in /, which
# it can read wherever root started the run. It reaches the tools through
# the toolchain's own directories, ahead of root's PATH, and trusts the
# session's proxy through copies of the certificate files root names: root's
# links in ~/.local/bin, and the certificates, may sit under a /root no other
# user can read, as a cloud session's image has kept it since December 2026.
#
# The session's disk is a fixed allowance that df reports as free space, and a
# race-and-coverage build fills about 7 GB of Go build cache. Under 10 GB free
# the gate user's cache is cleared first, and under 8 GB even so the run does
# not start. Between steps it checks again: under 3 GB the gate user's cache
# is cleared, and under 2 GB even so the run stops before the next step can
# die part way with "no space left on device".
#
# Exits with the failing step's own status, or task's own when it cannot list
# check's steps, or git's own when the gate user cannot ready its checkout
# (trust the repository, clone it, or fetch, check out or clean the commit);
# 1 when the disk has no room, another run holds the lock too long, or a
# certificate file cannot be copied for the gate user; and 2 when no worktree
# is named or the path named is none or has no commit, the gate user does not
# exist or cannot find task, the toolchain was not set up from the commit's
# pins, or `task check` has a step that is not a task of its own.
set -euo pipefail

# Read first, before any wait: bash reads a script as it runs it, and a setup
# may install another one over this path while the run waits for its lock.
self_text="$(<"${BASH_SOURCE[0]}")"
readonly self_text
readonly gate_user="${GATE_USER:-dev}"
readonly gate_home="/home/${gate_user}"
readonly tools="${GATE_TOOLS:-/opt/workflow-tools}"
readonly lock_file="${GATE_LOCK:-/tmp/gate-as-dev.lock}"
readonly run_lock_file="${GATE_RUN_LOCK:-/tmp/gate-as-dev-run.lock}"
readonly lock_wait="${GATE_LOCK_WAIT:-3600}"
readonly base="${GATE_BASE:-origin/main}"
readonly need_gb=10 floor_gb=8 step_need_gb=3 step_floor_gb=2

# The variables the gate user's environment is built from, when root has them:
# the locale and terminal, the proxy the session reaches the network through,
# and where Playwright finds its browsers and which Chromium it launches. PATH
# is handed on behind the toolchain's directories, and each certificate file
# as a copy (gate_environment).
readonly passed_on=(LANG TERM
  HTTPS_PROXY https_proxy HTTP_PROXY http_proxy NO_PROXY no_proxy
  PLAYWRIGHT_BROWSERS_PATH PLAYWRIGHT_CHROMIUM_EXECUTABLE)
readonly cert_vars=(SSL_CERT_FILE NODE_EXTRA_CA_CERTS GIT_SSL_CAINFO CURL_CA_BUNDLE)

# free_gb prints the whole gigabytes free on /.
free_gb() {
  df -Pk / | awk 'NR == 2 { print int($4 / 1048576) }'
}

# make_room clears the gate user's Go build cache when the disk is short of
# room for a run, and stops when that still leaves too little.
make_room() {
  local free
  free="$(free_gb)"
  echo "gate-as-dev: ${free} GB free on / before the run"
  ((free >= need_gb)) && return 0
  echo "gate-as-dev: under ${need_gb} GB free, so clearing ${gate_user}'s Go build cache" >&2
  runuser -u "${gate_user}" -- env -i HOME="${gate_home}" GOCACHE="${gate_home}/.cache/go-build" \
    GOTOOLCHAIN=local "${tools}/go/bin/go" clean -cache {lock}>&- {run_lock}>&-
  free="$(free_gb)"
  if ((free < floor_gb)); then
    echo "gate-as-dev: still only ${free} GB free; free space before running the gate" >&2
    exit 1
  fi
}

# wait_for waits for a lock on an open descriptor, saying so when another run
# holds it, and stops the run when it is held too long.
#   wait_for <descriptor> <file>
wait_for() {
  flock -n "$1" && return 0
  echo "gate-as-dev: waiting for another gate run to finish" >&2
  if ! flock -w "${lock_wait}" "$1"; then
    echo "gate-as-dev: another gate run has held $2 for ${lock_wait} s" >&2
    exit 1
  fi
}

# take_lock waits for any gate run already going, root's half or the gate
# user's, and holds both locks for this one: the first until the script exits,
# the run lock until the gate user's half takes it over. The run lock can be
# read by all, which is all flock needs of it.
take_lock() {
  exec {lock}>"${lock_file}"
  wait_for "${lock}" "${lock_file}"
  exec {run_lock}>"${run_lock_file}"
  chmod 0644 "${run_lock_file}"
  wait_for "${run_lock}" "${run_lock_file}"
}

# run_copy writes the text this run began with to the copy the gate user's
# half runs, in a directory only root writes and any user reads, whatever
# root's umask, and prints its path. The run lock, held from here to the
# run's end, keeps the copy as written.
run_copy() {
  local copy="${tools}/run/gate-as-dev"
  mkdir -p "${copy%/*}"
  chmod 0755 "${copy%/*}"
  printf '%s\n' "${self_text}" >"${copy}.new"
  chmod 0644 "${copy}.new"
  mv -f "${copy}.new" "${copy}"
  echo "${copy}"
}

# gate_environment sets gate_env to the variables root hands the gate user:
# PATH behind the toolchain's own directories, the passed_on root has, and
# each certificate variable root has. A certificate file is copied beside the
# run's copy, under the run lock, written whole and renamed into place as that
# copy is, readable by any user, and named there: a snapshot for this run, so
# a bundle the session rotates mid-run reaches the next run. A value that
# names no regular file root reads, or a file holding a private key, which no
# other user may read, is handed on as it is, for the gate user's tools to
# report. It runs in this shell, never a subshell, so a copy that fails stops
# the run.
gate_environment() {
  local name file cert_copy
  gate_env=("PATH=${tools}/bin:${tools}/go/bin:${tools}/node/bin:${PATH}")
  for name in "${passed_on[@]}"; do
    if [[ -n "${!name:-}" ]]; then gate_env+=("${name}=${!name}"); fi
  done
  mkdir -p "${tools}/run"
  for name in "${cert_vars[@]}"; do
    file="${!name:-}"
    [[ -n "${file}" ]] || continue
    if [[ -f "${file}" && -r "${file}" ]] && ! grep -q 'PRIVATE KEY' "${file}"; then
      cert_copy="${tools}/run/${name}.pem"
      install -m 0644 "${file}" "${cert_copy}.new"
      mv -f "${cert_copy}.new" "${cert_copy}"
      gate_env+=("${name}=${cert_copy}")
    else
      gate_env+=("${name}=${file}")
    fi
  done
}

# commit_file prints a file as a commit holds it.
#   commit_file <worktree> <sha> <path>
commit_file() {
  git -C "$1" show "$2:$3" 2>/dev/null
}

# check_pins stops the run when the toolchain was not set up from the commit's
# pins: a run would judge the commit with tools it does not pin. It reads them
# with the library the setup installs beside its copy of this script, found
# through the link on PATH; the gate user's half, whose PATH may reach no
# readlink, never sources it.
#   check_pins <worktree> <sha>
check_pins() {
  local digest
  # shellcheck source=lib/toolchain-pins.sh
  source "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/lib/toolchain-pins.sh"
  digest="$(toolchain_digest commit_file "$1" "$2")"
  [[ -e "${tools}/stamps/pins@${digest}" ]] && return 0
  echo "gate-as-dev: the toolchain in ${tools} was not set up from the pins ${2:0:8} holds;" \
    "run setup for this worktree: bash $1/scripts/cloud-session-setup.sh" >&2
  exit 2
}

# docs_only_tasks prints check:docs when the worktree changes the docs alone
# since the base, and nothing otherwise, so a change it cannot classify gets
# the whole of check. It asks scripts/docs-only.sh as the base holds it, as CI
# does: the gate runs from PATH as setup installed it, with no copy beside it,
# and a change cannot rewrite the copy that classifies it.
#   docs_only_tasks <worktree>
docs_only_tasks() {
  local classifier
  classifier="$(git -C "$1" show "${base}:scripts/docs-only.sh" 2>/dev/null || true)"
  if [[ -n "${classifier}" ]] && (cd "$1" && bash -c "${classifier}" docs-only.sh "${base}" >/dev/null 2>&1); then
    echo "gate-as-dev: the change since ${base} is docs only, so this runs task check:docs" >&2
    echo check:docs
  fi
}

# name_base names the commit the base is at in a worktree as refs/gate/base,
# for the gate user to fetch, and prints that ref; where the worktree holds no
# such base it takes back any earlier one, says so, and prints nothing.
#   name_base <worktree>
name_base() {
  local base_sha
  if base_sha="$(git -C "$1" rev-parse --verify --quiet "${base}^{commit}")"; then
    git -C "$1" update-ref refs/gate/base "${base_sha}"
    echo refs/gate/base
    return
  fi
  git -C "$1" update-ref -d refs/gate/base
  echo "gate-as-dev: $1 holds no ${base}, so no line is judged changed against a base" >&2
}

# hand_over names the worktree's HEAD for the gate user to fetch and runs the
# rest of the text this run began with as that user. Given no task, it runs
# check:docs for a docs-only change and the steps of check for any other.
#   hand_over <worktree> [task...]
hand_over() {
  local src common sha copy docs handed_base
  local -a gate_env
  if ! id "${gate_user}" >/dev/null 2>&1; then
    echo "gate-as-dev: no user ${gate_user}; scripts/cloud-session-setup.sh makes it" >&2
    exit 2
  fi
  if ! src="$(git -C "$1" rev-parse --show-toplevel 2>/dev/null)"; then
    echo "gate-as-dev: $1 is no git worktree" >&2
    exit 2
  fi
  shift
  common="$(git -C "${src}" rev-parse --path-format=absolute --git-common-dir)"
  if ! sha="$(git -C "${src}" rev-parse --verify --quiet HEAD)"; then
    echo "gate-as-dev: ${src} has no commit to gate" >&2
    exit 2
  fi
  if (($# == 0)); then
    docs="$(docs_only_tasks "${src}")"
    if [[ -n "${docs}" ]]; then set -- "${docs}"; fi
  fi
  if [[ -n "$(git -C "${src}" status --porcelain)" ]]; then
    echo "gate-as-dev: ${src} has uncommitted changes; the gate checks HEAD (${sha:0:8}) only" >&2
  fi
  take_lock
  # Named under the lock, as refs/gate/head is, so a run waiting on it
  # cannot move the base a run going has yet to fetch.
  handed_base="$(name_base "${src}")"
  check_pins "${src}" "${sha}"
  # runuser keeps the directory it is started in, which the gate user may not
  # read, as a worktree under root's 0700 /tmp/claude-0 is. Only now, since
  # check_pins finds its library through this script's path, which is
  # relative to that directory when the run began as `bash scripts/...`.
  cd /
  make_room
  copy="$(run_copy)"
  trap 'echo "gate-as-dev: $(free_gb) GB free on / after the run"' EXIT
  # A detached HEAD is no ref the gate user can fetch, so name the commit.
  git -C "${src}" update-ref refs/gate/head "${sha}"
  gate_environment
  exec {run_lock}>&-
  runuser -u "${gate_user}" -- env -i "${gate_env[@]}" \
    HOME="${gate_home}" USER="${gate_user}" LOGNAME="${gate_user}" \
    GOPATH="${gate_home}/go" GOCACHE="${gate_home}/.cache/go-build" GOFLAGS="" GOTOOLCHAIN=local \
    XDG_CACHE_HOME="${gate_home}/.cache" COREPACK_HOME="${gate_home}/.cache/node/corepack" \
    COREPACK_NPM_REGISTRY=https://registry.npmjs.org COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    NPM_CONFIG_USERCONFIG="${gate_home}/.npmrc" GATE_BASE="${handed_base}" \
    flock -o -w "${lock_wait}" "${run_lock_file}" bash "${copy}" --as-gate-user "${common}" "${sha}" "$@" {lock}>&-
}

# check_steps prints the steps of `task check`, one per line, but vuln when
# vuln.go.dev cannot be reached. It stops on a step that is no task of its
# own, which could not be run alone, and with task's own status when task
# cannot list them.
check_steps() {
  local line commands vuln_reachable=yes
  if ! curl -fsS -o /dev/null --max-time 10 https://vuln.go.dev/index/db.json.gz; then
    vuln_reachable=""
    # With vuln.go.dev refused, govulncheck cannot read its database, so vuln
    # is left to CI and check's other steps run.
    echo "gate-as-dev: vuln.go.dev cannot be reached from here, so this runs all of check but vuln; CI runs vuln" >&2
  fi
  # A command substitution runs without set -e, so its failure is passed on
  # here rather than read as a check with no steps.
  commands="$(task --summary check | sed -n '/^commands:$/,$p' | sed -n 's/^ - //p')" || exit "$?"
  while IFS= read -r line; do
    if [[ "${line}" != "Task: "* ]]; then
      echo "gate-as-dev: check runs '${line}', which is no task of its own, so it cannot be run a step at a time" >&2
      exit 2
    fi
    [[ "${line}" == "Task: vuln" && -z "${vuln_reachable}" ]] || echo "${line#Task: }"
  done <<<"${commands}"
}

# step_room clears the gate user's own Go build cache when the disk is short
# between steps, and stops when that still leaves too little.
#   step_room <step just run>
step_room() {
  local free
  free="$(free_gb)"
  ((free >= step_need_gb)) && return 0
  go clean -cache
  free="$(free_gb)"
  if ((free < step_floor_gb)); then
    echo "gate-as-dev: only ${free} GB free after $1; stopping before the next step" >&2
    exit 1
  fi
}

# fresh_tmpdir gives the run a temporary directory of the gate user's own.
# Root's tools keep fixed names in /tmp, golangci-lint's lock and the cli test
# worlds among them, and a root-owned 0600 one there refuses the gate user.
# One run holds the lock at a time, so what is in it is a past run's. A test
# binary cut short, by its timeout or by the gate being killed, never runs the
# cleanup that opens a directory it sealed, so everything is opened first.
fresh_tmpdir() {
  export TMPDIR="${HOME}/.cache/tmp"
  if [[ -e "${TMPDIR}" ]]; then chmod -R u+rwx "${TMPDIR}"; fi
  rm -rf "${TMPDIR}"
  mkdir -p "${TMPDIR%/*}"
  mkdir -m 0700 "${TMPDIR}"
}

# run_tasks checks a commit out in the gate user's own checkout and runs the
# tasks asked for there, or the steps of `task check`, one at a time.
#   run_tasks <common git dir> <sha> [task...]
run_tasks() {
  local common="$1" sha="$2" checkout="${HOME}/gate" index status listed
  local -a steps
  shift 2
  if ! command -v task >/dev/null; then
    echo "gate-as-dev: $(id -un) finds no task on PATH; run scripts/cloud-session-setup.sh" >&2
    exit 2
  fi
  fresh_tmpdir
  git config --global --get-all safe.directory | grep -qxF "${common}" \
    || git config --global --add safe.directory "${common}"
  if [[ ! -d "${checkout}/.git" ]]; then
    git clone --quiet --no-checkout "${common}" "${checkout}"
  fi
  git -C "${checkout}" fetch --quiet --no-tags "${common}" "+refs/gate/head:refs/gate/head"
  if [[ -n "${GATE_BASE:-}" ]]; then
    git -C "${checkout}" fetch --quiet --no-tags "${common}" "+${GATE_BASE}:${GATE_BASE}"
  fi
  export GATE_BASE="${GATE_BASE:-}"
  git -C "${checkout}" checkout --quiet --force --detach "${sha}"
  git -C "${checkout}" clean -ffdxq -e web/node_modules -e tmp/
  cd "${checkout}"
  echo "gate-as-dev: $(git log --oneline -1) as $(id -un)"
  if (($# > 0)); then
    steps=("$@")
  else
    listed="$(check_steps)"
    mapfile -t steps <<<"${listed}"
  fi
  for index in "${!steps[@]}"; do
    status=0
    task "${steps[index]}" || status=$?
    ((status == 0)) || exit "${status}"
    ((index == ${#steps[@]} - 1)) || step_room "${steps[index]}"
  done
}

if [[ "${1:-}" == --as-gate-user ]]; then
  shift
  run_tasks "$@"
  exit 0
fi

if (($# < 1)); then
  echo "Usage: gate-as-dev <worktree> [task...]" >&2
  exit 2
fi

hand_over "$@"
