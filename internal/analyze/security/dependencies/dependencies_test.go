package dependencies

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// data is a small snapshot, so the tests do not move when the shipped database does.
const data = `# Go vulnerability database (https://vuln.go.dev), data date: 2026-01-02
module,introduced,fixed,id,summary
"github.com/example/vulnerable","","1.4.0","GO-0000-0001","Something bad"
"github.com/example/vulnerable","2.0.0","","GO-0000-0002","Unfixed in v2"
"github.com/example/safe","3.0.0","","GO-0000-0003","Only affects v3"
`

func run(t *testing.T, fixture string, scope analyzer.Scope) *analyzer.Report {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	scope.Path = path
	report, err := analyze(context.Background(), scope, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestReportsBadFixtureWithFileAndLineAndDataDate(t *testing.T) {
	report := run(t, "bad", analyzer.Scope{})
	if len(report.Findings) != 1 {
		t.Fatalf("want one finding, got %+v", report.Findings)
	}
	f := report.Findings[0]
	if f.File != "go.mod" || f.Line != 7 || !strings.HasPrefix(f.Issue, "GO-0000-0001") {
		t.Errorf("unexpected finding: %+v", f)
	}
	if !strings.Contains(f.Recommendation, "v1.4.0") {
		t.Errorf("recommendation should name the fixed version: %q", f.Recommendation)
	}
	if !strings.Contains(report.Summary, "2026-01-02") {
		t.Errorf("summary should name the data date: %q", report.Summary)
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
		Files:  []string{"go.mod"},
		Lines:  map[string][]analyzer.LineRange{"go.mod": {{Start: 1, End: 3}}},
	}
	if report := run(t, "bad", scope); len(report.Findings) != 0 {
		t.Errorf("want no findings outside changed lines, got %+v", report.Findings)
	}
}

func TestShippedDataParsesWithDate(t *testing.T) {
	db, err := parse(advisories)
	if err != nil {
		t.Fatal(err)
	}
	if db.date == "" || len(db.byModule) == 0 {
		t.Errorf("shipped data is empty: date %q, %d modules", db.date, len(db.byModule))
	}
}
