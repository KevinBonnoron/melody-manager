#!/usr/bin/env bash

releasable() {
  grep -Eq '^((feat|fix|perf|revert)(\([^)]+\))?|[a-z]+(\([^)]+\))?!): ' <<< "$1"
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
  local subjects merged tag head version
  subjects=$(git log --format=%s "$1..$2" -- apps/{server,client,cli,desktop,android} docker .dockerignore package.json bun.lock patches ':!*.md') || return 1
  releasable "$subjects" || return 0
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
