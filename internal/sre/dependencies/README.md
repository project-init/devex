# Dependencies

Upgrade mise tools, Go modules, Buf dependencies, Ruby gems, Terraform versions, and Docker image tags, and keep every
Go version pin in the repository on one version.

A Go project states its Go version in several places: `mise.toml`, the `go.mod` directives, Dockerfile golang images, CI
`setup-go` steps. Tools that bump one leave the rest behind. `mise upgrade --bump` moves `mise.toml`; Dependabot raises
the `go.mod` floor; neither touches the Docker tag. The golang images set `GOTOOLCHAIN=local`, so a `go.mod` floor above
the image tag fails the build. `upgrade --go` moves every pin together, and `check` catches drift from every other
source.

## Usage

```shell
# Move every Go pin to the latest patch, then upgrade modules under that toolchain.
devex sre dependencies upgrade --go

# Upgrade everything listed in dependencies.upgrade.
devex sre dependencies upgrade --all

# Plan and verify without writing anything.
devex sre dependencies upgrade --all --dry-run

# The same plan as JSON, for scripts.
devex sre dependencies upgrade --all --dry-run --output json

# Take a deliberate minor bump, or settle existing drift.
devex sre dependencies upgrade --go --go-version 1.27.1

# Fail when pins disagree. Offline; run it in pull request CI.
devex sre dependencies check

# List every problem as JSON; the exit status still fails on any.
devex sre dependencies check --output json
```

Planning resolves the go, mise, and buf ecosystems at once, and runs each one's lookups, such as image digests,
`mise latest`, Buf plugins, and `git ls-remote`, up to eight of each kind at a time. The plan and its warnings still
print in a fixed order. Warnings and progress go to stderr, so stdout carries only the plan or the JSON document.

A `.sre` directory is optional for these commands. Without one, they run on the defaults below.

### Flags

| Flag              | Effect                                                                                            |
| ----------------- | ------------------------------------------------------------------------------------------------- |
| `--go`            | Sync every Go pin, then upgrade each module's direct requirements and run `go mod tidy`           |
| `--mise`          | Upgrade mise tools within their policies; only `--go` moves Go                                    |
| `--buf`           | Move `buf.gen.yaml` plugins and inputs within their policies, regenerate, and refresh `buf.lock`  |
| `--ruby`          | Run `bundle update` beside each `Gemfile.lock`; it takes no policy                                |
| `--terraform`     | Move registry module versions in `.tf` files, and providers when `terraform.providers` is set     |
| `--docker`        | Move versioned image tags in Dockerfiles and compose files within their policies and version caps |
| `--all`           | Enable the ecosystems in `dependencies.upgrade`                                                   |
| `--go-version`    | Move Go to this published release, ignoring `target` and waiving existing drift                   |
| `--dry-run`       | Resolve the target and verify image tags, then print each change and command without running them |
| `--show-commands` | Same as `--dry-run`                                                                               |
| `--output json`   | With `--dry-run`, print the plan as JSON; on `check`, list every problem as JSON                  |

## Configuration

Every field is optional.

```yaml
dependencies:
  upgrade: [mise, go, buf, ruby, terraform, docker] # what --all runs
  go:
    target: patch # patch | latest
    directive: none # none | minor | exact
    images: [golang] # images that carry the Go toolchain
    exclude: [] # globs skipped on top of .gitignore
    pins: [] # locations the finders cannot recognize
  mise:
    policies: {} # tool key → latest | minor | patch | pin
  buf:
    policies: {} # remote plugin or git_repo → latest | minor | patch | pin
  terraform:
    policies: {} # registry source → latest | minor | patch | pin
    providers: false # also move required_providers versions
    constraint: "~>" # ~> | keep; how an exact version is written
    exclude: [] # globs skipped on top of .gitignore
    registry: terraform # terraform | opentofu | both; where a source without a host resolves
  docker:
    policies: {} # image → latest | minor | patch | pin
    versions: {} # image → version it may not leave
    exclude: [] # globs skipped on top of .gitignore
```

### `target`

- **`patch`** (default): the latest patch of the current minor, so 1.26.6 becomes 1.26.8. Patches carry bug and security
  fixes and are safe to automate.
- **`latest`**: the latest release, crossing minors.

devex resolves releases from go.dev, so mise is optional. It never moves Go backwards.

### `directive`

`go.mod`'s `go` directive is a floor: the oldest Go that may build the module. A library's floor binds every consumer,
so devex leaves it alone unless told otherwise.

- **`none`** (default): never change it; require only that it stays at or below the toolchain.
- **`minor`**: hold it on the toolchain's minor line, at `X.Y.0` when the minor changes.
- **`exact`**: set it to the toolchain version. Suits applications that build in the golang image.

devex moves an existing `toolchain` directive with the toolchain and never adds one. It never lowers a floor: a `go`
directive above the target fails the run. Under every policy, a `go.work` `go` directive rises to the highest floor
among the modules it uses, the lowest version the go command accepts; `go work use` raises it again whenever
`go mod tidy` lifts a module's floor.

### `images`

A Dockerfile pin counts when its image's last path segment matches an entry, so `golang` matches `golang`,
`docker.io/library/golang`, and `public.ecr.aws/docker/library/golang`. An entry containing `/` must match the whole
repository, such as `cgr.dev/chainguard/go`.

### `exclude`

Discovery reads tracked files and untracked files `.gitignore` allows, and skips `testdata/` and `vendor/` at any depth.
Patterns follow `.gitignore`: one without `/` matches a name at any depth, one with `/` matches from the repository
root, and `**` as a whole segment spans directories. A pattern that matches a directory excludes everything under it,
and a trailing `/` matches directories only, so `examples` and `examples/` both skip the whole tree. Character classes
(`[ab]`, `[!ab]`, `[^ab]`) and backslash escapes work, and like other wildcards a class never matches `/`. POSIX classes
such as `[[:digit:]]` and a pattern starting with `!` are errors.

### `pins`

Declare any location the built-in finders miss. `files` takes the same globs as `exclude`; `pattern` is a regular
expression whose `version` group captures the version. devex replaces only that group.

```yaml
dependencies:
  go:
    pins:
      - files: ["docker-compose*.yaml"]
        pattern: 'GO_IMAGE_TAG:\s*"?(?P<version>\d+\.\d+(?:\.\d+)?)'
      - files: ["build/*.Dockerfile"]
        pattern: 'ENV GO_VERSION=(?P<version>\S+)'
```

### Policies

A policy bounds how far one version may move. Every entry without a policy takes `latest`.

| Policy   | Moves to                                    |
| -------- | ------------------------------------------- |
| `latest` | the newest release, across majors           |
| `minor`  | the newest release within the current major |
| `patch`  | the newest release within the current minor |
| `pin`    | nothing; devex never touches it             |

A policy naming nothing in the repository fails the run, so a typo cannot leave a pin on `latest`. A `mise.policies`
entry named only by configs mise does not load here, such as `mise.ci.toml` without `MISE_ENV=ci`, warns instead. No
version ever moves backwards.

### `docker`

`upgrade --docker` moves the versioned image tags in `FROM` lines of Dockerfiles and in the `image:` field of each
service in compose files (`compose.yaml`, `docker-compose.yml`, and variants such as `docker-compose.override.yaml`) to
the newest tag that the image's policy and version cap allow.

```yaml
dependencies:
  docker:
    policies: {} # image → latest | minor | patch | pin
    versions: {} # image → version it may not leave, such as postgres: "18"
    exclude: [] # globs skipped on top of .gitignore
```

- **Which tags move.** Only tags that begin with a release version: `18`, `18.3`, `4.8.1`, `v2.1`, and the same with a
  variant after it, such as `18.3-alpine3.22`, `24-slim`, or `3.12-bookworm`. A tag moves to a tag of the same variant
  and the same precision, so `18` stays a major tag and `18.1` a minor one. `latest`, tags without a version, date-like
  tags, tags built from a build arg or variable, and any image written with a `@sha256:` digest stay put, since a digest
  asks for one exact image. A tag never crosses between release numbers and calendar versions (a four-digit major, such
  as `2026.12.0`), so `localstack/localstack:4.14.0` ignores the `2026.*` tags its project switched to.
- **Alpine.** The alpine release in a tag is part of the variant but moves on its own: `18.3-alpine3.22` becomes
  `18.3-alpine3.23` once that tag is published.
- **Policies.** A key matches an image by its last path segment, such as `postgres` for `docker.io/library/postgres`, or
  by the whole repository when it contains a slash, such as `localstack/localstack`. Unlisted images take `latest`. A
  key that matches no image fails the run.
- **Version caps.** An image never leaves the version its tool pins in mise: `postgres = "18"` in a mise config holds
  `postgres:` tags on major 18, and `node = "24.1"` holds `node:` tags on 24.1. The tool is matched to the image by
  name, so `aqua:postgres/postgres` caps `postgres`. A `docker.versions` entry covers images with no mise tool, and wins
  over mise.
- **Go.** Images that carry the Go toolchain (`go.images`, `golang` by default) are left to `--go`, which keeps them on
  the Go version the repository uses.

devex lists each image's tags from its registry anonymously. A registry that refuses, or one that lists nothing, leaves
its images as they are, with a warning. Run `upgrade --docker --dry-run` to see each change first.

### `mise.policies`

Key each tool as a mise config at the repository root writes it. devex asks `mise config ls` which configs mise loads
there, so the set matches what `mise upgrade` acts on: set `MISE_ENV` and environment configs such as `mise.ci.toml`
join it. Global configs and those of parent directories stay out, and so does `.tool-versions`, whose tools cannot take
a policy. A key that names a tool the configs list under another key, such as `golangci-lint` for
`github:golangci/golangci-lint`, fails. The error suggests that key when exactly one tracked config mise loads here
names the tool, or says to keep one policy when two keys name it.

```yaml
dependencies:
  mise:
    policies:
      node: minor
      ruby: pin
      aqua:golangci/golangci-lint: minor
```

No key may name Go, whether `go`, `golang`, or `core:go`: `go.target` and `go.directive` govern it. A tool capped at
`minor` or `patch` moves to what `mise latest <tool>@<major>` or `@<major.minor>` reports, written at the pin's own
precision and prefix, so `26.8.2` becomes `26.10.0` and `v1.72.0` becomes `v1.73.0`. A pin with exactly the precision
the policy holds, such as `node = "26"` under `minor`, already names its range, so it stays as written and only its
install moves. A pin with less, such as `node = "26"` under `patch`, spans more than the policy allows, and a version
that is not a release, such as `latest` or `lts`, cannot be capped at all; devex warns about both and leaves them
pinned.

### `buf.policies`

Key each remote plugin by its name without a version, under `remote` in a v2 template or `plugin` in a v1 one, and each
git input by its `git_repo`:

```yaml
dependencies:
  buf:
    policies:
      buf.build/apple/swift: pin
      https://github.com/acme/protos.git: minor
```

Remote plugins take `latest` or `pin` only: the registry reports a plugin's newest version but lists no others. A plugin
moves to that version exactly as published. Git inputs take any policy; devex reads their tags with `git ls-remote` and
skips prereleases. A plugin without a version floats to the newest on every `buf generate`, so devex warns unless its
policy is `pin`. More forms stay unmanaged and warn unless their policy is `pin`: a plugin with a `revision`, which
belongs to one plugin version; a version or tag that is not a release, such as `proto/v1.8.2`; an input that follows a
`branch`, `commit`, or `ref`; and a `module` input with a version, keyed by its name without that version; and a version
devex cannot locate in its file, such as a block scalar. A failed registry or `git ls-remote` lookup stops the run
before devex writes anything; a `pin` policy on that entry skips the lookup.

#### Git inputs that follow a Go module

A git input whose repository a `go.mod` requires directly, at a release, follows that module instead of a policy.
`https://github.com/acme/protos.git` or `git@github.com:acme/protos.git` matches `github.com/acme/protos`, or
`github.com/acme/protos/v2` for a later major. The server and the generated clients then build from the same release:
`upgrade --buf` moves the tag to the version `go.mod` requires once `--go` has upgraded modules, and `check` fails when
the two differ, whichever of them moved. `upgrade --buf` and `check` reject a policy on a linked input, and
`upgrade --go` without `--buf` warns about the policy and about each tag it leaves behind. The version comes from what
the go command builds against: across `go.mod` files the highest wins, a `replace` naming another version of the same
module sets it, and a `go.mod` that `go.exclude` matches counts for nothing. An indirect requirement, a pseudo-version,
or a `replace` with a fork or a local path names no release to follow, so the input keeps its policy, as does one that
matches both a `v1` and a `/v2` path, with a warning. devex reads no `use` or `replace` from `go.work`.

## What it finds

| Pin                 | Where                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| mise                | `go` under `[tools]` as a string, an inline table, or `go.version`; `version` in a `[tools.go]` table; or a root `tools.go`, in every mise config: `mise.toml`, `.mise.toml`, their `<env>` and `local` variants, `config*.toml` under `mise/` or `.mise/`, and `conf.d/*.toml`. Other forms, including aliases such as `golang`, `core:go`, and `aqua:golang/go`, produce a warning, though aliases defined under `[tool_alias]` go unnoticed; lines continuing a multi-line string, array, or inline table are ignored |
| `go.mod`, `go.work` | the `go` directive (a floor) and the `toolchain` directive; a file that fails to parse stops the run                                                                                                                                                                                                                                                                                                                                                                                                                     |
| Dockerfile          | in `Dockerfile`, `Dockerfile.*`, `*.Dockerfile`, and their `Containerfile` equivalents, in any case and never with a source extension such as `.go`: golang images in `FROM`, and the ARGs declared before the first `FROM` that feed them                                                                                                                                                                                                                                                                               |
| setup-go            | literal `go-version` inputs in `.github/workflows` and `.github/actions/*/action.yml`; block scalars produce a warning                                                                                                                                                                                                                                                                                                                                                                                                   |
| `.go-version`       | the first version line                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `.tool-versions`    | the `golang` or `go` entry                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| declared            | each `pins` entry                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

A pin keeps its precision: `golang:1.26` stays `golang:1.26` through a patch upgrade, and the tag suffix, such as
`-alpine3.24`, stays put, except that its alpine release moves to the newest one published for the new Go version, so
`golang:1.26.6-alpine3.24` becomes `golang:1.26.9-alpine3.25` when that tag exists. devex warns about versions it sees
but cannot manage, such as `golang:latest`, a `${{ matrix.go }}` expression, or an ARG with no default.

When an ARG supplies a Dockerfile's version, devex also searches the rest of the repository for that ARG's name. A
`--build-arg` set in a compose file, workflow, or Makefile overrides the Dockerfile default, and neither `upgrade` nor
`check` can see it unless it is declared as a pin, so each mention produces a warning.

## How `upgrade` runs

1. **Plan, writing nothing.** Discover every pin, derive the current version, resolve the target from go.dev, and query
   the registry for each rewritten or digest-pinned image tag. The planned versions must pass `check`. The mise and buf
   plans resolve here too. Pins that disagree, an unpublished tag, a failed lookup, a bad policy, a floor above the
   target, or with `--mise` a mise older than 2026.1.3, the first release whose `upgrade` takes `--exclude`, stop the
   run here, with every file untouched.
2. **Write.** When a pin mise reads moves, in a mise config or `.tool-versions`, `mise install go@<target>` runs first
   if mise is on `PATH`, so its shims can run the new Go; it writes no config. devex then confirms every planned edit
   against the file's current text before changing any file. It replaces only the version digits, so comments,
   formatting, mise tool options, and any `go` prefix survive; in `go.mod` and `go.work` that yields the line
   `go mod edit` would write. Each edit prints to stdout as it is written, as `--dry-run` shows it. A mise lock file,
   such as `mise.lock` or `mise.ci.lock`, keeps the old Go, so devex warns; run `mise lock` to refresh it.
3. **`--mise`.** Rewrite each tool capped at `minor` or `patch` in place, alongside the Go pins, then run a plain
   `mise upgrade` of the capped tools, installing each within the range its config now names and refreshing `mise.lock`.
   `mise upgrade --bump` follows, with `--exclude` for Go and every tool whose policy is not `latest`. The capped tools
   install first because an uncapped tool can depend on one, as an npm tool does on `node`, and the bump fails while
   that dependency's new version is uninstalled. The bump runs after the write because it can shift the text of files
   devex edits in place, such as `.tool-versions`.
4. **Upgrade modules.** Run `go get`, naming every direct requirement at `@upgrade`, then `go mod tidy`, in every module
   with `GOTOOLCHAIN=go<target>` and `GOWORK=off`, so each works on its own `go.mod`. Indirect requirements move only as
   far as the direct requirements' new versions require; `go get -u` would take each to its newest release, which the
   modules importing it may not support yet, as when a newer `k8s.io/kube-openapi` outran `k8s.io/apimachinery`.
   `@upgrade` keeps a requirement already on a newer prerelease or pseudo-version. A `tool` module the code does not
   import is marked indirect, so the same rule applies.

   devex skips a requirement when a `replace` covers the version `go.mod` lists and either points at a local directory,
   which has no release to move to, or replaces only that exact version, which `@upgrade` would move off. When another
   requirement needs a version above an exact-version replacement, the module still moves off it to that version. A
   module with no direct requirement left gets no `go get`.

   devex holds a dependency at its current version when the version `go get` tries needs a newer Go, reports it, and
   upgrades the rest. A direct requirement whose new version needs a held module to move is held too. When other
   requirements' new versions need a direct requirement above what `@upgrade` picks, such as a prerelease, devex
   requests the highest version they need. Each new hold or raised version reruns `go get`.

   A vendored module gets `go mod vendor`, unless a `go.work` sits beside it. Holding a module back while its
   dependencies move can break the build, so a module with holds must compile on the host, tests included, or the run
   fails and names the Go version the holds need; a module with no package for the host passes. Once every module has
   upgraded, `go work use` lifts every `go.work` floor that `go mod tidy` left behind, and a vendored workspace gets
   `go work vendor`.

   Holds and raised versions come from go's error text, so they have limits. A module that is not yet in `go.mod`, such
   as one a dependency's new release pulls in, cannot be held, and the run fails; raise the target instead. A raised
   version stays requested even if the requirement that needed it later moves to a release that doesn't need it, which
   can leave a prerelease in place.

5. **Verify.** Run `check`; any drift fails the run.
6. **`--ruby`.** Run `bundle update` in the directory of every tracked `Gemfile.lock` that has a `Gemfile` beside it,
   skipping `testdata/`, `vendor/`, and `dependencies.go.exclude`. Each update moves gems within the constraints its
   `Gemfile` sets; no policy caps it. Bundler must be on `PATH`, or the run fails. `--terraform` (after Ruby) rewrites
   each registry module `version` in tracked `.tf` files (and `required_providers` versions when `terraform.providers`
   is true) across every directory in one batch. `terraform.registry` picks where a source without a host resolves:
   `terraform` (default) asks the Terraform registry, then the OpenTofu registry when it does not list the address;
   `opentofu` asks them in the other order; `both` merges the versions of each, so a release published to only one
   registry is still found. A source that names a host asks only that host. A `~>` constraint keeps its precision, as
   `~> 5.1` to `~> 5.9`; an exact version becomes `~>` unless `terraform.constraint` is `keep`. Ranges with a comma or
   upper bound, local paths, and `git::` sources stay put. It edits only `.tf` files and runs no `init`, so refresh
   `.terraform.lock.hcl` yourself.
7. **`--buf`.** Rewrite the plugin versions and input tags in each `buf.gen*.yaml`, with each git input that follows a
   Go module moved to the version `go.mod` now requires, run `buf dep update` beside every `buf.yaml` that declares
   `deps`, then run `buf generate` from the directory of every template that changed, so committed output follows. When
   a `buf.lock` moved, every template regenerates instead. buf runs last, so it generates with any buf CLI that mise
   just bumped.

Every command runs with an empty `GOROOT`, so a root the caller exports, such as `go run`'s, cannot pair a child's `go`
with another release's compiler.

A failure after step 2 leaves the written files in place. In CI the job fails and no pull request opens; locally, git is
the rollback.

### Image tags

devex queries each rewritten tag's registry anonymously before writing. An unpublished tag, such as a new Go release
that dropped the pinned Alpine suffix, fails the plan and names the tag; choose a new suffix by hand. When the registry
lists tags, the alpine release moves first, so the suffix rarely drops out. devex resolves a registry named by an ARG
through that ARG's default. It cannot query one supplied only as a `--build-arg`, so it writes that tag unverified. A
registry that needs credentials produces a warning and an unverified tag.

A digest pin (`@sha256:…`) moves to the new tag's digest, even when the tag text stays the same, as `golang:1.26` does
across patches. A registry that needs credentials fails the plan for a digest-pinned image that changes tag. When the
tag stays the same, any failed refresh keeps the old digest and devex warns. An image without a tag, or with a whole
reference or a digest from a build arg, such as `FROM ${GO_IMAGE}` or `@${GO_DIGEST}`, stays unmanaged with a warning.

## `check`

`check` makes no network calls. It fails when toolchain pins disagree, when any `go` directive sits above the toolchain,
when a `go.work` `go` directive sits below that of a module it uses (the go command refuses to build that workspace),
when the `directive` policy does not hold, or when a git input that follows a Go module sits on a tag other than the
version `go.mod` requires. It skips a buf template it cannot parse, with a warning. Run it in pull request CI:

```yaml
- run: devex sre dependencies check
```

## Tests

Unit tests fake go.dev, registries, and every external command. Live checks against go.dev, Docker Hub, and buf.build
run behind the `integration` build tag:

```shell
go test -tags integration ./internal/sre/dependencies/...
```
