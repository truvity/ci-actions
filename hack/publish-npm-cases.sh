#!/usr/bin/env bash
# publish-npm, run as written against a stub npm: what it refuses before npm
# is asked, the dist-tag it derives, and the exact publish command.
set -uo pipefail

here="$(cd "$(dirname "$0")/.." && pwd)"
script="$here/publish-npm/run.sh"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
ok() { printf 'ok    %s\n' "$1"; }
bad() { printf 'FAIL  %s\n' "$1"; fail=1; }
has() { case "$1" in *"$2"*) return 0 ;; *) return 1 ;; esac; }

mkdir -p "$work/bin"
cat >"$work/bin/npm" <<'STUB'
#!/usr/bin/env bash
if [ "${1:-}" = --version ]; then echo "${STUB_NPM_VERSION:-11.19.1}"; exit 0; fi
printf 'npm(%s) %s\n' "$(basename "$PWD")" "$*" >> "$STUB_LOG"
STUB
chmod +x "$work/bin/npm"
for t in bash sort head printf basename dirname cat; do
  command -v "$t" >/dev/null && [ ! -e "$work/bin/$t" ] && ln -s "$(command -v "$t")" "$work/bin/$t"
done

mkdir -p "$work/pkg/sub"
echo '{"name":"@truvity/x"}' >"$work/pkg/package.json"
echo '{"name":"@truvity/y"}' >"$work/pkg/sub/package.json"
: >"$work/pkg/x-1.0.0.tgz"

# run <case> VAR=value...: a fresh hosted job with an identity token. The
# log, the output and the exit code land under $work/<case>.
run() {
  local c=$1; shift
  mkdir -p "$work/$c"; : >"$work/$c/log"
  (
    cd "$work/pkg" || exit 99
    env -i PATH="$work/bin" STUB_LOG="$work/$c/log" \
      RUNNER_ENVIRONMENT=github-hosted ACTIONS_ID_TOKEN_REQUEST_URL=https://oidc.example/token \
      PN_VERSION=1.2.3 "$@" \
      bash "$script" >"$work/$c/out" 2>&1
  )
  echo $? >"$work/$c/rc"
}
rc() { cat "$work/$1/rc"; }
out() { cat "$work/$1/out"; }
log() { cat "$work/$1/log"; }

# expect_refuse <case> <text the error names> VAR=value...
expect_refuse() {
  local c=$1 text=$2; shift 2
  run "$c" "$@"
  if [ "$(rc "$c")" != 0 ] && has "$(out "$c")" "$text" && [ ! -s "$work/$c/log" ]; then ok "$c: refused, npm never asked"
  else bad "$c: rc=$(rc "$c") out=$(out "$c") log=$(log "$c")"; fi
}

expect_refuse self-hosted "GitHub-hosted" RUNNER_ENVIRONMENT=self-hosted
expect_refuse no-id-token "id-token: write" ACTIONS_ID_TOKEN_REQUEST_URL=
expect_refuse npm-token "NPM_TOKEN is set" NPM_TOKEN=abc
expect_refuse npmjs-token "NPMJS_TOKEN is set" NPMJS_TOKEN=abc
expect_refuse node-auth-token "NODE_AUTH_TOKEN holds a token" NODE_AUTH_TOKEN=ghs_realtoken
expect_refuse bad-version "is not X.Y.Z" PN_VERSION=1.2
expect_refuse empty-version "is not X.Y.Z" PN_VERSION=
expect_refuse bad-access "access must be" PN_ACCESS=secret
expect_refuse old-npm "older than 11.5.1" STUB_NPM_VERSION=10.9.2
expect_refuse old-npm-sort "older than 11.5.1" STUB_NPM_VERSION=11.4.9
expect_refuse no-package "package.json does not exist" PN_DIRECTORY=missing
expect_refuse no-tarball "does not exist" PN_TARBALL=nope.tgz

run setup-node-placeholder NODE_AUTH_TOKEN=XXXXX-XXXXX-XXXXX-XXXXX
[ "$(rc setup-node-placeholder)" = 0 ] && ok "setup-node's placeholder token is not a credential" || bad "placeholder refused: $(out setup-node-placeholder)"

run exact-npm STUB_NPM_VERSION=11.5.1
[ "$(rc exact-npm)" = 0 ] && ok "npm 11.5.1 is enough" || bad "npm 11.5.1 refused: $(out exact-npm)"

run stable
l=$(log stable)
if [ "$(rc stable)" = 0 ] \
  && has "$l" "npm(pkg) version 1.2.3 --no-git-tag-version --allow-same-version" \
  && has "$l" "npm(pkg) publish --registry https://registry.npmjs.org --access public --tag latest --ignore-scripts" \
  && ! has "$l" "--dry-run"; then ok "stable: version set, published as latest, scripts ignored"
else bad "stable: $(out stable) / $l"; fi

run v-prefix PN_VERSION=v1.2.3
has "$(log v-prefix)" "version 1.2.3 " && ok "a leading v is dropped" || bad "v-prefix: $(log v-prefix)"

run prerelease PN_VERSION=1.3.0-rc.1
has "$(log prerelease)" "--tag next" && ok "a pre-release goes to next" || bad "prerelease: $(log prerelease)"

run prerelease-custom PN_VERSION=1.3.0-rc.1 PN_PRERELEASE_DIST_TAG=canary
has "$(log prerelease-custom)" "--tag canary" && ok "the pre-release dist-tag is configurable" || bad "prerelease-custom: $(log prerelease-custom)"

run explicit-tag PN_VERSION=1.3.0-rc.1 PN_DIST_TAG=beta
has "$(log explicit-tag)" "--tag beta" && ok "an explicit dist-tag wins" || bad "explicit-tag: $(log explicit-tag)"

run directory PN_DIRECTORY=sub
l=$(log directory)
if has "$l" "npm(sub) version 1.2.3" && has "$l" "npm(sub) publish"; then ok "publishes from the directory"
else bad "directory: $l"; fi

run tarball PN_TARBALL=x-1.0.0.tgz
l=$(log tarball)
if has "$l" "publish --registry https://registry.npmjs.org --access public --tag latest --ignore-scripts x-1.0.0.tgz" && ! has "$l" " version "; then ok "a tarball is published as packed, no version written"
else bad "tarball: $l"; fi

run scripts-on PN_IGNORE_SCRIPTS=false
has "$(log scripts-on)" "--ignore-scripts" && bad "scripts-on: still ignoring" || ok "ignore-scripts can be turned off"

run dry PN_DRY_RUN=true
has "$(log dry)" "--dry-run" && ok "dry-run is passed" || bad "dry: $(log dry)"

run restricted PN_ACCESS=restricted
has "$(log restricted)" "--access restricted" && ok "access restricted is passed" || bad "restricted: $(log restricted)"

run other-registry PN_REGISTRY=https://npm.example.com
has "$(out other-registry)" "::warning::registry is" && ok "a registry other than npmjs warns" || bad "other-registry: $(out other-registry)"

run scan-note
has "$(out scan-note)" "not an installable version" && ok "the scan window is announced" || bad "scan-note: $(out scan-note)"

[ "$fail" = 0 ] && echo "publish-npm cases: all passed" || { echo "publish-npm cases: FAILED"; exit 1; }
