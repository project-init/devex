# Release

Simple tool used to create a release (as a tag) for a github repository. Meant to be added to repositories (like this
one) that use tagging as a way to kick off/generate releases.

## Configuration

```yaml
release:
  # Allow --bump major and suggest major for breaking changes. Off when unset.
  allowMajorVersionBump: false
  # false turns off repo-wide releases, so every run passes --module or --changed. On when unset.
  repoWide: true
  # The version a module with no <provider>/<name>-v* tag yet releases from.
  modules:
    aws/rds:
      baseline: 0.5.0
    aws/s3:
      baseline: 0.0.0
```

## Usage

```shell
devex sre release

# Without prompts, as in CI:
devex sre release --bump patch --yes
```

`--bump` takes `patch`, `minor`, or `major`; `major` needs `allowMajorVersionBump: true`. Without `--bump` the tool
prompts on a terminal, preselecting the bump the commit titles suggest, and fails with `pass --bump` otherwise. `--yes`
skips the confirmation.

The preview groups commits into features, fixes, and other changes by their conventional-commit type. A `feat` title
suggests a minor bump, a `!` after the type or `BREAKING CHANGE` in the title suggests major (minor when majors are
off), and anything else suggests patch. Only titles count: a `BREAKING CHANGE:` footer in a pull request body does not.
Merge commits list as themselves under other changes.

After pushing the tag, the tool waits for the runs the tag started. When a run appears it prints that workflow's page,
once per workflow file, and when the runs finish it prints each result. `--no-wait` returns right after the push and
prints the repository Actions tab, since no run is available yet to name the workflow. The command exits non-zero when a
run fails or is cancelled; if it cannot watch the runs, it warns and exits 0, since the tag is already pushed.
`--output json` needs `--bump` and `--yes` (except with `--dry-run`), because it prints no preview to choose or confirm
from.

```shell
# Preview the next version and changes without tagging; --bump is optional here.
devex sre release --dry-run

# Script it: the versions, the suggested bump, every change, and the workflow results.
devex sre release --bump minor --yes --output json
```

The above will generate a git tag and trigger your release if it is coupled with a GH workflow like
[this](../../../.github/workflows/release.yaml).

GitHub auth is required (`gh auth login` or `GITHUB_TOKEN`). `origin` must be a github.com remote.

Local tags are not consulted. Before anything else the tool makes them match `origin`: a tag that moved upstream is
updated, and a local tag `origin` does not have is deleted with a warning, because `git describe` would otherwise take
it as the latest release. Local tags are not backed up, so keep a tag you need on origin.

Before confirmation the tool lists commits on `origin/main` since the previous tag. See [PR preview](#pr-preview) for
what is included.

## Module releases

A repository that keeps modules at `modules/<provider>/<name>/` can release each one on its own tags,
`<provider>/<name>-vX.Y.Z`, such as `aws/s3-v0.1.0`.

```shell
# One module: commits since its last aws/s3-v* tag that touch modules/aws/s3/.
devex sre release --module=aws/s3
devex sre release --module=aws/s3 --bump minor --yes

# Pick modules from those with releasable commits, then each one's bump.
devex sre release --module

# Every module with releasable commits, each with its suggested bump, unattended.
devex sre release --changed --yes
```

- `--module=<provider>/<name>` needs the `=`: `--module aws/s3` fails and names `--module=aws/s3`. It reads only that
  module's tags and counts only commits on `origin/main`'s first-parent history that touch its directory, merges
  included. `--bump` overrides the suggested bump. A module with no such commits has nothing to release.
- A bare `--module` lists only modules with releasable commits, then asks each picked module's bump, preselecting its
  suggestion. It needs a terminal and text output; otherwise use `--module=<provider>/<name>` or `--changed`.
- `--changed` releases every module with releasable commits using each one's suggested bump. With `--yes` it runs
  without a terminal and needs no `--bump`.
- `--bump` cannot combine with a bare `--module` or with `--changed`, and `--module` cannot combine with `--changed`.

Any commit that touches a module's directory counts, and a title without a conventional-commit type suggests a patch.
With `allowMajorVersionBump` off, a breaking change warns and suggests minor in every mode. A root-only change releases
nothing.

A module with no tag starts from its `release.modules.<module>.baseline`, so a minor release from `0.0.0` is `0.1.0`. A
run that would release a module with neither a tag nor a baseline fails before pushing any tag and names the module.
Runs that leave that module out are unaffected.

Each tag is annotated. Its message lists the module's features, fixes, and other changes since its last tag, as
Markdown. Multi-module runs push each tag in its own `git push`, because GitHub fires no push event for a push carrying
more than three tags. Every tag is pushed before any workflow is watched, so one failed push or publish never stops the
rest from being tagged. The run exits non-zero if any of them failed. `--output json` prints a `modules` array, one
entry per module, with its tag, versions, bump, changes, workflows, and any error.

Repo-wide mode reads only `v[0-9]*` tags, so module tags never change its version. Set `repoWide: false` to turn it off.
A run without `--module` or `--changed` then fails and points to them.

#### PR preview

Before you confirm the tag, the tool fetches `origin/main` and its tags, then prints the commits on that tip.

- **With an existing tag:** `git log <tag>..origin/main --first-parent`. The tag is the latest tag on the first-parent
  history of `origin/main`, as tagged on origin.
- **No tags yet:** heading `all history` — the full first-parent history of `origin/main`.

Squash-merge subjects that end in `(#N)` are shown with that pull request's title and author, loaded in one GitHub
request. A commit without that suffix is listed as itself (short SHA, git author, and subject). The new tag is created
on the fetched `origin/main` tip, including when the checked-out branch is behind.

The tool refuses to tag a version that is not higher than one already tagged on `origin/main`'s history. An out-of-order
tag, such as a lower version on a newer commit, would otherwise make the next version land behind a release that already
happened, and only a person can decide which tag is wrong.

**Not included:** commits that are not on the first-parent history of `origin/main`, such as commits that only exist on
a merged side branch.

#### Description

The release cmd does a simple git tag and push and assumes the GH workflow covers the rest. Future upgrades will likely
include a better UI with more content, and configuration that limits what can be done.
