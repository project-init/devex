# Vulnerabilities

`devex sre vulnerabilities` lists the open GitHub security alerts in a set of repositories, most severe first, and files
a Jira ticket for each alert that has none.

It reads three alert sources:

- `code-scanning`: CodeQL and other code scanning alerts, such as
  `https://github.com/<owner>/<repo>/security/code-scanning/5`.
- `dependabot`: Dependabot alerts for vulnerable dependencies.
- `secret-scanning`: leaked secrets. Off by default. devex never reads the secret value, so it stays out of the output
  and out of Jira.

## Configuration

Put the section in `.sre/vulnerabilities.yaml` (any `.sre/*.yaml` file works):

```yaml
vulnerabilities:
  repositories:
    - project-init/infrastructure
    - project-init/devex
  # code-scanning | dependabot | secret-scanning. Default: code-scanning, dependabot.
  sources: [code-scanning, dependabot]
  # low | medium | high | critical. Default: low, so every open alert is listed.
  minimumSeverity: medium
  # Omit jira to list alerts only.
  jira:
    baseUrl: https://example.atlassian.net
    projectKey: SEC
    issueType: Bug # default Bug
    parent: INIT-858 # optional: the epic (or other issue) new tickets go under
    labels: [security] # added beside devex-vulnerability and the alert's source
    # Jira priority names by alert severity. Unlisted severities take the project default.
    priorities:
      critical: Highest
      high: High
```

A `.sre` directory is optional: `--repo` names repositories without one, though ticket filing needs the `jira` section.

## Usage

```shell
# List open alerts in the configured repositories.
devex sre vulnerabilities

# Only high and critical alerts, in one repository, from code scanning.
devex sre vulnerabilities --min-severity high --repo project-init/infrastructure --source code-scanning

# Preview the tickets that would be filed, then file them without a prompt.
devex sre vulnerabilities --convert-to-tickets --dry-run
devex sre vulnerabilities --convert-to-tickets

# Machine-readable list, with each alert's ticket.
devex sre vulnerabilities --output json
```

| Flag                   | Effect                                                                        |
| ---------------------- | ----------------------------------------------------------------------------- |
| `--repo owner/name`    | Repository to scan, repeatable. Replaces `vulnerabilities.repositories`.      |
| `--source <source>`    | Alert source, repeatable. Replaces `vulnerabilities.sources`.                 |
| `--min-severity <sev>` | Lowest severity listed. Replaces `vulnerabilities.minimumSeverity`.           |
| `--convert-to-tickets` | File a Jira ticket for every listed alert without one, without asking.        |
| `--dry-run`            | With `--convert-to-tickets`, print the ticket summaries without filing them.  |
| `--yes`                | Answers the ticket prompt, like `--convert-to-tickets`.                       |
| `--output json`        | Print `{alerts, skipped, planned}`; files tickets only with the convert flag. |

## Authentication

- GitHub: `GITHUB_TOKEN`, or `gh auth token` after `gh auth login`. The token needs to read security alerts: a classic
  token with `repo` (or `security_events` for public repositories), or a fine-grained token with read access to code
  scanning alerts, Dependabot alerts, and secret scanning alerts.
- Jira: `JIRA_EMAIL` and `JIRA_API_KEY`, as for `devex discovery`. Without them the list still prints, without tickets.

## Behavior

- **Severity.** Every source maps onto `low`, `medium`, `high`, `critical`. Dependabot's `moderate` is `medium`. A code
  scanning alert uses its rule's security severity; a rule that is not a security query reports `error`, `warning`, or
  `note`, which map to `high`, `medium`, and `low`. A secret scanning alert is always `critical`. An alert with no
  severity is always listed.
- **Skipped sources.** When GitHub refuses a source for a repository (HTTP 403 or 404, such as code scanning without an
  analysis, Dependabot alerts turned off, or a token without access), devex warns with GitHub's reason and scans the
  rest. A misspelled repository shows up the same way, as a warning.
- **Tickets.** With a `jira` section and credentials, the list gains a `TICKET` column. After the list, on a terminal,
  devex asks whether to file tickets for the alerts without one. Off a terminal it prints a reminder instead, so a
  scheduled list never fails on the prompt.
- **Ticket results.** After filing, or with `--dry-run`, a `Jira tickets in <project>` table lists every alert:
  `created` (or `would create`) with the new ticket, or `already filed (<status>)` with the existing ticket's key,
  summary, and link. A closing line counts both, so a run that lists more alerts than it files explains why.
- **One ticket per alert.** Each ticket carries the `devex-vulnerability` label and an issue property
  (`devex.vulnerabilities`) holding the alert's key, `<owner>/<repo>/<source>/<number>`. Every run searches the project
  for those tickets, open or closed, and never files an alert that already has one. Closing a ticket does not refile it.
  If filing fails partway, rerun: the tickets already filed are found.
- **Parent.** With `jira.parent`, each new ticket is created under that issue, such as an epic collecting this automated
  work. Tickets filed before `parent` was set keep their old parent; devex does not move them.
- **Links.** Ticket links read `<baseUrl>/jira/browse/<KEY>`, such as
  `https://project-init.atlassian.net/jira/browse/INIT-1250`.
- **Ticket content.** The summary reads `[<owner>/<repo>] <severity> <source> alert #<n>: <title>`. The description
  links the alert and lists its facts: package, manifest, vulnerable and patched versions, GHSA and CVE for Dependabot;
  tool, rule, location, and message for code scanning; and GitHub's description of the problem.
- **Exit codes.** A bad flag exits 2 and a bad `vulnerabilities` config value exits 3; missing GitHub or Jira
  credentials exit 4, and a GitHub or Jira rate limit or outage exits 5. See
  [exit codes](../../../cmd/devex/README.md#exit-codes).
