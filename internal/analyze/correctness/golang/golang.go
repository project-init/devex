// Package golang analyzes Go code for correctness with the analysis passes that ship with the Go
// tools: the checks `go vet` runs, plus nilness and a check for dropped errors. It reads the
// checkout and its module cache or vendor directory only, and never fetches anything.
package golang

import (
	"context"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/analysis/passes/appends"
	"golang.org/x/tools/go/analysis/passes/assign"
	"golang.org/x/tools/go/analysis/passes/atomic"
	"golang.org/x/tools/go/analysis/passes/bools"
	"golang.org/x/tools/go/analysis/passes/copylock"
	"golang.org/x/tools/go/analysis/passes/defers"
	"golang.org/x/tools/go/analysis/passes/errorsas"
	"golang.org/x/tools/go/analysis/passes/httpresponse"
	"golang.org/x/tools/go/analysis/passes/ifaceassert"
	"golang.org/x/tools/go/analysis/passes/loopclosure"
	"golang.org/x/tools/go/analysis/passes/lostcancel"
	"golang.org/x/tools/go/analysis/passes/nilfunc"
	"golang.org/x/tools/go/analysis/passes/nilness"
	"golang.org/x/tools/go/analysis/passes/printf"
	"golang.org/x/tools/go/analysis/passes/shift"
	"golang.org/x/tools/go/analysis/passes/sigchanyzer"
	"golang.org/x/tools/go/analysis/passes/stdmethods"
	"golang.org/x/tools/go/analysis/passes/stringintconv"
	"golang.org/x/tools/go/analysis/passes/structtag"
	"golang.org/x/tools/go/analysis/passes/testinggoroutine"
	"golang.org/x/tools/go/analysis/passes/tests"
	"golang.org/x/tools/go/analysis/passes/unreachable"
	"golang.org/x/tools/go/analysis/passes/unsafeptr"
	"golang.org/x/tools/go/analysis/passes/unusedresult"
	"golang.org/x/tools/go/analysis/passes/waitgroup"
	"golang.org/x/tools/go/packages"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Spec describes `devex analyze correctness go`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "go",
		Short: "Analyze Go code for correctness (vet checks, unchecked errors, nil and concurrency hazards)",
		Run:   analyze,
	}
}

// severities ranks each analyzer's findings. A check that finds a bug that fails at run time is
// high; one that finds a likely mistake is medium; one that finds a misuse with little effect is low.
var severities = map[string]analyzer.Severity{
	"nilness":          analyzer.SeverityHigh,
	"copylocks":        analyzer.SeverityHigh,
	"loopclosure":      analyzer.SeverityHigh,
	"lostcancel":       analyzer.SeverityHigh,
	"atomic":           analyzer.SeverityHigh,
	"unsafeptr":        analyzer.SeverityHigh,
	"waitgroup":        analyzer.SeverityHigh,
	"testinggoroutine": analyzer.SeverityHigh,
	"sigchanyzer":      analyzer.SeverityHigh,
	"httpresponse":     analyzer.SeverityHigh,
	"printf":           analyzer.SeverityMedium,
	"uncheckederror":   analyzer.SeverityMedium,
	"unusedresult":     analyzer.SeverityMedium,
	"errorsas":         analyzer.SeverityMedium,
	"ifaceassert":      analyzer.SeverityMedium,
	"nilfunc":          analyzer.SeverityMedium,
	"shift":            analyzer.SeverityMedium,
	"stringintconv":    analyzer.SeverityMedium,
	"appends":          analyzer.SeverityMedium,
	"assign":           analyzer.SeverityMedium,
	"bools":            analyzer.SeverityMedium,
	"defers":           analyzer.SeverityMedium,
	"stdmethods":       analyzer.SeverityLow,
	"structtag":        analyzer.SeverityLow,
	"tests":            analyzer.SeverityLow,
	"unreachable":      analyzer.SeverityLow,
}

var recommendations = map[string]string{
	"nilness":        "Check for nil before the value is used, or remove the impossible branch.",
	"copylocks":      "Pass the value containing the lock by pointer instead of copying it.",
	"loopclosure":    "Copy the loop variable into a new variable before the closure uses it.",
	"lostcancel":     "Call the cancel function on every path, usually with defer.",
	"uncheckederror": "Handle the returned error, or assign it to _ with a comment saying why it is safe to drop.",
}

func suite() []*analysis.Analyzer {
	return []*analysis.Analyzer{
		appends.Analyzer, assign.Analyzer, atomic.Analyzer, bools.Analyzer, copylock.Analyzer,
		defers.Analyzer, errorsas.Analyzer, httpresponse.Analyzer, ifaceassert.Analyzer,
		loopclosure.Analyzer, lostcancel.Analyzer, nilfunc.Analyzer, nilness.Analyzer,
		printf.Analyzer, shift.Analyzer, sigchanyzer.Analyzer, stdmethods.Analyzer,
		stringintconv.Analyzer, structtag.Analyzer, testinggoroutine.Analyzer, tests.Analyzer,
		unreachable.Analyzer, unsafeptr.Analyzer, unusedresult.Analyzer, waitgroup.Analyzer,
		uncheckedError,
	}
}

const loadMode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
	packages.NeedDeps | packages.NeedTypes | packages.NeedTypesSizes | packages.NeedSyntax | packages.NeedTypesInfo |
	packages.NeedModule

func analyze(ctx context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	patterns := patternsFor(scope)
	if len(patterns) == 0 {
		return &analyzer.Report{Summary: "No Go files in scope."}, nil
	}
	cfg := &packages.Config{
		Mode:    loadMode,
		Context: ctx,
		Dir:     scope.Path,
		Tests:   true,
		// Never fetch: go uses vendor/ when it exists and the module cache otherwise, read-only, and the
		// toolchain is the local one.
		Env: append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local", "GOWORK=off"),
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("load Go packages: %w", err)
	}
	if err := loadErrors(pkgs); err != nil {
		return nil, err
	}

	graph, err := checker.Analyze(suite(), pkgs, nil)
	if err != nil {
		return nil, fmt.Errorf("analyze Go packages: %w", err)
	}

	var findings []analyzer.Finding
	seen := map[analyzer.Finding]bool{}
	for _, root := range graph.Roots {
		if root.Err != nil {
			return nil, fmt.Errorf("%s on %s: %w", root.Analyzer.Name, root.Package.PkgPath, root.Err)
		}
		generated := generatedFiles(root.Package)
		for _, d := range root.Diagnostics {
			pos := root.Package.Fset.Position(d.Pos)
			end := root.Package.Fset.Position(d.End)
			rel, err := filepath.Rel(scope.Path, pos.Filename)
			if err != nil {
				continue
			}
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, "../") || generated[pos.Filename] || !scope.Includes(rel) {
				continue
			}
			endLine := 0
			if end.IsValid() && end.Filename == pos.Filename && end.Line > pos.Line {
				endLine = end.Line
			}
			if !inLines(scope, rel, pos.Line, max(endLine, pos.Line)) {
				continue
			}
			f := analyzer.Finding{
				Resource:       root.Package.PkgPath,
				File:           rel,
				Line:           pos.Line,
				EndLine:        endLine,
				Severity:       severityOf(root.Analyzer.Name),
				Issue:          fmt.Sprintf("%s: %s", root.Analyzer.Name, d.Message),
				Recommendation: recommendations[root.Analyzer.Name],
			}
			if !seen[f] {
				seen[f] = true
				findings = append(findings, f)
			}
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Issue < b.Issue
	})
	return &analyzer.Report{Summary: fmt.Sprintf("%d finding(s) in Go code.", len(findings)), Findings: findings}, nil
}

func severityOf(name string) analyzer.Severity {
	if s, ok := severities[name]; ok {
		return s
	}
	return analyzer.SeverityLow
}

// patternsFor names the packages to load: those holding an in-scope .go file, or everything.
func patternsFor(scope analyzer.Scope) []string {
	if !scope.Scoped {
		return []string{"./..."}
	}
	dirs := map[string]bool{}
	for _, f := range scope.Files {
		if !strings.HasSuffix(f, ".go") || strings.Contains(f, "testdata/") || strings.HasPrefix(f, "vendor/") {
			continue
		}
		if _, err := os.Stat(filepath.Join(scope.Path, filepath.FromSlash(f))); err != nil {
			continue // deleted in the change
		}
		dir := filepath.ToSlash(filepath.Dir(f))
		if dir == "." {
			dirs["."] = true
		} else {
			dirs["./"+dir] = true
		}
	}
	out := make([]string, 0, len(dirs))
	for d := range dirs {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func loadErrors(pkgs []*packages.Package) error {
	var msgs []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			msgs = append(msgs, e.Error())
		}
	})
	if len(msgs) == 0 {
		return nil
	}
	sort.Strings(msgs)
	if len(msgs) > 5 {
		msgs = append(msgs[:5], fmt.Sprintf("... and %d more", len(msgs)-5))
	}
	return fmt.Errorf("go packages did not load (dependencies must be vendored or in the module cache; nothing is fetched):\n%s",
		strings.Join(msgs, "\n"))
}

func generatedFiles(p *packages.Package) map[string]bool {
	out := map[string]bool{}
	for _, f := range p.Syntax {
		if ast.IsGenerated(f) {
			out[p.Fset.Position(f.Pos()).Filename] = true
		}
	}
	return out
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
