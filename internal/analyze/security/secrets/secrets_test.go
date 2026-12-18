package secrets

import (
	"context"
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
	type loc struct {
		file string
		line int
	}
	got := map[loc]analyzer.Finding{}
	for _, f := range report.Findings {
		got[loc{f.File, f.Line}] = f
	}
	for _, want := range []loc{{"config.go", 5}, {"config.go", 7}, {"deploy.pem", 1}} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing finding at %v; got %+v", want, report.Findings)
		}
	}
	if len(report.Findings) != 3 {
		t.Errorf("want 3 findings, got %+v", report.Findings)
	}
	for _, f := range report.Findings {
		if f.Issue == "" || containsSecret(f.Issue+f.Recommendation+f.Resource) {
			t.Errorf("finding leaks or lacks text: %+v", f)
		}
	}
}

func containsSecret(s string) bool {
	return strings.Contains(s, "AKIAQWERTYUIOP123456") || strings.Contains(s, "hunter2")
}

func TestGoodFixtureHasNoFindings(t *testing.T) {
	if report := run(t, "good", analyzer.Scope{}); len(report.Findings) != 0 {
		t.Errorf("findings for good fixture: %+v", report.Findings)
	}
}

func TestScopeLimitsFindingsToChangedLines(t *testing.T) {
	scope := analyzer.Scope{
		Scoped: true,
		Files:  []string{"config.go"},
		Lines:  map[string][]analyzer.LineRange{"config.go": {{Start: 7, End: 7}}},
	}
	report := run(t, "bad", scope)
	if len(report.Findings) != 1 || report.Findings[0].Line != 7 {
		t.Errorf("want one finding on line 7, got %+v", report.Findings)
	}
}
