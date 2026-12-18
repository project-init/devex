package s3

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
		"main.tf:8 high aws_s3_bucket.open",    // block_public_acls = false
		"main.tf:3 high aws_s3_bucket.open",    // acl = "public-read"
		"main.tf:1 medium aws_s3_bucket.open",  // no encryption
		"main.tf:1 low aws_s3_bucket.open",     // no lifecycle
		"main.tf:27 high aws_s3_bucket.bare",   // no public access block
		"main.tf:27 medium aws_s3_bucket.bare", // no encryption
		"main.tf:27 low aws_s3_bucket.bare",    // no lifecycle
		"main.tf:16 critical aws_s3_bucket_policy.open",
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

// A scoped run keeps only findings on changed lines.
func TestScopedToChangedLines(t *testing.T) {
	scope := analyzer.Scope{
		Scoped: true, Files: []string{"main.tf"},
		Lines: map[string][]analyzer.LineRange{"main.tf": {{Start: 8, End: 8}}},
	}
	want := []string{"main.tf:8 high aws_s3_bucket.open"}
	if got := run(t, "testdata/bad", scope); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
