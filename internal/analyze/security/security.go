// Package security groups the analyzers that look for security problems in a checkout.
package security

import (
	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/security/dependencies"
	"github.com/project-init/devex/internal/analyze/security/secrets"
)

// Spec describes `devex analyze security`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:      "security",
		Short:    "Analyze code for committed secrets and vulnerable dependencies",
		Children: []analyzer.Spec{secrets.Spec(), dependencies.Spec()},
	}
}
