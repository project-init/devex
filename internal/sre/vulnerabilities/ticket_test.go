package vulnerabilities

import (
	"slices"
	"strings"
	"testing"
)

func TestIssueBody(t *testing.T) {
	settings := jiraSettings{
		BaseURL:    "https://example.atlassian.net",
		ProjectKey: "SEC",
		IssueType:  "Bug",
		Parent:     "INIT-858",
		Labels:     []string{"security"},
		Priorities: map[Severity]string{SeverityHigh: "High"},
	}
	alert := Alert{
		Repository: "project-init/devex",
		Source:     SourceDependabot,
		Number:     12,
		Severity:   SeverityHigh,
		Title:      "Prototype pollution\nin lodash",
		URL:        "https://github.com/project-init/devex/security/dependabot/12",
		Facts:      []Fact{{Name: "Package", Value: "lodash"}},
	}
	body := issueBody(settings, alert)
	fields := body["fields"].(map[string]any)
	if got := fields["summary"]; got != "[project-init/devex] high dependabot alert #12: Prototype pollution in lodash" {
		t.Errorf("summary = %q", got)
	}
	if got := fields["parent"].(map[string]any)["key"]; got != "INIT-858" {
		t.Errorf("parent = %v", got)
	}
	if got := fields["priority"].(map[string]any)["name"]; got != "High" {
		t.Errorf("priority = %v", got)
	}
	if got := fields["labels"].([]string); !slices.Equal(got, []string{"dependabot", "devex-vulnerability", "security"}) {
		t.Errorf("labels = %v", got)
	}
	property := body["properties"].([]map[string]any)[0]
	if property["key"] != propertyKey || property["value"].(stamp).ID != "project-init/devex/dependabot/12" {
		t.Errorf("property = %v", property)
	}
}

func TestIssueBodyWithoutPriority(t *testing.T) {
	body := issueBody(jiraSettings{ProjectKey: "SEC", IssueType: "Bug"}, Alert{Severity: SeverityLow, Source: SourceCodeScanning})
	if _, ok := body["fields"].(map[string]any)["priority"]; ok {
		t.Error("a severity without a configured priority set one")
	}
	if _, ok := body["fields"].(map[string]any)["parent"]; ok {
		t.Error("a ticket got a parent with none configured")
	}
}

func TestTicketSummaryTruncates(t *testing.T) {
	summary := ticketSummary(Alert{Repository: "o/r", Source: SourceCodeScanning, Severity: SeverityLow, Title: strings.Repeat("x", 400)})
	if n := len([]rune(summary)); n != maxSummary {
		t.Errorf("summary is %d runes, want %d", n, maxSummary)
	}
}

func TestTicketDescriptionLinksTheAlert(t *testing.T) {
	description := ticketDescription(Alert{
		Repository: "o/r", Source: SourceCodeScanning, Number: 5, Severity: SeverityHigh,
		URL: "https://github.com/o/r/security/code-scanning/5", Description: "Avoid this.",
	})
	for _, want := range []string{"[code scanning #5](https://github.com/o/r/security/code-scanning/5)", "## Details", "Avoid this."} {
		if !strings.Contains(description, want) {
			t.Errorf("description lacks %q:\n%s", want, description)
		}
	}
}

func TestBrowseURL(t *testing.T) {
	for _, base := range []string{"https://project-init.atlassian.net", "https://project-init.atlassian.net/"} {
		if got := browseURL(base, "INIT-1250"); got != "https://project-init.atlassian.net/jira/browse/INIT-1250" {
			t.Errorf("browseURL(%q) = %q", base, got)
		}
	}
}
