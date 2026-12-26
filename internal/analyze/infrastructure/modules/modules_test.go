package modules

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

func run(t *testing.T, dir string, scope analyzer.Scope) []string {
	t.Helper()
	scope.Path = dir
	report, err := analyze(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, f := range report.Findings {
		out = append(out, fmt.Sprintf("%s:%d %s %s", f.File, f.Line, f.Severity, f.Resource))
	}
	return out
}

func TestBadFixture(t *testing.T) {
	want := []string{
		"callee/variables.tf:1 medium tflint",
		"callee/variables.tf:1 medium tflint",
		"main.tf:1 medium tflint",
		"main.tf:1 medium tflint",
		"main.tf:2 high module.vpc",
		"main.tf:6 high module.git",
		"main.tf:18 low variable.untyped",
		"main.tf:22 low variable.undescribed",
	}
	if got := run(t, "testdata/bad", analyzer.Scope{}); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestGoodFixture(t *testing.T) {
	if got := run(t, "testdata/good", analyzer.Scope{}); len(got) != 0 {
		t.Errorf("want no findings, got %q", got)
	}
}

// A changed default is reported when a caller leaves the argument unset, at the default's line.
func TestChangedDefault(t *testing.T) {
	scope := analyzer.Scope{
		Scoped: true, Files: []string{"callee/variables.tf"},
		Lines: map[string][]analyzer.LineRange{"callee/variables.tf": {{Start: 4, End: 4}}},
	}
	want := []string{
		"callee/variables.tf:1 medium tflint",
		"callee/variables.tf:1 medium tflint",
		"callee/variables.tf:4 medium variable.region",
	}
	if got := run(t, "testdata/bad", scope); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
