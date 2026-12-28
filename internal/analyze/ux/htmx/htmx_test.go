package htmx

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

func TestReportsBadFixtureWithFileAndLine(t *testing.T) {
	report := run(t, "bad", analyzer.Scope{})
	type loc struct {
		file string
		line int
	}
	want := map[loc]bool{
		{"page.templ", 5}: true, // hx-get on a delete path
		{"page.templ", 6}: true, // hx-get on update path and unknown target
		{"page.templ", 7}: true, // hx-delete without CSRF
		{"page.templ", 8}: true, // form hx-post without CSRF token
		{"page.html", 2}:  true, // hx-put without CSRF
	}
	got := map[loc]int{}
	for _, f := range report.Findings {
		got[loc{f.File, f.Line}]++
	}
	for w := range want {
		if got[w] == 0 {
			t.Errorf("missing finding at %v; got %+v", w, report.Findings)
		}
	}
	if got[loc{"page.templ", 6}] != 2 {
		t.Errorf("line 6 should report two rules, got %+v", report.Findings)
	}
	if len(report.Findings) != 6 {
		t.Errorf("want 6 findings, got %+v", report.Findings)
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
		Lines:  map[string][]analyzer.LineRange{"page.templ": {{Start: 5, End: 5}}},
	}
	report := run(t, "bad", scope)
	if len(report.Findings) != 1 || report.Findings[0].Line != 5 {
		t.Errorf("findings = %+v", report.Findings)
	}
}
