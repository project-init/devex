// Package ux groups the analyzers for user-facing code.
package ux

import (
	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/ux/accessibility"
	"github.com/project-init/devex/internal/analyze/ux/htmx"
	"github.com/project-init/devex/internal/analyze/ux/templ"
)

// Spec describes `devex analyze ux`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:      "ux",
		Short:    "Analyze user-facing code",
		Children: []analyzer.Spec{accessibility.Spec(), htmx.Spec(), templ.Spec()},
	}
}
