---
name: run-discovery
description:
  Turn an idea into a reviewable product or technical discovery bundle containing discovery.md, synopsis.md, and
  work-breakdown.yaml. Use when exploring a feature, problem, architectural change, or uncertain initiative; refining
  intent and requirements; comparing approaches; writing a discovery document; creating a structured implementation
  breakdown; or preparing approved discovery work for Jira or GitHub Issues.
---

# Run Discovery

Guide the user from an early idea to a validated discovery bundle. Keep reasoning adaptive and conversational; use the
`devex discovery` CLI for deterministic file generation, validation, and publication.

Announce: "I'm using the run-discovery skill to understand your intent and produce reviewable discovery artifacts."

## Check the project setup

1. Run `devex discovery --help` to verify that the project-installed CLI is available. If it is missing, stop and direct
   the user to install `github:project-init/devex` with their project tool manager.
2. Treat discovery artifacts and configuration as files owned by the consuming project, never by the devex source
   repository.
3. Run `devex discovery doctor --harness <active-harness>` before creating artifacts. Resolve missing or modified skill
   files and invalid configuration. Credential warnings may wait until publication.
4. When setup is incomplete, offer to run `devex discovery setup --harness <active-harness>`. Have the user customize
   target values generated in `.sre/discovery.yaml`. Never add credentials to that file.

## Discover

1. Inspect the current project, relevant documentation, and recent changes before asking design questions.
2. Use parallel workers for independent context gathering when the active harness supports them and parallelism will
   materially help.
3. Assess whether the idea is rough, partially formed, or implementation-ready. Read
   [references/discovery-playbook.md](references/discovery-playbook.md) for the readiness rubric.
4. Ask one question per turn. Prefer two or three concrete options with a recommended option first when the choice can
   be bounded.
5. Focus on purpose, constraints, evidence, success criteria, ownership, and consequential unknowns. Avoid speculative
   rabbit holes.
6. Label statements as known, assumed, or unknown when their status matters.

## Surface every fork and every correction

Later passes routinely overturn earlier ones. Take each reversal back to the user; never absorb it silently.

1. Ask any decision that appears after the first question round. A fork found late is still the user's to make, and an
   early question round buys no license to decide the rest alone.
2. When evidence contradicts an assessment you already gave, say so plainly, state what it changes, and re-ask every
   question whose premise it invalidated. Answers collected under a false premise are void.
3. Never park a decision in the bundle or a pull request body as an "open question" instead of asking it. That shifts
   the choice onto whoever reads the document and buries it where it is easy to miss.
4. Record in **Unknowns** only what the user explicitly deferred, or what the breakdown schedules as research. Unknowns
   is not an inbox for decisions you declined to raise.
5. Verify a claim before it becomes a premise. Read whole files rather than truncated output, and treat a conclusion
   drawn from a partial read as unverified.

## Compare approaches

1. Present two or three viable approaches with trade-offs.
2. Lead with the recommended approach and explain why it best fits the discovered constraints.
3. Apply YAGNI: remove optional systems, integrations, and abstractions that are not required to validate the idea.

## Validate the design

Present the design in sections of at most 300 words. Validate each section with the user before continuing. Cover
architecture, components, data flow, failure handling, security or access concerns, rollout or phasing, and testing when
applicable.

Do not create final artifacts until the important design sections are accepted.

## Create the bundle

Check for an earlier iteration first. List the discovery folders under `<directory>`; each name is a date and a slug, as
in `2026-11-21-audit-logs`. When one covers the same problem, ask the user whether this discovery is a new iteration of
it. On yes, pass that folder's name to `init` as written; `init` drops its date and starts the next iteration under
today's. Then copy the earlier iteration's title into the new `discovery.md`, `synopsis.md`, and `work-breakdown.yaml`,
since `init` builds the title from the folder name, link the latest earlier iteration from **Useful Context**, and state
what changed since. A folder without a leading date predates dated folders; treat it as the first iteration and leave it
where it is, because its published issues link to that path.

Run:

```bash
devex discovery init <directory> <name>
```

The CLI creates `<directory>/<YYYY-MM-DD>-<slug>/`, prints its path, and uses the folder name as `discovery.id`, as in
`2026-11-21-audit-logs`, so each iteration publishes its own issues and leaves earlier ones untouched.

Populate `discovery.md` using the accepted design and populate `work-breakdown.yaml` using
[references/work-breakdown.md](references/work-breakdown.md), estimating effort as its Estimates section describes. Read
`default_labels` from the discovery configuration (`.sre/discovery.yaml` unless `--config` selected another file) and
include every configured default on every work item, merging them with item-specific labels without duplicates. The CLI
seeds its starter items with these defaults. If the CLI is unavailable, use the templates in `assets/` as fallbacks,
apply the defaults manually, and follow the same dated layout and `discovery.id` rule.

### Give each ticket one repository

Find the repositories the accepted design changes, and split the work so each ticket changes one, as
[references/work-breakdown.md](references/work-breakdown.md#one-ticket-per-repository) describes. When you cannot tell
which repository owns a change, ask the user.

### Mark work an agent can finish alone

When the discovery configuration sets `agent_ready_label`, decide for each work item whether an agent could finish it
without any human intervention, and add the label only when you have high confidence. Leave it off when the
configuration does not set it.

Leaving the label off costs a person a few minutes of review. Adding it wrongly sends an agent into work it will guess
at. So when you hesitate, leave it off: expect most items to go without it, and never add it to make the breakdown look
more automatable.

Add the label only when every condition holds:

- The item is a `task`, `feature`, or `defect`. Never mark an `initiative` or a `research` item.
- Its scope is small and concrete enough to land in one reviewable change.
- Its description names the files, components, or behavior to change, so an agent need not rediscover the design.
- Its acceptance criteria are specific and an agent can verify them itself, with tests or commands it can run.
- It leaves no decision open: no product, design, naming, or trade-off choice that a person should make.
- It needs no access an agent lacks, such as credentials, production systems, manual testing, or another team's
  approval, and no coordination with people.
- Every item it depends on is either finished first or itself agent-ready.

Leave the label off when an item touches security, data migration, billing, or other work whose mistakes are costly to
undo, even if the other conditions hold.

When you present the bundle, list the items you marked and give one line of reasoning for each, so reviewers can remove
the label before publishing.

Keep narrative reasoning in `discovery.md`. Keep executable scope, hierarchy, dependencies, acceptance criteria, and
estimates in `work-breakdown.yaml`; do not duplicate the entire discovery narrative in every work item.

Write every word a human will read — `discovery.md`, `synopsis.md`, `work-breakdown.yaml`, and the pull request body
that carries them — to [references/prose-style.md](references/prose-style.md).

### Write the synopsis last

Write `synopsis.md` after `discovery.md`: it is the discovery told aloud in under a minute, as what we propose, how it
works, and why, with one diagram when a picture shows the change faster than prose can. Skip a separate approval of
`discovery.md` and `synopsis.md`: the user accepted the design under **Validate the design**. Follow
[references/synopsis.md](references/synopsis.md), including its review loop. Most readers stop at the synopsis, so never
present one that has not passed an independent review against `discovery.md`.

Run:

```bash
devex discovery validate <bundle-directory>
```

Resolve every validation error before presenting the bundle for peer review. Present the synopsis text with the bundle.
When the synopsis has a diagram, add its render, or a note that the diagram is unverified when Node is missing. Then
tell the user to review the Markdown and YAML through their normal GitHub workflow, starting with `synopsis.md`, where
GitHub renders any diagram.

When peer review feedback changes `discovery.md` or `synopsis.md`, rerun the synopsis review loop before presenting the
bundle again. `discovery.md` stays the source: bring the synopsis in line with it, and take any change the discovery
itself needs to the user.

## Publish after human review

Do not inspect, prove, or claim peer approval. Do not publish unless the user explicitly says human review is complete
and asks to publish.

Create and show the read-only plan first:

```bash
devex discovery publish plan <bundle-directory> [--target <target>]
```

The CLI uses an explicit `--target`, then `default_target`, then the sole configured target. If multiple targets remain
ambiguous, ask the user which target to use. Explain every warning or lossy provider mapping. Only run the explicit
apply command after the user confirms the displayed plan:

```bash
devex discovery publish apply <plan-file>
```

Report the receipt path and created or reused remote work items.

## Republish after the bundle changes

When a published bundle changes, plan with `--sync`:

```bash
devex discovery publish plan <bundle-directory> --sync
```

A sync plan reads the target and lists the creates, updates (with the fields each rewrites), link additions, and link
removals that bring published work in line with the bundle. Show it and explain every warning, above all issues skipped
because someone edited them since devex last wrote them. Offer `--force` for those only when the user confirms the
bundle should overwrite the edits. Apply only after the user confirms the plan.
