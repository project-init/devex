package rubysync

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanUpdatesEachGemfileLockBesideItsGemfile(t *testing.T) {
	list := func(string) ([]string, error) {
		return []string{
			"ios/Gemfile", "ios/Gemfile.lock",
			"Gemfile", "Gemfile.lock",
			"testdata/app/Gemfile", "testdata/app/Gemfile.lock",
			"vendor/gem/Gemfile.lock", "vendor/gem/Gemfile",
			"tools/Gemfile.lock",
			"examples/Gemfile", "examples/Gemfile.lock",
			"README.md",
		}, nil
	}
	plan, err := Planner{Root: ".", Exclude: []string{"examples/"}, ListFiles: list}.Plan()
	if err != nil {
		t.Fatal(err)
	}

	var dirs []string
	for _, c := range plan.Commands {
		dirs = append(dirs, c.Dir)
		if !slices.Equal(c.Args, []string{"bundle", "update"}) {
			t.Errorf("args for %s = %q, want bundle update", c.Dir, c.Args)
		}
	}
	if want := []string{".", "ios"}; !slices.Equal(dirs, want) {
		t.Errorf("dirs = %q, want %q (testdata, vendor, and excluded paths skipped)", dirs, want)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "tools/Gemfile.lock has no Gemfile") {
		t.Errorf("warnings = %q, want the lock without a Gemfile named", plan.Warnings)
	}
}
