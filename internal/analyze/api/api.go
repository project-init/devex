// Package api groups the analyzers that check how a service exposes its API.
package api

import (
	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/api/connect"
	"github.com/project-init/devex/internal/analyze/api/protobuf"
)

// Spec describes `devex analyze api`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:      "api",
		Short:    "Analyze API handlers and definitions",
		Children: []analyzer.Spec{connect.Spec(), protobuf.Spec()},
	}
}
