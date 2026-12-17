package golang

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// uncheckedError reports a call statement that returns an error and drops it. A deferred or
// goroutine call, an assignment to _, and calls whose error cannot happen or is conventionally
// ignored (fmt printing, writes to a bytes.Buffer, strings.Builder, or hash) are not reported.
var uncheckedError = &analysis.Analyzer{
	Name:     "uncheckederror",
	Doc:      "report calls whose error result is dropped",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runUncheckedError,
}

var errorType = types.Universe.Lookup("error").Type()

// ignoredFuncs are package-level functions whose error is conventionally ignored.
var ignoredFuncs = map[string]bool{
	"fmt.Print":   true,
	"fmt.Printf":  true,
	"fmt.Println": true,
}

// ignoredReceivers are types whose methods never return a non-nil error.
var ignoredReceivers = map[string]bool{
	"bytes.Buffer":    true,
	"strings.Builder": true,
	"hash.Hash":       true,
	"hash.Hash32":     true,
	"hash.Hash64":     true,
}

func runUncheckedError(pass *analysis.Pass) (any, error) {
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	insp.Preorder([]ast.Node{(*ast.ExprStmt)(nil)}, func(n ast.Node) {
		call, ok := n.(*ast.ExprStmt).X.(*ast.CallExpr)
		if !ok || !returnsError(pass.TypesInfo, call) || ignored(pass.TypesInfo, call) {
			return
		}
		pass.Reportf(call.Pos(), "error returned by %s is not checked", callName(call))
	})
	return nil, nil
}

func returnsError(info *types.Info, call *ast.CallExpr) bool {
	switch t := info.TypeOf(call).(type) {
	case *types.Tuple:
		for i := range t.Len() {
			if types.Identical(t.At(i).Type(), errorType) {
				return true
			}
		}
	case nil:
	default:
		return types.Identical(t, errorType)
	}
	return false
}

func ignored(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn, ok := info.Uses[sel.Sel].(*types.Func)
	if !ok {
		return false
	}
	if ignoredFuncs[fn.FullName()] {
		return true
	}
	// fmt.Fprint* is ignored only when it writes to an in-memory writer.
	if fn.Pkg() != nil && fn.Pkg().Path() == "fmt" && len(call.Args) > 0 {
		return ignoredType(info.TypeOf(call.Args[0]))
	}
	return ignoredType(info.TypeOf(sel.X))
}

func ignoredType(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return false
	}
	return ignoredReceivers[named.Obj().Pkg().Path()+"."+named.Obj().Name()]
}

func callName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok {
			return x.Name + "." + f.Sel.Name
		}
		return f.Sel.Name
	}
	return "call"
}
