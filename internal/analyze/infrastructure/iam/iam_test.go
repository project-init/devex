package iam

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

func run(t *testing.T, dir string) []string {
	t.Helper()
	report, err := analyze(context.Background(), analyzer.Scope{Path: dir})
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
		"main.tf:3 critical aws_iam_policy.admin",                 // Action "*" on Resource "*"
		"main.tf:14 medium data.aws_iam_policy_document.escalate", // Resource "*"
		"main.tf:14 high data.aws_iam_policy_document.escalate",   // PassRole, CreatePolicyVersion
		"main.tf:23 critical aws_iam_role.open",                   // trust policy for "*"
	}
	if got := run(t, "testdata/bad"); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestGoodFixture(t *testing.T) {
	if got := run(t, "testdata/good"); len(got) != 0 {
		t.Errorf("want no findings, got %q", got)
	}
}
