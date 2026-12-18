// Package secrets reports committed credentials and keys. It matches the files in scope against
// patterns for well-known secret formats, reads files only, and never prints a secret's value.
package secrets

import (
	"bufio"
	"bytes"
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

// maxFileSize skips files too large to be hand-written source or configuration.
const maxFileSize = 1 << 20

// Spec describes `devex analyze security secrets`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "secrets",
		Short: "Report committed credentials and keys",
		Run:   analyze,
	}
}

type rule struct {
	name     string
	re       *regexp.Regexp
	severity analyzer.Severity
}

var rules = []rule{
	{"AWS access key ID", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), analyzer.SeverityCritical},
	{"private key", regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`), analyzer.SeverityCritical},
	{"GitHub token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,})\b`), analyzer.SeverityCritical},
	{"Slack token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}\b`), analyzer.SeverityHigh},
	{"Stripe live key", regexp.MustCompile(`\b[sr]k_live_[A-Za-z0-9]{20,}\b`), analyzer.SeverityCritical},
	{"Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), analyzer.SeverityHigh},
	{"hard-coded secret", regexp.MustCompile(`(?i)\b[\w.-]*(?:secret|password|passwd|api[_-]?key|access[_-]?token|auth[_-]?token)[\w.-]*["']?\s*(?::=|[:=])\s*["']([^"'\s$<>{}()]{12,})["']`), analyzer.SeverityHigh},
}

// placeholderWords mark a value as an example rather than a credential.
var placeholderWords = []string{"example", "placeholder", "changeme", "change-me", "your", "dummy", "sample", "redacted", "xxxx", "****", "todo", "fake"}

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
		if !d.Type().IsRegular() {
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
		found, scanned, err := scanFile(path, rel, scope)
		if err != nil {
			return err
		}
		if scanned {
			files++
		}
		report.Findings = append(report.Findings, found...)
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
	report.Summary = fmt.Sprintf("%d possible secrets in %d files scanned.", len(report.Findings), files)
	return report, nil
}

// scanFile reports the secrets in one file. It skips binary and oversized files.
func scanFile(path, rel string, scope analyzer.Scope) ([]analyzer.Finding, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	if info.Size() > maxFileSize {
		return nil, false, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	if bytes.IndexByte(content[:min(len(content), 8000)], 0) >= 0 {
		return nil, false, nil
	}
	var findings []analyzer.Finding
	sc := bufio.NewScanner(bytes.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), maxFileSize)
	for n := 1; sc.Scan(); n++ {
		if !inLines(scope, rel, n) {
			continue
		}
		if r, ok := match(sc.Text()); ok {
			findings = append(findings, analyzer.Finding{
				Resource:       rel,
				File:           rel,
				Line:           n,
				Severity:       r.severity,
				Issue:          "Committed secret: " + r.name,
				Recommendation: "Revoke and rotate the credential, remove it from the repository, and load it from the environment or a secret store.",
			})
		}
	}
	return findings, true, sc.Err()
}

// match returns the first rule that line triggers with a value that is not a placeholder.
func match(line string) (rule, bool) {
	for _, r := range rules {
		m := r.re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		value := m[len(m)-1]
		if !placeholder(value) {
			return r, true
		}
	}
	return rule{}, false
}

func placeholder(value string) bool {
	lower := strings.ToLower(value)
	for _, w := range placeholderWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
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
