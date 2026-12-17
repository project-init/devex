package golang

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

func run(t *testing.T, fixture string, scope analyzer.Scope) *analyzer.Report {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	scope.Path = path
	report, err := analyze(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestReportsBadFixtureWithFileAndLine(t *testing.T) {
	report := run(t, "bad", analyzer.Scope{})
	got := map[string]bool{}
	for _, f := range report.Findings {
		if f.File != "main.go" || f.Line == 0 {
			t.Errorf("finding without location: %+v", f)
		}
		name, _, _ := strings.Cut(f.Issue, ":")
		got[fmt.Sprintf("%s:%d", name, f.Line)] = true
	}
	for _, want := range []string{"copylocks:14", "uncheckederror:19", "printf:21", "nilness:25", "loopclosure:33"} {
		if !got[want] {
			t.Errorf("missing finding %s; got %v", want, got)
		}
	}
}

func TestGoodFixtureHasNoFindings(t *testing.T) {
	if report := run(t, "good", analyzer.Scope{}); len(report.Findings) != 0 {
		t.Errorf("findings for good fixture: %+v", report.Findings)
	}
}

func TestScopeLimitsFindingsToChangedLines(t *testing.T) {
	scope := analyzer.Scope{
		Scoped: true,
		Files:  []string{"main.go"},
		Lines:  map[string][]analyzer.LineRange{"main.go": {{Start: 19, End: 19}}},
	}
	report := run(t, "bad", scope)
	if len(report.Findings) != 1 || report.Findings[0].Line != 19 {
		t.Errorf("want one finding on line 19, got %+v", report.Findings)
	}
}
