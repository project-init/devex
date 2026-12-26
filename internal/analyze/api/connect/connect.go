// Package connect analyzes Go implementations of generated Connect service handlers. It type
// checks the checkout and its module cache or vendor directory only, and never fetches anything.
package connect

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

const connectPkg = "connectrpc.com/connect"

// Spec describes `devex analyze api connect`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "connect",
		Short: "Analyze Connect handlers (error codes, request-context goroutines, missing interceptors) in Go code (offline)",
		Run:   analyze,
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

	var findings []analyzer.Finding
	seen := map[analyzer.Finding]bool{}
	for _, pkg := range pkgs {
		c := &checker{pkg: pkg, scope: scope, generated: generatedFiles(pkg)}
		for _, f := range c.run() {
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
	return &analyzer.Report{Summary: fmt.Sprintf("%d finding(s) in Connect handlers.", len(findings)), Findings: findings}, nil
}

type checker struct {
	pkg       *packages.Package
	scope     analyzer.Scope
	generated map[string]bool
}

func (c *checker) run() []analyzer.Finding {
	ifaces := c.handlerInterfaces()
	var out []analyzer.Finding
	for _, file := range c.pkg.Syntax {
		if c.generated[c.pkg.Fset.Position(file.Pos()).Filename] {
			continue
		}
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if ok && fd.Body != nil && fd.Recv != nil && c.isHandlerMethod(fd, ifaces) {
				out = append(out, c.checkErrors(fd)...)
				out = append(out, c.checkGoroutines(fd)...)
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && c.missingInterceptor(call) {
				f := c.finding(call.Pos(), call.End(), analyzer.SeverityLow,
					"generated Connect handler is created without an interceptor in its handler options",
					"Pass connect.WithInterceptors with an auth interceptor so the service does not serve unauthenticated requests.")
				if f.File != "" {
					out = append(out, f)
				}
			}
			return true
		})
	}
	return out
}

// finding builds a finding at pos, or a zero Finding when the lines are outside the scope.
func (c *checker) finding(pos, end token.Pos, sev analyzer.Severity, issue, rec string) analyzer.Finding {
	p := c.pkg.Fset.Position(pos)
	e := c.pkg.Fset.Position(end)
	rel, err := filepath.Rel(c.scope.Path, p.Filename)
	if err != nil {
		return analyzer.Finding{}
	}
	rel = filepath.ToSlash(rel)
	endLine := 0
	if e.IsValid() && e.Filename == p.Filename && e.Line > p.Line {
		endLine = e.Line
	}
	if strings.HasPrefix(rel, "../") || !c.scope.Includes(rel) || !inLines(c.scope, rel, p.Line, max(endLine, p.Line)) {
		return analyzer.Finding{}
	}
	return analyzer.Finding{
		Resource: c.pkg.PkgPath, File: rel, Line: p.Line, EndLine: endLine,
		Severity: sev, Issue: issue, Recommendation: rec,
	}
}

// handlerInterfaces returns the service handler interfaces that generated New<Service>Handler
// constructors in the package or its direct imports take.
func (c *checker) handlerInterfaces() []*types.Interface {
	var out []*types.Interface
	collect := func(p *types.Package) {
		if p == nil {
			return
		}
		for _, name := range p.Scope().Names() {
			if fn, ok := p.Scope().Lookup(name).(*types.Func); ok && isConstructor(fn) {
				if iface, ok := fn.Type().(*types.Signature).Params().At(0).Type().Underlying().(*types.Interface); ok {
					out = append(out, iface)
				}
			}
		}
	}
	collect(c.pkg.Types)
	for _, imp := range c.pkg.Imports {
		collect(imp.Types)
	}
	return out
}

// isConstructor reports whether fn has the shape protoc-gen-connect-go gives New<Service>Handler:
// func(svc Interface, opts ...connect.HandlerOption) (string, http.Handler).
func isConstructor(fn *types.Func) bool {
	if !strings.HasPrefix(fn.Name(), "New") || !strings.HasSuffix(fn.Name(), "Handler") {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Params().Len() != 2 || !sig.Variadic() || sig.Results().Len() != 2 {
		return false
	}
	if _, ok := sig.Params().At(0).Type().Underlying().(*types.Interface); !ok {
		return false
	}
	opts, ok := sig.Params().At(1).Type().(*types.Slice)
	if !ok || !isConnectNamed(opts.Elem(), "HandlerOption") {
		return false
	}
	b, ok := sig.Results().At(0).Type().(*types.Basic)
	return ok && b.Kind() == types.String
}

func isConnectNamed(t types.Type, name string) bool {
	named, ok := t.(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == connectPkg && named.Obj().Name() == name
}

func isConnectError(t types.Type) bool {
	p, ok := t.(*types.Pointer)
	return ok && isConnectNamed(p.Elem(), "Error")
}

func (c *checker) isHandlerMethod(fd *ast.FuncDecl, ifaces []*types.Interface) bool {
	obj, ok := c.pkg.TypesInfo.Defs[fd.Name].(*types.Func)
	if !ok {
		return false
	}
	recv := obj.Type().(*types.Signature).Recv()
	if recv == nil {
		return false
	}
	t := recv.Type()
	if _, ok := t.(*types.Pointer); !ok {
		t = types.NewPointer(t)
	}
	for _, iface := range ifaces {
		if !types.Implements(t, iface) {
			continue
		}
		for i := range iface.NumMethods() {
			if iface.Method(i).Name() == fd.Name.Name {
				return true
			}
		}
	}
	return false
}

// checkErrors reports a returned error that is not a *connect.Error: the client sees Unknown.
func (c *checker) checkErrors(fd *ast.FuncDecl) []analyzer.Finding {
	var out []analyzer.Finding
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false // its returns are not the handler's
		case *ast.ReturnStmt:
			if len(n.Results) == 0 {
				return true
			}
			last := n.Results[len(n.Results)-1]
			t := c.pkg.TypesInfo.TypeOf(last)
			if tup, ok := t.(*types.Tuple); ok && len(n.Results) == 1 && tup.Len() > 0 {
				t = tup.At(tup.Len() - 1).Type()
			}
			if t == nil || isNil(c.pkg.TypesInfo, last) || !isErrorImpl(t) || isConnectError(t) {
				return true
			}
			f := c.finding(n.Pos(), n.End(), analyzer.SeverityMedium,
				fmt.Sprintf("handler %s returns an error that is not a *connect.Error, so the client sees Unknown", fd.Name.Name),
				"Return connect.NewError with a code, wrapping the cause.")
			if f.File != "" {
				out = append(out, f)
			}
		}
		return true
	})
	return out
}

var errorType = types.Universe.Lookup("error").Type()

// isErrorImpl reports whether t is a concrete type that implements error.
func isErrorImpl(t types.Type) bool {
	return types.Implements(t, errorType.Underlying().(*types.Interface))
}

func isNil(info *types.Info, e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	_, isNil := info.Uses[id].(*types.Nil)
	return isNil
}

// checkGoroutines reports a goroutine that uses the request context, which Connect cancels when
// the handler returns.
func (c *checker) checkGoroutines(fd *ast.FuncDecl) []analyzer.Finding {
	ctxObjs := map[types.Object]bool{}
	if fd.Type.Params != nil {
		for _, field := range fd.Type.Params.List {
			for _, name := range field.Names {
				if obj := c.pkg.TypesInfo.Defs[name]; obj != nil && isContext(obj.Type()) {
					ctxObjs[obj] = true
				}
			}
		}
	}
	if len(ctxObjs) == 0 {
		return nil
	}
	var out []analyzer.Finding
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		g, ok := n.(*ast.GoStmt)
		if !ok {
			return true
		}
		used := false
		ast.Inspect(g.Call, func(m ast.Node) bool {
			if call, ok := m.(*ast.CallExpr); ok && c.isWithoutCancel(call) {
				return false
			}
			if id, ok := m.(*ast.Ident); ok && ctxObjs[c.pkg.TypesInfo.Uses[id]] {
				used = true
			}
			return !used
		})
		if used {
			f := c.finding(g.Pos(), g.End(), analyzer.SeverityMedium,
				fmt.Sprintf("handler %s starts a goroutine with the request context, which is canceled when the handler returns", fd.Name.Name),
				"Pass context.WithoutCancel(ctx) or a context owned by the server to the goroutine.")
			if f.File != "" {
				out = append(out, f)
			}
		}
		return true
	})
	return out
}

func isContext(t types.Type) bool {
	named, ok := t.(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "context" && named.Obj().Name() == "Context"
}

func (c *checker) isWithoutCancel(call *ast.CallExpr) bool {
	if fn := c.calledFunc(call); fn != nil {
		return fn.Pkg() != nil && fn.Pkg().Path() == "context" && fn.Name() == "WithoutCancel"
	}
	return false
}

func (c *checker) calledFunc(call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch f := call.Fun.(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return nil
	}
	fn, _ := c.pkg.TypesInfo.Uses[id].(*types.Func)
	return fn
}

// missingInterceptor reports a call to a generated handler constructor whose options hold no
// interceptor. Options that are not plain connect calls, such as a spread slice, are given the
// benefit of the doubt.
func (c *checker) missingInterceptor(call *ast.CallExpr) bool {
	fn := c.calledFunc(call)
	if fn == nil || !isConstructor(fn) || call.Ellipsis.IsValid() {
		return false
	}
	for _, arg := range call.Args[1:] {
		opt, ok := arg.(*ast.CallExpr)
		if !ok {
			return false
		}
		of := c.calledFunc(opt)
		if of == nil || of.Pkg() == nil || of.Pkg().Path() != connectPkg || of.Name() == "WithInterceptors" {
			return false
		}
	}
	return true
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
