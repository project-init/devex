package analyze

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/exitcode"
)

const (
	pathFlag  = "path"
	baseFlag  = "base"
	filesFlag = "files"
)

// scopeFlags holds the values of the flags that scope every analyzer.
type scopeFlags struct {
	path  string
	base  string
	files []string
}

// resolve turns the flags into the Scope every analyzer gets. It reads the checkout with local git
// only, so it needs no network.
func (f *scopeFlags) resolve(ctx context.Context) (analyzer.Scope, error) {
	if f.base != "" && len(f.files) > 0 {
		return analyzer.Scope{}, exitcode.Newf(exitcode.Usage, "--%s and --%s cannot be used together", baseFlag, filesFlag)
	}
	path := f.path
	if path == "" {
		path = "."
	}
	root, err := filepath.Abs(path)
	if err != nil {
		return analyzer.Scope{}, exitcode.Newf(exitcode.Usage, "--%s %q: %v", pathFlag, f.path, err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return analyzer.Scope{}, exitcode.Newf(exitcode.Usage, "--%s %q is not a directory", pathFlag, f.path)
	}
	scope := analyzer.Scope{Path: root, Base: f.base}
	switch {
	case len(f.files) > 0:
		files, err := relativeFiles(root, f.files)
		if err != nil {
			return analyzer.Scope{}, err
		}
		scope.Scoped, scope.Files = true, files
	case f.base != "":
		files, lines, err := changedSince(ctx, root, f.base)
		if err != nil {
			return analyzer.Scope{}, err
		}
		scope.Scoped, scope.Files, scope.Lines = true, files, lines
	}
	return scope, nil
}

// relativeFiles makes each file a clean slash path under root, or fails.
func relativeFiles(root string, files []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, file := range files {
		abs := file
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, file)
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, exitcode.Newf(exitcode.Usage, "--%s %q is outside --%s", filesFlag, file, pathFlag)
		}
		rel = filepath.ToSlash(rel)
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out, nil
}

// changedSince lists the files changed in root's working tree since the merge base of base and
// HEAD, with the changed line ranges of each. Deleted files are left out.
func changedSince(ctx context.Context, root, base string) ([]string, map[string][]analyzer.LineRange, error) {
	mb, err := git(ctx, root, "merge-base", base, "HEAD")
	if err != nil {
		return nil, nil, exitcode.Newf(exitcode.Usage, "--%s %q is not a commit in %s: %v", baseFlag, base, root, err)
	}
	from := strings.TrimSpace(string(mb))
	names, err := git(ctx, root, "diff", "--name-only", "-z", "--no-renames", "--diff-filter=ACMR", from)
	if err != nil {
		return nil, nil, err
	}
	var files []string
	for _, n := range strings.Split(string(names), "\x00") {
		if n != "" {
			files = append(files, n)
		}
	}
	sort.Strings(files)
	diff, err := git(ctx, root, "diff", "-U0", "--no-color", "--no-ext-diff", "--no-renames", "--diff-filter=ACMR", from)
	if err != nil {
		return nil, nil, err
	}
	return files, parseLines(diff), nil
}

// git runs git in dir with quoting of paths off, and returns its stdout.
func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.quotePath=false"}, args...)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// parseLines reads the added line ranges of each file out of a `git diff -U0`.
func parseLines(diff []byte) map[string][]analyzer.LineRange {
	lines := map[string][]analyzer.LineRange{}
	var file string
	sc := bufio.NewScanner(bytes.NewReader(diff))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "+++ "):
			file = ""
			if name, ok := strings.CutPrefix(line, "+++ b/"); ok {
				file = strings.TrimSuffix(name, "\t")
				if _, ok := lines[file]; !ok {
					lines[file] = nil
				}
			}
		case strings.HasPrefix(line, "@@") && file != "":
			if r, ok := parseHunk(line); ok {
				lines[file] = append(lines[file], r)
			}
		}
	}
	return lines
}

// parseHunk reads the new-side range of a hunk header such as "@@ -3,0 +4,2 @@". A hunk that only
// deletes lines has no new-side lines and returns false.
func parseHunk(header string) (analyzer.LineRange, bool) {
	_, rest, ok := strings.Cut(header, " +")
	if !ok {
		return analyzer.LineRange{}, false
	}
	spec, _, _ := strings.Cut(rest, " ")
	startStr, countStr, hasCount := strings.Cut(spec, ",")
	start, err := strconv.Atoi(startStr)
	if err != nil {
		return analyzer.LineRange{}, false
	}
	count := 1
	if hasCount {
		if count, err = strconv.Atoi(countStr); err != nil {
			return analyzer.LineRange{}, false
		}
	}
	if count == 0 {
		return analyzer.LineRange{}, false
	}
	return analyzer.LineRange{Start: start, End: start + count - 1}, true
}
