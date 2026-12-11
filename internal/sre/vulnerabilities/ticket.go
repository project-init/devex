package vulnerabilities

import (
	"fmt"
	"slices"
	"strings"
)

// Jira rejects a summary over 255 characters; the description is capped well below Jira's
// 32,767-character limit, since its ADF form is longer than the Markdown.
const (
	maxSummary     = 255
	maxDescription = 12000
)

// ticketSummary is the Jira summary for alert, such as
// "[project-init/devex] high dependabot alert #12: Prototype pollution in lodash".
func ticketSummary(alert Alert) string {
	summary := fmt.Sprintf("[%s] %s %s alert #%d: %s",
		alert.Repository, alert.Severity, alert.Source.Label(), alert.Number, oneLine(alert.Title))
	return truncate(summary, maxSummary)
}

// ticketDescription is the Markdown description for alert's ticket: its facts, GitHub's account
// of the problem, and a link back to the alert.
func ticketDescription(alert Alert) string {
	var b strings.Builder
	fmt.Fprintf(&b, "GitHub reports an open %s %s alert in **%s**.\n\n", alert.Severity, alert.Source.Label(), alert.Repository)
	fmt.Fprintf(&b, "- **Alert:** [%s #%d](%s)\n", alert.Source.Label(), alert.Number, alert.URL)
	fmt.Fprintf(&b, "- **Severity:** %s\n", alert.Severity)
	for _, fact := range alert.Facts {
		fmt.Fprintf(&b, "- **%s:** %s\n", fact.Name, oneLine(fact.Value))
	}
	if description := strings.TrimSpace(alert.Description); description != "" {
		b.WriteString("\n## Details\n\n")
		b.WriteString(truncate(description, maxDescription))
		b.WriteString("\n")
	}
	b.WriteString("\nClose this ticket once GitHub shows the alert as fixed or dismissed. ")
	b.WriteString("Filed by `devex sre vulnerabilities`, which will not file the alert again while this ticket exists.\n")
	return b.String()
}

// ticketLabels are the tracking label, the configured labels, and the alert's source.
func ticketLabels(settings jiraSettings, alert Alert) []string {
	labels := append([]string{trackingLabel, string(alert.Source)}, settings.Labels...)
	slices.Sort(labels)
	return slices.Compact(labels)
}

func oneLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// truncate shortens value to at most limit runes, ending it with an ellipsis when cut.
func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}
