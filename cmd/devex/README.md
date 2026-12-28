# devex

Developer Experience Tools - A unified CLI for common developer operations.

## Installation

Add the following to your `mise.toml` file:

```toml
[tools]
"github:project-init/devex" = "latest" # We suggest pinning a version here
```

This will install the pre-compiled binary from GitHub releases.

Then run:

```shell
mise install
```

## Usage

The `devex` CLI provides a unified interface for all developer experience tools:

```shell
devex <subcommand> [options]
```

Run `devex --help` to see all available subcommands, or `devex <subcommand> --help` for detailed help on a specific
command. Run `devex version` or `devex --version` to print the installed version.

Press Ctrl-C to cancel a running command; press it again to terminate devex immediately.

### Global flags

Every command accepts these flags, so scripts and CI can run devex without a terminal:

| Flag                      | Effect                                                                                                                                    |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `-o, --output text\|json` | Write JSON to stdout instead of text. A command that has no JSON form rejects `json`; `analyze` commands default to `json`.               |
| `-q, --quiet`             | Print only data, warnings, and errors.                                                                                                    |
| `--no-color`              | Turn off color and borders. devex also turns them off when `NO_COLOR` is set, when `TERM=dumb`, and for any stream that isn't a terminal. |
| `-y, --yes`               | Answer yes to every confirmation except replacing edited skill files, which needs `discovery install-skill --force`.                      |

devex writes data to stdout and status, warnings, prompts, spinners, and progress to stderr, so `devex ... > file`
captures only data. It prompts only when stdin and stderr are terminals. Without one, a command that needs an answer
fails and names the flag that supplies it, such as `pass --env`.

### Exit codes

The exit code says what kind of error ended a run, so a script can decide whether to retry. The error line on stderr
names the same category and code, such as `Error (usage, exit 2): unknown flag: --bogus`. A general failure prints just
`Error: <message>`.

| Code  | Category      | Meaning                                                                                                                                       |
| ----- | ------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `0`   | -             | Success.                                                                                                                                      |
| `1`   | `failure`     | Any other error, such as a failed git command or an API rejecting a request.                                                                  |
| `2`   | `usage`       | Unknown command or flag, bad flag value, flags that don't combine, or a prompt's flag missing off a terminal. Prints where to read the usage. |
| `3`   | `config`      | A config directory or file is missing, unreadable, or invalid, such as an unknown key in `.sre/*.yaml`.                                       |
| `4`   | `auth`        | Credentials missing, rejected, or without permission: no GitHub token, unset `JIRA_API_KEY`, HTTP 401/403.                                    |
| `5`   | `unavailable` | GitHub or Jira rate-limited, failing (HTTP 5xx), or timed out. Retrying later may succeed.                                                    |
| `130` | `cancelled`   | Ctrl-C, SIGTERM, or Esc at a prompt.                                                                                                          |

Codes 2, 3, and 4 fail again until the command line, config, or credentials change; only 5 is worth retrying as is.

---

## Subcommands

### Analyze

Analyze code and services. The analyzers are being rebuilt; each one is a placeholder for now. Their output is meant to
be piped to agents, so each analyzer writes a JSON report to stdout by default; pass `--output text` for text.

```json
{
  "analyzer": "devex analyze infrastructure s3",
  "summary": "TODO: Implement Me!",
  "findings": [{ "resource": "...", "severity": "high", "issue": "...", "recommendation": "..." }]
}
```

`findings` is always a list, empty when there are none. `severity` is one of `info`, `low`, `medium`, `high`, or
`critical`.

A finding in source also sets `file` and `line`, and `end_line` when it spans lines; JSON omits each that is unset. Text
output shows them as `file:line` (or `file:line-end_line`) in a Location column before the issue.

```json
{ "resource": "...", "file": "main.tf", "line": 12, "end_line": 20, "severity": "low", "issue": "..." }
```

- `api` - Analyze API handlers and definitions
  - `connect` - Go implementations of generated Connect handlers: errors that are not a `*connect.Error` (the client
    sees Unknown), goroutines started with the request context, and handlers created without an interceptor (offline)
  - `protobuf` - buf setup when a `.proto` or buf file changed (buf.yaml, lint at STANDARD or stricter with only
    optional exceptions, breaking detection, CI running `buf lint` and `buf breaking`) and message design in `.proto`
    files: more than 30 fields, large fields mixed with more than 10 scalar fields, and oversized oneofs or nested
    messages (offline; runs no buf binary)
- `correctness` - Analyze code for correctness
  - `go` - Vet-class checks, dropped errors, and nil and concurrency hazards in Go packages (offline)
- `db` - Analyze databases
  - `postgres-migrations` - Unsafe Postgres migration rules (offline)
  - `queries` - Queries run inside a loop over rows in Go files (N+1: `for rows.Next()` or a range over a value named
    for rows, calling `Query`, `QueryRow`, `Exec`, or their sqlx variants), and sqlc list queries (`-- name: X :many`)
    in `.sql` files that SELECT with no `WHERE` or `LIMIT` (offline). It does not run `sqlc vet`
- `infrastructure` (alias `infra`) - Analyze cloud infrastructure
  - `iam` - IAM policies in Terraform/OpenTofu files: wildcard actions and resources, privilege escalation, and open
    trust policies (offline)
  - `terraform-modules` - Terraform/OpenTofu module hygiene: tflint setup, unpinned module sources, untyped or
    undescribed variables, and changed defaults that callers leave unset (offline; runs no tflint)
  - `s3` - S3 buckets in Terraform/OpenTofu files: public access, encryption, and lifecycle (offline)
- `security` - Analyze code for committed secrets and vulnerable dependencies
  - `dependencies` - Go modules in `go.mod` files with known vulnerabilities, matched against a snapshot of the Go
    vulnerability database embedded in devex; the report names the snapshot's date. Refresh it with
    `mise r update:advisories` (offline when run; npm is not covered yet)
  - `secrets` - Committed credentials and keys, such as cloud access keys, tokens, and private keys, with file and line
    (offline; values are never printed)
- `ux` - Analyze user-facing code
  - `accessibility` - `.templ` and `.html` markup: `img` without `alt`, form controls without a label, click handlers on
    `div` or `span` without a role and tabindex, and buttons or links with no text (offline)
  - `templ` - `.templ` files: parse errors, `templ.Raw`, `templ.SafeURL`, and similar calls fed from a component's
    parameter (cross-site scripting), and components nothing in the repository calls (offline)

Running a group such as `infrastructure` runs every analyzer under it, in order, and writes their reports as one JSON
array. It first shows the plan and asks to confirm; `--all` (or `--yes`) skips the question, and without a terminal one
of them is required.

```shell
# One analyzer.
devex analyze infrastructure s3

# Unsafe Postgres migrations under any migrations directory.
devex analyze db postgres-migrations

# Network exposure: internet-open security groups, public databases, and HTTP listeners.
devex analyze infrastructure network

# ECS task definitions: health checks, image tags, logging, privileged containers, secrets, and sizing.
devex analyze infrastructure ecs

# Every infrastructure analyzer, after confirming the plan.
devex analyze infrastructure

# Every infrastructure analyzer, without asking, as an agent would run it.
devex analyze infrastructure --all
```

Scope analyzers to a change with `--path`, `--base`, and `--files`; a group passes them to each analyzer under it.
`--path` is the checkout (default `.`). `--base <commit>` limits analyzers to the files, and lines, changed in the
working tree since the merge base of that commit and `HEAD`. `--files a,b` names the files instead, relative to
`--path`, and cannot be combined with `--base`. Analyzers read files only and run offline: scoping uses the checkout's
local git history and never touches the network.

```shell
devex analyze infrastructure s3 --path ./checkout --base origin/main
```

List the analyzer tree, with canonical names and aliases, without running any analyzer. It writes JSON by default:

```shell
devex analyze --list
```

---

### Localize

Manage gotext translations and generate platform localization bundles.

**Usage:**

```shell
devex localize audit
devex localize html
devex localize mobile
devex localize translate
```

The `audit` command checks that every `en-US` message has a translation and that each locale's `messages.gotext.json`
holds every message gotext extracted into `out.gotext.json`. It prints findings to stdout and exits non-zero when it
finds any.

The `translate` command fills each locale's missing or empty messages with Gemini. It compares every locale's
`messages.gotext.json` with `en-US`, sends the gaps in batches through Google's Gemini API with the rubric at
`localize.rubricPath` as instructions, and writes the translations back without touching existing entries. It rejects
and reports any translation whose placeholders, such as `{Name}`, differ from the source. Empty `en-US` translations
take their source text, so `localize audit` passes afterward. It skips plural and select messages.

```shell
export GEMINI_API_KEY=...   # https://aistudio.google.com/apikey

# Fill every locale.
devex localize translate

# Preview Spanish and French without writing.
devex localize translate --locale es-US,fr-FR --dry-run

# Machine-readable results.
devex localize translate --output json
```

The `mobile` command generates localization bundles for the platforms present in its configuration. The currently
supported iOS generator converts every message in each `out.gotext.json` catalog into an `l10n-<locale>.json` bundle in
`localize.mobile.ios.outputDir`. It validates placeholders and rejects plural/select messages before replacing existing
bundles.

The `html` command reads each locale's curated `messages.gotext.json` catalog and writes a single combined HTML report
to `localize.html.outputPath`, with one column per locale and one row per message id, so English source strings and
their translations can be reviewed side by side in a browser. The report includes the full set of ids found across all
catalogs, including new English ids that do not yet exist in another locale; their missing translations appear as
highlighted cells. A tile per locale shows its translation coverage, and a search box and a "Missing only" filter narrow
the rows. The report is a single file with inline styles, so it renders offline.

Configure repository paths under `.localize/*.yaml`:

```yaml
localize:
  localesDir: internal/translations/locales
  rubricPath: .localize/rubric.md
  html:
    outputPath: build/translations.html
  translate:
    model: gemini-2.5-flash # default
    batchSize: 50 # messages per request (default)
    concurrency: 4 # Gemini requests in flight at once (default)
  mobile:
    ios:
      outputDir: ios/ProjectInit/Resources/l10n
```

---

### SRE

Site Reliability Engineering toolbox for common operational tasks.

**Available Tools:**

- [keygen](../../internal/sre/keygen/README.md) - Generate API keys based on configuration
- [postgres](../../internal/sre/postgres/README.md) - PostgreSQL operations and access management
- [release](../../internal/sre/release/README.md) - Git tag and release management with a merged-PR list preview
- [dependencies](../../internal/sre/dependencies/README.md) - Upgrade dependencies and keep every Go version pin in step
- [vulnerabilities](../../internal/sre/vulnerabilities/README.md) - List open GitHub code scanning, Dependabot, and
  secret scanning alerts, and file Jira tickets for them

**Usage:**

```shell
devex sre <tool> [args]
```

**Configuration:**

Create a `.sre` directory in your project root to store configuration files. The tool looks for this directory by
default, but you can override it with the `--config-dir` flag (`--configDir` still works). devex merges every `*.yaml`
file in the directory and rejects unknown keys, naming the file. It skips files with a top-level `targets` key, which
hold `devex discovery` configuration.

**Additional Dependencies:**

`postgres access` runs `psql`, so install a PostgreSQL client. The `postgres` tools call AWS through the SDK and read
credentials from the standard AWS configuration, so they work without the AWS CLI. To sign in through AWS SSO, run
`aws sso login` from the AWS CLI first.

**Examples:**

```shell
# Generate an API key, or capture one in a script
devex sre keygen
KEY=$(devex sre keygen --length 32)

# Access a postgres database
devex sre postgres access staging-readonly

# Create a new release
devex sre release

# Release a patch from CI
devex sre release --bump patch --yes

# Release one module under modules/aws/s3/ as aws/s3-vX.Y.Z, or every changed module
devex sre release --module=aws/s3
devex sre release --changed --yes
```

Requires GitHub auth (`gh auth login` or `GITHUB_TOKEN` set in terminal session `export GITHUB_TOKEN=xyz`) and a
github.com `origin`. Before you confirm the tag, lists commits on `origin/main` since the latest tag (full first-parent
history when nothing is tagged), grouped into features, fixes, and other changes. Squash merges show the pull request
title and author; other commits are listed too. The prompt preselects the bump the titles suggest. The new tag points at
`origin/main`, and the command then waits for the release workflow, printing each workflow page once its run appears
(`--no-wait` skips the wait and prints the Actions tab). `--dry-run` previews without tagging, and `--output json`
prints the versions, changes, and workflow results. `--module=<provider>/<name>`, a bare `--module` (pick at a prompt),
and `--changed` release modules under `modules/<provider>/<name>/` on their own tags; see the
[release README](../../internal/sre/release/README.md#module-releases).

#### Dependencies

Upgrade mise tools, Go modules, Buf dependencies, and Ruby gems. `--go` moves every Go version pin (mise, `go.mod`,
`go.work`, Dockerfile golang images, `setup-go`, `.go-version`, and `.tool-versions`) to one version, verifies each new
image tag against its registry, and upgrades each module's direct requirements under exactly that toolchain. Indirect
requirements move only as far as the direct ones need, and a dependency whose new version needs a newer Go stays put,
with a warning. `--mise` bumps every other mise tool and needs mise 2026.1.3 or newer, and `--buf` moves the plugin
versions and git input tags in `buf.gen.yaml`, then regenerates. A policy per tool or pin caps it at `minor` or `patch`,
or pins it. A git input whose repository a `go.mod` requires follows that module's version instead. `check` fails on
drift without network access. A `.sre` directory is optional.

```shell
# Move every Go pin to the latest patch and upgrade modules.
devex sre dependencies upgrade --go

# Upgrade the ecosystems listed in dependencies.upgrade, printing the plan without writing.
devex sre dependencies upgrade --all --dry-run

# Fail when Go pins disagree; run in pull request CI.
devex sre dependencies check
```

```yaml
dependencies:
  upgrade: [mise, go, buf, ruby]
  go:
    target: patch # patch | latest
    directive: none # none | minor | exact
  mise:
    policies:
      node: minor # latest | minor | patch | pin
  buf:
    policies:
      https://github.com/acme/protos.git: minor
```

See the [dependencies README](../../internal/sre/dependencies/README.md) for every flag, config field, and failure mode.

#### Vulnerabilities

List the open code scanning and Dependabot alerts (and, when enabled, secret scanning alerts) in the repositories under
`vulnerabilities.repositories`, most severe first. With a `vulnerabilities.jira` project and `JIRA_EMAIL` and
`JIRA_API_KEY` set, each alert shows its Jira ticket, and the command offers to file one for each alert without a
ticket. `--convert-to-tickets` files them without asking. devex files one ticket per alert, ever: it finds its earlier
tickets, open or closed, by label and issue property.

```shell
# List open alerts, high and critical only.
devex sre vulnerabilities --min-severity high

# Preview, then file, Jira tickets for alerts without one.
devex sre vulnerabilities --convert-to-tickets --dry-run
devex sre vulnerabilities --convert-to-tickets
```

```yaml
vulnerabilities:
  repositories: [project-init/infrastructure, project-init/devex]
  minimumSeverity: medium
  jira:
    baseUrl: https://example.atlassian.net
    projectKey: SEC
    parent: INIT-858 # optional epic for the new tickets
```

See the [vulnerabilities README](../../internal/sre/vulnerabilities/README.md) for every flag, severity mapping, and
ticket field.

---

### Discovery

Guide an idea through discovery, produce reviewable Markdown and YAML artifacts, and publish the resulting work
breakdown to Jira or GitHub Issues after human review.

Install `devex` in the repository where discovery work will happen using the [installation instructions](#installation).
The CLI and all generated configuration and artifacts are owned by that consuming project; you don't need a checkout of
the devex source repository.

Run the top-level command from a terminal for guided setup. It detects existing AI harness directories, offers to
install the companion skill, creates `.sre/discovery.yaml` when requested, and finishes with a readiness report:

```shell
devex discovery
```

The same flow is available explicitly and can safely install missing files without prompts:

```shell
devex discovery setup
devex discovery setup --harness codex --yes
```

You can also install only the companion Agent Skill:

```shell
# Installs for Codex, Claude Code, and Cursor by default.
devex discovery install-skill

# Or install only one harness.
devex discovery install-skill --harness codex
```

The command installs `run-discovery` under `.agents/skills/`, `.claude/skills/`, or `.cursor/skills/`. Commit the
installed skill so each harness can discover the workflow in that project. Installation is idempotent: identical files
are reported as `UNCHANGED` and are not rewritten. Different files are protected; review them before using `--force` to
install an updated bundled version.

**Check prerequisites:**

```shell
# Checks all supported harnesses by default.
devex discovery doctor

# Check only the harnesses used by this project.
devex discovery doctor --harness codex
```

`doctor` is read-only. It validates the project directory, Git metadata, installed skill contents,
`.sre/discovery.yaml`, and customized target values. It also reports whether provider credential environment variables
are available without printing their values. Results are grouped as passed, flagged, and failed, with failures rendered
last and highlighted on a terminal.

At least one selected harness must have the skill installed. Once one is installed, missing additional harness
integrations are flagged for awareness rather than treated as failures. Modified installed skills and missing, invalid,
or placeholder configuration remain failures. Missing credentials are warnings because they are only required by
`publish apply` and `publish plan --sync`. The command exits nonzero only when failures are present.

`doctor --online` also signs in to each configured target. It confirms the credentials work and can see the target's
project or repository, and, for Jira, that every issue type `kind_mapping` names exists in the project. An invalid token
or a missing issue type is a failure that names the problem. `--output json` prints the checks as JSON; the exit status
still reflects failures.

**Create and validate a bundle:**

```shell
devex discovery init docs/discoveries audit-logs
devex discovery validate docs/discoveries/2026-11-21-audit-logs
```

`init` names the bundle after today's date, so the bundle it created on November 21, 2026 contains:

```text
docs/discoveries/
└── 2026-11-21-audit-logs/
    ├── .gitignore
    ├── discovery.md
    ├── synopsis.md
    └── work-breakdown.yaml
```

`discovery.md` is the narrative document for GitHub-based peer review. `synopsis.md` is that discovery told aloud in
under a minute, as what we propose, how it works, and why, with one Mermaid diagram when a picture shows the change
faster than prose can. GitHub renders the diagram in the pull request. `work-breakdown.yaml` names the synopsis in
`discovery.synopsis`, and `validate` then requires it to open with an H1 title, hold only paragraphs after it, link
files only from a paragraph of their own, embed images only from the web, write no HTML but comments, keep its prose to
150 words, and draw at most one `flowchart`, `sequenceDiagram`, or `stateDiagram-v2` diagram, or their `graph` and
`stateDiagram` aliases. Bundles without the key still validate. The discovery skill writes the synopsis last, renders
its diagram, and has an independent reviewer check both against `discovery.md` before you see them.
`work-breakdown.yaml` is a provider-neutral graph with stable work-item IDs, hierarchy, dependencies, acceptance
criteria, labels, and estimates. The generated YAML includes every supported work-item field, using empty lists where
appropriate so teams can see what is configurable without consulting the Go schema; `repository` appears as a comment,
since the starter research item needs none.

Each ticket changes one repository. `validate` requires a `repository`, such as `acme/api`, on every task, feature, or
defect with none of those kinds beneath it. The discovery skill splits work that spans repositories into one item per
repository and chains the items with `depends_on` in the order they must land. A bundle written before this rule fails
validation until each such item names its repository. Then `publish plan --sync` and `publish apply` add the repository
line to its issues; issues edited since devex last wrote them need `publish plan --sync --force`.

Each folder is one iteration of a discovery, named for the day it began, so a listing sorts discoveries by date. To
revisit a discovery, run `init` on a later day with the same name, or with the earlier folder's name, whose date `init`
drops: the new iteration lands as `2027-02-03-audit-logs`. Its `discovery.id` matches the folder name, so publishing it
creates fresh issues and leaves the earlier iteration's issues, and the document they link, unchanged. `init` refuses a
second iteration on the same day; edit that day's bundle instead. A bundle created before dated folders keeps its
undated name. Leave it in place: its published issues link to that path.

**Configure project defaults and publication targets:**

Generate `.sre/discovery.yaml` in the consuming project and adjust its named targets:

```shell
devex discovery config init
```

The example it writes is [`internal/discovery/config/example.yaml`](../../internal/discovery/config/example.yaml).
Project configuration files contain no credentials. Use `--config <path>` on `init` or `publish plan` when a project
needs a different location.

Set credentials only for the provider being applied:

```shell
# GitHub: `gh auth login`, or
export GITHUB_TOKEN=...

# Jira
export JIRA_EMAIL=...
export JIRA_API_KEY=...
```

The Jira base URL and project key live in the target configuration. GitHub targets identify an owner and repository. Set
the top-level `default_target` to the name of the target normally used by the project:

```yaml
default_target: github-project
default_labels:
  - discovery
  - team-platform
```

`default_labels` is optional. `init` copies each configured label onto every starter work item in the generated
breakdown; the discovery skill preserves those labels as it replaces or adds work items. Labels added directly to an
item remain supported alongside the defaults.

`agent_ready_label` is optional. When it is set, the discovery skill adds that label only to work items it is highly
confident an agent can finish without human help: small, well-specified tasks, features, or defects with verifiable
acceptance criteria and no open decisions. It leans toward leaving the label off, and it lists the items it marked so
reviewers can remove the label before publishing. The label must not contain whitespace and must not also be a default
label.

```yaml
agent_ready_label: agent-ready
```

`publish plan` resolves its target in this order: an explicit `--target`, `default_target`, or the only configured
target. If multiple targets remain and no default is configured, it exits with an error listing the available targets.
This keeps scripted overrides explicit while allowing the common path to omit `--target`.

**Plan and apply publication:**

```shell
devex discovery publish plan docs/discoveries/2026-11-21-audit-logs
# Override the configured default when needed:
devex discovery publish plan docs/discoveries/2026-11-21-audit-logs --target jira-project
devex discovery publish apply docs/discoveries/2026-11-21-audit-logs/.publish/github-project/plan.yaml
```

`plan` performs no remote mutations; with `--sync` it reads the target but still writes nothing. It writes a frozen plan
and lists its operations grouped by action, with counts, and each update's fields with their before and after values.
Warnings go to stderr. `apply` executes that plan and atomically updates `.publish/<target>/receipt.yaml` after each
operation. It reports each operation with an `[n/N]` counter, including failed ones and those an earlier run already
finished, and ends with a count of created, updated, reused, and failed operations. On Jira, `apply` first checks that
the project has every issue type the plan creates, so a bad `kind_mapping` fails before anything is created. `apply`
runs operations whose dependencies have finished side by side: up to four at a time on Jira, and one at a time on
GitHub, which asks clients to create content serially. After a failure, it lets running operations finish and starts no
more; a rerun resumes from the receipt without duplicates.

On GitHub, every issue devex creates carries a `discovery:<id>` label, so `apply` and `plan --sync` list only the
discovery's issues instead of the whole repository. The label's description records that it covers every issue. Until it
does, as for a new discovery or one published before devex added the label, `apply` scans the repository once, labels
the issues it finds, and then records the description; an interrupted run scans again. `plan --sync` writes nothing, so
it scans until an `apply` has done that. GitHub keeps labels on new issues only for users with write access, so `apply`
stops before creating issues when GitHub reports the token lacks it. Leave the label on the discovery's issues: a
re-plan misses an unlabeled issue and creates it again.

When `apply` finds that its plan's receipt records another plan, as after re-planning an edited bundle, it moves the
receipt into an `archive/` directory beside the plan and starts a fresh one. It still reuses everything the old receipt
recorded. `apply` also reads issues directly when its search misses them. Jira's search can lag a minute behind a write,
and GitHub's lookup lists only issues that carry the discovery label, so for each item the search misses, `apply` reads
the issue that the newest receipt for the target recorded, from the main plan or a sync plan. An issue found that way
gets back the labels the search relies on, when the token may set them. `plan`, `apply`, `validate`, and `doctor` accept
`--output json`.

Planning without `--sync` is reproducible: an unchanged bundle and target produce the same operations and the same
`plan_digest` on any machine. Only `generated_at` records the run, and it is excluded from the digest. `apply` never
re-plans; it executes the frozen artifact and refuses to run against a bundle that changed after the plan was written.

**Republish a changed bundle:**

```shell
devex discovery publish plan docs/discoveries/2026-11-21-audit-logs --sync
devex discovery publish apply docs/discoveries/2026-11-21-audit-logs/.publish/jira-project/sync-<timestamp>/plan.yaml
```

A plain plan only creates: `apply` reuses any issue already published and changes nothing on it. `--sync` reads the
target and plans the changes that bring published work in line with the bundle. It creates missing items, keeps
unchanged ones, updates changed ones, and names the fields each update rewrites. On Jira it also adds missing links and
removes dependency links between the discovery's own issues that the bundle does not declare, including ones added by
hand in Jira; the plan lists each removal. A Jira update cannot change an issue's type or remove its parent, so the plan
warns instead. On GitHub, dependencies live in the issue body, so a changed dependency surfaces as a body update. A sync
never deletes an issue, never removes a label, and never touches links to issues outside the discovery; it warns about
published issues the bundle no longer lists.

Each write records a stamp: one digest per bundle field it wrote from, and one of the title and description as the
target stored them. Jira keeps the stamp in the issue property beside the idempotency marker; GitHub keeps it in a
hidden body comment. The stamp lets a sync tell bundle changes from edits made in Jira or on GitHub: a sync skips and
warns about an issue edited since devex last wrote it unless the plan uses `--force`, and `apply` re-checks before
writing, so an edit made after the plan stops it even under `--force`. On Jira, label and parent changes leave edits
intact, so they proceed without `--force`, and forcing over an edit rewrites both the summary and the description. On
GitHub, every update rewrites the title, body, and labels. Issues published before stamps existed carry none, so the
first sync rewrites each of them once and records one. A write devex could not read back, or a stamp damaged by hand,
counts as edited, because devex cannot rule out a later edit.

`--sync` needs the provider credentials `apply` needs, and a sync plan reflects the remote as it stood when planned. It
writes to `.publish/<target>/sync-<timestamp>/`, so each sync plan keeps its own receipt.

The generated `.gitignore` excludes `.publish/`. Receipts are small local YAML files that allow a later CLI session to
resume an interrupted publication. Jira issue properties and hidden GitHub issue-body markers provide a secondary
idempotency check if a receipt is lost.

The tool deliberately does not prove or verify peer approval. Review and approval happen through the team's normal
GitHub process; a human explicitly runs `publish apply` afterward.

GitHub initiatives are tracking issues, and hierarchy and dependencies are rendered as links in issue bodies. Each
published issue opens with its item's repository, when the item names one, as in ``Repository: `acme/api` ``; an
initiative puts it below the synopsis. Jira kind and issue-type mappings are configured per target. Jira publishes every
`depends_on` edge as a real issue link oriented so the dependency blocks the dependent item; set `link_type` on the
target to use a link type other than `Blocks`.

Write the discovery document's title as a Markdown link to the issue that prompted the investigation, as the template
does. Jira relates every published epic back to that issue, and GitHub links it from the tracking issue's body, so a
reader who lands there can reach the request behind it. A title linking another tracker is reported as a Jira warning
and skipped, because only an issue in the target instance can be linked.

Item descriptions and acceptance criteria are GitHub Flavored Markdown. GitHub renders them directly; Jira converts them
to Atlassian Document Format, so headings, lists, tables, task lists, code, emphasis, strikethrough, and links survive
rather than flattening into prose. Raw HTML has no ADF equivalent and is dropped, and an image becomes a link to its
source because ADF images reference uploaded attachments.

Published issues footer the discovery document as a URL on the repository's default branch, resolved from the `origin`
remote. The link works once the branch carrying the bundle merges. A bundle outside a GitHub checkout has no such URL,
and the footer is omitted rather than naming a path no reader can open.

Each initiative's description opens with the bundle's synopsis, minus its title and any paragraph that only links a file
beside it, such as the closing link to the discovery, which the issue's footer already carries. GitHub tracking issues
keep the diagram, since GitHub renders Mermaid. Jira's description format cannot draw Mermaid, so epics replace the
diagram with a link to `synopsis.md` on the default branch, or drop it when the bundle sits outside a GitHub checkout.
Editing the synopsis makes earlier plans stale; `plan --sync` carries the edit to the initiative.

---

### Contributions

A lightweight, opinionated contribution signal generator for GitHub-based engineering teams. Analyzes PR and review
activity over the look-back window set by `numLookBackDays` and produces structured output for evaluating contribution
patterns.

**What It Provides:**

- PR authorship counts
- PR review counts
- PR-to-review ratios
- Total merge time
- Average time-to-merge
- Weighted contribution scoring
- Share breakdowns across contributors and repositories

**Philosophy:**

This is **NOT** a replacement for leadership judgment.  
It **IS** a visibility tool.

**Usage:**

```shell
# Collect PR data
devex contributions collect <config_file>

# Generate signal output
devex contributions signal <config_file>
```

**Example:**

```shell
devex contributions collect contributions_config.yaml
devex contributions signal contributions_config.yaml
```

**Collection:**

`collect` reads the organization's repositories four at a time, or only those `reposToCheck` lists. For each one it asks
GitHub's GraphQL API for the pull requests merged inside the look-back window, with every review. A pull request opened
before the window counts if it merged inside it. Once a repository's CSV reaches back past the window, a rerun fetches
merges from an hour before its latest one, or from the window's start if that is later. Otherwise it fetches the whole
window again, which backfills a lengthened `numLookBackDays`. `collect` rewrites a CSV only when its pull requests
change. When a GraphQL reply refuses a query for a rate limit or spends the hourly limit, `collect` warns and pauses
every query: until the limit resets or for as long as GitHub asks, whichever is later and at most an hour, or otherwise
for a minute, doubling up to 16 minutes while the limit holds. It gives up on a query after six rate-limited attempts. A
limit GitHub returns as HTTP 403 or 429 waits silently instead: a secondary limit or a bare 429 pauses every query, a
spent hourly limit pauses only the query that hit it, and a secondary limit that outlasts five retries fails the run.
`collect` and `signal` create missing output directories. On a terminal, `collect` shows a progress bar with an ETA;
elsewhere it prints one line per repository.

`signal` weighs each review by its reviewer: a person's review counts 0.20 and a bot's 0.01, whoever wrote the pull
request.

**Output:**

User signal output:

```csv
user,weighted_total,weighted_prs,weighted_reviews,weighted_pr_share,weighted_review_share,weighted_distribution_modifier,num_prs,num_reviews,average_days_to_merge
user1,107.98172,73.58172,34.4,0.6814287,0.3185713,1,74,172,0.1133184
user2,49.2104,39.6104,9.6,0.8049193,0.1950807,1,42,48,1.1373741
```

Repository signal output:

```csv
repo,weighted_total,weighted_prs,weighted_reviews,weighted_pr_share,weighted_review_share,num_prs,num_reviews,num_contributors,average_days_to_merge
business-platform,72.6928,45.0928,27.6,0.6203197,0.3796803,48,138,6,1.2108122
admin-platform,48.0317,39.6317,8.4,0.8251176,0.1748824,40,42,4,0.1844425
```

These CSV outputs are easily imported into spreadsheets or analyzed with AI tools.

**Configuration:**

A sample configuration file:

```yaml
organization: project-init
numLookBackDays: 90
reposToSkip:
  - "documentation"
  - "super-secret-repo"

# Only set this to check specific repos. Otherwise, the tool checks every repo in the organization.
# reposToCheck:
#   - "onlyRepoICareAbout"

outputDirectories:
  prs: "contributions/prs"
  signals: "contributions/signals"
```

Loading fails on an unknown key, a second YAML document, or an empty file, so a mistake is caught rather than ignored.

---

## Additional Resources

- [Code of Conduct](../../CODE_OF_CONDUCT.md)
- [Contribution Guide](../../CONTRIBUTING.md)

## Development

Run tests:

```shell
mise test
```

Build locally:

```shell
go build -o devex ./cmd/devex
```

Run linting:

```shell
mise lint
```
