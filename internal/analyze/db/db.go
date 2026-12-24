// Package db groups the analyzers for databases.
package db

import (
	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/db/postgresmigrations"
)

// Spec describes `devex analyze db`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:      "db",
		Short:    "Analyze databases",
		Children: []analyzer.Spec{postgresmigrations.Spec()},
	}
}
