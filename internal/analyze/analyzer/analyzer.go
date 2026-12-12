// Package analyzer holds what every devex analyzer returns. An analyzer only gathers data into a
// Report; devex analyze builds its command and renders the Report in the requested format.
package analyzer

import "context"

// Spec describes one command under devex analyze: a leaf analyzer when Run is set, otherwise a
// group of Children.
type Spec struct {
	Use      string
	Aliases  []string
	Short    string
	Run      func(ctx context.Context) (*Report, error)
	Children []Spec
}

// Report is the result of one analyzer run.
type Report struct {
	// Analyzer is the command that produced the report. devex analyze sets it.
	Analyzer string    `json:"analyzer"`
	Summary  string    `json:"summary"`
	Findings []Finding `json:"findings"`
}

// Severity ranks a finding.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// Finding is one issue an analyzer found in a resource.
type Finding struct {
	Resource       string   `json:"resource"`
	Severity       Severity `json:"severity"`
	Issue          string   `json:"issue"`
	Recommendation string   `json:"recommendation,omitempty"`
}
