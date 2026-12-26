package templ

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
		"broken.templ:5 high broken.templ", // string expression with no close brace
		"unused.templ:3 low Orphan",
		"xss.templ:5 high Page",  // @templ.Raw(bio)
		"xss.templ:8 high Page",  // templ.Raw(item), item ranges over a parameter
		"xss.templ:11 high Page", // templ.SafeURL(title)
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

// A scoped run reports only the changed files, yet still counts calls from files outside the change.
func TestScopedToChangedFiles(t *testing.T) {
	scope := analyzer.Scope{Scoped: true, Files: []string{"unused.templ"}}
	want := []string{"unused.templ:3 low Orphan"}
	if got := run(t, "testdata/bad", scope); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
