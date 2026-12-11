package vulnerabilities

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-github/v74/github"
)

func TestGitHubSeverity(t *testing.T) {
	cases := map[string]Severity{
		"critical": SeverityCritical,
		"high":     SeverityHigh,
		"error":    SeverityHigh,
		"medium":   SeverityMedium,
		"moderate": SeverityMedium,
		"warning":  SeverityMedium,
		"low":      SeverityLow,
		"note":     SeverityLow,
		"":         SeverityUnknown,
	}
	for value, want := range cases {
		if got := githubSeverity(value); got != want {
			t.Errorf("githubSeverity(%q) = %s, want %s", value, got, want)
		}
	}
}

func TestFromCodeScanningPrefersSecuritySeverity(t *testing.T) {
	alert := fromCodeScanning("project-init/infrastructure", &github.Alert{
		Number:  github.Ptr(5),
		HTMLURL: github.Ptr("https://github.com/project-init/infrastructure/security/code-scanning/5"),
		Rule: &github.Rule{
			ID:                    github.Ptr("actions/missing-workflow-permissions"),
			Severity:              github.Ptr("warning"),
			SecuritySeverityLevel: github.Ptr("critical"),
			Description:           github.Ptr("Workflow does not contain permissions"),
		},
		Tool: &github.Tool{Name: github.Ptr("CodeQL")},
		MostRecentInstance: &github.MostRecentInstance{
			Location: &github.Location{Path: github.Ptr(".github/workflows/ci.yaml"), StartLine: github.Ptr(12)},
		},
	})
	if alert.Severity != SeverityCritical {
		t.Errorf("severity = %s, want critical", alert.Severity)
	}
	if alert.Where != ".github/workflows/ci.yaml:12" {
		t.Errorf("where = %q", alert.Where)
	}
	if alert.Key() != "project-init/infrastructure/code-scanning/5" {
		t.Errorf("key = %q", alert.Key())
	}
}

func TestFromCodeScanningFallsBackToRuleSeverity(t *testing.T) {
	alert := fromCodeScanning("o/r", &github.Alert{Number: github.Ptr(1), Rule: &github.Rule{Severity: github.Ptr("note")}})
	if alert.Severity != SeverityLow {
		t.Errorf("severity = %s, want low", alert.Severity)
	}
	if alert.Title != "Code scanning alert" {
		t.Errorf("title = %q", alert.Title)
	}
}

func TestFromDependabot(t *testing.T) {
	alert := fromDependabot("o/r", &github.DependabotAlert{
		Number: github.Ptr(12),
		Dependency: &github.Dependency{
			Package:      &github.VulnerabilityPackage{Name: github.Ptr("lodash"), Ecosystem: github.Ptr("npm")},
			ManifestPath: github.Ptr("package-lock.json"),
		},
		SecurityAdvisory: &github.DependabotSecurityAdvisory{
			Summary:  github.Ptr("Prototype pollution in lodash"),
			Severity: github.Ptr("high"),
			GHSAID:   github.Ptr("GHSA-xxxx"),
		},
		SecurityVulnerability: &github.AdvisoryVulnerability{
			Severity:            github.Ptr("moderate"),
			FirstPatchedVersion: &github.FirstPatchedVersion{Identifier: github.Ptr("4.17.21")},
		},
	})
	if alert.Severity != SeverityMedium {
		t.Errorf("severity = %s, want medium from the vulnerability over the advisory", alert.Severity)
	}
	if alert.Where != "lodash (package-lock.json)" {
		t.Errorf("where = %q", alert.Where)
	}
	if !hasFact(alert, "First patched version", "4.17.21") {
		t.Errorf("facts = %v, want the first patched version", alert.Facts)
	}
}

func TestFromSecretScanningNeverCarriesTheSecret(t *testing.T) {
	alert := fromSecretScanning("o/r", &github.SecretScanningAlert{
		Number:                github.Ptr(3),
		Secret:                github.Ptr("ghp_supersecretvalue"),
		SecretTypeDisplayName: github.Ptr("GitHub Personal Access Token"),
	})
	encoded, err := json.Marshal(alert)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "supersecret") || strings.Contains(ticketDescription(alert), "supersecret") {
		t.Fatalf("the secret value leaked into the alert: %s", encoded)
	}
	if alert.Severity != SeverityCritical {
		t.Errorf("severity = %s, want critical", alert.Severity)
	}
}

func TestSortAlerts(t *testing.T) {
	alerts := []Alert{
		{Repository: "b/r", Source: SourceDependabot, Number: 2, Severity: SeverityHigh},
		{Repository: "a/r", Source: SourceDependabot, Number: 9, Severity: SeverityLow},
		{Repository: "b/r", Source: SourceCodeScanning, Number: 7, Severity: SeverityHigh},
		{Repository: "a/r", Source: SourceSecretScanning, Number: 1, Severity: SeverityCritical},
	}
	sortAlerts(alerts)
	var keys []string
	for _, alert := range alerts {
		keys = append(keys, alert.Key())
	}
	want := "a/r/secret-scanning/1 b/r/code-scanning/7 b/r/dependabot/2 a/r/dependabot/9"
	if got := strings.Join(keys, " "); got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
}

func TestAtOrAboveKeepsUnknownSeverity(t *testing.T) {
	alerts := []Alert{{Number: 1, Severity: SeverityLow}, {Number: 2, Severity: SeverityHigh}, {Number: 3}}
	kept := atOrAbove(alerts, SeverityHigh)
	if len(kept) != 2 || kept[0].Number != 2 || kept[1].Number != 3 {
		t.Errorf("kept = %v", kept)
	}
}

func hasFact(alert Alert, name, value string) bool {
	for _, fact := range alert.Facts {
		if fact.Name == name && fact.Value == value {
			return true
		}
	}
	return false
}
