# shellcheck shell=bash
# shellcheck disable=SC2154 # get, github_api, at and github_get are the gate's
#
# Dating what runs in every job beside the package files: an action a
# workflow pins by commit, by the release of the tag its comment names, or
# that tag's commit; and an image mcr.microsoft.com serves, by its
# linux/amd64 configuration's created date. Each prints what it found or
# nothing, and never fails, as every lookup of the gate does; and the files
# that pin them, read as they stand at a revision.
#
# Sourced, never run, by check-dependency-age.sh once its helpers are defined:
#
#   # shellcheck source=lib/dependency-dates.sh
#   source "${here}/lib/dependency-dates.sh"

# action_published prints when an action's tag was published: its release,
# or, for a tag released without one, its commit.
#   action_published <owner/repo> <tag>
action_published() {
  local published commit
  published="$(tag_published "$1" "$2")"
  if [[ -z "${published}" ]]; then
    commit="$(github_get "/repos/$1/commits/$2")"
    published="$(jq -r '.commit.committer.date // empty' <<<"${commit}" 2>/dev/null || true)"
  fi
  printf '%s' "${published}"
}

# registry_get prints mcr.microsoft.com's answer for an image's manifest or
# blob, a manifest asked for in any form the registry keeps one in.
#   registry_get <repository> <manifests/digest|blobs/digest>
registry_get() {
  "${get[@]}" -H "Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, \
application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json" \
    "https://mcr.microsoft.com/v2/$1/$2" 2>/dev/null || true
}

# image_published prints when an image's digest was built, as its
# linux/amd64 configuration's created date records it, reading through an
# index of platforms where the digest names one.
#   image_published <mcr.microsoft.com/repository> <digest>
image_published() {
  local repository="${1#mcr.microsoft.com/}" manifest platform config blob
  manifest="$(registry_get "${repository}" "manifests/$2")"
  platform="$(jq -r '[.manifests[]? | select(.platform.os == "linux" and .platform.architecture == "amd64")][0].digest
    // empty' <<<"${manifest}" 2>/dev/null || true)"
  if [[ -n "${platform}" ]]; then
    manifest="$(registry_get "${repository}" "manifests/${platform}")"
  fi
  config="$(jq -r '.config.digest // empty' <<<"${manifest}" 2>/dev/null || true)"
  if [[ -n "${config}" ]]; then
    blob="$(registry_get "${repository}" "blobs/${config}")"
    jq -r '.created // empty' <<<"${blob}" 2>/dev/null || true
  fi
}

# workflows_at prints every workflow as it stands at a revision.
#   workflows_at <revision>
workflows_at() {
  local file
  while read -r file; do
    at "$1" "${file}"
  done < <(git ls-tree --name-only "$1" .github/workflows/ 2>/dev/null | grep -E '\.ya?ml$' || true)
}

# images_at prints every file that pins an image as it stands at a revision:
# the devcontainer's definition and the workflows.
#   images_at <revision>
images_at() {
  at "$1" .devcontainer/devcontainer.json
  workflows_at "$1"
}
