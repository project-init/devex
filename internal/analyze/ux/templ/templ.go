// Package templ analyzes templ files. It parses each changed .templ file with templ's own parser
// and reports parse errors, markup that bypasses templ's escaping with a parameter's value, and
// components nothing in the repository calls. It reads files only.
package templ

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/a-h/parse"
	templparser "github.com/a-h/templ/parser/v2"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Spec describes `devex analyze ux templ`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "templ",
		Short: "Analyze templ files: parse errors, unescaped parameters (XSS), and unused components",
		Run:   analyze,
	}
}

var skipDirs = map[string]bool{".git": true, "vendor": true, "node_modules": true}

// unsafeWrappers are templ functions that skip escaping or sanitizing their argument.
var unsafeWrappers = map[string]bool{"Raw": true, "SafeURL": true, "SafeScript": true, "SafeCSS": true}

// component is a component declared in a file.
type component struct {
	name string
	line int
}

// fileResult is what one .templ file holds.
type fileResult struct {
	findings   []analyzer.Finding
	components []component
	used       map[string]bool
}

func analyze(ctx context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	var templFiles, goFiles []string
	err := filepath.WalkDir(scope.Path, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.IsDir() {
			if path != scope.Path && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(scope.Path, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case strings.HasSuffix(rel, ".templ"):
			templFiles = append(templFiles, rel)
		case strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_templ.go"):
			goFiles = append(goFiles, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Every file is read for references, so a component used only outside the change is not unused.
	used := map[string]bool{}
	declared := map[string][]component{}
	var findings []analyzer.Finding
	for _, rel := range templFiles {
		res, err := checkFile(scope.Path, rel)
		if err != nil {
			return nil, err
		}
		for name := range res.used {
			used[name] = true
		}
		declared[rel] = res.components
		for _, f := range res.findings {
			if keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	for _, rel := range goFiles {
		src, err := os.ReadFile(filepath.Join(scope.Path, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		for name := range identifiers(string(src)) {
			used[name] = true
		}
	}
	checked := 0
	for _, rel := range templFiles {
		if scope.Includes(rel) {
			checked++
		}
		for _, c := range declared[rel] {
			if used[c.name] {
				continue
			}
			f := analyzer.Finding{
				Resource: c.name, File: rel, Line: c.line, Severity: analyzer.SeverityLow,
				Issue:          "Component " + c.name + " is declared but nothing in the repository calls it",
				Recommendation: "Remove the component, or call it from a template or Go code.",
			}
			if keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	if findings == nil {
		findings = []analyzer.Finding{}
	}
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d templ files; %d findings", checked, len(findings)),
		Findings: findings,
	}, nil
}

// keep reports whether a finding is in scope: its file is, and, when the changed lines are
// known, so is one of its lines.
func keep(scope analyzer.Scope, f analyzer.Finding) bool {
	if !scope.Includes(f.File) {
		return false
	}
	ranges, ok := scope.Lines[f.File]
	if !scope.Scoped || !ok {
		return true
	}
	for _, r := range ranges {
		if f.Line >= r.Start && f.Line <= r.End {
			return true
		}
	}
	return false
}

// checkFile parses one file. It reports its findings only when the file is parsed, and always
// returns the names it references and declares.
func checkFile(root, rel string) (*fileResult, error) {
	res := &fileResult{used: map[string]bool{}}
	src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	tf, err := templparser.ParseString(string(src))
	if err != nil {
		var perr parse.ParseError
		if errors.As(err, &perr) {
			res.findings = append(res.findings, analyzer.Finding{
				Resource: rel, File: rel, Line: perr.Pos.Line + 1, Severity: analyzer.SeverityHigh,
				Issue:          "templ parse error: " + perr.Msg,
				Recommendation: "Fix the syntax; templ generate fails on this file.",
			})
		} else {
			res.findings = append(res.findings, analyzer.Finding{
				Resource: rel, File: rel, Line: 1, Severity: analyzer.SeverityHigh,
				Issue: "templ parse error: " + err.Error(),
			})
		}
		// A partial tree is unreliable; fall back to the text so references still count.
		for name := range identifiers(string(src)) {
			res.used[name] = true
		}
		return res, nil
	}
	for _, node := range tf.Nodes {
		switch n := node.(type) {
		case *templparser.HTMLTemplate:
			name, params, ok := signature(n.Expression.Value)
			if !ok {
				continue
			}
			res.components = append(res.components, component{name, int(n.Expression.Range.From.Line) + 1})
			w := &walker{rel: rel, component: name, tainted: params, res: res}
			w.nodes(n.Children)
		case *templparser.TemplateFileGoExpression:
			addAll(res.used, identifiers(n.Expression.Value))
		}
	}
	return res, nil
}

func addAll(dst, src map[string]bool) {
	for k := range src {
		dst[k] = true
	}
}

// signature parses a component's declaration, such as `Page(title string)` or
// `(c Card) Body(items []string)`, into its name and its parameter and receiver names.
func signature(decl string) (string, map[string]bool, bool) {
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc "+decl+" {}", 0)
	if err != nil || len(file.Decls) != 1 {
		return "", nil, false
	}
	fn, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok {
		return "", nil, false
	}
	params := map[string]bool{}
	add := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, n := range f.Names {
				params[n.Name] = true
			}
		}
	}
	add(fn.Recv)
	add(fn.Type.Params)
	return fn.Name.Name, params, true
}

// identifiers returns the identifiers in Go source or an expression.
func identifiers(src string) map[string]bool {
	out := map[string]bool{}
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, []byte(src), func(token.Position, string) {}, 0)
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok == token.IDENT {
			out[lit] = true
		}
	}
}

// walker walks one component's nodes, tracking which variables hold a parameter's value.
type walker struct {
	rel       string
	component string
	tainted   map[string]bool
	res       *fileResult
}

func (w *walker) nodes(nodes []templparser.Node) {
	for _, n := range nodes {
		w.node(n)
	}
}

func (w *walker) node(n templparser.Node) {
	switch n := n.(type) {
	case *templparser.Element:
		w.attributes(n.Attributes)
		w.nodes(n.Children)
	case *templparser.StringExpression:
		w.expression(n.Expression)
	case *templparser.TemplElementExpression:
		w.expression(n.Expression)
		w.nodes(n.Children)
	case *templparser.CallTemplateExpression:
		w.expression(n.Expression)
	case *templparser.IfExpression:
		w.expression(n.Expression)
		w.nodes(n.Then)
		for _, e := range n.ElseIfs {
			w.expression(e.Expression)
			w.nodes(e.Then)
		}
		w.nodes(n.Else)
	case *templparser.SwitchExpression:
		w.expression(n.Expression)
		for _, c := range n.Cases {
			w.expression(c.Expression)
			w.nodes(c.Children)
		}
	case *templparser.ForExpression:
		w.loop(n)
	case *templparser.ScriptElement, *templparser.RawElement:
		// Script and raw text bodies hold no templ expressions we check.
	case templparser.CompositeNode:
		w.nodes(n.ChildNodes())
	}
}

// loop treats the variables a range clause declares from a parameter as parameters too.
func (w *walker) loop(n *templparser.ForExpression) {
	w.expression(n.Expression)
	added := w.loopVars(n.Expression.Value)
	w.nodes(n.Children)
	for _, name := range added {
		delete(w.tainted, name)
	}
}

func (w *walker) loopVars(clause string) []string {
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc f() { for "+clause+" {} }", 0)
	if err != nil {
		return nil
	}
	var added []string
	ast.Inspect(file, func(node ast.Node) bool {
		r, ok := node.(*ast.RangeStmt)
		if !ok || !w.uses(r.X) {
			return true
		}
		for _, e := range []ast.Expr{r.Key, r.Value} {
			if id, ok := e.(*ast.Ident); ok && id.Name != "_" && !w.tainted[id.Name] {
				w.tainted[id.Name] = true
				added = append(added, id.Name)
			}
		}
		return false
	})
	return added
}

func (w *walker) attributes(attrs []templparser.Attribute) {
	for _, a := range attrs {
		switch a := a.(type) {
		case *templparser.ExpressionAttribute:
			w.expression(a.Expression)
		case *templparser.ConditionalAttribute:
			w.attributes(a.Then)
			w.attributes(a.Else)
		}
	}
}

// expression reports a call to an escaping bypass whose arguments use a parameter.
func (w *walker) expression(e templparser.Expression) {
	addAll(w.res.used, identifiers(e.Value))
	expr, err := parser.ParseExpr(e.Value)
	if err != nil {
		return
	}
	ast.Inspect(expr, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "templ" || !unsafeWrappers[sel.Sel.Name] {
			return true
		}
		for _, arg := range call.Args {
			if w.uses(arg) {
				w.res.findings = append(w.res.findings, analyzer.Finding{
					Resource: w.component, File: w.rel, Line: int(e.Range.From.Line) + 1,
					Severity: analyzer.SeverityHigh,
					Issue: "templ." + sel.Sel.Name + " is fed from a parameter of " + w.component +
						", so its value skips escaping (cross-site scripting)",
					Recommendation: "Render the value with a plain { } expression so templ escapes it, or sanitize it first.",
				})
				return false
			}
		}
		return true
	})
}

// uses reports whether expr mentions a tainted variable.
func (w *walker) uses(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			// Only the operand can be a variable; the selected name is a field or method.
			if w.uses(n.X) {
				found = true
			}
			return false
		case *ast.Ident:
			if w.tainted[n.Name] {
				found = true
			}
		}
		return !found
	})
	return found
}
