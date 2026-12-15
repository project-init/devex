package analyze

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/ui"
)

func TestRunListsNoFindingsAsEmpty(t *testing.T) {
	report, err := run(context.Background(), "devex analyze x", analyzer.Scope{}, func(context.Context, analyzer.Scope) (*analyzer.Report, error) {
		return &analyzer.Report{Summary: "ok"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	u := ui.NewWithStreams(strings.NewReader(""), &out, &bytes.Buffer{}, ui.Options{Format: ui.FormatJSON})
	if err := renderReport(u, report); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"analyzer": "devex analyze x"`, `"findings": []`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %s, want it to contain %s", out.String(), want)
		}
	}
}

func TestLeavesNamesNestedAnalyzersByPath(t *testing.T) {
	noop := func(context.Context, analyzer.Scope) (*analyzer.Report, error) { return nil, nil }
	group := analyzer.Spec{Use: "network", Children: []analyzer.Spec{{Use: "vpc", Run: noop}, {Use: "dns", Run: noop}}}
	var names []string
	for _, l := range leaves(group, "") {
		names = append(names, l.name)
	}
	if got := strings.Join(names, ","); got != "network vpc,network dns" {
		t.Errorf("leaves = %s, want network vpc,network dns", got)
	}
}

func TestConfirmPlanWithoutTerminalNamesAll(t *testing.T) {
	u := ui.NewWithStreams(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}, ui.Options{})
	var missing *ui.MissingFlagError
	if err := confirmPlan(context.Background(), u, "devex analyze infrastructure", []string{"s3"}, false); !errors.As(err, &missing) || missing.Flag != "all" {
		t.Errorf("confirmPlan() = %v, want a MissingFlagError naming --all", err)
	}
	if err := confirmPlan(context.Background(), u, "devex analyze infrastructure", []string{"s3"}, true); err != nil {
		t.Errorf("confirmPlan(all) = %v, want nil", err)
	}
}

func TestRenderTextShowsSummaryAndFindings(t *testing.T) {
	var out bytes.Buffer
	u := ui.NewWithStreams(strings.NewReader(""), &out, &bytes.Buffer{}, ui.Options{Format: ui.FormatText, NoColor: true})
	report := &analyzer.Report{
		Summary:  "1 bucket checked",
		Findings: []analyzer.Finding{{Resource: "logs-bucket", Severity: analyzer.SeverityHigh, Issue: "public read"}},
	}
	if err := renderReport(u, report); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1 bucket checked", "logs-bucket", "high", "public read"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %q, want it to contain %q", out.String(), want)
		}
	}
}
