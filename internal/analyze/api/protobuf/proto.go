package protobuf

import (
	"fmt"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

type token struct {
	text string
	line int
}

// tokenize drops comments and replaces string literals with a placeholder token.
func tokenize(src string) []token {
	var toks []token
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			i += 2
			for i < len(src) && !strings.HasPrefix(src[i:], "*/") {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			i += 2
		case c == '"' || c == '\'':
			start := line
			i++
			for i < len(src) && src[i] != c && src[i] != '\n' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			i++
			toks = append(toks, token{"\"\"", start})
		case isWord(c):
			j := i
			for j < len(src) && isWord(src[j]) {
				j++
			}
			toks = append(toks, token{src[i:j], line})
			i = j
		default:
			toks = append(toks, token{string(c), line})
			i++
		}
	}
	return toks
}

func isWord(c byte) bool {
	return c == '_' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

var scalarTypes = map[string]bool{
	"double": true, "float": true, "int32": true, "int64": true, "uint32": true, "uint64": true,
	"sint32": true, "sint64": true, "fixed32": true, "fixed64": true, "sfixed32": true, "sfixed64": true,
	"bool": true, "string": true,
}

// msg is what one message holds.
type msg struct {
	name            string
	line, end       int
	fields, scalars int
	large           int
	nested          bool
	oneof           bool
}

type parser struct {
	toks  []token
	pos   int
	enums map[string]bool
	msgs  []*msg
}

// checkProto applies devex's message design rules to one .proto file.
func checkProto(file, src string) []analyzer.Finding {
	p := &parser{toks: tokenize(src), enums: map[string]bool{}}
	for i, t := range p.toks {
		if t.text == "enum" && i+1 < len(p.toks) {
			p.enums[lastName(p.toks[i+1].text)] = true
		}
	}
	for p.pos < len(p.toks) {
		switch p.peek() {
		case "message":
			p.pos++
			p.message("", false)
		case "enum", "service", "extend":
			p.skipBlock()
		default:
			p.skipStatement()
		}
	}
	var out []analyzer.Finding
	add := func(m *msg, sev analyzer.Severity, issue, rec string) {
		out = append(out, analyzer.Finding{
			Resource: m.name, File: file, Line: m.line, EndLine: m.end, Severity: sev, Issue: issue, Recommendation: rec,
		})
	}
	for _, m := range p.msgs {
		switch {
		case m.oneof || m.nested:
			kind := "Nested message"
			if m.oneof {
				kind = "oneof"
			}
			if m.fields > nestedMax {
				add(m, analyzer.SeverityMedium, fmt.Sprintf("%s %s has %d fields (more than %d)", kind, m.name, m.fields, nestedMax),
					"Move it to its own message and fetch it separately, or reduce what it carries.")
			} else if m.fields > nestedWarn {
				add(m, analyzer.SeverityLow, fmt.Sprintf("%s %s has %d fields (more than %d)", kind, m.name, m.fields, nestedWarn),
					"Move it to its own message and fetch it separately, or reduce what it carries.")
			}
		case m.fields > maxFields:
			add(m, analyzer.SeverityMedium, fmt.Sprintf("Message %s has %d fields (more than %d)", m.name, m.fields, maxFields),
				"Split the message by what readers fetch together.")
		}
		if !m.oneof && m.large > 0 && m.scalars > maxScalars {
			add(m, analyzer.SeverityLow,
				fmt.Sprintf("Message %s mixes %d large fields (bytes, maps, or repeated messages) with %d scalar fields (more than %d); readers fetch both",
					m.name, m.large, m.scalars, maxScalars),
				"Split it into a summary message of the scalar fields and a detail message of the large ones.")
		}
	}
	return out
}

func lastName(s string) string {
	if i := strings.LastIndex(s, "."); i >= 0 {
		return s[i+1:]
	}
	return s
}

func (p *parser) peek() string {
	if p.pos < len(p.toks) {
		return p.toks[p.pos].text
	}
	return ""
}

func (p *parser) line() int {
	if p.pos < len(p.toks) {
		return p.toks[p.pos].line
	}
	if len(p.toks) > 0 {
		return p.toks[len(p.toks)-1].line
	}
	return 1
}

// skipStatement skips to the end of a statement: a `;` outside braces.
func (p *parser) skipStatement() {
	depth := 0
	for p.pos < len(p.toks) {
		switch p.toks[p.pos].text {
		case "{":
			depth++
		case "}":
			depth--
		case ";":
			if depth <= 0 {
				p.pos++
				return
			}
		}
		p.pos++
	}
}

// skipBlock skips a keyword, its header, and its braced body.
func (p *parser) skipBlock() {
	for p.pos < len(p.toks) && p.peek() != "{" && p.peek() != ";" {
		p.pos++
	}
	if p.peek() != "{" {
		p.pos++
		return
	}
	depth := 0
	for p.pos < len(p.toks) {
		switch p.toks[p.pos].text {
		case "{":
			depth++
		case "}":
			depth--
		}
		p.pos++
		if depth == 0 {
			return
		}
	}
}

// message parses a message after its keyword. prefix is the enclosing message's name.
func (p *parser) message(prefix string, nested bool) *msg {
	startLine := p.toks[p.pos-1].line
	name := p.peek()
	p.pos++
	if prefix != "" {
		name = prefix + "." + name
	}
	m := &msg{name: name, line: startLine, nested: nested}
	p.msgs = append(p.msgs, m)
	if p.peek() != "{" {
		return m
	}
	p.pos++
	p.body(m, name)
	return m
}

// body parses message members up to the closing brace.
func (p *parser) body(m *msg, name string) {
	for p.pos < len(p.toks) {
		switch t := p.peek(); t {
		case "}":
			m.end = p.line()
			p.pos++
			return
		case "message":
			p.pos++
			p.message(name, true)
		case "enum", "extend":
			p.skipBlock()
		case "oneof":
			p.pos++
			o := &msg{name: name + "." + p.peek(), line: p.toks[p.pos-1].line, oneof: true}
			p.msgs = append(p.msgs, o)
			p.pos++
			if p.peek() == "{" {
				p.pos++
				p.body(o, name)
				// A oneof's members are fields of its message too.
				m.fields += o.fields
				m.scalars += o.scalars
				m.large += o.large
			}
		case "option", "reserved", "extensions":
			p.skipStatement()
		case ";":
			p.pos++
		default:
			p.field(m)
		}
	}
}

// field parses one field and counts it.
func (p *parser) field(m *msg) {
	start := p.pos
	p.skipStatement()
	var words []string
	depth := 0
	for _, t := range p.toks[start:p.pos] {
		if t.text == "=" || t.text == "[" {
			break
		}
		if t.text == "<" {
			depth++
		}
		words = append(words, t.text)
		if t.text == ">" {
			depth--
		}
	}
	repeated := false
	for len(words) > 0 && (words[0] == "repeated" || words[0] == "optional" || words[0] == "required") {
		repeated = repeated || words[0] == "repeated"
		words = words[1:]
	}
	if len(words) < 2 {
		return
	}
	m.fields++
	typ := words[0]
	switch {
	case typ == "map" || typ == "bytes":
		m.large++
	case scalarTypes[typ]:
		m.scalars++
	case p.enums[lastName(typ)]:
		// An enum counts toward the total only.
	case repeated:
		m.large++
	}
}
