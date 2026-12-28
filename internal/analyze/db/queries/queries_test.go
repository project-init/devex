package queries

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
		if f.File == "" || f.Line == 0 || f.Severity != analyzer.SeverityMedium {
			t.Errorf("finding without location or severity: %+v", f)
		}
		rule, _, _ := strings.Cut(f.Issue, ":")
		got[fmt.Sprintf("%s:%s:%d", rule, f.File, f.Line)] = true
	}
	// n+1 at the query in the rows.Next loop and at the one in the range over rows, and the unbounded
	// list at its SELECT.
	for _, want := range []string{
		"n+1:main.go:20", "n+1:main.go:30", "unbounded-list:queries.sql:2",
	} {
		if !got[want] {
			t.Errorf("missing finding %s; got %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("want 3 findings, got %v", got)
	}
}

func TestGoodFixtureHasNoFindings(t *testing.T) {
	report := run(t, "good", analyzer.Scope{})
	if len(report.Findings) != 0 {
		t.Errorf("good fixture: %+v", report)
	}
}

func TestScopeLimitsFindingsToChangedLines(t *testing.T) {
	scope := analyzer.Scope{
		Scoped: true,
		Files:  []string{"main.go", "queries.sql"},
		Lines: map[string][]analyzer.LineRange{
			"main.go":     {{Start: 20, End: 20}},
			"queries.sql": {{Start: 5, End: 6}},
		},
	}
	report := run(t, "bad", scope)
	if len(report.Findings) != 1 || report.Findings[0].Line != 20 {
		t.Errorf("want one finding on main.go:20, got %+v", report.Findings)
	}
}
