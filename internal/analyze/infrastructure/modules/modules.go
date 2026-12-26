// Package modules analyzes Terraform and OpenTofu module hygiene: the tflint setup, module source
// pins, variable declarations, and changed variable defaults. It runs no tflint binary.
package modules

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

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/infrastructure/tf"
)

// Spec describes `devex analyze infrastructure terraform-modules`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "terraform-modules",
		Short: "Analyze Terraform module hygiene: tflint setup, source pins, variables, and changed defaults",
		Run:   analyze,
	}
}

// block is a module or variable block of a .tf file.
type block struct {
	File    string
	Dir     string
	Name    string
	Line    int
	EndLine int
	Block   *hclsyntax.Block
}

func (b *block) attr(name string) *hclsyntax.Attribute { return b.Block.Body.Attributes[name] }

var registrySource = regexp.MustCompile(`^([A-Za-z0-9.-]+/)?[A-Za-z0-9_-]+/[A-Za-z0-9_-]+/[A-Za-z0-9_-]+(//.*)?$`)

func analyze(_ context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	files, modules, variables, err := load(scope.Path)
	if err != nil {
		return nil, fmt.Errorf("read terraform files: %w", err)
	}
	findings := []analyzer.Finding{}
	checked := 0
	for _, f := range files {
		if scope.Includes(f) {
			checked++
			findings = append(findings, checkSetup(scope.Path, f)...)
		}
	}
	for _, m := range modules {
		for _, f := range checkSource(m) {
			if tf.Keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	for _, v := range variables {
		for _, f := range checkVariable(v) {
			if tf.Keep(scope, f) {
				findings = append(findings, f)
			}
		}
		if f, ok := checkDefault(scope, v, modules); ok {
			findings = append(findings, f)
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		return findings[i].Line < findings[j].Line
	})
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d Terraform files; %d findings", checked, len(findings)),
		Findings: findings,
	}, nil
}

// load parses every .tf file under root and returns the file names, module blocks, and variable blocks.
func load(root string) ([]string, []*block, []*block, error) {
	var files []string
	var modules, variables []*block
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".terraform", ".git", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(p) != ".tf" {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		files = append(files, rel)
		file, _ := hclsyntax.ParseConfig(src, rel, hcl.InitialPos)
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok {
			return nil
		}
		for _, blk := range body.Blocks {
			if (blk.Type != "module" && blk.Type != "variable") || len(blk.Labels) != 1 {
				continue
			}
			b := &block{
				File: rel, Dir: path.Dir(rel), Name: blk.Labels[0],
				Line: blk.TypeRange.Start.Line, EndLine: blk.CloseBraceRange.End.Line, Block: blk,
			}
			if blk.Type == "module" {
				modules = append(modules, b)
			} else {
				variables = append(variables, b)
			}
		}
		return nil
	})
	sort.Strings(files)
	return files, modules, variables, err
}

// checkSetup checks the tflint setup for a changed file. Every finding is at the file's line 1.
func checkSetup(root, file string) []analyzer.Finding {
	var out []analyzer.Finding
	add := func(issue, rec string) {
		out = append(out, analyzer.Finding{
			Resource: "tflint", File: file, Line: 1, Severity: analyzer.SeverityMedium,
			Issue: issue, Recommendation: rec,
		})
	}
	src, err := os.ReadFile(filepath.Join(root, ".tflint.hcl"))
	if err != nil {
		add("The repository has no .tflint.hcl", "Add a .tflint.hcl that enables the aws plugin.")
	} else if !awsPluginEnabled(src) {
		add(".tflint.hcl does not enable the aws plugin", `Add plugin "aws" { enabled = true } to .tflint.hcl.`)
	}
	if !workflowRunsTflint(root) {
		add("No CI workflow runs tflint", "Add a step that runs tflint to a workflow under .github/workflows.")
	}
	return out
}

func awsPluginEnabled(src []byte) bool {
	file, _ := hclsyntax.ParseConfig(src, ".tflint.hcl", hcl.InitialPos)
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return false
	}
	for _, blk := range body.Blocks {
		if blk.Type != "plugin" || len(blk.Labels) != 1 || blk.Labels[0] != "aws" {
			continue
		}
		if a := blk.Body.Attributes["enabled"]; a != nil {
			if v, ok := tf.Value(a.Expr).(bool); ok && v {
				return true
			}
		}
	}
	return false
}

func workflowRunsTflint(root string) bool {
	dir := filepath.Join(root, ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.IsDir() || (ext != ".yaml" && ext != ".yml") {
			continue
		}
		if src, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && strings.Contains(string(src), "tflint") {
			return true
		}
	}
	return false
}

// checkSource flags a registry or git module source with no version or ref pin. Local paths are exempt.
func checkSource(m *block) []analyzer.Finding {
	a := m.attr("source")
	if a == nil {
		return nil
	}
	src, _ := tf.Value(a.Expr).(string)
	line, end := tf.Span(a.SrcRange)
	switch {
	case src == "" || strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../") || strings.HasPrefix(src, "/"):
		return nil
	case isGit(src):
		if !strings.Contains(src, "?ref=") && !strings.Contains(src, "&ref=") {
			return []analyzer.Finding{{
				Resource: "module." + m.Name, File: m.File, Line: line, EndLine: end, Severity: analyzer.SeverityHigh,
				Issue:          "Module source is a git repository with no ref pin: " + src,
				Recommendation: "Pin the source to a tag or commit with ?ref=.",
			}}
		}
	case registrySource.MatchString(src):
		if m.attr("version") == nil {
			return []analyzer.Finding{{
				Resource: "module." + m.Name, File: m.File, Line: line, EndLine: end, Severity: analyzer.SeverityHigh,
				Issue:          "Module source is from a registry with no version: " + src,
				Recommendation: "Set version to an exact release.",
			}}
		}
	}
	return nil
}

func isGit(src string) bool {
	for _, p := range []string{"git::", "git@", "github.com/", "bitbucket.org/", "ssh://git@"} {
		if strings.HasPrefix(src, p) {
			return true
		}
	}
	return false
}

// checkVariable flags a variable without a type or a description.
func checkVariable(v *block) []analyzer.Finding {
	var missing []string
	if v.attr("type") == nil {
		missing = append(missing, "type")
	}
	if v.attr("description") == nil {
		missing = append(missing, "description")
	}
	if len(missing) == 0 {
		return nil
	}
	return []analyzer.Finding{{
		Resource: "variable." + v.Name, File: v.File, Line: v.Line, EndLine: v.EndLine, Severity: analyzer.SeverityLow,
		Issue:          "Variable has no " + strings.Join(missing, " and no "),
		Recommendation: "Declare the variable's type and describe it.",
	}}
}

// checkDefault flags a variable whose default changed in a module that other modules call without
// setting it. A change is any changed line of the default attribute, so it needs line information.
func checkDefault(scope analyzer.Scope, v *block, modules []*block) (analyzer.Finding, bool) {
	a := v.attr("default")
	if a == nil || !scope.Scoped || scope.Lines[v.File] == nil {
		return analyzer.Finding{}, false
	}
	line, end := tf.Span(a.SrcRange)
	f := analyzer.Finding{
		Resource: "variable." + v.Name, File: v.File, Line: line, EndLine: end, Severity: analyzer.SeverityMedium,
	}
	if !tf.Keep(scope, f) {
		return analyzer.Finding{}, false
	}
	var callers []string
	for _, m := range modules {
		sa := m.attr("source")
		if sa == nil {
			continue
		}
		src, _ := tf.Value(sa.Expr).(string)
		if !strings.HasPrefix(src, "./") && !strings.HasPrefix(src, "../") {
			continue
		}
		if path.Join(m.Dir, src) != v.Dir || m.attr(v.Name) != nil {
			continue
		}
		callers = append(callers, fmt.Sprintf("module.%s (%s:%d)", m.Name, m.File, m.Line))
	}
	if len(callers) == 0 {
		return analyzer.Finding{}, false
	}
	f.Issue = fmt.Sprintf("Default of variable %q changed, and callers do not set it: %s", v.Name, strings.Join(callers, ", "))
	f.Recommendation = "Check each caller still gets the value it expects, or set the argument explicitly."
	return f, true
}
