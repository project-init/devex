// Package s3 analyzes S3 buckets.
package s3

import (
	"context"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Spec describes `devex analyze infrastructure s3`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "s3",
		Short: "Analyze S3 buckets",
		Run:   analyze,
	}
}

func analyze(ctx context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	return &analyzer.Report{Summary: "TODO: Implement Me!"}, nil
}
