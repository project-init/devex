package postgresmigrations

import (
	"context"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

func TestBadMigrations(t *testing.T) {
	report, err := analyze(context.Background(), analyzer.Scope{Path: "testdata/bad"})
	if err != nil {
		t.Fatal(err)
	}
	const file = "migrations/001_bad.up.sql"
	want := []struct {
		line, end int
		sev       analyzer.Severity
	}{
		{2, 2, analyzer.SeverityHigh},   // ADD COLUMN NOT NULL
		{4, 4, analyzer.SeverityHigh},   // CREATE INDEX
		{6, 6, analyzer.SeverityHigh},   // ALTER COLUMN TYPE
		{8, 8, analyzer.SeverityMedium}, // DROP COLUMN
		{10, 10, analyzer.SeverityMedium},
		{12, 13, analyzer.SeverityMedium}, // foreign key
		{15, 15, analyzer.SeverityMedium}, // check
		{17, 17, analyzer.SeverityMedium}, // rename column
		{19, 19, analyzer.SeverityMedium}, // rename table
	}
	if len(report.Findings) != len(want) {
		t.Fatalf("got %d findings, want %d: %+v", len(report.Findings), len(want), report.Findings)
	}
	for i, w := range want {
		f := report.Findings[i]
		if f.File != file || f.Line != w.line || f.EndLine != w.end || f.Severity != w.sev {
			t.Errorf("finding %d = %s:%d-%d %s, want %s:%d-%d %s", i, f.File, f.Line, f.EndLine, f.Severity, file, w.line, w.end, w.sev)
		}
	}
}

func TestGoodMigrations(t *testing.T) {
	report, err := analyze(context.Background(), analyzer.Scope{Path: "testdata/good"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("findings = %+v, want none", report.Findings)
	}
}
