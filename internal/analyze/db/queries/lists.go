package queries

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

var (
	nameLine    = regexp.MustCompile(`^\s*--\s*name:\s*(\w+)\s+:(\w+)`)
	selectStart = regexp.MustCompile(`(?i)^\s*select\b`)
	whereWord   = regexp.MustCompile(`(?i)\bwhere\b`)
	limitWord   = regexp.MustCompile(`(?i)\blimit\b`)
	stringLit   = regexp.MustCompile(`'(?:[^']|'')*'`)
)

// unboundedLists reports a sqlc list query (`-- name: X :many`) that is a SELECT with no WHERE
// and no LIMIT, so it returns every row of the table. It reports at the SELECT's line.
func unboundedLists(scope analyzer.Scope, file string) ([]analyzer.Finding, error) {
	data, err := os.ReadFile(filepath.Join(scope.Path, filepath.FromSlash(file)))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	lines := strings.Split(string(data), "\n")

	var findings []analyzer.Finding
	for i := 0; i < len(lines); i++ {
		m := nameLine.FindStringSubmatch(lines[i])
		if m == nil || m[2] != "many" {
			continue
		}
		// The query runs to the next name comment or the end of the file.
		end := i + 1
		for end < len(lines) && !nameLine.MatchString(lines[end]) {
			end++
		}
		selectLine := 0
		var body strings.Builder
		for j := i + 1; j < end; j++ {
			code := stringLit.ReplaceAllString(stripComment(lines[j]), "''")
			if strings.TrimSpace(code) == "" {
				continue
			}
			if selectLine == 0 {
				if !selectStart.MatchString(code) {
					break // a WITH, INSERT, or other statement: not this rule's concern
				}
				selectLine = j + 1
			}
			body.WriteString(code)
			body.WriteByte('\n')
		}
		if selectLine == 0 || whereWord.MatchString(body.String()) || limitWord.MatchString(body.String()) {
			continue
		}
		if !inLines(scope, file, i+1, end) {
			continue
		}
		findings = append(findings, analyzer.Finding{
			Resource:       m[1],
			File:           file,
			Line:           selectLine,
			Severity:       analyzer.SeverityMedium,
			Issue:          fmt.Sprintf("unbounded-list: list query %s selects with no WHERE or LIMIT, so it returns every row", m[1]),
			Recommendation: "Filter the query with WHERE, or page it with LIMIT and OFFSET (or a keyset condition).",
		})
	}
	return findings, nil
}

// stripComment drops a trailing `-- ...` comment from a line of SQL.
func stripComment(line string) string {
	inString := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\'':
			inString = !inString
		case !inString && strings.HasPrefix(line[i:], "--"):
			return line[:i]
		}
	}
	return line
}
