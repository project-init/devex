// Package dependencies reports Go modules with known vulnerabilities. It reads every go.mod in the
// checkout and matches the pinned versions against a snapshot of the Go vulnerability database that
// is embedded in the binary, so it runs offline. `mise r update:advisories` refreshes the snapshot.
package dependencies

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

//go:embed advisories.csv
var advisories []byte

// dateMarker precedes the snapshot's date in the CSV's first line.
const dateMarker = "data date: "

// Spec describes `devex analyze security dependencies`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "dependencies",
		Short: "Report Go dependencies with known vulnerabilities, from data shipped in devex",
		Run: func(ctx context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
			return analyze(ctx, scope, advisories)
		},
	}
}

// advisory is one affected version range of a module. An empty introduced means from the first
// version; an empty fixed means no fix exists.
type advisory struct {
	introduced, fixed string
	id, summary       string
}

// database is the parsed snapshot.
type database struct {
	date     string
	byModule map[string][]advisory
}

func parse(data []byte) (*database, error) {
	db := &database{byModule: map[string][]advisory{}}
	if first, _, _ := bytes.Cut(data, []byte("\n")); bytes.Contains(first, []byte(dateMarker)) {
		_, date, _ := strings.Cut(string(first), dateMarker)
		db.date = strings.TrimSpace(date)
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comment = '#'
	r.FieldsPerRecord = 5
	header := true
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read advisories: %w", err)
		}
		if header {
			header = false
			continue
		}
		db.byModule[rec[0]] = append(db.byModule[rec[0]], advisory{introduced: rec[1], fixed: rec[2], id: rec[3], summary: rec[4]})
	}
	if db.date == "" {
		return nil, errors.New("advisories data has no date")
	}
	return db, nil
}

// canonical turns a database version such as "1.2.3" or "0.0.0-2019..." into semver form.
func canonical(v string) string {
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

// affected reports whether version falls in a's range: at or after introduced, before fixed.
func (a advisory) affected(version string) bool {
	if a.introduced != "" && semver.Compare(version, canonical(a.introduced)) < 0 {
		return false
	}
	return a.fixed == "" || semver.Compare(version, canonical(a.fixed)) < 0
}

var skipDirs = map[string]bool{".git": true, "vendor": true, "node_modules": true, "testdata": true}

func analyze(ctx context.Context, scope analyzer.Scope, data []byte) (*analyzer.Report, error) {
	db, err := parse(data)
	if err != nil {
		return nil, err
	}
	report := &analyzer.Report{Findings: []analyzer.Finding{}}
	checked := 0
	err = filepath.WalkDir(scope.Path, func(path string, d fs.DirEntry, err error) error {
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
		if d.Name() != "go.mod" {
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
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := modfile.ParseLax(path, content, nil)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		for _, req := range file.Require {
			line := req.Syntax.Start.Line
			if !inLines(scope, rel, line) {
				continue
			}
			checked++
			version := strings.TrimSuffix(req.Mod.Version, "+incompatible")
			if !semver.IsValid(version) {
				continue
			}
			seen := map[string]bool{}
			for _, adv := range db.byModule[req.Mod.Path] {
				if seen[adv.id] || !adv.affected(version) {
					continue
				}
				seen[adv.id] = true
				report.Findings = append(report.Findings, finding(rel, line, req.Mod.Path, req.Mod.Version, adv))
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
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Issue < b.Issue
	})
	report.Summary = fmt.Sprintf("%d known vulnerabilities in %d Go requirements checked, using the Go vulnerability database as of %s.",
		len(report.Findings), checked, db.date)
	return report, nil
}

func finding(file string, line int, module, version string, adv advisory) analyzer.Finding {
	recommendation := "No fixed version exists yet; remove the dependency or avoid the vulnerable code."
	if adv.fixed != "" {
		recommendation = fmt.Sprintf("Upgrade %s to v%s or later.", module, strings.TrimPrefix(adv.fixed, "v"))
	}
	return analyzer.Finding{
		Resource:       module + "@" + version,
		File:           file,
		Line:           line,
		Severity:       analyzer.SeverityHigh,
		Issue:          fmt.Sprintf("%s: %s", adv.id, adv.summary),
		Recommendation: recommendation,
	}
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
