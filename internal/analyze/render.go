package analyze

import (
	"fmt"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/ui"
)

// renderReport writes one analyzer's report to stdout: as a JSON object, or as text.
func renderReport(u *ui.UI, report *analyzer.Report) error {
	if u.JSON() {
		return u.WriteJSON(report)
	}
	writeText(u, report)
	return nil
}

// renderReports writes the reports of a group run to stdout: as a JSON array, or as text with
// each report under the analyzer that produced it.
func renderReports(u *ui.UI, reports []*analyzer.Report) error {
	if u.JSON() {
		return u.WriteJSON(reports)
	}
	for i, report := range reports {
		if i > 0 {
			u.Printf("\n")
		}
		u.Printf("%s\n", report.Analyzer)
		writeText(u, report)
	}
	return nil
}

// writeText writes a report's summary and a table of its findings.
func writeText(u *ui.UI, report *analyzer.Report) {
	u.Printf("%s\n", report.Summary)
	if len(report.Findings) == 0 {
		return
	}
	rows := make([][]string, 0, len(report.Findings))
	for _, f := range report.Findings {
		rows = append(rows, []string{string(f.Severity), f.Resource, location(f), f.Issue, f.Recommendation})
	}
	u.Table([]string{"Severity", "Resource", "Location", "Issue", "Recommendation"}, rows)
}

// location formats where a finding is: file, file:line, or file:line-end_line; empty without a file.
func location(f analyzer.Finding) string {
	if f.File == "" {
		return ""
	}
	if f.Line == 0 {
		return f.File
	}
	if f.EndLine > f.Line {
		return fmt.Sprintf("%s:%d-%d", f.File, f.Line, f.EndLine)
	}
	return fmt.Sprintf("%s:%d", f.File, f.Line)
}
