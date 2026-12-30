#!/usr/bin/env bash

source_fingerprint() {
  git ls-tree -rz "$1" -- apps/{server,client,cli,desktop,android} apps/website/package.json \
    docker .dockerignore package.json bun.lock patches .github/workflows/build.yml .github/scripts/release.sh |
    LC_ALL=C grep -zvE '\.md$' | sha256sum | cut -d' ' -f1
}

# Slots 1–999 precede the signed stable build of the same version.
android_code() {
  local pattern='^(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)(-rc\.([1-9][0-9]{0,2}))?$'
  [[ $1 =~ $pattern ]] || return 1
  local code=$(( (BASH_REMATCH[1] * 10000 + BASH_REMATCH[2] * 100 + BASH_REMATCH[3]) * 1000 + ${BASH_REMATCH[5]:-1000} ))
  (( code <= 2100000000 )) || return 1
  echo "$code"
}

release_channel() {
  local code base
  [[ $1 == v* && $2 != *-* ]] || return 1
  code=$(android_code "${1#v}") || return 1
  base=$(android_code "$2") || return 1
  if [[ $1 == "v$2" ]]; then
    echo stable
  elif [[ $1 == *-rc.* ]] && (( code > base )); then
    echo rc
  else
    return 1
  fi
}

latest_candidate() {
  sed -nE '/^v[0-9]+\.[0-9]+\.[0-9]+-rc\.[1-9][0-9]{0,2}$/p' <<< "$1" | sort -V | tail -1
}

next_candidate() {
  local prefix="v$1-rc." previous number
  previous=$(latest_candidate "$(awk -v prefix="$prefix" 'index($0, prefix) == 1' <<< "$2")")
  number=${previous##*.}
  (( ${number:-0} < 999 )) || return 1
  echo "$prefix$((${number:-0} + 1))"
}

candidate_for_push() {
  local before after merged tag head version
  before=$(source_fingerprint "$1") || return 1
  after=$(source_fingerprint "$2") || return 1
  [[ $before != "$after" ]] || return 0
  merged=$(gh api "repos/$GITHUB_REPOSITORY/commits/$2/pulls" --jq '.[] | select(.base.ref == "main" and .merged_at) | .number') || return 1
  [[ -n $merged ]] || return 0

  # A retry after dispatch failed must reuse the tag, even if the release PR has moved on.
  tag=$(latest_candidate "$(git tag --points-at "$2")")
  if [[ -z $tag ]]; then
    head=$(gh pr list --base main --head release-please--branches--main --label 'autorelease: pending' \
      --json headRefOid,isCrossRepository --jq '.[] | select(.isCrossRepository == false) | .headRefOid') || return 1
    [[ -n $head ]] || return 0
    version=$(gh api -H 'Accept: application/vnd.github.raw+json' "repos/$GITHUB_REPOSITORY/contents/VERSION?ref=$head") || return 1
    tag=$(next_candidate "$version" "$(git tag -l 'v*-rc.*')") || return 1
  fi
  release_channel "$tag" "$(git show "$2:VERSION")" >/dev/null || return 1
  echo "$tag"
}

validate_candidate() {
  local version tag fingerprint published
  version=$(git show "$1:VERSION") || return 1
  release_channel "v$version" "$version" >/dev/null || return 1
  if ! git show "$1:.release-please-manifest.json" | jq -e --arg version "$version" '.["."] == $version' >/dev/null; then
    echo "::error::VERSION does not match the release-please manifest" >&2
    return 1
  fi
  tag=$(latest_candidate "$(git tag -l "v$version-rc.*")")
  if [[ -z $tag ]]; then
    echo "::error::No release candidate for $version" >&2
    return 1
  fi
  git merge-base --is-ancestor "$tag" "$1" || {
    echo "::error::$tag is not part of this release" >&2
    return 1
  }
  fingerprint=$(source_fingerprint "$1") || return 1
  published=$(gh release download "$tag" --repo "$GITHUB_REPOSITORY" --pattern source-fingerprint.txt --output -) || {
    echo "::error::No successful publication for $tag. Retry after its Release workflow succeeds." >&2
    return 1
  }
  if [[ $published != "$(source_fingerprint "$tag")" ]]; then
    echo "::error::$tag does not match its published fingerprint" >&2
    return 1
  fi
  if [[ $published != "$fingerprint" ]]; then
    echo "::error::Release inputs differ from $tag. Build a new candidate before releasing." >&2
    return 1
  fi
  echo "Release inputs match $tag ($fingerprint)."
}

# Release-please can publish any merged PR still labelled pending, not just this push.
validated_release_commit() {
  local pending
  pending=$(gh api graphql -f owner="${GITHUB_REPOSITORY%/*}" -f repo="${GITHUB_REPOSITORY#*/}" \
    --jq '.data.repository.pullRequests.nodes[].mergeCommit.oid' -F query=@- <<'GRAPHQL'
    query($owner: String!, $repo: String!) {
      repository(owner: $owner, name: $repo) {
        pullRequests(first: 2, baseRefName: "main", states: MERGED, labels: ["autorelease: pending"]) {
          nodes { mergeCommit { oid } }
        }
      }
    }
GRAPHQL
  ) || return 1
  [[ -n $pending ]] || return 0
  if [[ $pending == *$'\n'* ]] || ! git merge-base --is-ancestor "$pending" "$1"; then
    echo "::error::Expected a single pending release commit on main" >&2
    return 1
  fi
  validate_candidate "$pending" >&2 || return 1
  echo "$pending"
}

floating_tags() {
  [[ $1 == "$2" ]] || return 0
  local version=${1#v}
  if [[ $version == *-rc.* ]]; then
    echo rc
  else
    echo latest
    echo "${version%.*}"
    if [[ ${version%%.*} != 0 ]]; then echo "${version%%.*}"; fi
  fi
}
