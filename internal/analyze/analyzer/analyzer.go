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
	Run      func(ctx context.Context, scope Scope) (*Report, error)
	Children []Spec
}

// LineRange is a run of lines in a file, from Start to End inclusive, counted from 1.
type LineRange struct {
	Start int
	End   int
}

// Scope tells an analyzer what to look at. Analyzers read files under Path only and run offline.
type Scope struct {
	// Path is the checkout's root directory.
	Path string
	// Base is the commit the change is measured from. Empty when no --base was given.
	Base string
	// Scoped is true when --base or --files limited the files. When false, every file is in scope.
	Scoped bool
	// Files are the changed files, as slash paths relative to Path, sorted. Only meaningful when Scoped.
	Files []string
	// Lines holds the added or changed line ranges of each file in Files, when known (--base). A file
	// absent from Lines has no line information, such as one named by --files.
	Lines map[string][]LineRange
}

// Includes reports whether file, a slash path relative to Path, is in scope.
func (s Scope) Includes(file string) bool {
	if !s.Scoped {
		return true
	}
	for _, f := range s.Files {
		if f == file {
			return true
		}
	}
	return false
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
	Resource string `json:"resource"`
	// File, Line, and EndLine locate the finding in source. All are optional; EndLine is omitted when unset.
	File           string   `json:"file,omitempty"`
	Line           int      `json:"line,omitempty"`
	EndLine        int      `json:"end_line,omitempty"`
	Severity       Severity `json:"severity"`
	Issue          string   `json:"issue"`
	Recommendation string   `json:"recommendation,omitempty"`
}
