package release

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/sre/config"
	"github.com/project-init/devex/internal/ui"
	"github.com/project-init/gommon/pkg/githubclient"
)

// modulesJSON is the --output json document in module mode.
type modulesJSON struct {
	DryRun  bool                `json:"dryRun"`
	Modules []moduleReleaseJSON `json:"modules"`
}

// moduleReleaseJSON is one module's release. Error is set when its tag or workflow failed.
type moduleReleaseJSON struct {
	Module         string           `json:"module"`
	Tag            string           `json:"tag"`
	CurrentVersion string           `json:"currentVersion"`
	NextVersion    string           `json:"nextVersion"`
	Bump           string           `json:"bump"`
	SuggestedBump  string           `json:"suggestedBump"`
	Tagged         bool             `json:"tagged"`
	Changes        []releaseLine    `json:"changes"`
	Workflows      []workflowResult `json:"workflows"`
	Error          string           `json:"error,omitempty"`
}

// moduleRelease is a module picked for release, with its bump settled.
type moduleRelease struct {
	plan      modulePlan
	suggested bumpType
	selected  bumpType
	next      version
	tag       string
	message   string
}

// errPickModulesNeedsTerminal is a bare --module that cannot prompt.
var errPickModulesNeedsTerminal = fmt.Errorf("a bare --%s picks modules at a prompt, which needs a terminal and text output: pass --%s=<provider>/<name> to release one module, or --%s to release every module with changes", moduleFlag, moduleFlag, changedFlag)

// validateModuleFlags checks module mode's flags, and that a run without a terminal has every
// answer, before any network work. It returns --bump parsed, for --module=<name>.
func validateModuleFlags(u session, f flags, allowMajor bool) (bumpType, error) {
	switch {
	case f.module != "" && f.changed:
		return 0, exitcode.Newf(exitcode.Usage, "--%s cannot combine with --%s: pass --%s=<provider>/<name> for one module, or --%s alone for every module with changes", moduleFlag, changedFlag, moduleFlag, changedFlag)
	case f.pickingModules() && f.bump != "":
		return 0, exitcode.Newf(exitcode.Usage, "--%s cannot combine with a bare --%s, which asks each picked module's bump: pass --%s=<provider>/<name> --%s %s for one module", bumpFlag, moduleFlag, moduleFlag, bumpFlag, f.bump)
	case f.changed && f.bump != "":
		return 0, exitcode.Newf(exitcode.Usage, "--%s cannot combine with --%s, which releases each module with its suggested bump: pass --%s=<provider>/<name> --%s %s for one module", bumpFlag, changedFlag, moduleFlag, bumpFlag, f.bump)
	case f.pickingModules():
		if !u.Interactive() || u.JSON() {
			return 0, errPickModulesNeedsTerminal
		}
		return 0, nil
	case f.changed:
		if !f.dryRun && (!u.Interactive() || u.JSON()) && !u.Yes() {
			return 0, &ui.MissingFlagError{Flag: ui.YesFlag}
		}
		return 0, nil
	}
	if !moduleName.MatchString(f.module) {
		return 0, exitcode.Newf(exitcode.Usage, "--%s must name a module under %s/ as <provider>/<name>, such as aws/s3, got %q", moduleFlag, modulesDir, f.module)
	}
	return validateFlags(u, f, allowMajor)
}

func runModules(ctx context.Context, u *ui.UI, f flags, cfg config.ReleaseConfiguration) error {
	allowMajor, majorConfigured := majorSetting(cfg)
	selected, err := validateModuleFlags(u, f, allowMajor)
	if err != nil {
		return err
	}
	token, err := githubclient.ResolveToken()
	if err != nil {
		return githubAuthError(err)
	}
	if err := requireGitHubOrigin(ctx); err != nil {
		return err
	}

	var tip string
	var plans []modulePlan
	err = u.Spin(ctx, "Fetching origin/main, its tags, and its pull requests", func(ctx context.Context) error {
		var dropped []string
		var err error
		if tip, dropped, err = syncOrigin(ctx); err != nil {
			return err
		}
		for _, tag := range dropped {
			u.Warn("dropped local tag %s: origin does not have it", tag)
		}
		modules, err := listModules(ctx, tip)
		if err != nil {
			return err
		}
		if !f.changed && !f.pickingModules() {
			if !slices.Contains(modules, f.module) {
				return unknownModuleError(f.module, modules)
			}
			modules = []string{f.module}
		}
		plans, err = loadModulePlans(ctx, token, tip, modules, cfg)
		return err
	})
	if err != nil {
		return err
	}
	if f.changed || f.pickingModules() {
		plans = releasable(plans)
	}

	releases := make([]moduleRelease, len(plans))
	for index, plan := range plans {
		releases[index].plan = plan
		var blocked bool
		releases[index].suggested, blocked = suggestBump(plan.lines, allowMajor)
		if blocked {
			u.Warn("%s: a change marks itself breaking, but release.allowMajorVersionBump is off; suggesting minor", plan.module)
		}
		if !u.JSON() {
			printModuleLines(u, plan)
		}
	}
	if len(releases) == 0 {
		return finishModules(u, modulesJSON{DryRun: f.dryRun}, "No module has commits to release.")
	}
	if !f.changed && !f.pickingModules() && len(plans[0].lines) == 0 {
		return fmt.Errorf("%s has no commits that touch %s since %s: nothing to release", f.module, plans[0].dir(), sinceLabel(plans[0]))
	}

	if f.pickingModules() {
		if releases, err = pickReleases(ctx, u, releases); err != nil {
			return err
		}
	}
	// A module without a version fails the run here, before any tag is pushed.
	picked := make([]modulePlan, len(releases))
	for index := range releases {
		picked[index] = releases[index].plan
	}
	if err := requireVersions(picked); err != nil {
		return err
	}

	if !majorConfigured && !f.dryRun && !f.changed && f.bump == "" {
		u.Status("Major bumps are off: release.allowMajorVersionBump is unset.")
	}
	for index := range releases {
		rel := &releases[index]
		switch {
		case f.bump != "":
			rel.selected = selected
		case f.dryRun || f.changed:
			rel.selected = rel.suggested
		default:
			title := fmt.Sprintf("Select version bump for %s (now %s)", rel.plan.module, rel.plan.current)
			if rel.selected, err = selectBumpType(ctx, u, title, allowMajor, rel.suggested); err != nil {
				return err
			}
		}
		rel.next = bump(rel.plan.current, rel.selected)
		rel.tag = tagName(rel.plan.prefix(), rel.next)
		if err := guardNextVersion(rel.plan.prefix(), rel.next, rel.plan.released); err != nil {
			return fmt.Errorf("%s: %w", rel.plan.module, err)
		}
		rel.message = moduleTagMessage(rel.tag, rel.plan.since, rel.plan.lines)
	}

	out := modulesJSON{DryRun: f.dryRun, Modules: make([]moduleReleaseJSON, len(releases))}
	tags := make([]string, len(releases))
	for index, rel := range releases {
		out.Modules[index] = moduleReleaseJSON{
			Module:         rel.plan.module,
			Tag:            rel.tag,
			CurrentVersion: rel.plan.current.String(),
			NextVersion:    rel.next.String(),
			Bump:           rel.selected.String(),
			SuggestedBump:  rel.suggested.String(),
			Changes:        rel.plan.lines,
		}
		tags[index] = rel.tag
		if !u.JSON() {
			u.Status("%s: %s → %s (%s)", rel.plan.module, sinceLabel(rel.plan), rel.tag, rel.selected)
		}
		if rel.selected == BumpMajor && !f.dryRun {
			u.Warn("%s: a major version bump signals breaking changes", rel.plan.module)
		}
	}
	if f.dryRun {
		return finishModules(u, out, fmt.Sprintf("Dry run: would push %s. No tag created.", strings.Join(tags, ", ")))
	}
	if err := confirmTags(ctx, u, tags); err != nil {
		return err
	}

	// Push every tag before waiting on any workflow, each in its own push, so one failure never
	// keeps another module from being tagged.
	var failures []error
	pushedAt := make([]time.Time, len(releases))
	for index, rel := range releases {
		pushedAt[index] = time.Now()
		err := u.Spin(ctx, fmt.Sprintf("Pushing tag %s", rel.tag), func(ctx context.Context) error {
			return createAndPushTag(ctx, rel.tag, tip, rel.message)
		})
		if err != nil {
			if ctx.Err() != nil {
				return errors.Join(append(failures, err)...)
			}
			u.Warn("%s: %v", rel.tag, err)
			out.Modules[index].Error = err.Error()
			failures = append(failures, fmt.Errorf("%s: %w", rel.tag, err))
			continue
		}
		out.Modules[index].Tagged = true
		u.Success("Pushed tag %s", rel.tag)
	}

	if f.noWait {
		if actionsURL, err := getActionsURL(ctx); err == nil {
			u.Status("Actions: %s", actionsURL)
		}
		return errors.Join(append([]error{finishModules(u, out, "")}, failures...)...)
	}
	for index, rel := range releases {
		if !out.Modules[index].Tagged {
			continue
		}
		title := fmt.Sprintf("Waiting for the release workflow of %s", rel.tag)
		results, err := waitForRelease(ctx, u, token, title, rel.tag, tip, pushedAt[index])
		out.Modules[index].Workflows = results
		if err != nil {
			out.Modules[index].Error = err.Error()
			failures = append(failures, fmt.Errorf("%s: %w", rel.tag, err))
			if ctx.Err() != nil {
				break
			}
		}
	}
	return errors.Join(append([]error{finishModules(u, out, "")}, failures...)...)
}

// pickReleases asks which of releases to release and keeps those, in order.
func pickReleases(ctx context.Context, u *ui.UI, releases []moduleRelease) ([]moduleRelease, error) {
	options := make([]ui.Option, len(releases))
	for index, rel := range releases {
		options[index] = ui.Option{
			Label: fmt.Sprintf("%s (%s, %d %s, suggests %s)", rel.plan.module, sinceLabel(rel.plan), len(rel.plan.lines), plural(len(rel.plan.lines), "commit", "commits"), rel.suggested),
			Value: rel.plan.module,
		}
	}
	values, err := u.MultiSelect(ctx, "Select modules to release", options, changedFlag)
	if errors.Is(err, ui.ErrAborted) {
		return nil, errReleaseCancelled
	}
	if err != nil {
		return nil, err
	}
	picked := make([]moduleRelease, 0, len(values))
	for _, rel := range releases {
		if slices.Contains(values, rel.plan.module) {
			picked = append(picked, rel)
		}
	}
	return picked, nil
}

// confirmTags asks before creating and pushing tags; --yes answers.
func confirmTags(ctx context.Context, u *ui.UI, tags []string) error {
	question := fmt.Sprintf("Create and push tag %s?", tags[0])
	if len(tags) > 1 {
		question = fmt.Sprintf("Create and push %d tags (%s)?", len(tags), strings.Join(tags, ", "))
	}
	confirmed, err := u.Confirm(ctx, question)
	if errors.Is(err, ui.ErrAborted) || (err == nil && !confirmed) {
		return errReleaseCancelled
	}
	return err
}

// printModuleLines shows one module's commits grouped into features, fixes, and other changes.
func printModuleLines(u *ui.UI, plan modulePlan) {
	heading := fmt.Sprintf("%s: commits on %s touching %s since %s", plan.module, releaseBaseBranch, plan.dir(), sinceLabel(plan))
	printGroupedLines(u, heading, plan.lines)
	u.Printf("\n")
}

// sinceLabel names what a module releases from: its tag, its baseline, or its whole history.
func sinceLabel(plan modulePlan) string {
	switch {
	case plan.since != "":
		return plan.since
	case plan.hasVersion:
		return "baseline " + plan.current.String()
	default:
		return "the start (no tag or baseline)"
	}
}

func unknownModuleError(module string, modules []string) error {
	if len(modules) == 0 {
		return exitcode.Newf(exitcode.Usage, "--%s=%s: origin/%s has no modules under %s/<provider>/<name>/", moduleFlag, module, releaseBaseBranch, modulesDir)
	}
	return exitcode.Newf(exitcode.Usage, "--%s=%s: origin/%s has no %s/%s/; modules: %s", moduleFlag, module, releaseBaseBranch, modulesDir, module, strings.Join(modules, ", "))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// finishModules writes the JSON document in --output json mode, and otherwise prints message.
func finishModules(u *ui.UI, out modulesJSON, message string) error {
	if u.JSON() {
		if out.Modules == nil {
			out.Modules = []moduleReleaseJSON{}
		}
		for index := range out.Modules {
			if out.Modules[index].Workflows == nil {
				out.Modules[index].Workflows = []workflowResult{}
			}
			if out.Modules[index].Changes == nil {
				out.Modules[index].Changes = []releaseLine{}
			}
		}
		return u.WriteJSON(out)
	}
	if message != "" {
		u.Status("%s", message)
	}
	return nil
}
