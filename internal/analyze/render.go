package analyze

import (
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
		rows = append(rows, []string{string(f.Severity), f.Resource, f.Issue, f.Recommendation})
	}
	u.Table([]string{"Severity", "Resource", "Issue", "Recommendation"}, rows)
}
