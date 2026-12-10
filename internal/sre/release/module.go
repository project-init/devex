package release

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/project-init/devex/internal/sre/config"
)

// modulesDir holds the modules, each at modulesDir/<provider>/<name>.
const modulesDir = "modules"

// moduleName matches a module flag value, <provider>/<name>.
var moduleName = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// modulePlan is one module's pending release: its version and tag, the highest version it
// already tags, and its commits since that tag.
type modulePlan struct {
	module string
	// since is the module's latest tag, or "" when it has none.
	since string
	// current is the version the release bumps: the latest tag's, or else the configured
	// baseline. hasVersion is false when the module has neither.
	current    version
	hasVersion bool
	released   version
	commits    []releaseCommit
	lines      []releaseLine
}

// prefix is the module's tag prefix, such as aws/s3-.
func (p modulePlan) prefix() string { return modulePrefix(p.module) }

func modulePrefix(module string) string { return module + "-" }

// dir is the module's directory with a trailing slash, such as modules/aws/s3/.
func (p modulePlan) dir() string { return path.Join(modulesDir, p.module) + "/" }

// errNoVersion names a module that has neither a tag nor a baseline.
func (p modulePlan) errNoVersion() error {
	return fmt.Errorf("module %s has no %sv* tag and no baseline: set release.modules.%s.baseline in the sre config, such as 0.0.0 for a new module", p.module, p.prefix(), p.module)
}

// listModules returns the modules at tip, sorted: every directory exactly two levels under
// modules/.
func listModules(ctx context.Context, tip string) ([]string, error) {
	out, err := gitOutput(ctx, "ls-tree", "-r", "-d", "-z", "--name-only", tip, "--", modulesDir)
	if err != nil {
		return nil, fmt.Errorf("list modules: %w", err)
	}
	return modulesFromTree(out), nil
}

// modulesFromTree picks the <provider>/<name> directories out of NUL-separated tree paths.
func modulesFromTree(out string) []string {
	var modules []string
	for entry := range strings.SplitSeq(out, "\x00") {
		rest, ok := strings.CutPrefix(entry, modulesDir+"/")
		if !ok || strings.Count(rest, "/") != 1 {
			continue
		}
		modules = append(modules, rest)
	}
	slices.Sort(modules)
	return modules
}

// planModule reads module's tags and its commits since the latest one. A module without a tag
// starts from its configured baseline.
func planModule(ctx context.Context, tip, module string, cfg config.ReleaseConfiguration) (modulePlan, error) {
	plan := modulePlan{module: module}
	var err error
	if plan.current, plan.since, err = versionAtTip(ctx, tip, plan.prefix()); err != nil {
		return plan, err
	}
	plan.hasVersion = plan.since != ""
	if !plan.hasVersion {
		if baseline := cfg.Modules[module].Baseline; baseline != "" {
			if plan.current, err = parseVersion(baseline); err != nil {
				return plan, fmt.Errorf("release.modules.%s.baseline: %w", module, err)
			}
			plan.hasVersion = true
		}
	}
	if plan.released, err = latestReleased(ctx, tip, plan.prefix()); err != nil {
		return plan, err
	}
	plan.commits, err = commitsSince(ctx, plan.since, tip, plan.dir())
	return plan, err
}

// loadModulePlans plans each of modules, then loads every plan's pull requests in one GitHub
// request.
func loadModulePlans(ctx context.Context, token, tip string, modules []string, cfg config.ReleaseConfiguration) ([]modulePlan, error) {
	plans := make([]modulePlan, 0, len(modules))
	var all []releaseCommit
	for _, module := range modules {
		plan, err := planModule(ctx, tip, module, cfg)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
		all = append(all, plan.commits...)
	}
	prs, err := loadPullRequests(ctx, token, all)
	if err != nil {
		return nil, err
	}
	for index := range plans {
		plans[index].lines = releaseLines(plans[index].commits, prs)
	}
	return plans, nil
}

// releasable keeps the plans with at least one commit that touches their module.
func releasable(plans []modulePlan) []modulePlan {
	var kept []modulePlan
	for _, plan := range plans {
		if len(plan.lines) > 0 {
			kept = append(kept, plan)
		}
	}
	return kept
}

// requireVersions fails, naming each module, when a plan has neither a tag nor a baseline.
func requireVersions(plans []modulePlan) error {
	var missing []string
	for _, plan := range plans {
		if !plan.hasVersion {
			missing = append(missing, plan.module)
		}
	}
	switch len(missing) {
	case 0:
		return nil
	case 1:
		for _, plan := range plans {
			if plan.module == missing[0] {
				return plan.errNoVersion()
			}
		}
	}
	return fmt.Errorf("modules %s have no tag and no baseline: set release.modules.<module>.baseline in the sre config for each", strings.Join(missing, ", "))
}

// moduleTagMessage is the annotated tag's message: a title, then the changes since the
// module's last tag grouped as Markdown, which the publish workflow uses as release notes.
func moduleTagMessage(tag, since string, lines []releaseLine) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Release %s\n", tag)
	if since != "" {
		fmt.Fprintf(&b, "\nChanges since %s.\n", since)
	}
	for _, group := range lineGroups {
		var rows []string
		for _, line := range lines {
			if line.Kind != group.kind {
				continue
			}
			title := line.Title
			if line.Breaking {
				title = "**BREAKING** " + title
			}
			rows = append(rows, fmt.Sprintf("- %s (%s)", title, lineCredit(line)))
		}
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", group.title, strings.Join(rows, "\n"))
	}
	return b.String()
}

// lineCredit is a line's ref and author, such as "#12, octocat".
func lineCredit(line releaseLine) string {
	if line.Author == "" {
		return line.Ref
	}
	return line.Ref + ", " + line.Author
}
