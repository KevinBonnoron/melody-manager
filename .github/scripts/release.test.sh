#!/usr/bin/env bash
set -euo pipefail
source .github/scripts/release.sh

for subject in 'feat: add shuffle' 'fix(cli): restore playback' 'perf(api): cache' 'revert: remove shuffle' 'refactor!: remove profiles'; do
  releasable "$subject" || exit 1
done
releasable $'fix: login\ntest: cover login'
for subject in 'chore(main): release 0.4.0' 'docs: explain feat: login' 'ci: build' 'build(deps): update' 'test: cover login'; do
  if releasable "$subject"; then exit 1; fi
done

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
