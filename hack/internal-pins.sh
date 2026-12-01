#!/usr/bin/env bash
# A composite action of this repository that calls another action of it by
# commit must not pin that action BEHIND a released change of it.
#
# Why: a commit cannot pin its own release, so an internal pin always names an
# earlier one. When nobody moves it, a fix released in the target never reaches
# the callers that go through the composite: v4.2.2's nested-module detection in
# `setup-cache` never ran through `setup-devbox`, which still pinned v3.6.0
# (found 2026-12-01; the same lag had cost v3.0.1 and v3.6.1 before).
#
# The rule compares CONTENT, not version numbers: for each `action.yaml` pin
# `truvity/ci-actions/<action>@<sha>`, the pinned commit and the newest release
# must hold the same files under `<action>/`. A release that did not touch the
# target needs no bump. Workflows under .github/ are not checked: they pin
# their own releases on purpose.
set -uo pipefail

repo=${1:-truvity/ci-actions}
tags=$(git ls-remote --tags "https://github.com/${repo}" \
       | sed -n 's|^\([0-9a-f]\{40\}\)[[:space:]]*refs/tags/\(.*\)^{}$|\1 \2|p')
newest=$(cut -d' ' -f2 <<<"$tags" | sort -V | tail -1)
newest_sha=$(awk -v t="$newest" '$2 == t { print $1; exit }' <<<"$tags")
if [ -z "$newest_sha" ]; then
  echo "internal-pins: cannot read the releases of ${repo}; nothing checked"
  exit 0
fi

mapfile -t refs < <(grep -rhoE --include=action.yaml --exclude-dir=.git "truvity/ci-actions/[a-z0-9-]+@[0-9a-f]{40}" . 2>/dev/null | sort -u)
if [ ${#refs[@]} -eq 0 ]; then
  echo "internal-pins: no internal pins in this checkout"
  exit 0
fi

fail=0
for ref in "${refs[@]}"; do
  what=${ref#truvity/ci-actions/}
  what=${what%@*}
  sha=${ref##*@}
  if [ "$sha" = "$newest_sha" ]; then
    printf 'ok        %-22s %.12s  is the newest release %s\n' "$what" "$sha" "$newest"
    continue
  fi
  if ! git fetch -q --depth=1 origin "$sha" "$newest_sha" 2>/dev/null; then
    printf 'skipped   %-22s %.12s  cannot fetch the commits to compare\n' "$what" "$sha"
    continue
  fi
  if git diff --quiet "$sha" "$newest_sha" -- "$what"; then
    printf 'ok        %-22s %.12s  %s/ is the same in %s\n' "$what" "$sha" "$what" "$newest"
  else
    printf 'STALE     %-22s %.12s  %s/ changed since; pin %s or later\n' "$what" "$sha" "$what" "$newest"
    fail=1
  fi
done

if [ "$fail" != 0 ]; then
  echo "ERROR: an internal pin is behind a released change of its target. Bump it to the newest release that holds the change."
  exit 1
fi
echo "internal-pins: every internal pin holds the released state of its target"
