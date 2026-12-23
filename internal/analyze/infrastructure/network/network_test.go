package network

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
		out = append(out, fmt.Sprintf("%s:%d %s %s %s", f.File, f.Line, f.Severity, f.Resource, f.Issue))
	}
	return out
}

func TestBadFixture(t *testing.T) {
	want := []string{
		"main.tf:9 high aws_vpc_security_group_ingress_rule.debug Ingress opens port 6060 to the internet (0.0.0.0/0 or ::/0)",
		"main.tf:17 high aws_vpc_security_group_ingress_rule.via_defaults Ingress opens port 6060 to the internet (0.0.0.0/0 or ::/0)",
		"main.tf:25 high aws_security_group_rule.everything Ingress allows all protocols and ports from the internet (0.0.0.0/0 or ::/0)",
		"main.tf:37 medium aws_security_group.api Ingress opens port 8080 to the internet (0.0.0.0/0 or ::/0)",
		"main.tf:46 high aws_db_instance.db Database is publicly accessible (publicly_accessible = true)",
		"main.tf:50 medium aws_lb_listener.http Listener serves HTTP and its default action does not redirect to HTTPS",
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
