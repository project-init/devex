// Package htmx reports htmx attribute problems in .templ and .html files: hx-get on a path that
// names a mutating action, hx-target id selectors nothing declares, and state-changing requests
// without a CSRF token in a repository that has CSRF middleware. It reads files only.
package htmx

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Spec describes `devex analyze ux htmx`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "htmx",
		Short: "Report htmx attribute problems: mutating hx-get, unknown hx-target ids, and missing CSRF tokens",
		Run:   analyze,
	}
}

var skipDirs = map[string]bool{".git": true, "vendor": true, "node_modules": true}

// mutatingVerbs start the name of a path that changes state.
var mutatingVerbs = []string{"delete", "create", "update", "remove"}

var (
	csrfMiddleware = regexp.MustCompile(`(?i)gorilla/csrf|nosurf|filippo\.io/csrf|func\s+(?:\([^)]*\)\s*)?\w*csrf\w*\s*\(`)
	templDecl      = regexp.MustCompile(`(?m)^\s*templ\s+(\w+)\s*\(`)
	templCall      = regexp.MustCompile(`@(\w+)\s*\(`)
	idSelector     = regexp.MustCompile(`^#([A-Za-z_][\w-]*)$`)
)

// file is one parsed markup file.
type file struct {
	rel      string
	src      []byte
	ids      map[string]bool
	declares []string
	calls    []string
}

func analyze(ctx context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	var markup []*file
	hasCSRF := false
	err := filepath.WalkDir(scope.Path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.IsDir() {
			if p != scope.Path && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(scope.Path, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case strings.HasSuffix(rel, ".templ"), strings.HasSuffix(rel, ".html"):
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			markup = append(markup, newFile(rel, src))
		case strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_templ.go") && !strings.HasSuffix(rel, "_test.go") && !hasCSRF:
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			hasCSRF = csrfMiddleware.Match(src)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Components are resolved within a directory, which is a templ package.
	byDir := map[string][]*file{}
	for _, f := range markup {
		byDir[path.Dir(f.rel)] = append(byDir[path.Dir(f.rel)], f)
	}

	findings := []analyzer.Finding{}
	checked := 0
	for _, f := range markup {
		if !scope.Includes(f.rel) {
			continue
		}
		checked++
		known := reachableIDs(f, byDir[path.Dir(f.rel)])
		for _, fd := range check(f, known, hasCSRF) {
			if keep(scope, fd) {
				findings = append(findings, fd)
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
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d files; %d findings", checked, len(findings)),
		Findings: findings,
	}, nil
}

func newFile(rel string, src []byte) *file {
	f := &file{rel: rel, src: src, ids: map[string]bool{}}
	if strings.HasSuffix(rel, ".templ") {
		for _, m := range templDecl.FindAllSubmatch(src, -1) {
			f.declares = append(f.declares, string(m[1]))
		}
		for _, m := range templCall.FindAllSubmatch(src, -1) {
			f.calls = append(f.calls, string(m[1]))
		}
	}
	z := html.NewTokenizer(bytes.NewReader(src))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return f
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		for _, a := range attrs(z) {
			if a.Key == "id" && a.Val != "" {
				f.ids[a.Val] = true
			}
		}
	}
}

// reachableIDs holds the ids f declares and those of the components it calls, transitively.
func reachableIDs(f *file, siblings []*file) map[string]bool {
	owner := map[string]*file{}
	for _, s := range siblings {
		for _, name := range s.declares {
			owner[name] = s
		}
	}
	ids := map[string]bool{}
	seen := map[*file]bool{}
	var visit func(*file)
	visit = func(cur *file) {
		if seen[cur] {
			return
		}
		seen[cur] = true
		for id := range cur.ids {
			ids[id] = true
		}
		for _, call := range cur.calls {
			if o := owner[call]; o != nil {
				visit(o)
			}
		}
	}
	visit(f)
	return ids
}

func attrs(z *html.Tokenizer) []html.Attribute {
	var out []html.Attribute
	for {
		k, v, more := z.TagAttr()
		if len(k) > 0 {
			out = append(out, html.Attribute{Key: strings.ToLower(string(k)), Val: string(v)})
		}
		if !more {
			return out
		}
	}
}

// open is an element on the stack of open elements.
type open struct {
	name    string
	headers bool
	form    bool
	csrf    bool
	pending []analyzer.Finding
}

var voidTags = map[string]bool{"input": true, "img": true, "br": true, "hr": true, "meta": true, "link": true}

func check(f *file, known map[string]bool, hasCSRF bool) []analyzer.Finding {
	var out []analyzer.Finding
	var stack []*open
	z := html.NewTokenizer(bytes.NewReader(f.src))
	line := 1
	unprotected := func(n *open) {
		if !n.csrf {
			out = append(out, n.pending...)
		}
	}
	for {
		tt := z.Next()
		start := line
		line += bytes.Count(z.Raw(), []byte("\n"))
		switch tt {
		case html.ErrorToken:
			for _, n := range stack {
				if n.form {
					unprotected(n)
				}
			}
			return out
		case html.EndTagToken:
			name, _ := z.TagName()
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].name == string(name) {
					if stack[i].form {
						unprotected(stack[i])
					}
					stack = stack[:i]
					break
				}
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			nameB, _ := z.TagName()
			name := string(nameB)
			// Line of the tag itself, not of trailing text the raw token may not include.
			tagLine := start
			as := attrs(z)
			get := map[string]string{}
			for _, a := range as {
				get[a.Key] = a.Val
			}
			_, hasHeaders := get["hx-headers"]
			if name == "input" && strings.Contains(strings.ToLower(get["name"]), "csrf") {
				for i := len(stack) - 1; i >= 0; i-- {
					if stack[i].form {
						stack[i].csrf = true
						break
					}
				}
			}
			if v, ok := get["hx-get"]; ok && mutating(v) {
				out = append(out, analyzer.Finding{
					Resource: f.rel, File: f.rel, Line: tagLine, Severity: analyzer.SeverityMedium,
					Issue:          "hx-get is used for " + v + ", a path that names a mutating action",
					Recommendation: "Use hx-post or hx-delete for requests that change state.",
				})
			}
			if v, ok := get["hx-target"]; ok {
				if m := idSelector.FindStringSubmatch(strings.TrimSpace(v)); m != nil && !known[m[1]] {
					out = append(out, analyzer.Finding{
						Resource: f.rel, File: f.rel, Line: tagLine, Severity: analyzer.SeverityMedium,
						Issue:          "hx-target " + v + " selects an id that no element in this file or its called components declares",
						Recommendation: "Declare an element with id=\"" + m[1] + "\" or point hx-target at an existing element.",
					})
				}
			}
			self := &open{name: name, headers: hasHeaders, form: name == "form"}
			if hasCSRF && hasKey(get, "hx-post", "hx-put", "hx-delete") && !hasHeaders && !headersAbove(stack) {
				fd := analyzer.Finding{
					Resource: f.rel, File: f.rel, Line: tagLine, Severity: analyzer.SeverityMedium,
					Issue:          "State-changing htmx request sends no CSRF token, and the repository has CSRF middleware",
					Recommendation: "Add hx-headers with the CSRF token, or put the request in a form with a CSRF token field.",
				}
				if self.form {
					self.pending = append(self.pending, fd)
				} else if form := innermostForm(stack); form != nil {
					form.pending = append(form.pending, fd)
				} else {
					out = append(out, fd)
				}
			}
			if tt == html.StartTagToken && !voidTags[name] {
				stack = append(stack, self)
			}
		}
	}
}

func hasKey(m map[string]string, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func headersAbove(stack []*open) bool {
	for _, n := range stack {
		if n.headers {
			return true
		}
	}
	return false
}

func innermostForm(stack []*open) *open {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].form {
			return stack[i]
		}
	}
	return nil
}

// mutating reports whether the last segment of a static hx-get path starts with a mutating verb.
func mutating(v string) bool {
	if strings.ContainsAny(v, "{}$") {
		return false
	}
	if i := strings.IndexAny(v, "?#"); i >= 0 {
		v = v[:i]
	}
	seg := path.Base(strings.TrimRight(v, "/"))
	for _, verb := range mutatingVerbs {
		if len(seg) < len(verb) || !strings.EqualFold(seg[:len(verb)], verb) {
			continue
		}
		rest := seg[len(verb):]
		if rest == "" || (rest[0] < 'a' || rest[0] > 'z') {
			return true
		}
	}
	return false
}

// keep reports whether a finding falls in a changed line of a changed file.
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
