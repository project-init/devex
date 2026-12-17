// Package correctness groups the analyzers that look for code that is wrong rather than code that
// is merely unstyled.
package correctness

import (
	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/correctness/golang"
)

// Spec describes `devex analyze correctness`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:      "correctness",
		Short:    "Analyze code for correctness",
		Children: []analyzer.Spec{golang.Spec()},
	}
}
