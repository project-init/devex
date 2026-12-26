package accessibility

import (
	"context"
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

type loc struct {
	file string
	line int
}

func locs(report *analyzer.Report) map[loc]bool {
	got := map[loc]bool{}
	for _, f := range report.Findings {
		got[loc{f.File, f.Line}] = true
	}
	return got
}

func TestReportsBadFixtureWithFileAndLine(t *testing.T) {
	report := run(t, "bad", analyzer.Scope{})
	want := []loc{
		{"page.html", 2}, {"page.html", 3}, {"page.html", 4}, {"page.html", 5}, {"page.html", 6},
		{"page.templ", 5}, {"page.templ", 6}, {"page.templ", 7}, {"page.templ", 8},
	}
	got := locs(report)
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing finding at %v; got %+v", w, report.Findings)
		}
	}
	if len(report.Findings) != len(want) {
		t.Errorf("want %d findings, got %+v", len(want), report.Findings)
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
		Files:  []string{"page.templ"},
		Lines:  map[string][]analyzer.LineRange{"page.templ": {{Start: 7, End: 7}}},
	}
	report := run(t, "bad", scope)
	if len(report.Findings) != 1 || report.Findings[0].Line != 7 || report.Findings[0].File != "page.templ" {
		t.Errorf("findings = %+v", report.Findings)
	}
}
