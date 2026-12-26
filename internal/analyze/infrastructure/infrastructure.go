// Package infrastructure groups the analyzers for cloud resources.
package infrastructure

import (
	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/infrastructure/ecs"
	"github.com/project-init/devex/internal/analyze/infrastructure/iam"
	"github.com/project-init/devex/internal/analyze/infrastructure/modules"
	"github.com/project-init/devex/internal/analyze/infrastructure/network"
	"github.com/project-init/devex/internal/analyze/infrastructure/s3"
)

// Spec describes `devex analyze infrastructure`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:      "infrastructure",
		Aliases:  []string{"infra"},
		Short:    "Analyze cloud infrastructure",
		Children: []analyzer.Spec{ecs.Spec(), iam.Spec(), modules.Spec(), network.Spec(), s3.Spec()},
	}
}
