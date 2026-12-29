#!/usr/bin/env bash
#
# Tests for keychain-canary.sh, over a stand-in workflow that keeps what is
# typed at `secret set`'s terminal in a directory of the test's own, removes
# it once yes is typed at `secret remove`'s, refuses both where stdin is no
# terminal, and answers the rest as the real one does, and a stand-in lookup
# that reads that directory. Each check the script makes has a stand-in flawed
# so that the check alone refuses it, failing the run and naming the file, the
# output or the source, never a canary. In keychain mode a stand-in that
# behaves passes, and one fails that leaves a canary under its home, prints a
# kept one, the planted one or a webhook's path without its host, runs
# token_command's program, gh or glab, leaves out a warning or one of doctor's
# Ignored rows, says one twice, says another store keeps credentials or doctor
# --online read a token from elsewhere, keeps another value than it was given,
# keeps an item it was asked to remove, or exits non-zero from secret, config
# show, doctor or status; on macOS, run under a HOME of its own, security is
# asked under the account's own home, and the run stops before anything is
# kept unless the default keychain it names there is under $RUNNER_TEMP. In
# fallback mode a stand-in that behaves passes, and one fails that keeps a
# secret, warns of an ignored source, prints the Jira token, the forge token
# or the webhook, says a keychain keeps credentials or doctor --online read a
# token from it, or exits non-zero from config show or doctor. Anything but a
# mode and a program is a usage error.
#
# Usage:
#   scripts/keychain-canary_test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly canary_script="${here}/keychain-canary.sh"

# shellcheck source=lib/testing.sh
source "${here}/lib/testing.sh"

readonly stub="${workdir}/workflow" lookup="${workdir}/lookup" store="${workdir}/store"
mkdir -p "${store}"

# The stand-in workflow. STUB_FLAW names what it does wrong, if anything;
# STUB_KEYCHAIN=no answers as a system with no keychain.
cat >"${stub}" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
item_file() { printf '%s/%s' "${STUB_STORE}" "$(tr ' /:' '___' <<<"$1")"; }
item() {
  case "$1" in
    jira) printf 'workflow-jira %s' "$2" ;;
    confluence) printf 'workflow-confluence %s' "$2" ;;
    jira-header) printf 'workflow-jira-header http://127.0.0.1:9 %s' "$2" ;;
    forge) printf 'workflow-forge %s' "$2" ;;
    webhook) printf 'workflow-webhook %s' "$2" ;;
  esac
}
flaw() { [[ "${STUB_FLAW:-}" == "$1" ]]; }
keychain() { [[ "${STUB_KEYCHAIN:-yes}" == yes ]]; }
sources() {
  if keychain && grep -q token_command "${HOME}/.workflow.json"; then
    local keys=(jira.headers.X-Gateway jira.token jira.token_command jira.token_env confluence.token_command)
    keys+=(confluence.token_env)
    flaw miss-warning || keys+=(forge.token)
    flaw miss-confluence-warning || keys+=(confluence.token)
    if grep -q client_id "${HOME}/.workflow.json"; then
      keys+=(messaging.access_token messaging.refresh_token)
    else
      keys+=(messaging.webhook_url)
    fi
    for key in "${keys[@]}"; do echo "${key} in ~/.workflow.json"; done
    flaw warn-twice && echo "jira.token in ~/.workflow.json"
    for name in GH_ENTERPRISE_TOKEN GH_TOKEN GITHUB_ENTERPRISE_TOKEN GITHUB_TOKEN GITLAB_TOKEN GLAB_TOKEN; do
      echo "\$${name} in the environment"
    done
  fi
  if flaw warn-in-fallback; then echo "jira.token in ~/.workflow.json"; fi
}
warn() { sources | sed 's/^\(.*\)$/WARN \1 is ignored: keep it in the keychain./' >&2; }
# keychain_said is whether doctor speaks as where a keychain answers, which
# the flaw credentials-elsewhere, or online-elsewhere for doctor --online's
# rows, turns around.
keychain_said() { if keychain; then ! flaw "$1"; else flaw "$1"; fi; }
rows() { if flaw miss-row; then sources | grep -v '^forge\.token '; else sources; fi; }
doctor() {
  if keychain_said credentials-elsewhere; then
    echo "Credentials:   the Secret Service (/usr/bin/secret-tool) alone"
  else
    echo "Credentials:   files, the environment and programs, since there is no D-Bus session"
  fi
  if [[ -f "${PWD}/.workflow.json" ]] && ! flaw miss-ignored-file; then
    echo "Not read:      ${PWD}/.workflow.json (ignored: only ~/.workflow.json is read; move its settings" \
      "into the repositories section there)"
  fi
  rows | awk 'NR == 1 { print "Ignored:       " $0; next } { print "               " $0 }'
}
online() {
  doctor
  if keychain_said online-elsewhere; then
    echo "  jira  unreachable (token from the keychain item workflow-jira http://127.0.0.1:9)"
    echo "  forge unreachable (token from the keychain item workflow-forge 127.0.0.1)"
    echo "  confluence unreachable (token from the keychain item workflow-confluence http://127.0.0.1:9)"
  else
    echo "  jira  unreachable (token from the configuration file)"
    echo "  forge unreachable (token from the environment)"
    echo "  confluence unreachable (token from the configuration file)"
  fi
  if flaw run-token-command; then
    "$(sed -n 's/.*"token_command": "\([^"]*\)".*/\1/p' "${HOME}/.workflow.json" | head -n 1)"
  fi
  if flaw run-gh; then gh >/dev/null; fi
  if flaw run-glab; then glab >/dev/null; fi
  exit 5
}
# config_show prints what config show prints, and what a flaw adds to it:
# the home file, the forge variable, or a webhook's path without its host.
config_show() {
  echo "# configuration"
  if flaw echo; then cat "${STUB_STORE}"/*; fi
  if flaw print-config; then cat "${HOME}/.workflow.json"; fi
  if flaw print-environment; then echo "${GH_ENTERPRISE_TOKEN:-}"; fi
  if flaw leak-webhook-path; then
    cat "${STUB_STORE}"/* "${HOME}/.workflow.json" 2>/dev/null | grep -oE '/services/canary-[0-9a-f]+' || true
  fi
}
if [[ "$1" == --request-log ]]; then
  echo "GET /rest/api/2/myself" >>"$2"
  shift 2
fi
# fail-<command> exits 1 once the command has done its work.
trap 'status=$?; if ((status == 0)) && flaw "fail-${command}"; then exit 1; fi' EXIT
command="$1"
case "$1 ${2:-}" in
  "secret set")
    keychain || { echo "ERROR no keychain here" >&2; exit 4; }
    [[ -t 0 ]] || { echo "ERROR no terminal to answer on; run it at a terminal" >&2; exit 2; }
    read -r value
    flaw not-kept && value="another-value"
    flaw leak-home && echo "${value}" >>"${HOME}/leak.txt"
    printf '%s' "${value}" >"$(item_file "$(item "$3" "${4:-}")")"
    ;;
  "secret remove")
    [[ -t 0 ]] || { echo "ERROR no terminal to answer on; run it at a terminal" >&2; exit 2; }
    read -r answer
    [[ "${answer}" == y ]] || { echo "Nothing removed." >&2; exit 0; }
    flaw not-removed || rm -f "$(item_file "$(item "$3" "${4:-}")")"
    ;;
  "config show") warn; config_show ;;
  "status --json") warn; echo "{}" ;;
  "doctor --online") online ;;
  "doctor ") doctor ;;
  *) echo "unexpected: $*" >&2; exit 64 ;;
esac
STUB

cat >"${lookup}" <<'LOOKUP'
#!/usr/bin/env bash
cat "${STUB_STORE}/$(tr ' /:' '___' <<<"$1")" 2>/dev/null
LOOKUP
chmod +x "${stub}" "${lookup}"

# canary_run runs the script in mode $1 over the stand-in, flawed as $2 says,
# with a keychain unless $3 is no, its store emptied first.
#   canary_run <mode> <flaw> [no]
canary_run() {
  rm -f "${store}"/*
  STUB_STORE="${store}" STUB_FLAW="$2" STUB_KEYCHAIN="${3:-yes}" CANARY_LOOKUP="${lookup}" \
    CANARY_SYSTEM=Linux "${canary_script}" "$1" "${stub}"
}

# expect_no_canary fails the case named $1 when what the last case printed
# holds a canary.
expect_no_canary() {
  count_case
  if grep -qE 'canary-[0-9a-f]{32}' "${case_output}"; then
    fail_case "$1" "a failure printed a canary"
    show_output
  fi
}

# expect_refused runs the script in mode $1 over a stand-in flawed as $2,
# wanting it to fail saying $3 and no canary.
#   expect_refused <mode> <flaw> <text> [no]
expect_refused() {
  expect_output fail "$1 over a stand-in that is $2" "$3" canary_run "$1" "$2" "${4:-yes}"
  expect_no_canary "$1 over a stand-in that is $2 prints no canary"
}

expect_output pass "keychain over a stand-in that behaves" "keychain-canary: keychain holds" canary_run keychain ""

expect_refused keychain leak-home "keeping/leak.txt holds the Jira token"
expect_refused keychain echo "out/webhook-config.out holds the Jira token"
expect_refused keychain run-token-command "webhook: the planted print-token ran"
expect_refused keychain run-gh "webhook: the planted gh ran"
expect_refused keychain run-glab "webhook: the planted glab ran"
expect_refused keychain miss-warning "config show did not warn once of forge.token in ~/.workflow.json"
expect_refused keychain miss-confluence-warning \
  "config show did not warn once of confluence.token in ~/.workflow.json"
expect_refused keychain warn-twice "status did not warn once of jira.token in ~/.workflow.json"
expect_refused keychain not-kept "workflow-jira http://127.0.0.1:9 does not hold the Jira token"
expect_refused keychain not-kept "workflow-confluence http://127.0.0.1:9 does not hold the Confluence token"
expect_refused keychain not-removed "workflow-forge 127.0.0.1 still holds a secret once removed"
expect_refused keychain not-removed "workflow-confluence http://127.0.0.1:9 still holds a secret once removed"
expect_refused keychain print-config "out/webhook-config.out holds the planted canary"
expect_refused keychain leak-webhook-path "out/webhook-config.out holds the webhook"
expect_refused keychain credentials-elsewhere "webhook: doctor does not say the keychain alone keeps credentials"
expect_refused keychain online-elsewhere "webhook: doctor --online did not read workflow-jira http://127.0.0.1:9"
expect_refused keychain online-elsewhere "webhook: doctor --online did not read workflow-forge 127.0.0.1"
expect_refused keychain online-elsewhere \
  "webhook: doctor --online did not read workflow-confluence http://127.0.0.1:9"
expect_refused keychain miss-row "webhook: doctor did not list forge.token in ~/.workflow.json once"
expect_refused keychain miss-ignored-file "webhook: doctor did not name the repository's .workflow.json as not read"
expect_refused keychain fail-config "webhook-config exited 1, not 0"
expect_refused keychain fail-doctor "webhook-doctor exited 1, not 0"
expect_refused keychain fail-status "webhook-status exited 1, not 0"
expect_refused keychain fail-secret "keep-jira exited 1, not 0"
expect_refused keychain fail-secret "remove-jira exited 1, not 0"
expect_refused keychain fail-secret "keep-confluence exited 1, not 0"

expect_output pass "fallback over a stand-in that behaves" "keychain-canary: fallback holds" \
  canary_run fallback "" no
expect_refused fallback warn-in-fallback "fallback: a source is said to be ignored" no
expect_refused fallback "" "fallback-secret exited 0, not 4"
expect_refused fallback print-config "out/fallback-config.out holds the Jira token" no
expect_refused fallback print-config "out/fallback-config.out holds the webhook" no
expect_refused fallback print-config "out/fallback-config.out holds the Confluence token" no
expect_refused fallback print-environment "out/fallback-config.out holds the forge token" no
expect_refused fallback leak-webhook-path "out/fallback-config.out holds the webhook" no
expect_refused fallback credentials-elsewhere \
  "fallback: doctor does not say credentials come from files, the environment and programs" no
expect_refused fallback online-elsewhere "fallback: doctor --online did not read the Jira token from the file" no
expect_refused fallback online-elsewhere \
  "fallback: doctor --online did not read the Confluence token from the file" no
expect_refused fallback online-elsewhere \
  "fallback: doctor --online did not read the forge token from \$GH_ENTERPRISE_TOKEN" no
expect_refused fallback fail-config "fallback-config exited 1, not 0" no
expect_refused fallback fail-doctor "fallback-doctor exited 1, not 0" no

# account_home is the home directory the user database gives the account
# running the tests, where macOS's security finds its keychains.
account_home="$(getent passwd "$(id -un)" | cut -d: -f6)"
readonly account_home

# on_macos runs the script in keychain mode as on macOS, under a HOME of its
# own, with $RUNNER_TEMP $2. Its security, as macOS's does, finds the
# account's preferences only under the account's own home: there it names $1
# the default keychain and finds the items the stand-in workflow kept, and
# under any other HOME it finds no default keychain and no item.
#   on_macos <default keychain> <runner temp>
on_macos() {
  cat >"${workdir}/security" <<SECURITY
#!/usr/bin/env bash
if [[ "\${HOME}" != '${account_home}' ]]; then
  echo "security: no default keychain and no item under \${HOME}" >&2
  exit 44
fi
case "\$1" in
  default-keychain) echo '    "$1"' ;;
  find-generic-password)
    while ((\$#)) && [[ "\$1" != -s ]]; do shift; done
    '${lookup}' "\$2" || exit 44
    ;;
  *) exit 64 ;;
esac
SECURITY
  chmod +x "${workdir}/security"
  rm -f "${store}"/*
  mkdir -p "${workdir}/elsewhere"
  HOME="${workdir}/elsewhere" STUB_STORE="${store}" CANARY_SYSTEM=Darwin CANARY_SECURITY="${workdir}/security" \
    RUNNER_TEMP="$2" "${canary_script}" keychain "${stub}"
}

expect_output pass "macOS whose default keychain, as security says under the account's own home, is under \$RUNNER_TEMP" \
  "keychain-canary: keychain holds" on_macos /runner/temp/canary.keychain-db /runner/temp
expect_output fail "macOS whose default keychain is the login one" "is not under \$RUNNER_TEMP" \
  on_macos /Users/me/Library/Keychains/login.keychain-db /runner/temp
expect_output fail "macOS whose security names no default keychain" "the default keychain, none, is not under" \
  on_macos "" /runner/temp
expect_output fail "macOS with no \$RUNNER_TEMP" "is not under \$RUNNER_TEMP" \
  on_macos /runner/temp/canary.keychain-db ""

expect_exit 2 "no arguments" "${canary_script}"
expect_exit 2 "a mode it does not know" "${canary_script}" everywhere "${stub}"
expect_exit 2 "a program that is not there" "${canary_script}" keychain "${workdir}/missing"

finish_tests
