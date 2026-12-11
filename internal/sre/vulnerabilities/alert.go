package vulnerabilities

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-github/v74/github"
)

// Source is a kind of GitHub security alert.
type Source string

const (
	SourceCodeScanning   Source = "code-scanning"
	SourceDependabot     Source = "dependabot"
	SourceSecretScanning Source = "secret-scanning"
)

// allSources lists every source in the order alerts of equal severity print.
var allSources = []Source{SourceCodeScanning, SourceDependabot, SourceSecretScanning}

// defaultSources are read when neither the config nor --source names any.
var defaultSources = []Source{SourceCodeScanning, SourceDependabot}

// parseSource returns the source value names, or an error listing the valid names.
func parseSource(value string) (Source, error) {
	source := Source(strings.ToLower(strings.TrimSpace(value)))
	if slices.Contains(allSources, source) {
		return source, nil
	}
	return "", fmt.Errorf("unknown source %q: use code-scanning, dependabot, or secret-scanning", value)
}

// Label is the source's name in prose, such as "code scanning".
func (s Source) Label() string {
	return strings.ReplaceAll(string(s), "-", " ")
}

// Severity ranks an alert. Each source's own scale maps onto it, so alerts sort and filter together.
type Severity int

const (
	SeverityUnknown Severity = iota
	SeverityLow
	SeverityMedium
	SeverityHigh
	SeverityCritical
)

var severityNames = map[Severity]string{
	SeverityUnknown:  "unknown",
	SeverityLow:      "low",
	SeverityMedium:   "medium",
	SeverityHigh:     "high",
	SeverityCritical: "critical",
}

func (s Severity) String() string { return severityNames[s] }

func (s Severity) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

// parseSeverity reads a severity name from the config or --min-severity.
func parseSeverity(value string) (Severity, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "low":
		return SeverityLow, nil
	case "medium", "moderate":
		return SeverityMedium, nil
	case "high":
		return SeverityHigh, nil
	case "critical":
		return SeverityCritical, nil
	}
	return SeverityUnknown, fmt.Errorf("unknown severity %q: use low, medium, high, or critical", value)
}

// githubSeverity maps a severity GitHub reports onto Severity. Dependabot says "moderate" where
// code scanning says "medium". Code scanning rules that are not security queries report error,
// warning, or note instead; those map to high, medium, and low.
func githubSeverity(value string) Severity {
	switch strings.ToLower(value) {
	case "critical":
		return SeverityCritical
	case "high", "error":
		return SeverityHigh
	case "medium", "moderate", "warning":
		return SeverityMedium
	case "low", "note":
		return SeverityLow
	}
	return SeverityUnknown
}

// Fact is one labelled detail of an alert, such as its package or file.
type Fact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Alert is one open GitHub security alert, whatever its source.
type Alert struct {
	Repository string    `json:"repository"`
	Source     Source    `json:"source"`
	Number     int       `json:"number"`
	Severity   Severity  `json:"severity"`
	Title      string    `json:"title"`
	Where      string    `json:"where,omitempty"`
	URL        string    `json:"url"`
	CreatedAt  time.Time `json:"createdAt,omitzero"`
	Facts      []Fact    `json:"facts,omitempty"`
	// Description is GitHub's longer account of the problem, such as an advisory's Markdown.
	Description string  `json:"description,omitempty"`
	Ticket      *Ticket `json:"ticket,omitempty"`
}

// Key identifies the alert across runs. Jira tickets carry it to mark which alert they track.
func (a Alert) Key() string {
	return a.Repository + "/" + string(a.Source) + "/" + strconv.Itoa(a.Number)
}

// sortAlerts orders alerts most severe first, then by repository, source, and number.
func sortAlerts(alerts []Alert) {
	slices.SortFunc(alerts, func(a, b Alert) int {
		if a.Severity != b.Severity {
			return int(b.Severity) - int(a.Severity)
		}
		if c := strings.Compare(a.Repository, b.Repository); c != 0 {
			return c
		}
		if a.Source != b.Source {
			return slices.Index(allSources, a.Source) - slices.Index(allSources, b.Source)
		}
		return a.Number - b.Number
	})
}

func fromCodeScanning(repository string, alert *github.Alert) Alert {
	rule := alert.GetRule()
	severity := githubSeverity(rule.GetSecuritySeverityLevel())
	if severity == SeverityUnknown {
		severity = githubSeverity(rule.GetSeverity())
	}
	title := firstNonEmpty(rule.GetDescription(), rule.GetName(), rule.GetID(), "Code scanning alert")
	location := alert.GetMostRecentInstance().GetLocation()
	where := location.GetPath()
	if where != "" && location.GetStartLine() > 0 {
		where += ":" + strconv.Itoa(location.GetStartLine())
	}
	facts := compactFacts(
		Fact{"Tool", alert.GetTool().GetName()},
		Fact{"Rule", rule.GetID()},
		Fact{"Location", where},
		Fact{"Message", alert.GetMostRecentInstance().GetMessage().GetText()},
	)
	return Alert{
		Repository:  repository,
		Source:      SourceCodeScanning,
		Number:      alert.GetNumber(),
		Severity:    severity,
		Title:       title,
		Where:       where,
		URL:         alert.GetHTMLURL(),
		CreatedAt:   alert.GetCreatedAt().Time,
		Facts:       facts,
		Description: rule.GetFullDescription(),
	}
}

func fromDependabot(repository string, alert *github.DependabotAlert) Alert {
	advisory := alert.GetSecurityAdvisory()
	vulnerability := alert.GetSecurityVulnerability()
	severity := githubSeverity(vulnerability.GetSeverity())
	if severity == SeverityUnknown {
		severity = githubSeverity(advisory.GetSeverity())
	}
	dependency := alert.GetDependency()
	pkg := dependency.GetPackage().GetName()
	where := pkg
	if manifest := dependency.GetManifestPath(); manifest != "" {
		where += " (" + manifest + ")"
	}
	facts := compactFacts(
		Fact{"Package", pkg},
		Fact{"Ecosystem", dependency.GetPackage().GetEcosystem()},
		Fact{"Manifest", dependency.GetManifestPath()},
		Fact{"Scope", dependency.GetScope()},
		Fact{"Vulnerable versions", vulnerability.GetVulnerableVersionRange()},
		Fact{"First patched version", vulnerability.GetFirstPatchedVersion().GetIdentifier()},
		Fact{"GHSA", advisory.GetGHSAID()},
		Fact{"CVE", advisory.GetCVEID()},
	)
	return Alert{
		Repository:  repository,
		Source:      SourceDependabot,
		Number:      alert.GetNumber(),
		Severity:    severity,
		Title:       firstNonEmpty(advisory.GetSummary(), advisory.GetGHSAID(), "Dependabot alert"),
		Where:       where,
		URL:         alert.GetHTMLURL(),
		CreatedAt:   alert.GetCreatedAt().Time,
		Facts:       facts,
		Description: advisory.GetDescription(),
	}
}

// fromSecretScanning reads a secret scanning alert. It never reads the alert's Secret, so the
// leaked value stays out of the output and out of Jira. A leaked secret is always critical.
func fromSecretScanning(repository string, alert *github.SecretScanningAlert) Alert {
	secretType := firstNonEmpty(alert.GetSecretTypeDisplayName(), alert.GetSecretType(), "secret")
	publiclyLeaked := ""
	if alert.GetPubliclyLeaked() {
		publiclyLeaked = "yes"
	}
	return Alert{
		Repository: repository,
		Source:     SourceSecretScanning,
		Number:     alert.GetNumber(),
		Severity:   SeverityCritical,
		Title:      "Exposed " + secretType,
		Where:      alert.GetValidity(),
		URL:        alert.GetHTMLURL(),
		CreatedAt:  alert.GetCreatedAt().Time,
		Facts: compactFacts(
			Fact{"Secret type", secretType},
			Fact{"Validity", alert.GetValidity()},
			Fact{"Publicly leaked", publiclyLeaked},
		),
		Description: "Revoke or rotate the secret first, then remove it from the repository. " +
			"Removing it from the code alone does not make it safe: it stays in the git history.",
	}
}

func compactFacts(facts ...Fact) []Fact {
	return slices.DeleteFunc(facts, func(f Fact) bool { return strings.TrimSpace(f.Value) == "" })
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
