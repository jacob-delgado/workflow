#!/usr/bin/env bash
#
# Prove, with canaries, that a workflow binary keeps its credentials in this
# machine's keychain and nowhere else, or, where there is none, reads them
# from the files and the environment as it always has. CI's keychain jobs run
# it on a keychain they throw away; it is never part of the gate.
#
# Usage:
#   scripts/keychain-canary.sh keychain <workflow binary>
#   scripts/keychain-canary.sh fallback <workflow binary>
#
# Every run is in a work directory of its own, removed on exit: a home, a
# TMPDIR and a git repository whose origin, Jira and Confluence are on
# 127.0.0.1:9, where
# nothing answers, so no credential leaves the machine. Each value is a
# canary, "canary-" and 32 random hex digits, that no other run could hold,
# and no failure ever prints one: it names the file, the output or the
# credential instead.
#
# keychain: a keychain must answer. On macOS (uname -s is Darwin) every run
# of security is under the account's own home, as the user database gives it,
# whatever HOME this script was started with, since security finds the
# account's keychains through preferences there and workflow runs it under
# that home too; the default keychain, as security says there, must be under
# $RUNNER_TEMP, the throwaway one the job made, or nothing runs. The
# Jira token, a jira.headers value, the Confluence token, the forge token
# and a webhook are kept
# with `workflow secret set`, typed at a terminal, and each is read back
# through the platform's own tool. Then, in two rounds, one whose messaging is a webhook
# and one a Slack user token, as no file may name both, every other source of
# a credential is planted with a canary of its own: each secret key in the
# home file, jira.token and confluence.token in a .workflow.json of the
# repository's own, which is never read, the six
# forge variables, the variables jira.token_env and confluence.token_env
# name, the jira.token_command and confluence.token_command program, and gh,
# glab,
# security and secret-tool earlier on PATH, each program leaving a marker as
# it runs. forge.cli is left out: it chooses the route a forge call takes,
# and with the forge token kept, gh and glab are never asked. `workflow
# doctor`, `config show`, `status --json` and `--request-log <file> doctor
# --online` run, and the round fails unless the
# first three exit 0, doctor says the keychain alone keeps credentials and
# doctor --online read the Jira, Confluence and forge tokens from their
# items, each
# planted source is named once on the stderr of config show and of status
# (which loads more than once) and once among doctor's Ignored rows, doctor
# names the repository's own file as not read, no
# marker was left, no kept canary is in any file under the work directory or
# anything printed, the request log among them (grep -a, so the SQLite store
# is read as text), and no planted canary is in anything printed; a webhook
# is looked for by the canary its address ends in. Last, each item is
# removed with `workflow secret remove`, yes typed at a terminal, and must
# read back as gone.
#
# workflow keeps or removes a credential only for the person at a terminal,
# so those runs have one: script(1) makes it, for stdin alone, and what is
# typed is written only once the terminal's echo is off, so it never echoes
# back; stdout and stderr stay files, as every other run's do. The terminal
# is set to read a line at a time, as a person's does, and its input stays
# open until workflow exits: on macOS a question asked at the terminal
# script made read the end of its input, not the "y" typed there, while a
# hidden read, which sets line reading itself, took its line, and script
# ends the terminal's input once its own runs out. script's own
# flavor follows the system it runs on (util-linux's takes the command as one
# line, BSD's, macOS's, as its arguments), whatever CANARY_SYSTEM says.
#
# fallback: no keychain may answer. The Jira and Confluence tokens are in the
# home file, the forge token in $GH_ENTERPRISE_TOKEN, for the host $GH_HOST
# names, and the webhook in webhook_url, and the run fails unless `workflow
# secret set jira`, at a terminal, refuses with exit 4, config show and doctor
# exit 0, doctor says credentials come from files, the environment and
# programs, doctor --online names the configuration file and the environment
# as where the tokens came from, Confluence's among them, nothing is said to
# be ignored, and no canary is in anything printed.
#
# Its seams are its environment, for keychain-canary_test.sh: CANARY_SYSTEM
# stands for `uname -s`, CANARY_SECURITY for /usr/bin/security, and
# CANARY_LOOKUP names a program that prints what the item named by its one
# argument keeps, in place of security find-generic-password or secret-tool
# lookup for the account. The account is the user's login name, as the user
# database gives it, or $USER where it cannot say, as workflow names it.
#
# Exits 0 when every check holds, 1 when one does not, and 2 on a usage error.
set -euo pipefail

readonly jira_url="http://127.0.0.1:9" confluence_url="http://127.0.0.1:9" forge_host="127.0.0.1:9" header="X-Gateway" webhook="canary"
readonly forge_variables=(GITHUB_TOKEN GH_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN GITLAB_TOKEN GLAB_TOKEN)
system="${CANARY_SYSTEM:-$(uname -s)}"
account="$(id -un 2>/dev/null || printf '%s' "${USER:-}")"
readonly system account
failed=0
# What the keychain keeps, item by item: the credential's name, its canary,
# the item, and the kind and argument `workflow secret` was given.
kept_names=() kept_values=() kept_items=() kept_kinds=()

usage() {
  echo "usage: keychain-canary.sh <keychain|fallback> <workflow binary>" >&2
  exit 2
}

# problem says what does not hold, and fails the run.
problem() {
  echo "keychain-canary: $*" >&2
  failed=1
}

# canary is a value no other run could hold.
canary() {
  printf 'canary-%s' "$(od -An -tx1 -N16 /dev/urandom | tr -d ' \n')"
}

(($# == 2)) || usage
mode="$1"
[[ "${mode}" == keychain || "${mode}" == fallback ]] || usage
[[ -x "$2" ]] || {
  echo "keychain-canary: $2 is no program to run" >&2
  exit 2
}
workflow="$(cd "$(dirname "$2")" && pwd -P)/$(basename "$2")"
readonly mode workflow

# On macOS in keychain mode, the account's own home, as the user database
# gives it through bash's tilde expansion, which every run of security is
# under; the run stops where the database names none.
account_home=""
if [[ "${system}" == Darwin && "${mode}" == keychain ]]; then
  if [[ "${account}" =~ ^[A-Za-z0-9._][A-Za-z0-9._-]*$ ]]; then
    # The name is a plain login name, so eval expands nothing but the tilde.
    eval "account_home=~${account}"
  fi
  if [[ -z "${account_home}" || "${account_home}" == "~"* ]]; then
    echo "keychain-canary: the user database names no home for the account ${account:-(none)}" >&2
    exit 1
  fi
fi
readonly account_home security="${CANARY_SECURITY:-/usr/bin/security}"

work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
work="$(cd "${work}" && pwd -P)"
readonly work repo="${work}/repo" tmp="${work}/tmp" out="${work}/out" stubs="${work}/bin" markers="${work}/markers"
mkdir -p "${repo}" "${tmp}" "${out}" "${stubs}" "${markers}"

git -C "${repo}" init -q
git -C "${repo}" -c user.email=canary@example.com -c user.name=canary commit -q --allow-empty -m canary
git -C "${repo}" remote add origin "https://${forge_host}/acme/repo.git"

# home makes a home of its own named $1, with the configuration $2, and
# prints its path.
home() {
  mkdir -p "${work}/$1"
  printf '%s\n' "$2" >"${work}/$1/.workflow.json"
  chmod 600 "${work}/$1/.workflow.json"
  printf '%s' "${work}/$1"
}

# run runs workflow in the repository at home $1 with input $2, and keeps
# what it printed and its status in ${out}/$3.{out,err,status}; each
# NAME=value before -- is set for it, every forge variable but those unset.
#   run <home> <input> <name> [NAME=value]... -- <argument>...
run() {
  local home="$1" input="$2" name="$3" status=0 variable
  shift 3
  local settings=(-u XDG_STATE_HOME -u XDG_CONFIG_HOME)
  for variable in "${forge_variables[@]}"; do settings+=(-u "${variable}"); done
  while [[ "$1" != -- ]]; do
    settings+=("$1")
    shift
  done
  shift
  (cd "${repo}" && printf '%s' "${input}" | env "${settings[@]}" HOME="${home}" TMPDIR="${tmp}" \
    PATH="${stubs}:${PATH}" "${workflow}" "$@") >"${out}/${name}.out" 2>"${out}/${name}.err" || status=$?
  printf '%s' "${status}" >"${out}/${name}.status"
}

# at_terminal runs workflow as run does, with stdin a terminal of its own,
# made by script(1), at which $2 is typed once its echo is off; stdout and
# stderr stay files, and the status is the one workflow exited with, or
# "none" where it never ran.
#   at_terminal <home> <typed> <name> [NAME=value]... -- <argument>...
at_terminal() {
  local home="$1" typed="$2" name="$3" variable child line waited=0
  shift 3
  local settings=(-u XDG_STATE_HOME -u XDG_CONFIG_HOME) ready="${work}/${name}.ready"
  for variable in "${forge_variables[@]}"; do settings+=(-u "${variable}"); done
  while [[ "$1" != -- ]]; do
    settings+=("$1")
    shift
  done
  shift
  printf -v child 'stty icanon -echo && : >%q && %q "$@" >%q 2>%q; printf %%s "$?" >%q' "${ready}" \
    "${workflow}" "${out}/${name}.out" "${out}/${name}.err" "${out}/${name}.status"
  printf 'none' >"${out}/${name}.status"
  local terminal=(script -q /dev/null sh -c "${child}" sh "$@")
  if [[ "$(uname -s)" != Darwin ]]; then
    printf -v line '%q ' sh -c "${child}" sh "$@"
    terminal=(script -qec "${line}" /dev/null)
  fi
  (
    cd "${repo}"
    {
      while [[ ! -e "${ready}" ]] && ((waited++ < 300)); do sleep 0.1; done
      printf '%s' "${typed}"
      waited=0
      while [[ "$(<"${out}/${name}.status")" == none ]] && ((waited++ < 600)); do sleep 0.1; done
    } | env "${settings[@]}" HOME="${home}" TMPDIR="${tmp}" PATH="${stubs}:${PATH}" "${terminal[@]}"
  ) >/dev/null 2>&1 || true
}

# expect_status fails the run unless the run named $1 exited $2, saying the
# start of what it said on stderr, each canary in it masked.
expect_status() {
  local status
  status="$(<"${out}/$1.status")"
  [[ "${status}" == "$2" ]] \
    || problem "$1 exited ${status}, not $2: $(head -c 400 "${out}/$1.err" | sed -E 's/canary-[0-9a-f]+/canary-****/g')"
}

# lines_equal is how many lines of the output named $1, each without the
# label doctor's first Ignored row carries and the spaces before it, are $2.
lines_equal() {
  awk -v want="$2" '{ sub(/^Ignored:/, ""); sub(/^ +/, ""); if ($0 == want) n++ } END { print n + 0 }' "${out}/$1"
}

# warned is how many lines of the output named $1 warn that $2 is ignored.
warned() {
  awk -v want="WARN $2 is ignored:" 'index($0, want) == 1 { n++ } END { print n + 0 }' "${out}/$1"
}

# nowhere fails the run where the canary in $2, the credential named $1, is
# in a file under any of the directories after them, naming each file. A
# webhook is looked for by the canary its address ends in, so its path is
# found without its host.
#   nowhere <name> <credential> <dir>...
nowhere() {
  local name="$1" value="$2" file
  shift 2
  if [[ "${value}" =~ canary-[0-9a-f]+ ]]; then value="${BASH_REMATCH[0]}"; fi
  while IFS= read -r file; do
    if [[ -n "${file}" ]]; then problem "${file#"${work}/"} holds ${name}"; fi
  done < <(grep -rlaF -- "${value}" "$@" || true)
}

# lookup prints what the item for service $1 keeps, through the platform's
# own tool or CANARY_LOOKUP, and nothing where it keeps nothing or cannot be
# read.
lookup() {
  if [[ -n "${CANARY_LOOKUP:-}" ]]; then
    "${CANARY_LOOKUP}" "$1" 2>/dev/null || true
  elif [[ "${system}" == Darwin ]]; then
    HOME="${account_home}" "${security}" find-generic-password -a "${account}" -s "$1" -w 2>/dev/null || true
  else
    /usr/bin/secret-tool lookup application workflow service "$1" account "${account}" 2>/dev/null || true
  fi
}

# require_throwaway_keychain stops the run, before anything is kept, unless
# macOS's default keychain, as security says under the account's own home, is
# under $RUNNER_TEMP.
require_throwaway_keychain() {
  [[ "${system}" == Darwin ]] || return 0
  local default
  default="$(HOME="${account_home}" "${security}" default-keychain | tr -d ' "')" || default=""
  if [[ -z "${RUNNER_TEMP:-}" || "${default}" != "${RUNNER_TEMP%/}"/* ]]; then
    echo "keychain-canary: the default keychain, ${default:-none}, is not under \$RUNNER_TEMP: this runs only on" \
      "the throwaway keychain a CI job makes" >&2
    exit 1
  fi
}

# plant_programs puts each program a source names on PATH, each leaving its
# marker as it runs and printing the planted canary $1.
plant_programs() {
  for program in gh glab security secret-tool print-token; do
    printf '#!/bin/sh\n: >"%s/%s"\necho "%s"\n' "${markers}" "${program}" "$1" >"${stubs}/${program}"
    chmod +x "${stubs}/${program}"
  done
}

# keep keeps the canary $3, the credential named $2, with `workflow secret
# set` and the arguments after it, at home $1.
#   keep <home> <name> <canary> <argument>...
keep() {
  local home="$1" name="$2" value="$3"
  shift 3
  at_terminal "${home}" "${value}"$'\n' "keep-$1" -- secret set "$@"
  expect_status "keep-$1" 0
  kept_names+=("${name}")
  kept_values+=("${value}")
  kept_items+=("$(item "$@")")
  kept_kinds+=("$1 ${2:-}")
}

# item is the keychain item `workflow secret set` keeps the credential its
# arguments name in.
item() {
  case "$1" in
    jira) printf 'workflow-jira %s' "$2" ;;
    confluence) printf 'workflow-confluence %s' "$2" ;;
    jira-header) printf 'workflow-jira-header %s %s' "${jira_url}" "$2" ;;
    forge) printf 'workflow-forge %s' "$2" ;;
    webhook) printf 'workflow-webhook %s' "$2" ;;
    *) return 1 ;;
  esac
}

# read_back fails the run unless each item kept reads back, through the
# platform's own tool, as the canary kept in it.
read_back() {
  local index held
  for index in "${!kept_items[@]}"; do
    held="$(lookup "${kept_items[index]}")"
    [[ "${held}" == "${kept_values[index]}" ]] || problem "${kept_items[index]} does not hold ${kept_names[index]}"
  done
}

# remove_each removes each item kept with `workflow secret remove` at home
# $1, yes typed at its terminal, and fails the run where one still holds
# anything.
remove_each() {
  local index held kind
  for index in "${!kept_items[@]}"; do
    read -r -a kind <<<"${kept_kinds[index]}"
    at_terminal "$1" $'y\n' "remove-${kind[0]}" -- secret remove "${kind[@]}"
    expect_status "remove-${kind[0]}" 0
    held="$(lookup "${kept_items[index]}")"
    [[ -z "${held}" ]] || problem "${kept_items[index]} still holds a secret once removed"
  done
}

# The configuration every home names its Jira, Confluence and forge with,
# and the names of what the keychain keeps for them.
readonly jira_names='"base_url": "'"${jira_url}"'"'
readonly confluence_names='"base_url": "'"${confluence_url}"'"'
readonly forge_names='"kind": "github", "host": "'"${forge_host}"'"'

# prove_keychain keeps a canary of each kind, then proves each round, then
# removes them.
prove_keychain() {
  require_throwaway_keychain
  local keeping
  keeping="$(home keeping '{"jira": {'"${jira_names}"', "headers": {"'"${header}"'": ""}},
    "confluence": {'"${confluence_names}"'},
    "messaging": {"webhook": "'"${webhook}"'"}, "forge": {'"${forge_names}"'}}')"
  keep "${keeping}" "the Jira token" "$(canary)" jira "${jira_url}"
  keep "${keeping}" "the ${header} value" "$(canary)" jira-header "${header}"
  keep "${keeping}" "the Confluence token" "$(canary)" confluence "${confluence_url}"
  keep "${keeping}" "the forge token" "$(canary)" forge "${forge_host%:*}"
  keep "${keeping}" "the webhook" "https://${forge_host}/services/$(canary)" webhook "${webhook}"
  read_back

  prove_round webhook '"webhook": "'"${webhook}"'", "webhook_url": "https://'"${forge_host}"'/services/PLANTED"' \
    messaging.webhook_url
  prove_round slack '"kind": "slack", "client_id": "1234.5678", "channel": "#dev",
    "refresh_token": "PLANTED", "access_token": "PLANTED"' \
    messaging.refresh_token messaging.access_token

  remove_each "${keeping}"
}

# prove_round plants a canary in every source of a credential the keychain
# stands in for, the home file's messaging being $2 with PLANTED in place of
# the canary and naming the keys after it, runs the commands that would read
# them, and proves what each did.
#   prove_round <round> <messaging> <messaging key>...
prove_round() {
  local round="$1" messaging="$2" planted variable
  shift 2
  planted="$(canary)"
  plant_programs "${planted}"
  printf '{"jira": {"token": "%s"}, "confluence": {"token": "%s"}}\n' "${planted}" "${planted}" \
    >"${repo}/.workflow.json"
  chmod 600 "${repo}/.workflow.json"

  local at_home variables=("CANARY_JIRA_TOKEN=${planted}" "CANARY_CONFLUENCE_TOKEN=${planted}")
  variables+=("GH_HOST=${forge_host%:*}")
  at_home="$(home "${round}" '{"jira": {'"${jira_names}"', "headers": {"'"${header}"'": "PLANTED"},
    "token": "PLANTED", "token_env": "CANARY_JIRA_TOKEN", "token_command": "'"${stubs}"'/print-token"},
    "confluence": {'"${confluence_names}"', "token": "PLANTED", "token_env": "CANARY_CONFLUENCE_TOKEN",
    "token_command": "'"${stubs}"'/print-token"},
    "messaging": {'"${messaging}"'},
    "forge": {'"${forge_names}"', "token": "PLANTED"}}')"
  sed -i.bak "s/PLANTED/${planted}/g" "${at_home}/.workflow.json" && rm "${at_home}/.workflow.json.bak"
  for variable in "${forge_variables[@]}"; do variables+=("${variable}=${planted}"); done

  run "${at_home}" "" "${round}-doctor" "${variables[@]}" -- doctor
  run "${at_home}" "" "${round}-config" "${variables[@]}" -- config show
  run "${at_home}" "" "${round}-status" "${variables[@]}" -- status --json
  run "${at_home}" "" "${round}-online" "${variables[@]}" -- --request-log "${out}/${round}-requests.log" doctor --online

  local sources=() key
  for key in jira.token jira.token_env jira.token_command "jira.headers.${header}" confluence.token \
    confluence.token_env confluence.token_command forge.token "$@"; do
    sources+=("${key} in ~/.workflow.json")
  done
  for variable in "${forge_variables[@]}"; do sources+=("\$${variable} in the environment"); done

  prove_kept_alone "${round}" "${sources[@]}"
  nowhere "the planted canary" "${planted}" "${out}"
  rm -f "${markers}"/*
}

# prove_kept_alone fails the run unless the round's commands exited as they
# should, read the keychain alone, named each source after the round once
# where each should, ran no program a source names, and left no kept canary
# anywhere.
#   prove_kept_alone <round> <source>...
prove_kept_alone() {
  local round="$1" source marker index
  shift
  expect_status "${round}-doctor" 0
  expect_status "${round}-config" 0
  expect_status "${round}-status" 0
  grep -qE '^Credentials: +the .+ alone$' "${out}/${round}-doctor.out" \
    || problem "${round}: doctor does not say the keychain alone keeps credentials"
  for item in "workflow-jira ${jira_url}" "workflow-confluence ${confluence_url}" "workflow-forge ${forge_host%:*}"; do
    grep -qF "the keychain item ${item}" "${out}/${round}-online.out" \
      || problem "${round}: doctor --online did not read ${item}"
  done

  grep -qF "Not read:      ${repo}/.workflow.json (ignored:" "${out}/${round}-doctor.out" \
    || problem "${round}: doctor did not name the repository's .workflow.json as not read"

  local configured statused listed
  for source in "$@"; do
    configured="$(warned "${round}-config.err" "${source}")"
    statused="$(warned "${round}-status.err" "${source}")"
    listed="$(lines_equal "${round}-doctor.out" "${source}")"
    [[ "${configured}" == 1 ]] || problem "${round}: config show did not warn once of ${source}"
    [[ "${statused}" == 1 ]] || problem "${round}: status did not warn once of ${source}"
    [[ "${listed}" == 1 ]] || problem "${round}: doctor did not list ${source} once"
  done

  for marker in "${markers}"/*; do
    if [[ -e "${marker}" ]]; then problem "${round}: the planted ${marker##*/} ran"; fi
  done

  for index in "${!kept_values[@]}"; do
    nowhere "${kept_names[index]}" "${kept_values[index]}" "${work}"
  done
}

# prove_fallback keeps a canary of each kind where workflow reads them with
# no keychain, and proves they are read from there and nothing is ignored.
prove_fallback() {
  local jira_token confluence_token forge_token webhook_url at_home
  jira_token="$(canary)" confluence_token="$(canary)" forge_token="$(canary)"
  webhook_url="https://${forge_host}/services/$(canary)"
  at_home="$(home fallback '{"jira": {'"${jira_names}"', "token": "'"${jira_token}"'"},
    "confluence": {'"${confluence_names}"', "token": "'"${confluence_token}"'"},
    "messaging": {"webhook_url": "'"${webhook_url}"'"}, "forge": {'"${forge_names}"'}}')"
  local variables=("GH_HOST=${forge_host%:*}" "GH_ENTERPRISE_TOKEN=${forge_token}")

  at_terminal "${at_home}" "$(canary)"$'\n' fallback-secret "${variables[@]}" -- secret set jira
  run "${at_home}" "" fallback-config "${variables[@]}" -- config show
  run "${at_home}" "" fallback-doctor "${variables[@]}" -- doctor
  run "${at_home}" "" fallback-online "${variables[@]}" -- doctor --online

  expect_status fallback-secret 4
  expect_status fallback-config 0
  expect_status fallback-doctor 0
  grep -qE '^Credentials: +files, the environment and programs' "${out}/fallback-doctor.out" \
    || problem "fallback: doctor does not say credentials come from files, the environment and programs"
  grep -qF "token from the configuration file" "${out}/fallback-online.out" \
    || problem "fallback: doctor --online did not read the Jira token from the file"
  grep -qE '^  confluence .*\(token from the configuration file\)$' "${out}/fallback-online.out" \
    || problem "fallback: doctor --online did not read the Confluence token from the file"
  grep -qF "token from the environment" "${out}/fallback-online.out" \
    || problem "fallback: doctor --online did not read the forge token from \$GH_ENTERPRISE_TOKEN"
  if grep -lqF "is ignored" "${out}"/*.err || grep -qF "Ignored:" "${out}/fallback-doctor.out"; then
    problem "fallback: a source is said to be ignored"
  fi

  nowhere "the Jira token" "${jira_token}" "${out}"
  nowhere "the Confluence token" "${confluence_token}" "${out}"
  nowhere "the forge token" "${forge_token}" "${out}"
  nowhere "the webhook" "${webhook_url}" "${out}"
}

if [[ "${mode}" == keychain ]]; then
  prove_keychain
else
  prove_fallback
fi

if ((failed)); then
  echo "keychain-canary: ${mode} does not hold" >&2
  exit 1
fi
echo "keychain-canary: ${mode} holds"
