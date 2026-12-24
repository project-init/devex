package connect

import (
	"context"
	"fmt"
	"path/filepath"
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
		got[fmt.Sprintf("%s:%d", f.Severity, f.Line)] = true
	}
	// error not wrapped (15), goroutine with the request context (17), handler without interceptor (25).
	for _, want := range []string{"medium:15", "medium:17", "low:25"} {
		if !got[want] {
			t.Errorf("missing finding %s; got %v", want, got)
		}
	}
	if len(report.Findings) != 3 {
		t.Errorf("want 3 findings, got %+v", report.Findings)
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
		Lines:  map[string][]analyzer.LineRange{"main.go": {{Start: 15, End: 15}}},
	}
	report := run(t, "bad", scope)
	if len(report.Findings) != 1 || report.Findings[0].Line != 15 {
		t.Errorf("want one finding on line 15, got %+v", report.Findings)
	}
}
