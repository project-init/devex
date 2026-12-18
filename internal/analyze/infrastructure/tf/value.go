package tf

import (
	"encoding/json"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// Value reads an expression as plain Go data without evaluating it: strings, bools, []any, and
// map[string]any. A reference becomes the text "${address}", and an expression it cannot read
// becomes nil. jsonencode(x) reads as x, so a policy built either way looks the same.
func Value(expr hcl.Expression) any {
	switch e := expr.(type) {
	case *hclsyntax.ParenthesesExpr:
		return Value(e.Expression)
	case *hclsyntax.TemplateWrapExpr:
		return Value(e.Wrapped)
	case *hclsyntax.TemplateExpr:
		var sb strings.Builder
		for _, part := range e.Parts {
			if s, ok := Value(part).(string); ok {
				sb.WriteString(s)
			} else {
				sb.WriteString("${...}")
			}
		}
		return sb.String()
	case *hclsyntax.LiteralValueExpr:
		return fromCty(e.Val)
	case *hclsyntax.TupleConsExpr:
		out := make([]any, 0, len(e.Exprs))
		for _, item := range e.Exprs {
			out = append(out, Value(item))
		}
		return out
	case *hclsyntax.ObjectConsExpr:
		out := map[string]any{}
		for _, item := range e.Items {
			if key, ok := objectKey(item.KeyExpr); ok {
				out[key] = Value(item.ValueExpr)
			}
		}
		return out
	case *hclsyntax.FunctionCallExpr:
		if e.Name == "jsonencode" && len(e.Args) == 1 {
			return Value(e.Args[0])
		}
	case *hclsyntax.ScopeTraversalExpr:
		return "${" + traversalText(e.Traversal) + "}"
	}
	return nil
}

func objectKey(expr hclsyntax.Expression) (string, bool) {
	if k, ok := expr.(*hclsyntax.ObjectConsKeyExpr); ok {
		if t, ok := k.Wrapped.(*hclsyntax.ScopeTraversalExpr); ok && len(t.Traversal) == 1 {
			return t.Traversal.RootName(), true
		}
		expr = k.Wrapped
	}
	s, ok := Value(expr).(string)
	return s, ok
}

func traversalText(t hcl.Traversal) string {
	parts := []string{t.RootName()}
	for _, step := range t[1:] {
		if a, ok := step.(hcl.TraverseAttr); ok {
			parts = append(parts, a.Name)
		}
	}
	return strings.Join(parts, ".")
}

func fromCty(v cty.Value) any {
	if v.IsNull() || !v.IsKnown() {
		return nil
	}
	switch v.Type() {
	case cty.String:
		return v.AsString()
	case cty.Bool:
		return v.True()
	case cty.Number:
		return v.AsBigFloat().String()
	}
	return nil
}

// Strings flattens a string or a list of strings; anything else is skipped.
func Strings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Statement is one statement of an IAM or bucket policy.
type Statement struct {
	// Effect is "Allow" or "Deny".
	Effect     string
	Actions    []string
	Resources  []string
	Principals []string
	// Condition is true when the statement has a condition.
	Condition bool
	// Line and EndLine locate the statement, or the attribute that holds it as JSON.
	Line    int
	EndLine int
}

// JSONStatements reads a policy document held in an attribute, as jsonencode(...) or JSON text,
// and locates every statement at the attribute's lines.
func JSONStatements(attr *hclsyntax.Attribute) []Statement {
	v := Value(attr.Expr)
	if s, ok := v.(string); ok {
		var decoded any
		if json.Unmarshal([]byte(s), &decoded) != nil {
			return nil
		}
		v = decoded
	}
	doc, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	var items []any
	switch s := doc["Statement"].(type) {
	case []any:
		items = s
	case map[string]any:
		items = []any{s}
	}
	line, end := Span(attr.SrcRange)
	var out []Statement
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		st := Statement{
			Effect: "Allow", Actions: Strings(m["Action"]), Resources: Strings(m["Resource"]),
			Condition: m["Condition"] != nil, Line: line, EndLine: end,
		}
		if e, ok := m["Effect"].(string); ok {
			st.Effect = e
		}
		switch p := m["Principal"].(type) {
		case string:
			st.Principals = []string{p}
		case map[string]any:
			for _, ids := range p {
				st.Principals = append(st.Principals, Strings(ids)...)
			}
		}
		out = append(out, st)
	}
	return out
}

// DocumentStatements reads the statement blocks of a data.aws_iam_policy_document.
func DocumentStatements(b *Block) []Statement {
	var out []Statement
	for _, blk := range b.Blocks("statement") {
		st := Statement{Effect: "Allow", Line: blk.TypeRange.Start.Line, EndLine: blk.CloseBraceRange.End.Line}
		attrs := blk.Body.Attributes
		if a := attrs["effect"]; a != nil {
			if s, ok := Value(a.Expr).(string); ok {
				st.Effect = s
			}
		}
		if a := attrs["actions"]; a != nil {
			st.Actions = Strings(Value(a.Expr))
		}
		if a := attrs["resources"]; a != nil {
			st.Resources = Strings(Value(a.Expr))
		}
		for _, nested := range blk.Body.Blocks {
			switch nested.Type {
			case "condition":
				st.Condition = true
			case "principals":
				if a := nested.Body.Attributes["identifiers"]; a != nil {
					st.Principals = append(st.Principals, Strings(Value(a.Expr))...)
				}
			}
		}
		out = append(out, st)
	}
	return out
}

// HasWildcard reports whether any value is exactly "*".
func HasWildcard(values []string) bool {
	for _, v := range values {
		if v == "*" {
			return true
		}
	}
	return false
}
