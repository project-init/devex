// Package postgresmigrations flags Postgres migrations that lock or rewrite a live table.
package postgresmigrations

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

// Spec describes `devex analyze db postgres-migrations`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "postgres-migrations",
		Short: "Analyze Postgres migrations for unsafe changes: table rewrites, blocking indexes, and unvalidated constraints",
		Run:   analyze,
	}
}

func analyze(_ context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	files, err := migrationFiles(scope)
	if err != nil {
		return nil, fmt.Errorf("find migrations: %w", err)
	}
	findings := []analyzer.Finding{}
	for _, file := range files {
		src, err := os.ReadFile(filepath.Join(scope.Path, filepath.FromSlash(file)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		found, err := checkFile(file, string(src))
		if err != nil {
			return nil, err
		}
		for _, f := range found {
			if keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d migrations; %d findings", len(files), len(findings)),
		Findings: findings,
	}, nil
}

// migrationFiles lists the in-scope up-migration .sql files under a migrations directory.
func migrationFiles(scope analyzer.Scope) ([]string, error) {
	var out []string
	err := filepath.WalkDir(scope.Path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(scope.Path, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, ".sql") || strings.HasSuffix(rel, ".down.sql") || !inMigrations(rel) {
			return nil
		}
		if scope.Includes(rel) {
			out = append(out, rel)
		}
		return nil
	})
	return out, err
}

func inMigrations(rel string) bool {
	dirs := strings.Split(rel, "/")
	for _, d := range dirs[:len(dirs)-1] {
		if d == "migrations" {
			return true
		}
	}
	return false
}

// keep reports whether a finding overlaps a changed line, when the scope knows them.
func keep(scope analyzer.Scope, f analyzer.Finding) bool {
	if !scope.Scoped {
		return true
	}
	ranges, ok := scope.Lines[f.File]
	if !ok {
		return true
	}
	end := max(f.EndLine, f.Line)
	for _, r := range ranges {
		if f.Line <= r.End && end >= r.Start {
			return true
		}
	}
	return false
}

func checkFile(file, src string) ([]analyzer.Finding, error) {
	tree, err := pgquery.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	// Tables the migration creates are empty and unused, so no rule applies to them.
	created := map[string]bool{}
	for _, raw := range tree.Stmts {
		if c := raw.Stmt.GetCreateStmt(); c != nil {
			created[c.Relation.Relname] = true
		}
	}
	var out []analyzer.Finding
	for _, raw := range tree.Stmts {
		start, end := span(src, int(raw.StmtLocation), int(raw.StmtLen))
		add := func(table string, sev analyzer.Severity, issue, rec string) {
			if created[table] {
				return
			}
			out = append(out, analyzer.Finding{
				Resource: table, File: file, Line: start, EndLine: end,
				Severity: sev, Issue: issue, Recommendation: rec,
			})
		}
		stmt := raw.Stmt
		switch {
		case stmt.GetAlterTableStmt() != nil:
			a := stmt.GetAlterTableStmt()
			table := a.Relation.Relname
			for _, n := range a.Cmds {
				checkCmd(n.GetAlterTableCmd(), table, add)
			}
		case stmt.GetIndexStmt() != nil:
			i := stmt.GetIndexStmt()
			if !i.Concurrent {
				add(i.Relation.Relname, analyzer.SeverityHigh, "CREATE INDEX without CONCURRENTLY blocks writes to the table while it builds",
					"Use CREATE INDEX CONCURRENTLY, in a migration that does not run in a transaction.")
			}
		case stmt.GetDropStmt() != nil:
			d := stmt.GetDropStmt()
			if d.RemoveType == pg.ObjectType_OBJECT_TABLE {
				for _, o := range d.Objects {
					name := tableName(o)
					add(name, analyzer.SeverityMedium, "DROP TABLE breaks code that still reads the table",
						"Expand then contract: stop using the table in one release and drop it in a later one.")
				}
			}
		case stmt.GetRenameStmt() != nil:
			r := stmt.GetRenameStmt()
			if r.Relation == nil {
				continue
			}
			switch r.RenameType {
			case pg.ObjectType_OBJECT_COLUMN:
				add(r.Relation.Relname, analyzer.SeverityMedium, "Renaming column "+r.Subname+" breaks code that still uses the old name",
					"Expand then contract: add the new column, copy the data, switch the code, then drop the old column.")
			case pg.ObjectType_OBJECT_TABLE:
				add(r.Relation.Relname, analyzer.SeverityMedium, "Renaming table "+r.Relation.Relname+" breaks code that still uses the old name",
					"Expand then contract: create the new table, migrate readers and writers, then drop the old table.")
			}
		}
	}
	return out, nil
}

func checkCmd(c *pg.AlterTableCmd, table string, add func(string, analyzer.Severity, string, string)) {
	if c == nil {
		return
	}
	switch c.Subtype {
	case pg.AlterTableType_AT_AddColumn:
		col := c.Def.GetColumnDef()
		if col == nil {
			return
		}
		notNull, hasDefault := false, false
		for _, n := range col.Constraints {
			switch n.GetConstraint().GetContype() {
			case pg.ConstrType_CONSTR_NOTNULL:
				notNull = true
			case pg.ConstrType_CONSTR_DEFAULT, pg.ConstrType_CONSTR_GENERATED, pg.ConstrType_CONSTR_IDENTITY:
				hasDefault = true
			}
		}
		if notNull && !hasDefault {
			add(table, analyzer.SeverityHigh, "ADD COLUMN "+col.Colname+" NOT NULL without a DEFAULT fails on a table that has rows",
				"Add the column as nullable, backfill it, then set NOT NULL; or give it a DEFAULT.")
		}
	case pg.AlterTableType_AT_AlterColumnType:
		add(table, analyzer.SeverityHigh, "ALTER COLUMN "+c.Name+" TYPE rewrites the table under an exclusive lock",
			"Add a new column of the new type, backfill it, switch the code, then drop the old column.")
	case pg.AlterTableType_AT_DropColumn:
		add(table, analyzer.SeverityMedium, "DROP COLUMN "+c.Name+" breaks code that still uses the column",
			"Expand then contract: stop using the column in one release and drop it in a later one.")
	case pg.AlterTableType_AT_AddConstraint:
		con := c.Def.GetConstraint()
		if con == nil || con.SkipValidation {
			return
		}
		switch con.Contype {
		case pg.ConstrType_CONSTR_FOREIGN:
			add(table, analyzer.SeverityMedium, "Foreign key added without NOT VALID scans the table under a lock",
				"Add the constraint NOT VALID, then run VALIDATE CONSTRAINT in a later statement.")
		case pg.ConstrType_CONSTR_CHECK:
			add(table, analyzer.SeverityMedium, "Check constraint added without NOT VALID scans the table under a lock",
				"Add the constraint NOT VALID, then run VALIDATE CONSTRAINT in a later statement.")
		}
	}
}

// tableName reads the table name from a DROP TABLE object, a list of name parts.
func tableName(n *pg.Node) string {
	l := n.GetList()
	if l == nil || len(l.Items) == 0 {
		return ""
	}
	return l.Items[len(l.Items)-1].GetString_().GetSval()
}

// span returns the first and last line (from 1) of the statement at byte offset loc with length n,
// skipping the whitespace and comments before it. n is 0 for the last statement.
func span(src string, loc, n int) (int, int) {
	stop := len(src)
	if n > 0 {
		stop = min(loc+n, len(src))
	}
	i := loc
	for i < stop {
		switch {
		case src[i] == ' ' || src[i] == '\t' || src[i] == '\n' || src[i] == '\r':
			i++
		case strings.HasPrefix(src[i:], "--"):
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				i = stop
			} else {
				i += j
			}
		case strings.HasPrefix(src[i:], "/*"):
			j := strings.Index(src[i:], "*/")
			if j < 0 {
				i = stop
			} else {
				i += j + 2
			}
		default:
			goto found
		}
	}
found:
	text := strings.TrimRight(src[i:stop], " \t\r\n;")
	start := 1 + strings.Count(src[:i], "\n")
	return start, start + strings.Count(text, "\n")
}
