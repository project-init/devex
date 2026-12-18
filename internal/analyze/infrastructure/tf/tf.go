// Package tf reads Terraform and OpenTofu files for the infrastructure analyzers. It parses
// the files with HCL and nothing else: no providers, no modules, no network. Values it cannot
// know, such as references, come back as "${address}" text so a check can still match on them.
package tf

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Block is a resource or data block in a .tf file.
type Block struct {
	// Kind is "resource" or "data".
	Kind string
	Type string
	Name string
	// File is the slash path of the file relative to the checkout.
	File string
	// Line and EndLine are the first and last line of the block.
	Line    int
	EndLine int
	Block   *hclsyntax.Block
}

// Address is the block's Terraform address, such as aws_s3_bucket.logs.
func (b *Block) Address() string {
	if b.Kind == "data" {
		return "data." + b.Type + "." + b.Name
	}
	return b.Type + "." + b.Name
}

// Attr returns the block's attribute called name, or nil.
func (b *Block) Attr(name string) *hclsyntax.Attribute {
	return b.Block.Body.Attributes[name]
}

// Blocks returns the block's nested blocks of the given type.
func (b *Block) Blocks(typ string) []*hclsyntax.Block {
	var out []*hclsyntax.Block
	for _, nested := range b.Block.Body.Blocks {
		if nested.Type == typ {
			out = append(out, nested)
		}
	}
	return out
}

// Load parses every .tf file under root, skipping .terraform, .git, and node_modules, and returns
// its resource and data blocks sorted by file and line. A file that does not parse contributes
// whatever HCL recovered from it.
func Load(root string) ([]*Block, error) {
	var blocks []*Block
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
		file, _ := hclsyntax.ParseConfig(src, rel, hcl.InitialPos)
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok {
			return nil
		}
		for _, blk := range body.Blocks {
			if (blk.Type != "resource" && blk.Type != "data") || len(blk.Labels) != 2 {
				continue
			}
			blocks = append(blocks, &Block{
				Kind: blk.Type, Type: blk.Labels[0], Name: blk.Labels[1], File: rel,
				Line: blk.TypeRange.Start.Line, EndLine: blk.CloseBraceRange.End.Line, Block: blk,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(blocks, func(i, j int) bool {
		if blocks[i].File != blocks[j].File {
			return blocks[i].File < blocks[j].File
		}
		return blocks[i].Line < blocks[j].Line
	})
	return blocks, nil
}

// OfType returns the blocks of one kind and type.
func OfType(blocks []*Block, kind, typ string) []*Block {
	var out []*Block
	for _, b := range blocks {
		if b.Kind == kind && b.Type == typ {
			out = append(out, b)
		}
	}
	return out
}

// References reports whether expr refers to the resource typ.name, as in aws_s3_bucket.logs.id.
func References(expr hcl.Expression, typ, name string) bool {
	for _, t := range expr.Variables() {
		if t.RootName() != typ || len(t) < 2 {
			continue
		}
		if attr, ok := t[1].(hcl.TraverseAttr); ok && attr.Name == name {
			return true
		}
	}
	return false
}

// Keep reports whether a finding belongs in the scope: its file is in scope and, when the scope
// knows which lines changed, the finding's lines overlap one of them.
func Keep(scope analyzer.Scope, f analyzer.Finding) bool {
	if !scope.Includes(f.File) {
		return false
	}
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

// Span returns the first and last line of a range.
func Span(r hcl.Range) (int, int) {
	return r.Start.Line, r.End.Line
}

// ReferencesData reports whether expr refers to the data source data.typ.name.
func ReferencesData(expr hcl.Expression, typ, name string) bool {
	for _, t := range expr.Variables() {
		if t.RootName() != "data" || len(t) < 3 {
			continue
		}
		a, ok1 := t[1].(hcl.TraverseAttr)
		b, ok2 := t[2].(hcl.TraverseAttr)
		if ok1 && ok2 && a.Name == typ && b.Name == name {
			return true
		}
	}
	return false
}
