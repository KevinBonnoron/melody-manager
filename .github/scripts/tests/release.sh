#!/usr/bin/env bash
set -euo pipefail
source .github/scripts/release.sh

existing=$'v0.3.0\nv0.3.1-rc.1\nv0.4.0-rc.10\nv0.4.0-rc.2'
[[ $(next_candidate 0.3.1 '') == v0.3.1-rc.1 ]]
[[ $(next_candidate 0.3.1 "$existing") == v0.3.1-rc.2 ]]
[[ $(next_candidate 0.4.0 "$existing") == v0.4.0-rc.11 ]]
[[ $(next_candidate 0.5.0 "$existing") == v0.5.0-rc.1 ]]
if next_candidate 0.4.0 'v0.4.0-rc.999'; then exit 1; fi
[[ $(latest_candidate "$existing") == v0.4.0-rc.10 ]]

[[ $(release_channel v0.3.0 0.3.0) == stable ]]
[[ $(release_channel v0.4.0-rc.1 0.3.0) == rc ]]
for tag in v0.4.0 v0.3.0-rc.1 v0.2.1-rc.2 v0.4.0-rc.0 v0.4.0-rc.01 v0.4.0-rc.1000 v0.4.0-beta.2 v0.100.0-rc.1 v0.4.100-rc.1 v210.0.0-rc.1; do
  if release_channel "$tag" 0.3.0; then exit 1; fi
done
previous=300
for version in 0.3.1-rc.1 0.3.1-rc.2 0.3.1-rc.999 0.3.1 0.3.2-rc.1 0.99.99 1.0.0-rc.1 1.0.0; do
  code=$(android_code "$version")
  (( code > previous ))
  previous=$code
done

[[ $(floating_tags v0.4.0-rc.10 v0.4.0-rc.10) == rc ]]
[[ -z $(floating_tags v0.4.0-rc.2 v0.4.0-rc.10) ]]
[[ -z $(floating_tags v0.3.0 v0.4.0) ]]
[[ $(floating_tags v0.4.0 v0.4.0) == $'latest\n0.4' ]]
[[ $(floating_tags v1.2.3 v1.2.3) == $'latest\n1.2\n1' ]]

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cd "$dir"
git init -q
export GIT_AUTHOR_NAME=CI GIT_AUTHOR_EMAIL=ci@example.org
export GIT_COMMITTER_NAME=$GIT_AUTHOR_NAME GIT_COMMITTER_EMAIL=$GIT_AUTHOR_EMAIL
export GITHUB_REPOSITORY=example/project

revision() {
  local blob
  blob=$(git hash-object -w --stdin <<< "$2")
  git update-index --add --cacheinfo "100644,$blob,$1"
  git commit-tree "$(git write-tree)" -m "$1" "${@:3}"
}

revision VERSION 0.3.0 >/dev/null
base=$(revision apps/server/main.go initial)
git tag v0.4.0-rc.1 "$base"
published_hash=$(source_fingerprint "$base")
revision CHANGELOG.md changes >/dev/null
revision .release-please-manifest.json '{".":"0.4.0"}' >/dev/null
revision apps/server/README.md help >/dev/null
revision apps/website/guide/docker.md help >/dev/null
release=$(revision VERSION 0.4.0 -p "$base")

pending_commits=''
gh() {
  if [[ $1 == api && $2 == graphql ]]; then
    echo "$pending_commits"
    return
  fi
  [[ $1 == release && $2 == download && $3 == v0.4.0-rc.1 ]] || return 1
  echo "$published_hash"
}

skipped=$(candidate_for_push "$base" "$release")
[[ -z $skipped ]]
validate_candidate "$release"
for path in apps/client/src/player.ts apps/cli/go.sum apps/server/go.mod apps/desktop/main.go apps/android/app/build.gradle docker/Dockerfile bun.lock .github/workflows/build.yml; do
  git read-tree "$release"
  changed=$(revision "$path" changed -p "$release")
  if validate_candidate "$changed" 2>/dev/null; then exit 1; fi
done
git read-tree "$release"
other=$(revision VERSION 0.5.0 -p "$release")
if validate_candidate "$other" 2>/dev/null; then exit 1; fi
other=$(revision .release-please-manifest.json '{".":"0.5.0"}' -p "$other")
if validate_candidate "$other" 2>/dev/null; then exit 1; fi

git read-tree "$release"
docs=$(revision README.md update -p "$release")
no_release=$(validated_release_commit "$docs")
[[ -z $no_release ]]
pending_commits=$release
[[ $(validated_release_commit "$docs") == "$release" ]]
later=$(revision apps/server/main.go next -p "$docs")
[[ $(validated_release_commit "$later") == "$release" ]]
pending_commits="$release"$'\n'"$later"
if validated_release_commit "$later" 2>/dev/null; then exit 1; fi

pending_commits=$release
git tag v0.4.0-rc.2 "$release"
if validate_candidate "$release" 2>/dev/null; then exit 1; fi
if validated_release_commit "$release" 2>/dev/null; then exit 1; fi
if validated_release_commit "$docs" 2>/dev/null; then exit 1; fi
