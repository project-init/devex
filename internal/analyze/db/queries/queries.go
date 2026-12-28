// Package queries analyzes database queries with two rules: a query run inside a loop over rows (N+1)
// in Go files, and a sqlc list query with no WHERE or LIMIT in .sql files. It reads the checkout only
// and connects to no database.
//
// It does not run `sqlc vet`. sqlc's public pkg/cli runs in-process with CGO_ENABLED=0 on its own, but
// linking it into devex panics at start-up: it registers "pg_query.proto" in the protobuf registry, which
// pg_query_go/v6 (used by the postgres-migrations analyzer) already registered.
package queries

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Spec describes `devex analyze db queries`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "queries",
		Short: "Analyze database queries (queries run in a loop over rows, unbounded list queries)",
		Run:   analyze,
	}
}

var skipDirs = map[string]bool{".git": true, "vendor": true, "node_modules": true}

func analyze(ctx context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	var goFiles, sqlFiles []string
	err := filepath.WalkDir(scope.Path, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.IsDir() {
			if path != scope.Path && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(scope.Path, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if !scope.Includes(rel) {
			return nil
		}
		switch filepath.Ext(rel) {
		case ".go":
			goFiles = append(goFiles, rel)
		case ".sql":
			sqlFiles = append(sqlFiles, rel)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", scope.Path, err)
	}

	findings := []analyzer.Finding{}
	for _, f := range goFiles {
		found, err := loopQueries(scope, f)
		if err != nil {
			return nil, err
		}
		findings = append(findings, found...)
	}
	for _, f := range sqlFiles {
		found, err := unboundedLists(scope, f)
		if err != nil {
			return nil, err
		}
		findings = append(findings, found...)
	}

	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Issue < b.Issue
	})
	return &analyzer.Report{Summary: fmt.Sprintf("%d finding(s) in database queries.", len(findings)), Findings: findings}, nil
}

// inLines reports whether lines start..end touch a changed range of file; a file without line
// information is wholly in scope.
func inLines(scope analyzer.Scope, file string, start, end int) bool {
	ranges, ok := scope.Lines[file]
	if !scope.Scoped || !ok {
		return true
	}
	for _, r := range ranges {
		if start <= r.End && end >= r.Start {
			return true
		}
	}
	return false
}
