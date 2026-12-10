package release

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/sre/config"
	"github.com/project-init/devex/internal/ui"
)

// commitPath writes body to name, creating its directories, and commits it.
func commitPath(t *testing.T, dir, name, body, message string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
		t.Fatal(err)
	}
	return commitFile(t, dir, name, body, message)
}

// moduleRepo builds a hub with modules aws/s3 and aws/sqs, repo-wide and module tags, and
// commits on main and a merged side branch. It returns the tip.
func moduleRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	initRepo(t, dir)
	commitPath(t, dir, "modules/aws/s3/main.tf", "a\n", "feat: add s3")
	commitPath(t, dir, "modules/aws/sqs/main.tf", "a\n", "feat: add sqs")
	gitRun(t, dir, "tag", "v0.0.1")
	commitPath(t, dir, "modules/aws/s3/main.tf", "b\n", "fix: s3 before its tag")
	gitRun(t, dir, "tag", "-a", "aws/s3-v0.1.0", "-m", "Release aws/s3-v0.1.0")
	commitPath(t, dir, "README.md", "root\n", "docs: root only")
	commitPath(t, dir, "modules/aws/s3/variables.tf", "x\n", "update s3 variables")
	commitPath(t, dir, "modules/aws/sqs/main.tf", "b\n", "feat!: rework sqs")
	gitRun(t, dir, "checkout", "-b", "side")
	commitPath(t, dir, "modules/aws/s3/outputs.tf", "o\n", "side branch s3 change")
	gitRun(t, dir, "checkout", "main")
	commitPath(t, dir, "modules/aws/sqs/other.tf", "c\n", "chore: sqs on main")
	gitRun(t, dir, "merge", "--no-ff", "-m", "Merge branch 'side'", "side")
	t.Chdir(dir)
	return strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
}

func subjects(commits []releaseCommit) []string {
	out := make([]string, len(commits))
	for index, commit := range commits {
		out[index] = commit.Subject
	}
	return out
}

func TestModulesFromTreeKeepsProviderNameDirectories(t *testing.T) {
	tree := strings.Join([]string{"modules", "modules/aws", "modules/aws/s3", "modules/aws/s3/examples", "modules/aws/sqs", "modules/gcp", "modules/gcp/gcs", "other/aws/x"}, "\x00") + "\x00"
	got := modulesFromTree(tree)
	want := []string{"aws/s3", "aws/sqs", "gcp/gcs"}
	if !slices.Equal(got, want) {
		t.Errorf("modulesFromTree() = %v, want %v", got, want)
	}
}

func TestPlanModuleCountsOnlyItsDirectoryAndTags(t *testing.T) {
	tip := moduleRepo(t)
	ctx := context.Background()

	modules, err := listModules(ctx, tip)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(modules, []string{"aws/s3", "aws/sqs"}) {
		t.Fatalf("listModules() = %v", modules)
	}

	s3, err := planModule(ctx, tip, "aws/s3", config.ReleaseConfiguration{})
	if err != nil {
		t.Fatal(err)
	}
	if s3.since != "aws/s3-v0.1.0" || s3.current != (version{0, 1, 0}) || !s3.hasVersion || s3.released != (version{0, 1, 0}) {
		t.Fatalf("aws/s3 plan = since %q current %s released %s", s3.since, s3.current, s3.released)
	}
	// The merge brings an s3 change onto main's first-parent history; the root-only commit
	// and sqs's commits do not count.
	wantS3 := []string{"Merge branch 'side'", "update s3 variables"}
	if got := subjects(s3.commits); !slices.Equal(got, wantS3) {
		t.Errorf("aws/s3 commits = %q, want %q", got, wantS3)
	}

	sqs, err := planModule(ctx, tip, "aws/sqs", config.ReleaseConfiguration{})
	if err != nil {
		t.Fatal(err)
	}
	if sqs.since != "" || sqs.hasVersion {
		t.Fatalf("aws/sqs plan = since %q hasVersion %v, want no tag and no version", sqs.since, sqs.hasVersion)
	}
	wantSQS := []string{"chore: sqs on main", "feat!: rework sqs", "feat: add sqs"}
	if got := subjects(sqs.commits); !slices.Equal(got, wantSQS) {
		t.Errorf("aws/sqs commits = %q, want %q", got, wantSQS)
	}
}

func TestRepoWideReadsOnlyVersionTags(t *testing.T) {
	tip := moduleRepo(t)
	ctx := context.Background()
	got, baseline, err := versionAtTip(ctx, tip, "")
	if err != nil {
		t.Fatal(err)
	}
	if baseline != "v0.0.1" || got != (version{0, 0, 1}) {
		t.Fatalf("repo-wide version = %s from %q, want v0.0.1: an aws/* tag is nearer", got, baseline)
	}
	released, err := latestReleased(ctx, tip, "")
	if err != nil {
		t.Fatal(err)
	}
	if released != (version{0, 0, 1}) {
		t.Fatalf("repo-wide released = %s, want v0.0.1", released)
	}
}

func TestPlanModuleStartsFromBaseline(t *testing.T) {
	tip := moduleRepo(t)
	cfg := config.ReleaseConfiguration{Modules: map[string]config.ReleaseModuleConfiguration{"aws/sqs": {Baseline: "0.0.0"}}}
	plan, err := planModule(context.Background(), tip, "aws/sqs", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.hasVersion || plan.since != "" {
		t.Fatalf("plan = hasVersion %v since %q, want the baseline", plan.hasVersion, plan.since)
	}
	if next := tagName(plan.prefix(), bump(plan.current, BumpMinor)); next != "aws/sqs-v0.1.0" {
		t.Errorf("minor from baseline 0.0.0 = %s, want aws/sqs-v0.1.0", next)
	}

	cfg.Modules["aws/sqs"] = config.ReleaseModuleConfiguration{Baseline: "zero"}
	if _, err := planModule(context.Background(), tip, "aws/sqs", cfg); err == nil || !strings.Contains(err.Error(), "release.modules.aws/sqs.baseline") {
		t.Errorf("planModule(bad baseline) error = %v, want one naming the setting", err)
	}
}

func TestRequireVersionsNamesTheModule(t *testing.T) {
	ok := modulePlan{module: "aws/s3", hasVersion: true}
	missing := modulePlan{module: "aws/sqs"}
	if err := requireVersions([]modulePlan{ok}); err != nil {
		t.Errorf("requireVersions(versioned) = %v, want nil", err)
	}
	err := requireVersions([]modulePlan{ok, missing})
	if err == nil || !strings.Contains(err.Error(), "aws/sqs") || strings.Contains(err.Error(), "aws/s3 ") {
		t.Errorf("requireVersions() = %v, want an error naming aws/sqs alone", err)
	}
	err = requireVersions([]modulePlan{missing, {module: "aws/rds"}})
	if err == nil || !strings.Contains(err.Error(), "aws/sqs, aws/rds") {
		t.Errorf("requireVersions(two) = %v, want both named", err)
	}
}

func TestReleasableKeepsModulesWithCommits(t *testing.T) {
	plans := []modulePlan{{module: "a/x", lines: []releaseLine{{Title: "anything"}}}, {module: "a/y"}}
	got := releasable(plans)
	if len(got) != 1 || got[0].module != "a/x" {
		t.Errorf("releasable() = %v, want a/x alone", got)
	}
	// A title without a conventional-commit type still releases, as a patch.
	if suggested, _ := suggestBump(got[0].lines, false); suggested != BumpPatch {
		t.Errorf("suggestBump(plain title) = %s, want patch", suggested)
	}
}

func TestModuleTagMessageGroupsChanges(t *testing.T) {
	lines := []releaseLine{
		newReleaseLine("#12", "octocat", "feat: add lifecycle rules"),
		newReleaseLine("abc1234", "Ada", "tidy variables"),
		newReleaseLine("#13", "hubot", "fix!: rename output"),
	}
	got := moduleTagMessage("aws/s3-v0.2.0", "aws/s3-v0.1.0", lines)
	want := `Release aws/s3-v0.2.0

Changes since aws/s3-v0.1.0.

## Features

- feat: add lifecycle rules (#12, octocat)

## Fixes

- **BREAKING** fix!: rename output (#13, hubot)

## Other changes

- tidy variables (abc1234, Ada)
`
	if got != want {
		t.Errorf("moduleTagMessage() =\n%s\nwant\n%s", got, want)
	}
	if first := moduleTagMessage("aws/s3-v0.1.0", "", lines[:1]); strings.Contains(first, "Changes since") {
		t.Errorf("first release message names a previous tag:\n%s", first)
	}
}

func TestCreateAndPushTagKeepsTheMessageVerbatim(t *testing.T) {
	bare := t.TempDir()
	work := t.TempDir()
	gitRun(t, bare, "init", "--bare", "-b", "main")
	initRepo(t, work)
	tip := commitPath(t, work, "modules/aws/s3/main.tf", "a\n", "feat: add s3")
	gitRun(t, work, "remote", "add", "origin", bare)
	gitRun(t, work, "push", "origin", "main")

	t.Chdir(work)
	message := moduleTagMessage("aws/s3-v0.1.0", "", []releaseLine{newReleaseLine("#1", "octocat", "feat: add s3")})
	if err := createAndPushTag(context.Background(), "aws/s3-v0.1.0", tip, message); err != nil {
		t.Fatal(err)
	}
	got := gitRun(t, bare, "tag", "-l", "--format=%(contents)", "aws/s3-v0.1.0")
	if !strings.Contains(got, "## Features\n\n- feat: add s3 (#1, octocat)") {
		t.Errorf("pushed tag message =\n%s\nwant the grouped changes with headings", got)
	}
}

func TestValidateModuleFlagsConflicts(t *testing.T) {
	terminal := fakeSession{interactive: true}
	tests := []struct {
		name string
		f    flags
		want string
	}{
		{"module with changed", flags{module: "aws/s3", changed: true}, "--module cannot combine with --changed"},
		{"bare module with changed", flags{module: pickModules, changed: true}, "--module cannot combine with --changed"},
		{"bump with bare module", flags{module: pickModules, bump: "minor"}, "--bump cannot combine with a bare --module"},
		{"bump with changed", flags{changed: true, bump: "patch"}, "--bump cannot combine with --changed"},
		{"bad module name", flags{module: "s3"}, "--module must name a module"},
	}
	for _, test := range tests {
		if _, err := validateModuleFlags(terminal, test.f, false); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: error = %v, want %q", test.name, err, test.want)
		}
	}
	if got, err := validateModuleFlags(terminal, flags{module: "aws/s3", bump: "minor"}, false); err != nil || got != BumpMinor {
		t.Errorf("--module=aws/s3 --bump minor = %v, %v; want minor", got, err)
	}
	if _, err := validateModuleFlags(terminal, flags{module: "aws/s3", bump: "major"}, false); err == nil || !strings.Contains(err.Error(), "allowMajorVersionBump") {
		t.Errorf("--module --bump major with majors off = %v, want the allowMajorVersionBump error", err)
	}
}

func TestValidateModuleFlagsWithoutTerminal(t *testing.T) {
	noTerminal := fakeSession{}
	if _, err := validateModuleFlags(noTerminal, flags{module: pickModules}, false); !errors.Is(err, errPickModulesNeedsTerminal) {
		t.Errorf("bare --module without a terminal = %v, want the pointer to --module=<name> and --changed", err)
	}
	if _, err := validateModuleFlags(fakeSession{interactive: true, json: true}, flags{module: pickModules}, false); !errors.Is(err, errPickModulesNeedsTerminal) {
		t.Errorf("bare --module with JSON = %v, want the pointer to --module=<name> and --changed", err)
	}
	var missing *ui.MissingFlagError
	if _, err := validateModuleFlags(noTerminal, flags{changed: true}, false); !errors.As(err, &missing) || missing.Flag != ui.YesFlag {
		t.Errorf("--changed without a terminal = %v, want pass --yes", err)
	}
	if _, err := validateModuleFlags(fakeSession{yes: true}, flags{changed: true}, false); err != nil {
		t.Errorf("--changed --yes without a terminal = %v, want none: it needs no --bump", err)
	}
	if _, err := validateModuleFlags(noTerminal, flags{module: "aws/s3"}, false); !errors.As(err, &missing) || missing.Flag != bumpFlag {
		t.Errorf("--module=aws/s3 without a terminal = %v, want pass --bump", err)
	}
}

func TestRepoWideOffPointsToModuleFlags(t *testing.T) {
	off := false
	ctx := config.WithConfig(context.Background(), &config.Configuration{Release: config.ReleaseConfiguration{RepoWide: &off}})
	u := ui.NewWithStreams(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}, ui.Options{Yes: true})
	err := run(ctx, u, flags{bump: "patch"})
	if err == nil || !strings.Contains(err.Error(), "--module=") || !strings.Contains(err.Error(), "--changed") {
		t.Errorf("run() with repo-wide off = %v, want a pointer to --module and --changed", err)
	}
}
