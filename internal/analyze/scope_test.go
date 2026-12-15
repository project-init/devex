package analyze

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/project-init/devex/internal/analyze/analyzer"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveScopesToFilesChangedSinceBase(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "old.tf", "a\nb\nc\n")
	write(t, dir, "gone.tf", "x\n")
	write(t, dir, "untouched.tf", "u\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "base")
	gitIn(t, dir, "tag", "base")
	write(t, dir, "old.tf", "a\nB\nc\nd\n")
	write(t, dir, "sub/new.tf", "n1\nn2\n")
	if err := os.Remove(filepath.Join(dir, "gone.tf")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "change")

	scope, err := (&scopeFlags{path: dir, base: "base"}).resolve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"old.tf", "sub/new.tf"}; !reflect.DeepEqual(scope.Files, want) {
		t.Errorf("files = %v, want %v", scope.Files, want)
	}
	if !scope.Scoped || scope.Includes("untouched.tf") || !scope.Includes("old.tf") {
		t.Errorf("scope = %+v", scope)
	}
	wantLines := map[string][]analyzer.LineRange{
		"old.tf":     {{Start: 2, End: 2}, {Start: 4, End: 4}},
		"sub/new.tf": {{Start: 1, End: 2}},
	}
	if !reflect.DeepEqual(scope.Lines, wantLines) {
		t.Errorf("lines = %v, want %v", scope.Lines, wantLines)
	}
}

func TestResolveFlagErrors(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	ctx := context.Background()
	if _, err := (&scopeFlags{path: dir, base: "HEAD", files: []string{"a"}}).resolve(ctx); err == nil {
		t.Error("--base with --files: want an error")
	}
	if _, err := (&scopeFlags{path: dir, base: "nope"}).resolve(ctx); err == nil {
		t.Error("bad base: want an error")
	}
	if _, err := (&scopeFlags{path: dir, files: []string{"../x"}}).resolve(ctx); err == nil {
		t.Error("file outside path: want an error")
	}
	scope, err := (&scopeFlags{path: dir, files: []string{"b.tf", "./a.tf"}}).resolve(ctx)
	if err != nil || !reflect.DeepEqual(scope.Files, []string{"a.tf", "b.tf"}) {
		t.Errorf("files scope = %+v, %v", scope, err)
	}
	if scope, err := (&scopeFlags{path: dir}).resolve(ctx); err != nil || scope.Scoped {
		t.Errorf("no flags should leave the scope open: %+v, %v", scope, err)
	}
}
