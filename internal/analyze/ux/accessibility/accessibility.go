// Package accessibility reports markup accessibility problems in .templ and .html files: images
// without alt text, form controls without a label, clickable div and span elements that a keyboard
// cannot reach, and buttons or links with no accessible name. Contrast, focus order, and reading
// order are judged by a person, not here.
package accessibility

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// maxFileSize skips files too large to be hand-written markup.
const maxFileSize = 1 << 20

// Spec describes `devex analyze ux accessibility`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "accessibility",
		Short: "Report markup accessibility problems in .templ and .html files",
		Run:   analyze,
	}
}

var skipDirs = map[string]bool{".git": true, "vendor": true, "node_modules": true}

func analyze(ctx context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	report := &analyzer.Report{Findings: []analyzer.Finding{}}
	files := 0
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
		ext := strings.ToLower(filepath.Ext(path))
		if !d.Type().IsRegular() || (ext != ".templ" && ext != ".html") {
			return nil
		}
		rel, err := filepath.Rel(scope.Path, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !scope.Includes(rel) {
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.Size() > maxFileSize {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		for _, f := range scan(string(content)) {
			if inLines(scope, rel, f.line) {
				report.Findings = append(report.Findings, analyzer.Finding{
					Resource:       rel,
					File:           rel,
					Line:           f.line,
					Severity:       analyzer.SeverityMedium,
					Issue:          f.issue,
					Recommendation: f.recommendation,
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	report.Summary = fmt.Sprintf("%d accessibility findings in %d files scanned.", len(report.Findings), files)
	return report, nil
}

// inLines reports whether line is in scope for file: always, unless a base commit gave the file's changed ranges.
func inLines(scope analyzer.Scope, file string, line int) bool {
	ranges, ok := scope.Lines[file]
	if !scope.Scoped || !ok {
		return true
	}
	for _, r := range ranges {
		if line >= r.Start && line <= r.End {
			return true
		}
	}
	return false
}

type finding struct {
	line           int
	issue          string
	recommendation string
}

type tag struct {
	name   string
	attrs  map[string]bool
	values map[string]string
	spread bool
	start  int // offset of '<'
	end    int // offset just past '>'
	line   int
}

var attrRe = regexp.MustCompile(`([^\s=/>"'{}]+)(?:\s*=\s*("[^"]*"|'[^']*'|\{[^}]*\}|[^\s>]+))?`)

// clickAttrs are attributes that make an element respond to a click.
var clickAttrs = []string{"onclick", "@click", "x-on:click", "hx-trigger", "hx-on:click", "hx-on:click"}

// scan returns the findings in one file's content.
func scan(src string) []finding {
	tags, labels := parseTags(src)
	labelFor := map[string]bool{}
	for _, t := range tags {
		if t.name == "label" {
			if v, ok := t.values["for"]; ok {
				labelFor[v] = true
			}
		}
	}
	var out []finding
	for _, t := range tags {
		if t.spread {
			continue // attributes spread from a value; they cannot be judged here
		}
		switch t.name {
		case "img":
			if !t.attrs["alt"] {
				out = append(out, finding{t.line, "Image has no alt attribute.", `Add alt text describing the image, or alt="" if it is decorative.`})
			}
		case "input", "select", "textarea":
			if t.name == "input" {
				switch strings.ToLower(t.values["type"]) {
				case "hidden", "submit", "button", "reset", "image":
					continue
				}
			}
			if t.attrs["aria-label"] || t.attrs["aria-labelledby"] || (t.values["id"] != "" && labelFor[t.values["id"]]) || insideLabel(labels, t.start) {
				continue
			}
			out = append(out, finding{t.line, fmt.Sprintf("Form control <%s> has no label.", t.name), "Wrap it in a <label>, point a <label for> at its id, or add aria-label or aria-labelledby."})
		case "div", "span":
			clickable := false
			for _, a := range clickAttrs {
				if t.attrs[a] {
					clickable = true
				}
			}
			if clickable && (!t.attrs["role"] || !t.attrs["tabindex"]) {
				out = append(out, finding{t.line, fmt.Sprintf("Click handler on <%s> without a role and tabindex.", t.name), "Use a <button> or <a>, or add a role and tabindex so keyboards and screen readers can use it."})
			}
		case "button", "a":
			if t.attrs["aria-label"] || t.attrs["aria-labelledby"] {
				continue
			}
			if !hasText(src, t) {
				out = append(out, finding{t.line, fmt.Sprintf("<%s> has no text or aria-label.", t.name), "Give it visible text or an aria-label."})
			}
		}
	}
	return out
}

type span struct{ start, end int }

func insideLabel(labels []span, off int) bool {
	for _, l := range labels {
		if off > l.start && off < l.end {
			return true
		}
	}
	return false
}

var (
	closeTagRe = regexp.MustCompile(`(?is)</\s*(\w+)\s*>`)
	innerTagRe = regexp.MustCompile(`(?s)<[^>]*>`)
	altRe      = regexp.MustCompile(`(?i)\b(?:alt|aria-label)\s*=\s*("[^"]+"|'[^']+'|\{[^}]+\})`)
)

// hasText reports whether the element opened by t has content a person can read.
func hasText(src string, t tag) bool {
	rest := src[t.end:]
	end := -1
	depth := 1
	for _, m := range closeTagRe.FindAllStringSubmatchIndex(rest, -1) {
		if strings.EqualFold(rest[m[2]:m[3]], t.name) {
			depth--
			if depth == 0 {
				end = m[0]
				break
			}
		}
	}
	if end < 0 {
		return true // unclosed or templ-structured; do not guess
	}
	inner := rest[:end]
	if altRe.MatchString(inner) {
		return true
	}
	return strings.TrimSpace(innerTagRe.ReplaceAllString(inner, "")) != ""
}

// parseTags returns the opening tags of src in order, and the extent of each <label> element.
func parseTags(src string) ([]tag, []span) {
	var tags []tag
	var labels []span
	var labelStarts []int
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		if c == '\n' {
			line++
			i++
			continue
		}
		if c != '<' || i+1 >= len(src) {
			i++
			continue
		}
		if strings.HasPrefix(src[i:], "<!--") {
			end := strings.Index(src[i:], "-->")
			if end < 0 {
				return tags, labels
			}
			line += strings.Count(src[i:i+end], "\n")
			i += end + 3
			continue
		}
		if src[i+1] == '/' {
			if len(src) >= i+7 && strings.EqualFold(src[i:i+7], "</label") && len(labelStarts) > 0 {
				labels = append(labels, span{labelStarts[len(labelStarts)-1], i})
				labelStarts = labelStarts[:len(labelStarts)-1]
			}
			i++
			continue
		}
		if !isLetter(src[i+1]) {
			i++
			continue
		}
		end := tagEnd(src, i)
		if end < 0 {
			return tags, labels
		}
		body := src[i+1 : end-1]
		nameEnd := strings.IndexAny(body, " \t\r\n/")
		name := body
		attrText := ""
		if nameEnd >= 0 {
			name, attrText = body[:nameEnd], body[nameEnd:]
		}
		t := tag{name: strings.ToLower(name), attrs: map[string]bool{}, values: map[string]string{}, start: i, end: end, line: line}
		t.spread = strings.Contains(attrText, "...}")
		for _, m := range attrRe.FindAllStringSubmatch(attrText, -1) {
			key := strings.ToLower(m[1])
			t.attrs[key] = true
			t.values[key] = strings.Trim(m[2], `"'`)
		}
		tags = append(tags, t)
		if t.name == "label" {
			labelStarts = append(labelStarts, i)
		}
		line += strings.Count(src[i:end], "\n")
		i = end
		if t.name == "script" || t.name == "style" {
			if j := strings.Index(strings.ToLower(src[i:]), "</"+t.name); j >= 0 {
				line += strings.Count(src[i:i+j], "\n")
				i += j
			}
		}
	}
	return tags, labels
}

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// tagEnd returns the offset just past the '>' that closes the tag starting at start, skipping
// quoted values and templ { expressions }. It returns -1 when the tag never closes.
func tagEnd(src string, start int) int {
	var quote byte
	braces := 0
	for i := start + 1; i < len(src); i++ {
		c := src[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case braces > 0:
			switch c {
			case '{':
				braces++
			case '}':
				braces--
			case '"', '`':
				quote = c
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			braces++
		case c == '>':
			return i + 1
		}
	}
	return -1
}
