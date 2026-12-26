package protobuf

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

func run(t *testing.T, scope analyzer.Scope) []string {
	t.Helper()
	report, err := analyze(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, f := range report.Findings {
		out = append(out, fmt.Sprintf("%s:%d %s %s %s", f.File, f.Line, f.Severity, f.Resource, f.Issue))
	}
	return out
}

func TestMissingBufAndWideMessages(t *testing.T) {
	want := []string{
		"thing.proto:1 medium buf No buf.yaml found in the repository",
		"thing.proto:1 medium ci No CI workflow under .github/workflows runs buf lint and buf breaking",
		"thing.proto:5 medium Wide Message Wide has 31 fields (more than 30)",
		"thing.proto:39 low Mixed Message Mixed mixes 1 large fields (bytes, maps, or repeated messages) with 11 scalar fields (more than 10); readers fetch both",
	}
	if got := run(t, analyzer.Scope{Path: "testdata/nobuf"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestWeakBufSetup(t *testing.T) {
	want := []string{
		"buf.yaml:3 medium buf lint buf lint does not use STANDARD (or DEFAULT in v1) or stricter",
		"buf.yaml:6 medium buf lint buf lint excepts rule PACKAGE_VERSION_SUFFIX, which buf does not document as optional",
		"buf.yaml:1 medium buf breaking buf.yaml configures no breaking-change detection",
		"buf.yaml:1 medium ci No CI workflow under .github/workflows runs buf lint and buf breaking",
	}
	if got := run(t, analyzer.Scope{Path: "testdata/weak"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestGoodFixture(t *testing.T) {
	if got := run(t, analyzer.Scope{Path: "testdata/good"}); len(got) != 0 {
		t.Errorf("want no findings, got %q", got)
	}
}

func TestUnrelatedChangeChecksNothing(t *testing.T) {
	scope := analyzer.Scope{Path: "testdata/nobuf", Scoped: true, Files: []string{"README.md"}}
	if got := run(t, scope); len(got) != 0 {
		t.Errorf("want no findings, got %q", got)
	}
}

func TestOneofAndNestedLimits(t *testing.T) {
	src := "message A {\n  oneof pick {\n"
	for i := 1; i <= 16; i++ {
		src += fmt.Sprintf("    string s%d = %d;\n", i, i)
	}
	src += "  }\n  message B {\n"
	for i := 1; i <= 21; i++ {
		src += fmt.Sprintf("    int32 n%d = %d;\n", i, i)
	}
	src += "  }\n}\n"
	var got []string
	for _, f := range checkProto("a.proto", src) {
		got = append(got, fmt.Sprintf("%d %s %s", f.Line, f.Severity, f.Resource))
	}
	want := []string{"2 low A.pick", "20 medium A.B"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}
