# ci-actions

The composite actions [truvity/ci-workflows](https://github.com/truvity/ci-workflows)
is built from: bootstrapping a runner, running a recipe, guarding pins
and runners, discovering and comparing the fleet, standing up an
end-to-end cluster, and checking a repository against the component
contract.

## What ships

| action | what it does | key inputs | used by (ci-workflows) |
| -- | -- | -- | -- |
| [`setup-devbox`](setup-devbox/action.yaml) | Installs devbox, proto and the toolchain, logs into CodeArtifact, mints or exchanges a GitHub App token for private-module reads, and wires the caches by delegating to [`setup-cache`](setup-cache/action.yaml); warns when a `go.mod` asks for a newer Go than the devbox environment provides | `go-cache-bucket`, `go-cache-region`, `goproxy`, `npm-registry`, `bazel-remote`, `go-private`, `module-app` (or `module-app-client-id`), `aws-config-file`, `codeartifact-domain`, `devbox-config` | `check`, `integration`, `release-public`, `release-private`, `release-pkl`, `auto-release`, `parity-fleet`, `pkl-fleet` |
| [`setup-cache`](setup-cache/action.yaml) | Detects the build systems a repository uses and wires each to the estate's cache (Go build cache through go-cache-plugin to the bucket; checks the Yarn and moon settings). Nested: only `setup-devbox` calls it, moved here from `truvity/ci-cache` | `bucket`, `region`, `endpoint`, `path-style`, `goproxy`, `npm-registry`, `bazel-remote`, `languages`, `client-version` | none directly (through `setup-devbox`) |
| [`recipe`](recipe/action.yaml) | Runs one task-runner recipe inside devbox, then fails if the working tree changed | `recipe` (required), `command` (`just`), `devbox-config` | `check` |
| [`s3-cache`](s3-cache/README.md) | `actions/cache` against the CI cache bucket (zstd tar, keys and restore-keys), falling back to GitHub's cache without a bucket or without credentials (decided by configuration, not by runner type) | `path`, `key`, `restore-keys`, `bucket`, `region` (`restore` and `save` sub-actions) | `check` (golangci-lint cache), `integration` (yarn cache), `setup-devbox` (proto) |
| [`stable-mtimes`](stable-mtimes/README.md) | Gives every tracked file a content-derived modification time right after checkout, so Go's test cache hits when the content is unchanged | `working-directory` | `check` (default on, opt out with `stable-mtimes: false`) |
| [`public-runners`](public-runners/action.yaml) | Refuses a public repository that asks for self-hosted runners | `runners` (required), `visibility` | `check`, `integration`, `release-public`, `release-pkl` |
| [`tagged-pins`](tagged-pins/action.yaml) | Refuses a pin into the shared CI libraries that is not the commit of a tag | `libraries` (ci-workflows, ci-actions) | `check` |
| [`policy-conformance`](policy-conformance/README.md) | Checks a repository against the component contract, rules C1 to C13 and C18, one line per rule | `strict` (`false`), `skip`, `reason`, `runner-code` (`error`) | `check`, opt-in |
| [`cluster`](cluster/README.md) | Stands up the end-to-end cluster (a disposable kind box, or a shared cluster) behind one set of outputs | `mode` (required), `policy-version`, `namespace`, `background` | `integration` (kind tier) |
| [`setup-remote-builders`](setup-remote-builders/action.yaml) | Attaches the remote BuildKit builders a cross-architecture image build needs, over mutual TLS when the runner provides a client certificate | `remote-builders` (required), `wake-timeout` (seconds a stopped builder is retried while it boots, default 240) | none (`check`, `integration` and `release-private` plan the builders in their own steps) |
| [`setup-buildkit-tls`](setup-buildkit-tls/action.yaml) | Settles where the runner's BuildKit client certificate comes from: `CI_BUILDKIT_TLS_DIR` as it is, or three PEM environment variables written to a fresh directory and exported as `CI_BUILDKIT_TLS_DIR` | none (reads the runner's environment) | `check`, `integration`, `release-private`, before their "Plan the remote builders" steps |
| [`ssm-secrets`](ssm-secrets/action.yaml) | Reads a job's secrets from AWS SSM Parameter Store at run time, as the job: a sluis token exchange, then an STS web-identity role and one decrypted `GetParametersByPath` (see [below](#ssm-secrets-reads-a-jobs-secrets-from-parameter-store)) | `issuer`, `account`, `role`, `region`, `path` (required), `keys`, `sluisctl` | a release job whose secrets live in SSM |
| [`token-exchange`](token-exchange/action.yaml) | Exchanges the job's GitHub identity token at a roster issuer for the clusters, cloud roles and GitHub App tokens its rules grant (curl and jq only, nothing downloaded) | `issuer` (required), `audiences`, `kubeconfig`, `default-profile`, `region`, `github-app`, `repositories`, `permissions` | `auto-release`, `renovate-fleet`, `parity-fleet`, `pkl-fleet` |
| [`fleet-discover`](fleet-discover/action.yaml) | Decides which repositories a fleet job touches, and whether each default branch is gated | `token` (required), `estate`, `require-check`, `repositories` | `renovate-fleet`, `parity-fleet`, `pkl-fleet` |
| [`caller-parity`](caller-parity/action.yaml) | Compares each repository's shared caller workflows (and the depguard block, and the check caller of a company repository, once those kits are switched on) against the kits in [`caller-parity/kits/`](caller-parity/kits/), and reports; a kit's `applies_if` may name a file, or a directory with a trailing `/` | `token`, `repositories` (required), `fail-on-diff` (`false`) | `parity-fleet` |
| [`company-boundary`](company-boundary/action.yaml) | Refuses, offline, what a company repository must not hold: an Argo CD or Kargo object, a Namespace, a Secret with data, a symlink out of the tree; a `config` repository also holds no Go `replace` and no import, requirement or vendored copy under a prefix the caller names; a `delivery` repository also holds no infrastructure project or `tenant/` tree and keeps `pins/` and `values/` to their envelope. A deny-list, not a path allow-list | `kind` (required, `config` or `delivery`), `forbidden-import-prefixes`, `path` | `check` (with `company-kind`) |
| [`tenant-inputs`](tenant-inputs/action.yaml) | Fetches the digest-pinned artifact of a company's published inputs, read-only: the reference must be `<registry>/<name>@sha256:<hex>` (a tag is refused), every byte is checked against its digest, the client sends only GET and HEAD, and a copy committed in the company repository is never read | `reference` (required), `token`, `username`, `output-dir`, `max-bytes` | `check` (with `company-kind`) |
| [`chart-auth`](chart-auth/action.yaml) | Obtains a scoped chart-read registry credential from the job's own identity (`token-exchange`, then `aws ecr get-login-password`) and keeps it under `RUNNER_TEMP`, masked: refuses a long-lived AWS key, fails a missing profile, and under GitHub Actions fails (never skips) a failed login | `registry` (required), `issuer`, `audience`, `profile`, `region`, `exchange` (`true`), `export-env` (`false`) | `check` (with `company-kind`) |
| [`company-validation`](company-validation/action.yaml) | **Deprecated** (see [below](#company-validation-is-deprecated)). Dispatches a private platform validation for a company pull request, waits for that exact run, and accepts only the check result the platform correlated with the request; re-reads the pull request before dispatch and before accepting | `token`, `dispatch-token`, `company`, `company-repository`, `platform-repository`, `platform-workflow`, `pull-request`, `head-sha`, `check-app-slug` (required), `platform-ref`, `base-branch`, `check-name`, `wait-timeout-seconds`, `poll-interval-seconds`, `api-url` | none in ci-workflows |
| [`devbox-parity`](devbox-parity/action.yaml) | Refreshes devbox packages and aligns a Go repository's toolchain triple, opening a pull request | `token` (required), `mode`, `module-dirs` | `parity-fleet` |
| [`auto-release`](auto-release/action.yaml) | The steps of the shared auto-release workflow: `gate` (a security-labelled merge, a `chore: release vX.Y.Z` merge, a merged `docs(changelog): heading for the vX.Y.Z release` or a hand-written fix releases now, the rest waits for the batch) and `tag` (cuts the version the CHANGELOG's first heading declares when it is the next release after the newest tag (the next patch, minor or major), else the next patch tag, behind a CHANGELOG heading pull request when the release needs one; a minor or a major therefore comes only from a person's heading. A first heading below the newest tag (another minor or major) or one that skips versions fails the step with no tag cut. Before it tags it waits for green checks on the commit, unless `wait-for-checks` is `false`) | `step`, `token`, `repository` (required), `sha`, `tag-prefix`, `bot`, `changelog-heading`, `wait-for-checks`, `version-bump-command` | `auto-release` |
| [`publish-nix-flakes`](publish-nix-flakes/action.yaml) | Generates, checks and uploads a Nix flake per GoReleaser archive id, deterministically packed | `flakes`, `flake-dir`, `token` (required) | `release-public` |
| [`publish-charts`](publish-charts/action.yaml) | Refuses a wrong chart name before anything is pushed, then packages and pushes each chart with helmctl | `charts`, `chart-root`, `registry`, `app-version-mode`, `helmctl-version`, `token` (required), `images`, `require-image-digests` | `release-public` |
| [`require-green-checks`](require-green-checks/action.yaml) | Refuses a release unless the tagged commit has a successful `check` and nothing else on it is red or pending | `token` (required) | `release-private` |
| [`release-pkl`](release-pkl/action.yaml) | The steps of the shared Pkl-package release: read the declared version, refuse a tag that is not it or has no changelog heading, check the assets and their checksums, publish (safe to re-run), smoke-test the published packages | `step` (required), then per step: `tag`, `version`, `manifest`, `repository`, `token`, `pkl-command`, `smoke-import` | `release-pkl` |
| [`publish-npm`](publish-npm/action.yaml) | Publishes an npm package to npmjs.org by trusted publishing, with no npm token: refuses a self-hosted runner, a job without `id-token: write`, any npm token in the environment and an npm older than 11.5.1, sets the version, picks the dist-tag (a pre-release goes to `next`) and runs `npm publish`; runs in the caller's job, so the workflow npm sees is the caller's own file | `version` (required), `directory`, `tarball`, `dist-tag`, `prerelease-dist-tag` (`next`), `access` (`public`), `ignore-scripts` (`true`), `registry`, `dry-run` | the publisher repositories' own release workflows |
| [`pkl-fleet`](pkl-fleet/action.yaml) | The per-repository steps of the Pkl contracts fleet bump: rewrite the dependency URIs (refusing what it cannot classify), resolve and regenerate, open or update the pull request | `step` (required), then per step: `target`, `source`, `dirs-file`, `token`, `repository`, `base`, `version`, `from`, `breaking` | `pkl-fleet` |
| [`fleet-step`](fleet-step/action.yaml) | Small fleet steps: print the job's OIDC claims, resolve the commit author, read a repository's parity settings, approve non-major renovate pull requests, summarise the majors available across an estate | `step` (required), then per step: `token`, `repository`, `user-login`, `run-mode` | `parity-fleet`, `renovate-fleet`, `pkl-fleet` |
| [`token-inputs`](token-inputs/action.yaml) | Checks a fleet caller's token inputs against its `token-source`, reporting every fault at once | `source`, `secret-name` (required), `has-key`, `id`, `extra-keys` | `parity-fleet`, `renovate-fleet`, `pkl-fleet`, `auto-release` |
| [`enrolment-list`](enrolment-list/action.yaml) | Reads a dotted-path list of repository names from the caller's repositories file, as JSON for `fleet-discover` | `file`, `list` (required) | `parity-fleet`, `renovate-fleet`, `pkl-fleet` |

Every input is described in full in its `action.yaml`.

### `company-validation` is deprecated

A company repository's gate is local now: [`company-boundary`](company-boundary/action.yaml)
refuses what it must not hold, [`tenant-inputs`](tenant-inputs/action.yaml)
fetches the digest-pinned inputs it validates against, and
[`chart-auth`](chart-auth/action.yaml) gives it a read-only chart credential,
all on the pull request itself, with nothing dispatched to another repository
and no token that can dispatch. `company-validation` (a dispatch-and-poll
transport that needs an `actions: write` grant on the platform repository) keeps
working for the callers that already use it, is not extended, and is removed in a
later major release, once no caller dispatches. A new caller should not adopt it.
The canonical caller workflows for the two kinds of company repository are kits
in [`caller-parity/kits/`](caller-parity/kits/) (`company-delivery-check.yaml`,
`company-config-check.yaml`), compared by [`caller-parity`](caller-parity/action.yaml)
once they are switched on.

### `ssm-secrets` reads a job's secrets from Parameter Store

The job's own identity is the only credential: `sluisctl token` exchanges the
GitHub identity token at the sluis issuer for the audience
`aws:<account>:<role>`, which the issuer's grants admit only for the jobs they
name, and that token assumes the role through STS web identity. The credentials
stay in the action's process and are never written to a profile or exported. The
job needs `permissions: { id-token: write }`, and the role needs `ssm:GetParametersByPath`
on the path (and `kms:Decrypt` on the key of a SecureString).

```yaml
permissions:
  id-token: write
steps:
  - uses: truvity/ci-actions/ssm-secrets@<commit of a release tag>
    id: secrets
    with:
      issuer: ${{ vars.SLUIS_ISSUER }}
      account: ${{ vars.AWS_ACCOUNT }}
      role: ci-reader
      region: eu-west-1
      path: /example/ci/release     # reads /example/ci/release/<key>, one level
      keys: maven-username maven-password   # optional; default every key
  - run: set -a; . "${{ steps.secrets.outputs.env-file }}"; set +a; ./publish
```

Each parameter directly under `path` is a key named by its last path segment;
`maven-username` becomes `MAVEN_USERNAME`. The outputs are `env-file` (a mode-0600
file of `NAME='value'` lines under `RUNNER_TEMP`) and `value` (set when exactly one
key is taken). Every value is masked as it is read. The step fails when a named
key is missing, when the path holds nothing, or when a key is no environment
variable name.

## Who it is for

Mostly for truvity/ci-workflows, which is the only thing a repository in
either organisation pins: its reusable workflows call these actions, so
a repository gets them without naming this repository at all. Pin an
action here directly when you are writing a workflow that
ci-workflows does not provide, or when you maintain ci-workflows itself.

## The model

The actions lived in ci-workflows until 2026-09-24. A workflow cannot
pin the commit that introduces an action in its **own** repository: that
commit does not exist until the merge, and rebase-merge rewrites it. So
every action change was a three-step dance (land the action, tag,
land a second pull request moving the pin) with `master` red in between.
Across repositories that problem does not exist: ci-workflows pins
`truvity/ci-actions/<action>@<sha>` the way it pins any third party.

**Pin the commit of a tag, never a tag or a branch.** Every repository in
both organisations executes this code, so a compromise here reaches the
whole estate. Tags move; commit SHAs do not. Take the commit, not the
annotated tag object (`git rev-parse vX.Y.Z^{commit}`); a `uses:` at a
tag object resolves to nothing. `tagged-pins` refuses anything that is
not the commit of a tag.

## Install and a worked example

Nothing to install: GitHub fetches an action from its `uses:` line. The
smallest useful job, on a public repository:

```yaml
jobs:
  guard:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          lfs: true # fetch Git LFS objects; see "Git LFS" below
      - uses: truvity/ci-actions/public-runners@f9130c63db2899c18884c027a7eade20d0ab796a # v1.18.0
        with:
          runners: ubuntu-latest
          visibility: ${{ github.event.repository.visibility }}
      - uses: truvity/ci-actions/tagged-pins@73a8e54d28025275f2b2750ae4bfc56f008b36cb # v1.3.0
```

The first action prints `ok ubuntu-latest` and `public repository,
hosted runners only — checked`; the second prints one `ok` or `UNTAGGED`
line per pin into the shared CI libraries and fails on an `UNTAGGED`
one. A repository that calls ci-workflows' `check.yaml` already runs
both.

## Platform part and company part

**Platform part.** None. Nothing in this repository is applied by a platform
admin: GitHub fetches an action from its `uses:` line. The runners and caches
the actions read are run by the platform, and the variables they offer are
described under [Runner-provided overrides](#runner-provided-overrides).

**Company part.** A company's repositories reach these actions through
ci-workflows, which pins them (see [Who it is for](#who-it-is-for)). A company
repository that writes its own workflow may pin an action here directly, by the
commit of a tag, and passes the inputs and organisation variables the action
asks for. The gates for a company repository are
[`company-boundary`](company-boundary/action.yaml),
[`tenant-inputs`](tenant-inputs/action.yaml) and
[`chart-auth`](chart-auth/action.yaml).

## Runner-provided overrides

The cache endpoints are org-wide variables (`CI_GOPROXY`, `CI_NPM_REGISTRY`,
`CI_BAZEL_REMOTE_CACHE`, `CI_REMOTE_BUILDERS`), one value for every runner a
workflow may land on. A runner pool that reaches the same services by other
names (a container-task pool going through a private gateway, where a Kubernetes
pod uses in-cluster service names) would need a variable of its own. Instead the
**runner exports its own value**, in the process environment of the runner (a pod
spec, a task definition), and that wins:

| the runner exports | overrides | read by |
| -- | -- | -- |
| `CI_RUNNER_GOPROXY` | the `goproxy` input | `setup-devbox` (and so `setup-cache`) |
| `CI_RUNNER_NPM_REGISTRY` | the `npm-registry` input | the "Point npm and yarn" steps of ci-workflows (`setup-devbox` logs it) |
| `CI_RUNNER_BAZEL_REMOTE_CACHE` | the `bazel-remote` input | `setup-devbox`, which exports the winner to the job as `CI_BAZEL_REMOTE_CACHE` |
| `CI_RUNNER_REMOTE_BUILDERS` | the `remote-builders` input | `setup-remote-builders`; the "Plan the remote builders" steps of ci-workflows |
| `CI_RUNNER_MAVEN_REGISTRY` | the `maven-registry` input | `setup-devbox` ("Wire the Gradle caches"), which exports the winner to the job as `CI_MAVEN_REGISTRY` |
| `CI_RUNNER_GRADLE_BUILD_CACHE` | the `gradle-build-cache` input | the same step; exported as `CI_GRADLE_BUILD_CACHE`. A runner that names no build cache does not export it; each tier's runner names its own environment's |
| `CI_RUNNER_GRADLE_BUILD_CACHE_TOKEN` | none (a secret; absent: writes are anonymous) | the same step and its Gradle init script: the credential for writing the runner's OWN build cache (`CI_RUNNER_GRADLE_BUILD_CACHE`), sent as Basic credentials over https only and never to a caller's cache. Masked by the first step of `setup-devbox`, never exported or printed; see "The build cache write credential" below for what the mask does not cover |
| `CI_RUNNER_GOCACHE_S3_BUCKET`, `CI_RUNNER_GOCACHE_S3_REGION` | the `go-cache-bucket` and `go-cache-region` inputs (the caller's endpoint and path style are dropped with them) | `setup-devbox` (proto cache, and `setup-cache` for the Go build cache), `s3-cache/restore` and `s3-cache/save`; the Go cache plugin also uses the runner's own identity for it, see below |
| `CI_RUNNER_BUILDX_CACHE` | the `buildx-cache` input (the BuildKit registry cache, `<registry>/<repository>`) | `setup-remote-builders`, which exports the winner as `CI_BUILDX_CACHE_FROM` (always) and as `CI_BUILDX_CACHE` (unless `CI_RUNNER_CACHE_WRITES` says otherwise); the "Plan the remote builders" steps of ci-workflows |
| `CI_RUNNER_CACHE_WRITES` | none (absent: the runner's identity reads and writes its caches, as before) | `release-credentials`: the runner's identity only READS the caches; writes need the credentials of a role the job assumed. See "Who writes the caches" below |
| `CI_RUNNER_GITHUB_RELEASES` | none (absent or empty: GitHub release files come from github.com, as before) | the `ci-actions` binary download of every action (`lib/ci-actions-bin.sh`), `setup-devbox` (the devbox installer, and devbox's flake tarballs), `setup-cache` (the `go-cache-plugin` client). See "GitHub release downloads" below |

Precedence, per value: **runner environment, then the input (the caller's
organisation variable), then the action's default.** With no `CI_RUNNER_*` set
nothing changes. The names are distinct from the variables and inputs they
override, so they never collide with them. Each step logs which source won and the
address with any `user:password@` removed. A runner value holding whitespace or a
control character (a list of builders may hold whitespace between entries) fails
the step; a malformed value never falls back silently to the caller's.

**One bucket per tier.** An organisation variable names one cache bucket, but an
organisation can have two tiers of runners (preview and stable), each with a
bucket and a BuildKit cache in its own account, and a stable job must neither
read nor write the preview cache. The tier's runner exports its own
`CI_RUNNER_GOCACHE_S3_*` and `CI_RUNNER_BUILDX_CACHE`; the caller's variable
stays for runners that export none. A release job exports the keys of the AWS
role it assumed; for the runner's own bucket the Go cache plugin is started
without them, so it uses the runner's identity, which is the one the bucket's
policy names (this applies only when the task has container credentials).

**Who writes the caches.** A tier can be reachable by any job of the repositories
allowed on it, so its runner identity should not be what lets a job WRITE a
cache. Such a runner exports `CI_RUNNER_CACHE_WRITES=release-credentials`: the
task or pod role reads the Go build cache, the archive caches and the BuildKit
registry cache, and a write needs the credentials of a role the job assumed itself
(the release job assumes one by GitHub OIDC, and `aws-actions/configure-aws-credentials`
exports its keys as `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`).
Only when this variable has exactly that value, and only for the runner's own
bucket or registry cache; otherwise everything is as described above.

| cache | job keys in the environment | no job keys |
|---|---|---|
| Go build cache (`setup-cache/gocacheprog`) | the plugin gets them as they are and reads and writes with them | the runner's role, read only: the plugin starts with `GOCACHE_MIN_SIZE` at its maximum, so nothing is uploaded; one line on stderr says so |
| archive caches (`s3-cache`) | restore: the runner's role (the job's keys, profile and web-identity variables are not offered to the SDK); save: the job's keys | restore: the runner's role; save: **skipped** with a `::notice::`, output `skipped=true`, and GitHub's cache is not used in its place |
| BuildKit registry cache (`setup-remote-builders`) | the release workflow sets `CI_BUILDX_CACHE` itself, after it assumed its role | only `CI_BUILDX_CACHE_FROM` (the read reference) is exported; there is no `--cache-to` |

`setup-remote-builders` always exports `CI_BUILDX_CACHE_FROM`, the effective read
reference (the runner's, else the input). `CI_BUILDX_CACHE`, which consumers turn
into both `--cache-from` and `--cache-to`, is exported as before except on a
runner with `CI_RUNNER_CACHE_WRITES=release-credentials`. A build that wants to
read the cache without writing it takes `CI_BUILDX_CACHE_FROM`, falling back to
`CI_BUILDX_CACHE`.

The presence of keys is a hint for behaviour, not the fence. The fence is IAM: the
runner's role cannot write the cache bucket or push to the registry cache, and a
job that fakes the presence of keys gets `AccessDenied`.

Example, for a pool whose gateway serves all four: `CI_RUNNER_GOPROXY=https://gateway.example/goproxy,direct`,
`CI_RUNNER_NPM_REGISTRY=https://gateway.example/npm`,
`CI_RUNNER_BAZEL_REMOTE_CACHE=grpcs://gateway.example:443`,
`CI_RUNNER_REMOTE_BUILDERS="linux/amd64=tcp://builder.example:1234"`.

## GitHub release downloads

GitHub's release-download edge answers 5xx for minutes at a time (2026-11-05 and
2026-11-09), and a job that cannot download its tools fails with it. A runner
pool that has a pull-through cache for release files exports
`CI_RUNNER_GITHUB_RELEASES=<cache base>/github` (no trailing slash). A download of

    https://github.com/<owner>/<repo>/releases/download/<tag>/<asset>

is then asked first at

    $CI_RUNNER_GITHUB_RELEASES/<owner>/<repo>/releases/download/<tag>/<asset>

Only the leading `https://github.com/` is swapped, and only for
`/releases/download/` URLs whose tag is a version (`v1.2.3`, `1.2.3`, `v1.2.3-rc.1`):
the mirror stores assets as immutable, so `latest`, `nightly`, `edge`, `main` and
the like are never sent to it. A query string or fragment is kept as it is. Unset or
empty (a GitHub-hosted runner, which is where public repositories run), nothing
changes. A value that is not an `http(s)` URL is treated as unset. The mirror is
asked once, following redirects, for up to ten minutes (a file it does not hold yet
is fetched from GitHub and stored before it answers). Any error from it, whether a
404 (not a public asset), 413, 502 or a timeout, sends the download to github.com
as it always was, so the mirror cannot make a job worse. Unlike the variables above it has no input behind it.

What goes through it, all of it mirror first and github.com second:

- every action's `ci-actions` binary: the release archive and `checksums.txt`
  (`lib/ci-actions-bin.sh`), the archive checked against the `checksums.txt` that
  was fetched with it;
- `setup-devbox`'s devbox installer (the archive and `checksums.txt`; the
  `releases/latest` lookup is a web page, not a download, and stays on github.com);
- `setup-devbox`'s `go-cache-plugin` client (`setup-cache`, `client-version`);
- devbox's own flake tarballs, a package named by a release URL such as
  `https://github.com/<owner>/<repo>/releases/download/<tag>/<tool>_nix-flake.tar.gz#<tool>`.
  Nix downloads these itself and cannot fall back, so the **Route devbox flake
  downloads through the runner's GitHub releases mirror** step rewrites the URLs
  in the workspace copy of `devbox.json` and `devbox.lock` before the first
  `devbox run`, the way "Strip local-only proto tools" edits `.prototools`: the
  two files are marked `git update-index --assume-unchanged` and nothing is
  committed. It asks the mirror for each URL first and rewrites only those the
  mirror delivered whole. Only a string that **begins** with the URL is a package
  reference, so a command in an init hook that mentions one is not touched. Nix
  accepts the mirrored file because the `?narHash=` in the lock hashes the
  unpacked content, not the URL: the same bytes from another host give the same
  hash, and anything else is refused with a NAR hash mismatch
  (`internal/setupdevbox`'s `TestNixAcceptsAMirroredFlakeTarball` shows both against a real
  nix). A job that runs `devbox update` after `setup-devbox` on such a runner
  would resolve against the mirror URLs; the files are hidden from git, so
  nothing is committed by it, but run `devbox update` where the variable is not set.

The mirror is trusted to serve the bytes GitHub serves: the archive checksum comes
from the same place as the archive, as it always did.

## Gradle caches

`setup-devbox` points the Gradle builds of a job at the estate's caches when the
runner (or, behind it, the `maven-registry` and `gradle-build-cache` inputs)
names them: a Maven pull-through cache for the dependencies and plugins, and
Gradle's remote build cache for task outputs. The step:

1. picks each address as above and **probes it**: a `GET <address>/` must answer
   200, which the cache does for exactly the front-ends it has enabled. A cache
   that is down, does not resolve, is not trusted or is an older release is a
   `::warning::` and nothing else: the job's builds use the public repositories
   and no remote cache, as before this step existed;
2. exports the addresses that answered as `CI_MAVEN_REGISTRY` and
   `CI_GRADLE_BUILD_CACHE`;
3. writes an **init script** to `$GRADLE_USER_HOME/init.d` (default
   `~/.gradle/init.d`), which every Gradle build of the job reads, so a
   repository changes nothing but its own `org.gradle.caching=true`. The script
   rewrites the repositories the build declares (`mavenCentral()`, `google()`,
   `gradlePluginPortal()`, in buildscript, project, plugin management and
   dependency resolution management) to the cache, keeping their order, and
   registers the HTTP remote build cache with push on. It does nothing without
   the two variables, and it never turns the build cache on: that stays the
   repository's decision, because a task that is not safe to cache must not become
   cached by a switch the repository did not throw;
4. for an `https` cache, writes a **PKCS12 trust store** made of the runner's OS
   trust store (which holds the estate's private CA, installed on the image) and
   names it in `$GRADLE_USER_HOME/gradle.properties` (`systemProp.javax.net.ssl.trustStore*`).
   A JVM does not read the OS trust store, so without this every request to a cache
   with a private certificate fails Gradle's TLS handshake although the probe, which
   uses the OS store, passed. A user home that already names a trust store is left
   alone, with a warning.

A cache that dies in the middle of a job fails dependency resolution the way an
unreachable repository does; the cache's pods are replicated for that.

### The build cache write credential

A runner that exports `CI_RUNNER_GRADLE_BUILD_CACHE_TOKEN` has its builds write
its own build cache with it. The init script reads it from the runner's
environment and sends it as Basic credentials (user name `ci`) only when the
build cache in use is the runner's own (`CI_GRADLE_BUILD_CACHE` equals
`CI_RUNNER_GRADLE_BUILD_CACHE`, trailing slashes aside) and https. A caller's
`gradle-build-cache` and a plain http cache never receive it. Tests run a real
Gradle against both cases and check that the cache sees no `Authorization`
header.

The value is in the environment of **every step of every job** on that runner,
because the runner puts it there; it is not a GitHub secret, so GitHub does not
mask it by itself. `setup-devbox` masks it (`::add-mask::`, one per line) in its
very first step, a plain bash one, before it prints anything and before anything
can fail. From then on the job's log shows `***` in its place. The mask does
**not** cover:

- steps that run **before** `setup-devbox` in the same job;
- jobs that **never use** `setup-devbox`.

Either can print the value, for example with `env` or `printenv`. The boundary
is the runner's environment: give the variable only to runners whose jobs may
hold the cache's write credential, and keep steps that dump the environment out
of jobs on those runners, or after `setup-devbox`.

## BuildKit client certificate

The remote builders are dialled with mutual TLS when the runner provides a client
certificate. The runner provides it in one of two forms, in its own process
environment:

| the runner exports | form | typical runner |
| -- | -- | -- |
| `CI_BUILDKIT_TLS_DIR` | a directory holding `ca.pem`, `cert.pem` and `key.pem` | a Kubernetes pod with a mounted Secret |
| `CI_BUILDKIT_TLS_CA_PEM`, `CI_BUILDKIT_TLS_CERT_PEM`, `CI_BUILDKIT_TLS_KEY_PEM` | the three PEM documents as values | a container task with secrets injected as environment variables |

`CI_BUILDKIT_TLS_SERVERNAME` (the certificate name the builders are verified
against, when it is not the endpoint host) is separate and unchanged.

The [`setup-buildkit-tls`](setup-buildkit-tls/action.yaml) action, run before the
step that reads `CI_BUILDKIT_TLS_DIR`, makes the second form look like the first:

1. `CI_BUILDKIT_TLS_DIR` is set: nothing changes, the PEM variables are ignored.
2. It is unset and all three PEM variables are set: each value is checked to be
   PEM of the right type (certificates for the CA and the client certificate, one
   unencrypted private key), then written to a fresh directory under
   `$RUNNER_TEMP` (mode 0700) as `ca.pem`, `cert.pem` and `key.pem` (key mode 0600),
   and that directory is exported as `CI_BUILDKIT_TLS_DIR` to the later steps.
3. Only some of the three are set: the step fails and names the missing ones. A
   value of the wrong type, an encrypted key, or text that is not PEM fails it too,
   naming the variable and never the value.
4. None is set: nothing happens.

No value is printed. The key is registered with `::add-mask::` line by line before
anything else is written, the action takes no inputs (so the key never passes
through an `env:` block that step debug logging would expand), and the log says
only which source won: `TLS material from runner env` or `TLS material from
CI_BUILDKIT_TLS_DIR`. The PEM variables stay in the runner's environment for the
rest of the job; the files stay on the runner's disk for as long as the runner
lives.

```yaml
      - uses: truvity/ci-actions/setup-buildkit-tls@<commit of a release tag>
```

The logic is `ci-actions buildkit-tls` (`internal/buildkittls`, table-tested).

[`setup-remote-builders`](setup-remote-builders/action.yaml) reads the result: with
`CI_BUILDKIT_TLS_DIR` set, every node is registered with
`--driver-opt cacert=…,cert=…,key=…` (plus `servername=…` from
`CI_BUILDKIT_TLS_SERVERNAME` when that is set); with it unset the nodes are plain
TCP, as before. It takes no input for this, so a caller changes nothing but the
order: `setup-buildkit-tls` first when the runner passes the PEM variables.

### moon's remote cache

`setup-devbox` ("Wire moon's remote cache mTLS") hands the same client
certificate to moon, for a bazel-remote that wants a client certificate before it
accepts writes. It exports the three variables moon reads for `remote.mtls`
(moon 2.5 and 2.6: `RemoteMtlsConfig` carries `env_prefix = "MOON_REMOTE_MTLS_"`
and each name is that prefix plus the field name):

| exported | points at |
| -- | -- |
| `MOON_REMOTE_MTLS_CA_CERT` | `ca.pem` |
| `MOON_REMOTE_MTLS_CLIENT_CERT` | `cert.pem` |
| `MOON_REMOTE_MTLS_CLIENT_KEY` | `key.pem` |

all three or none, and only when every one of these holds:

1. the bazel-remote address the job resolved (the runner's
   `CI_RUNNER_BAZEL_REMOTE_CACHE`, else the `bazel-remote` input) is `grpcs://`;
2. the repository uses moon (`.moon` in the workspace);
3. the job has set none of the three itself (a job's own setting is left alone);
4. the runner provides the certificate, as `CI_BUILDKIT_TLS_DIR` or as the three
   PEM variables. The PEM form is checked and written to a fresh directory under
   `$RUNNER_TEMP` by the same code as `setup-buildkit-tls`, but that directory is
   **not** exported as `CI_BUILDKIT_TLS_DIR`: how the remote builders are dialled
   stays `setup-buildkit-tls`'s decision, so no workflow has to run it first for
   moon's sake;
5. `ca.pem`, `cert.pem` and `key.pem` are regular, non-empty files.

All or nothing because moon treats a partial set as a configuration error, and a
set that names a missing file as a failed connection that turns the remote cache
off for the whole run. Anything else is one log line, `moon remote mTLS: off
(<the reason>)`, and the job runs exactly as before; a certificate that is broken
(a missing or empty file, only some of the PEM variables, a value that is not PEM
of the right type) is also a `::warning::`, never a failed step. The log names the
source and the paths, never a value; the key is masked before anything is written.

moon verifies the server against the OS trust store **plus** `ca.pem` (its gRPC
client is built with native roots), so passing the BuildKit CA never narrows which
server certificate is accepted. moon still has to be pointed at the address
(`MOON_REMOTE_HOST`, typically from `CI_BAZEL_REMOTE_CACHE` in `devbox.json`, or
`remote.host`); this step only adds the client identity.

## Git LFS

No action here checks out the repository: the caller does, with
`actions/checkout`. The shared convention is to fetch Git LFS objects at
checkout (`lfs: true`), because a repository that tracks images or other
binaries in LFS otherwise builds from pointer files. The reusable workflows
in truvity/ci-workflows do this by default through an `lfs` input (default
`true`; `false` opts out). It needs `git-lfs` on the runner: the self-hosted runner image
has it since ci-plane v6.7.0, and GitHub-hosted runners ship it. This
repository's own workflows follow the convention; it holds no LFS objects.

## Running without privilege

Every action here runs with **no privilege, by contract**: no root, no
`sudo`, no changes outside `$HOME`, `$RUNNER_TEMP` and the work
directory. The reference environment is a runner under the Pod Security
`restricted` profile: uid 1001, `runAsNonRoot`, `allowPrivilegeEscalation:
false` (so `no_new_privs`, and `sudo` can never work), all capabilities
dropped. GitHub-hosted runners have passwordless `sudo`; we do not use it,
with one exception named below.

- **devbox is installed without privilege.** When the runner does not bake
  devbox, `setup-devbox` fetches the release binary (`devbox-version`, a tag
  or `latest`), checks it against that release's own `checksums.txt` and puts
  it in `$RUNNER_TEMP/bin`, which it adds to `PATH`. It no longer pipes
  `get.jetify.com` into `bash`. Pin a tag to make the release a reviewed one.
- **A second, smaller devbox environment is opt-in.** `devbox-config` (on
  `setup-devbox` and on `recipe`, the same value on both) names a
  workspace-relative directory holding its own `devbox.json` and
  `devbox.lock`; every devbox call runs as `devbox run -c <dir>`, so the job
  downloads that closure instead of the repository's full one. devbox makes
  that directory the project root, and `just` finds the Justfile by searching
  parent directories, so recipes still run from the repository root. The value
  must be a relative path inside the workspace that contains a `devbox.json`;
  anything else fails with a message. Empty (the default) changes nothing. A
  second environment that ships no proto needs `proto: "false"`.
- **The one remaining root step is the nix installer.** It runs only when nix
  is not on the runner (`Install nix` in `setup-devbox`), which means a
  GitHub-hosted runner, the one place root exists. A runner that cannot
  escalate (`no_new_privs`) must bake nix into its image: the preflight says
  so in one `::error::` instead of letting the installer fail a minute later.
  Where nix is baked (the self-hosted pool, any restricted runner) no step
  here needs root at all.

- **`/bin/sh` is left alone.** `setup-devbox` used to relink it to bash;
  it no longer does. Every step in these actions says `shell: bash`
  explicitly and every script has a bash shebang.
- **Inside `devbox run`, `sh` is already bash.** devbox puts its own bash,
  with a `sh` link, on `PATH`, so `just`'s default `sh -cu` line recipes
  and devbox scripts run under bash whatever `/bin/sh` is. Verified with
  devbox 0.18 and just 1.58.
- **Outside devbox, say so.** A caller step that relies on bash
  semantics (`[[ ]]`, arrays, `pipefail`) must not assume `sh` is bash
  on a hosted runner. Either set `defaults.run.shell: bash` in the
  workflow (it applies to `run:` steps only, never to `just`), or give
  a Justfile whose recipes need bash `set shell := ["bash", "-euo",
  "pipefail", "-c"]`.
- `setup-devbox`'s first step runs the `ci-actions` binary, so the runner
  needs `curl`, `tar` and `sha256sum` (or Go): hosted runners and the actions
  runner base image have them. It then starts with a `preflight` that prints the uid, gid,
  `no_new_privs`, what `/bin/sh` is, whether `HOME`, `RUNNER_TEMP` and the
  work directory are writable, whether devbox and nix are baked or will be
  installed (and that the nix installer is the one step needing root), and,
  when nix is present, whether its store answers. It fails with one
  `::error::` naming what is missing.

`ci-actions repo-check no-escalation` fails the gate if any action file or script says
`sudo`; the Go tests of `internal/setupdevbox` check the devbox install, including that
a tampered archive is refused, and the preflight, one failure at a time. `hack/restricted-sim.sh` runs the actions' step scripts in a
container with `--user 1001:1001 --security-opt no-new-privileges
--cap-drop ALL --read-only` (see the `restricted-sim` job).

## Consumers

| consumer | what it uses |
| -- | -- |
| [truvity/ci-workflows](https://github.com/truvity/ci-workflows) | every action, from the workflows in the table above; and through them, every repository that calls ci-workflows |
| [truvity/policy](https://github.com/truvity/policy) | `policy-conformance` (strict), through ci-workflows' `check.yaml` |

## Neighbours

- **ci-workflows → ci-actions → ci-cache; ci-plane hosts the runners.**
  [ci-workflows](https://github.com/truvity/ci-workflows) is the only
  thing a caller pins; this repository holds the composite steps;
  [ci-cache](https://github.com/truvity/ci-cache) (archived) held the cache
  engine and the go-cache-plugin client releases that `setup-cache` downloads;
  [ci-plane](https://github.com/truvity/ci-plane) is where work executes
  (runner and nix-worker images, `ci-builders`).
- **[policy](https://github.com/truvity/policy)**: the component contract
  `policy-conformance` checks, and the `hack/kind/` box `cluster` runs at
  a pinned release.
- **[sluis](https://github.com/truvity/sluis)** (formerly access-roster):
  its issuer mints this repository's tagging token in `auto-release.yaml`,
  its `sluisctl` is the exec plugin `cluster`'s `mode: shared` expects,
  and `ssm-secrets` runs it for the exchange.

## Documentation

- [`cluster/README.md`](cluster/README.md): both tiers, which one is
  neutral, and the five variables.
- [`policy-conformance/README.md`](policy-conformance/README.md): each
  rule, what it reads, and how to skip one.
- Each action's `action.yaml`: every input, with its reason.
- [CHANGELOG.md](CHANGELOG.md): every release.
- When to reach for these, in ci-workflows: the
  [estate lifecycle](https://github.com/truvity/ci-workflows/blob/master/docs/estate-lifecycle.md),
  the [fleet model](https://github.com/truvity/ci-workflows/blob/master/docs/fleet.md),
  the [devbox contract](https://github.com/truvity/ci-workflows/blob/master/docs/devbox.md)
  and [its update job](https://github.com/truvity/ci-workflows/blob/master/docs/devbox-update.md),
  and the [secret plane](https://github.com/truvity/ci-workflows/blob/master/docs/secrets.md).

## The rule that makes this repository public

**Mechanism only.** Account ids, role ARNs, registry hostnames, bucket
names, cluster names and internal DNS are caller inputs or organisation
variables, never content here. Public history cannot be unpublished, so
`hack/leak-canary.sh` enforces the rule in CI.

Public because a private repository's actions cannot be used across an
organisation boundary, and *internal* visibility needs an Enterprise
plan neither organisation has. Public is what lets the second
organisation consume these directly: no mirror, no sync job, no drift
check.

## Status

Every release is listed on the
[releases page](https://github.com/truvity/ci-actions/releases) and in
[CHANGELOG.md](CHANGELOG.md). Pin the commit of a tag, as
[The model](#the-model) says.

## Development

`just check` runs what CI runs on every pull request. Set up your
environment with `direnv allow`, or run `devbox run just <recipe>` to
call a recipe without direnv.

There is no unit test for a composite action that is not "run its step
bodies and read what they do". That is what `hack/` is, with recipes for
each:

- `just lint` — actionlint over every workflow and composite.
- `just kit` — the golangci-depguard kit against truvity/policy.
- `just cache-env` — setup-devbox's cache delegation holds, read live at the pinned setup-cache sha.
- `just go-test` — `go vet` and the table tests of the Go CLI: the pin guard against local git remotes, `fleet pins` against a fake GitHub.
- `just pins-wrapper` — the thin `tagged-pins` wrapper that finds the binary, with the binary stubbed.
- `just no-escalation` — fail if any action file or script calls `sudo`.
- `just restricted-sim` — the step scripts under uid 1001, no_new_privs, no capabilities, read-only root (needs docker and yq).
- `just pins` — verify all pins point to release tags.
- `just runners` — verify the repository uses public runners.
- `just conformance` — run policy-conformance against this repository.
- `just leak-canary` — scan for secrets and sensitive data.
- `just check` — run all recipes (the merge gate).

All but `kit` need no network and no token. `self-check.yaml` runs every
one of them plus `policy-conformance` against this repository, under the
`check` context. `check` is the whole merge gate: no approving review,
and no bypass. Renovate opens a pull request like anyone else and
GitHub's auto-merge finishes it when `check` goes green.

`restricted-sim` needs docker, so `self-check.yaml` runs it as its own
`restricted-sim` job, outside `check` and not required.

`cluster`'s `mode: kind` needs a real kind cluster and a container
runtime, so `self-check.yaml`'s separate `cluster-kind` job proves it
end to end, outside `check` and not required.

## The `ci-actions` CLI

Logic that outgrows a shell script lives in one Go binary, `cmd/ci-actions`
(standard library only), and the composite actions become thin wrappers that
run it. `tagged-pins`, `public-runners`, `fleet-discover`, `devbox-parity`, `caller-parity`, `company-boundary`, `chart-auth`, `company-validation`, `tenant-inputs`, `ssm-secrets`, `cluster`, `token-inputs`, `enrolment-list` and `auto-release` are in: each
action keeps its inputs, outputs and messages and runs `ci-actions <command>`.
The wrapper (`<action>/run.sh`, sharing `lib/ci-actions-bin.sh`) uses a `ci-actions` already on `PATH`, else the goreleaser archive of the tag
the action is pinned at (the pinned commit resolves back to its tag; the
archive is checked against `checksums.txt`), else builds the binary with Go.

```
ci-actions tagged-pins                 # env LIBRARIES, as the action's `libraries` input
ci-actions public-runners              # env RUNNERS, VISIBILITY, GITHUB_REPOSITORY, GH_TOKEN
ci-actions fleet discover              # env TOKEN, ESTATE, REQUIRE_CHECK, REQUIRE_FILE, FILTER, ENROLLED, API
ci-actions devbox-parity               # env TOKEN, WORKDIR, BASE, LABEL, MODE, FULL_DAY, MODULE_DIRS, GIT_USER, GIT_EMAIL
ci-actions caller-parity               # env TOKEN, REPOSITORIES, KITS, FAIL_ON_DIFF, API
ci-actions company-boundary            # --kind config|delivery [--dir D] [--forbidden-import-prefixes P]; or env KIND, DIR, FORBIDDEN_IMPORT_PREFIXES
ci-actions tenant-inputs               # env REFERENCE, TOKEN, USERNAME, OUTPUT_DIR, MAX_BYTES, GITHUB_WORKSPACE, GITHUB_OUTPUT
ci-actions chart-auth                  # env PROFILE, PROFILES, REGISTRY, REGION, EXPORT_ENV, AWS_CONFIG_FILE, RUNNER_TEMP, GITHUB_ACTIONS (no secret is ever printed)
ci-actions company-validation          # env TOKEN, DISPATCH_TOKEN, COMPANY, COMPANY_REPOSITORY, PLATFORM_REPOSITORY, PLATFORM_WORKFLOW, PULL_REQUEST, HEAD_SHA, CHECK_APP_SLUG, ...
ci-actions ssm-secrets                 # env ISSUER, ACCOUNT, ROLE, REGION, SSM_PATH, WANTED, ... (no value is ever printed)
ci-actions token-inputs                # env SOURCE, ISSUER, APP, ID, ID_NAME, SECRET, HAS_KEY, EXTRA_KEYS, WARN_*
ci-actions enrolment-list              # env FILE, LIST, GITHUB_OUTPUT
ci-actions fleet-step oidc-claims      # also: commit-author, parity-settings, approve-renovate, available-majors
ci-actions pkl-fleet rewrite           # also: resolve, publish (env: see pkl-fleet/action.yaml)
ci-actions release-pkl declared        # also: checks, assets, publish, smoke (env: see release-pkl/action.yaml)
ci-actions release-gate                # env GH_TOKEN, GITHUB_REPOSITORY, GITHUB_SHA, GITHUB_RUN_ID
ci-actions publish-charts              # env CHARTS, CHART_ROOT, REGISTRY, APP_VERSION_MODE, CHART_IMAGES, REQUIRE_IMAGE_DIGESTS, HELMCTL_VERSION
ci-actions publish-nix-flakes          # env FLAKES, FLAKE_DIR, GITHUB_REPOSITORY, GITHUB_REF_NAME
ci-actions auto-release gate           # env REPO, SHA, GITHUB_OUTPUT, GITHUB_STEP_SUMMARY
ci-actions auto-release tag            # env PREFIX, BOT, REPO, BASE, HEADING_MODE, CHANGELOG, WAIT_MINUTES, VERSION_BUMP_COMMAND
ci-actions buildkit-tls                # env CI_BUILDKIT_TLS_DIR, or CI_BUILDKIT_TLS_CA_PEM, _CERT_PEM and _KEY_PEM; RUNNER_TEMP, GITHUB_ENV
ci-actions cluster kind                # also: fork-guard, wait, shared-connect, shared-finish
ci-actions fleet pins --org example-org --org other-org \
    --min-setup-devbox v1.6.1 --json pins.json
```

`fleet pins` reads every non-archived repository of the organisations with a
token from `GITHUB_TOKEN` (or `GH_TOKEN`; it is never printed), resolves
which ci-workflows and ci-actions versions each repository's workflows pin,
and reads each pinned reusable workflow at its pinned commit to find the
TRANSITIVE setup-devbox pin. The version is the tag the pinned commit IS,
never the `# vX.Y.Z` comment beside it. A setup-devbox vendored inside a
pre-split ci-workflows shows as `in-tree`, and a commit that names no release
as `untagged:<sha>`; both count as below any `--min-setup-devbox`. It also
follows the repository's own composite actions: every
`.github/actions/**/action.y*ml` is read, and so is any `uses: ./path` (a local
action may call another), so a setup-devbox pin hidden inside them is seen; a
pin found there shows as `local action <file>` in the VIA column. The RUNNERS
column says what the repository's own workflows run on (`hosted`,
`self-hosted`, `mixed`, `dynamic` for an expression, `-` when only reusable
workflows are called); `--runner-filter hosted|self-hosted` narrows the
printed table. It is reporting only: the JSON, the gate and the exit codes
ignore it. It prints a
table and, with `--json`, a machine-readable report. Exit codes: 1 when the
gate fails, 3 when a repository could not be read (a gate that cannot see a
repository must not pass it), 2 for usage.

## Releasing

A release is an annotated `vX.Y.Z` tag on `master`; add its heading to
[CHANGELOG.md](CHANGELOG.md) in the same change that is tagged. Pushing the
tag runs [`release.yaml`](.github/workflows/release.yaml), which publishes the
`ci-actions` binary archives with goreleaser.
[`auto-release.yaml`](.github/workflows/auto-release.yaml) cuts the
next tag each Monday when `master` has moved, and at once for a merged
pull request labelled `security`, a fix or a release pull request, but only
while `vars.AUTO_RELEASE` is `true` and `vars.ACCESS_ROSTER_ISSUER` is set.
The tag is the version the CHANGELOG's first heading declares when that is
the next release, else the next patch. Consumers pin the tag's commit.

`auto-release.yaml` is standalone rather than a call into ci-workflows'
shared workflow, because ci-workflows pins these actions and the two
libraries would otherwise pin each other.

## Licence

MIT, as [LICENSE](LICENSE); the same text as ci-cache and ci-plane.
