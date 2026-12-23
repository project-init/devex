package tf

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// Names holds the locals and variable defaults of each module directory, so a check can resolve
// var.x and local.x from the same module without evaluating anything else.
type Names struct {
	// vars and locals map a slash directory, relative to the checkout, to name -> expression.
	vars   map[string]map[string]hcl.Expression
	locals map[string]map[string]hcl.Expression
}

// LoadNames reads every `locals` and `variable` block under root, skipping the directories Load skips.
func LoadNames(root string) (*Names, error) {
	n := &Names{vars: map[string]map[string]hcl.Expression{}, locals: map[string]map[string]hcl.Expression{}}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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
		if filepath.Ext(path) != ".tf" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		dir := filepath.ToSlash(filepath.Dir(rel))
		file, _ := hclsyntax.ParseConfig(src, rel, hcl.InitialPos)
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok {
			return nil
		}
		for _, blk := range body.Blocks {
			switch {
			case blk.Type == "variable" && len(blk.Labels) == 1:
				if def := blk.Body.Attributes["default"]; def != nil {
					n.add(n.vars, dir, blk.Labels[0], def.Expr)
				}
			case blk.Type == "locals":
				for name, attr := range blk.Body.Attributes {
					n.add(n.locals, dir, name, attr.Expr)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return n, nil
}

func (n *Names) add(m map[string]map[string]hcl.Expression, dir, name string, expr hcl.Expression) {
	if m[dir] == nil {
		m[dir] = map[string]hcl.Expression{}
	}
	m[dir][name] = expr
}

// Unresolved reports whether a resolved value still holds a reference or an expression Value could not read.
func Unresolved(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.Contains(x, "${")
	case []any:
		for _, item := range x {
			if Unresolved(item) {
				return true
			}
		}
	}
	return false
}

// Resolve reads expr like Value, then replaces var.x and local.x with the variable's default or
// the local's value from the module in dir (a slash directory relative to the checkout). What it
// cannot resolve stays "${...}" text or nil; test it with Unresolved.
func (n *Names) Resolve(dir string, expr hcl.Expression) any {
	return n.resolve(dir, Value(expr), 0)
}

func (n *Names) resolve(dir string, v any, depth int) any {
	switch x := v.(type) {
	case string:
		for _, prefix := range []string{"var.", "local."} {
			if !strings.HasPrefix(x, "${"+prefix) || !strings.HasSuffix(x, "}") {
				continue
			}
			name := strings.TrimSuffix(strings.TrimPrefix(x, "${"+prefix), "}")
			src := n.vars
			if prefix == "local." {
				src = n.locals
			}
			expr, ok := src[dir][name]
			if !ok || depth > 8 || strings.ContainsAny(name, ".[") {
				return x
			}
			return n.resolve(dir, Value(expr), depth+1)
		}
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = n.resolve(dir, item, depth)
		}
		return out
	}
	return v
}

// Dir is the slash directory of a block's file, which names its module.
func (b *Block) Dir() string {
	return filepath.ToSlash(filepath.Dir(b.File))
}
