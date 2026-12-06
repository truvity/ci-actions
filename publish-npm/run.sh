#!/usr/bin/env bash
# publish-npm: the step body of publish-npm/action.yaml. Inputs arrive as PN_*
# variables; the job's own environment decides the rest.
set -euo pipefail

err() { echo "::error::$*"; exit 1; }

version=${PN_VERSION:-}
version=${version#v}
directory=${PN_DIRECTORY:-.}
tarball=${PN_TARBALL:-}
dist_tag=${PN_DIST_TAG:-}
pre_tag=${PN_PRERELEASE_DIST_TAG:-next}
access=${PN_ACCESS:-public}
ignore_scripts=${PN_IGNORE_SCRIPTS:-true}
registry=${PN_REGISTRY:-https://registry.npmjs.org}
dry_run=${PN_DRY_RUN:-false}

# --- what npm would refuse late -------------------------------------------

[ "${RUNNER_ENVIRONMENT:-}" = github-hosted ] \
  || err "npm trusted publishing accepts only a GitHub-hosted runner (RUNNER_ENVIRONMENT is '${RUNNER_ENVIRONMENT:-}'): a self-hosted run fails the exchange after the build."

[ -n "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ] \
  || err "no identity token: the job needs 'permissions: id-token: write'."

for v in NPM_TOKEN NPMJS_TOKEN; do
  [ -z "${!v:-}" ] || err "$v is set: this action publishes without a token, so a token could quietly stand in for the Trusted Publisher. Unset it."
done
# actions/setup-node with a registry-url exports this placeholder; any other
# value is a credential (the GitHub Packages publish passed GITHUB_TOKEN).
case "${NODE_AUTH_TOKEN:-}" in
  ""|XXXXX-XXXXX-XXXXX-XXXXX) ;;
  *) err "NODE_AUTH_TOKEN holds a token: this action publishes without one. Remove it from the job's env." ;;
esac

[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] \
  || err "version '${PN_VERSION:-}' is not X.Y.Z or X.Y.Z-pre.N."

case "$access" in public|restricted) ;; *) err "access must be public or restricted, not '$access'." ;; esac

[ "$registry" = https://registry.npmjs.org ] \
  || echo "::warning::registry is '$registry': trusted publishing exists only on https://registry.npmjs.org."

npm_version=$(npm --version)
floor=11.5.1
[ "$(printf '%s\n%s\n' "$floor" "$npm_version" | sort -V | head -1)" = "$floor" ] \
  || err "npm $npm_version is older than $floor, the first to publish by trusted publishing. Set up a newer node (actions/setup-node, node 24)."

# --- the dist-tag ---------------------------------------------------------

if [ -z "$dist_tag" ]; then
  case "$version" in
    *-*) dist_tag=$pre_tag ;;
    *) dist_tag=latest ;;
  esac
fi

args=(publish --registry "$registry" --access "$access" --tag "$dist_tag")
[ "$ignore_scripts" = true ] && args+=(--ignore-scripts)
[ "$dry_run" = true ] && args+=(--dry-run)

# --- publish --------------------------------------------------------------

if [ -n "$tarball" ]; then
  [ -f "$tarball" ] || err "tarball '$tarball' does not exist."
  echo "Publishing $tarball (dist-tag $dist_tag)"
  npm "${args[@]}" "$tarball"
else
  [ -f "$directory/package.json" ] || err "$directory/package.json does not exist."
  echo "Publishing $directory at $version (dist-tag $dist_tag)"
  (
    cd "$directory"
    npm version "$version" --no-git-tag-version --allow-same-version
    npm "${args[@]}"
  )
fi

echo "A green step is an accepted upload, not an installable version: npm scans the new version first (about 5 minutes, up to 15 or more), and 'npm view' answers E404 until it is done. Do not re-run."
