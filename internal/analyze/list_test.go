package analyze

import (
	"context"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

func TestListDescribesTreeWithoutRunning(t *testing.T) {
	boom := func(context.Context, analyzer.Scope) (*analyzer.Report, error) {
		t.Fatal("list ran an analyzer")
		return nil, nil
	}
	got := list([]analyzer.Spec{{
		Use: "infrastructure", Aliases: []string{"infra"},
		Children: []analyzer.Spec{{Use: "s3 [x]", Run: boom}},
	}})
	root := got.Analyzers[0]
	if root.Kind != "group" || root.Aliases[0] != "infra" || len(root.Children) != 1 {
		t.Fatalf("root = %+v", root)
	}
	if leaf := root.Children[0]; leaf.Path != "infrastructure s3" || leaf.Kind != "analyzer" || leaf.Aliases == nil {
		t.Fatalf("leaf = %+v", leaf)
	}
}

func TestListIncludesRegisteredAnalyzers(t *testing.T) {
	got := list(analyzers())
	if len(got.Analyzers) == 0 {
		t.Fatal("no analyzers listed")
	}
}
