// Package protobuf analyzes a repository's buf setup and the design of its .proto files. It runs no
// buf binary and imports none of buf's packages: it reads buf.yaml, the CI workflows, and the .proto
// sources directly.
package protobuf

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Spec describes `devex analyze api protobuf`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "protobuf",
		Short: "Analyze buf setup (lint level, breaking detection, CI) and message design in .proto files (offline)",
		Run:   analyze,
	}
}

const (
	// maxFields is the most fields a message may hold before it rates medium.
	maxFields = 30
	// maxScalars is the most scalar fields a message with large fields may hold.
	maxScalars = 10
	// nestedWarn and nestedMax bound a oneof or nested message: more than nestedWarn fields rates low
	// and more than nestedMax rates medium.
	nestedWarn = 15
	nestedMax  = 20
)

var bufConfigNames = map[string]bool{
	"buf.yaml": true, "buf.yml": true, "buf.gen.yaml": true, "buf.gen.yml": true,
	"buf.work.yaml": true, "buf.work.yml": true, "buf.lock": true,
}

var (
	lintStep     = regexp.MustCompile(`\bbuf\s+lint\b|bufbuild/buf-lint-action|bufbuild/buf-action`)
	breakingStep = regexp.MustCompile(`\bbuf\s+breaking\b|bufbuild/buf-breaking-action|bufbuild/buf-action`)
)

type files struct {
	protos    []string // every .proto file
	bufConfig []string // every buf configuration file
	bufYAML   []string // buf.yaml and buf.yml files
	workflows []string
}

func analyze(_ context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	fl, err := collect(scope.Path)
	if err != nil {
		return nil, fmt.Errorf("read checkout: %w", err)
	}
	var changed []string
	for _, f := range append(append([]string{}, fl.protos...), fl.bufConfig...) {
		if scope.Includes(f) {
			changed = append(changed, f)
		}
	}
	sort.Strings(changed)
	findings := []analyzer.Finding{}
	if len(changed) == 0 {
		return &analyzer.Report{Summary: "No .proto or buf configuration files in scope.", Findings: findings}, nil
	}
	// The buf setup belongs to the repository, not to a line, so its findings are not limited to
	// changed lines. A finding with no file of its own sits at line 1 of the first changed file.
	setup, err := checkSetup(scope.Path, fl, changed[0])
	if err != nil {
		return nil, err
	}
	findings = append(findings, setup...)

	checked := 0
	for _, p := range fl.protos {
		if !scope.Includes(p) {
			continue
		}
		src, err := os.ReadFile(filepath.Join(scope.Path, filepath.FromSlash(p)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		checked++
		for _, f := range checkProto(p, string(src)) {
			if keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked buf setup and %d .proto files; %d findings", checked, len(findings)),
		Findings: findings,
	}, nil
}

func collect(root string) (files, error) {
	var fl files
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" || n == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		base := path.Base(rel)
		switch {
		case strings.HasSuffix(base, ".proto"):
			fl.protos = append(fl.protos, rel)
		case bufConfigNames[base]:
			fl.bufConfig = append(fl.bufConfig, rel)
			if base == "buf.yaml" || base == "buf.yml" {
				fl.bufYAML = append(fl.bufYAML, rel)
			}
		case strings.HasPrefix(rel, ".github/workflows/") && path.Dir(rel) == ".github/workflows" &&
			(strings.HasSuffix(base, ".yaml") || strings.HasSuffix(base, ".yml")):
			fl.workflows = append(fl.workflows, rel)
		}
		return nil
	})
	return fl, err
}

// keep reports whether a finding overlaps a changed line, when the scope knows them.
func keep(scope analyzer.Scope, f analyzer.Finding) bool {
	if !scope.Scoped {
		return true
	}
	ranges, ok := scope.Lines[f.File]
	if !ok {
		return true
	}
	end := f.EndLine
	if end < f.Line {
		end = f.Line
	}
	for _, r := range ranges {
		if f.Line <= r.End && end >= r.Start {
			return true
		}
	}
	return false
}

// checkSetup checks buf.yaml and the CI workflows. anchor is where a finding without a file of its
// own goes.
func checkSetup(root string, fl files, anchor string) ([]analyzer.Finding, error) {
	var out []analyzer.Finding
	add := func(file string, line int, resource string, sev analyzer.Severity, issue, rec string) {
		out = append(out, analyzer.Finding{
			Resource: resource, File: file, Line: line, Severity: sev, Issue: issue, Recommendation: rec,
		})
	}
	if len(fl.bufYAML) == 0 {
		add(anchor, 1, "buf", analyzer.SeverityMedium, "No buf.yaml found in the repository",
			"Add a buf.yaml (v1 or v2) with lint and breaking configuration.")
	} else {
		// The shallowest buf.yaml is the repository's own.
		sort.SliceStable(fl.bufYAML, func(i, j int) bool {
			return strings.Count(fl.bufYAML[i], "/") < strings.Count(fl.bufYAML[j], "/")
		})
		cfg := fl.bufYAML[0]
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(cfg)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", cfg, err)
		}
		out = append(out, checkBufYAML(cfg, data)...)
	}

	var lint, breaking bool
	for _, w := range fl.workflows {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(w)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", w, err)
		}
		lint = lint || lintStep.Match(data)
		breaking = breaking || breakingStep.Match(data)
	}
	var missing []string
	if !lint {
		missing = append(missing, "buf lint")
	}
	if !breaking {
		missing = append(missing, "buf breaking")
	}
	if len(missing) > 0 {
		add(anchor, 1, "ci", analyzer.SeverityMedium,
			fmt.Sprintf("No CI workflow under .github/workflows runs %s", strings.Join(missing, " and ")),
			"Run buf lint and buf breaking in a workflow on pull requests.")
	}
	return out, nil
}

// optionalRules are the lint rules buf documents as optional: the COMMENTS and UNARY_RPC categories.
var optionalRules = map[string]bool{
	"COMMENTS": true, "UNARY_RPC": true, "RPC_NO_CLIENT_STREAMING": true, "RPC_NO_SERVER_STREAMING": true,
}

func isOptional(rule string) bool {
	rule = strings.ToUpper(rule)
	return optionalRules[rule] || strings.HasPrefix(rule, "COMMENT_")
}

func checkBufYAML(file string, data []byte) []analyzer.Finding {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return []analyzer.Finding{{
			Resource: "buf", File: file, Line: 1, Severity: analyzer.SeverityMedium,
			Issue: "buf.yaml cannot be read as a YAML mapping", Recommendation: "Fix buf.yaml so buf can load it.",
		}}
	}
	top := doc.Content[0]
	// A v2 file configures each module; a v1 file configures the whole directory at the top.
	scopes := []*yaml.Node{top}
	if mods := value(top, "modules"); mods != nil && mods.Kind == yaml.SequenceNode {
		scopes = append(scopes, mods.Content...)
	}
	var out []analyzer.Finding
	breaking := false
	breakingLine := 1
	for _, s := range scopes {
		if s.Kind != yaml.MappingNode {
			continue
		}
		if lint := value(s, "lint"); lint != nil && lint.Kind == yaml.MappingNode {
			if use := value(lint, "use"); use != nil {
				if !hasStandard(use) {
					out = append(out, analyzer.Finding{
						Resource: "buf lint", File: file, Line: key(lint, "use").Line, Severity: analyzer.SeverityMedium,
						Issue:          "buf lint does not use STANDARD (or DEFAULT in v1) or stricter",
						Recommendation: "Set lint.use to STANDARD; add COMMENTS or UNARY_RPC for more.",
					})
				}
			}
			if ex := value(lint, "except"); ex != nil && ex.Kind == yaml.SequenceNode {
				for _, r := range ex.Content {
					if !isOptional(r.Value) {
						out = append(out, analyzer.Finding{
							Resource: "buf lint", File: file, Line: r.Line, Severity: analyzer.SeverityMedium,
							Issue:          fmt.Sprintf("buf lint excepts rule %s, which buf does not document as optional", r.Value),
							Recommendation: "Remove the exception and fix the proto, or ignore the specific files instead.",
						})
					}
				}
			}
		}
		if b := value(s, "breaking"); b != nil {
			breakingLine = key(s, "breaking").Line
			if b.Kind == yaml.MappingNode {
				if u := value(b, "use"); u != nil && len(u.Content) > 0 {
					breaking = true
				}
			}
		}
	}
	if !breaking {
		out = append(out, analyzer.Finding{
			Resource: "buf breaking", File: file, Line: breakingLine, Severity: analyzer.SeverityMedium,
			Issue:          "buf.yaml configures no breaking-change detection",
			Recommendation: "Add a breaking section with use: [FILE] (or WIRE_JSON, WIRE).",
		})
	}
	return out
}

func hasStandard(use *yaml.Node) bool {
	for _, n := range use.Content {
		switch strings.ToUpper(n.Value) {
		case "STANDARD", "DEFAULT":
			return true
		}
	}
	return false
}

// value returns the value node of a mapping's key, or nil.
func value(m *yaml.Node, name string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			return m.Content[i+1]
		}
	}
	return nil
}

func key(m *yaml.Node, name string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			return m.Content[i]
		}
	}
	return m
}
