package dockersync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/sre/dependencies/edit"
	"github.com/project-init/devex/internal/sre/dependencies/pins"
	"github.com/project-init/devex/internal/sre/dependencies/policy"
)

type fakeTags map[string][]string

func (f fakeTags) Tags(_ context.Context, image string) ([]string, error) { return f[image], nil }

var published = fakeTags{
	"postgres":              {"17.6", "18", "18.1", "18.3", "18.1-alpine3.22", "18.3-alpine3.22", "18.3-alpine3.23", "18.3-bookworm", "19", "19.0", "latest"},
	"node":                  {"22-slim", "24-slim", "24.1.0-slim", "latest"},
	"golang":                {"1.99.0"},
	"localstack/localstack": {"4.8", "4.9", "4.9.1", "4.14.0", "5.0", "2026.11", "2026.12", "2026.12.0", "latest"},
}

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func run(t *testing.T, root string, p Planner) Plan {
	t.Helper()
	p.Root, p.Tags, p.ListFiles, p.GoImages = root, published, pins.WalkFiles, pins.DefaultImages
	plan, err := p.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.Apply(root, plan.Changes); err != nil {
		t.Fatal(err)
	}

	return plan
}

func read(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestUpgradesDockerfilesAndComposeFiles(t *testing.T) {
	root := write(t, map[string]string{
		"Dockerfile":                 "FROM --platform=$BUILDPLATFORM node:22-slim AS base\nFROM base\nFROM golang:1.20\nFROM node:24-slim@sha256:abc\nFROM node:latest\nARG V=1\nFROM node:${V}-slim\n",
		"docker/docker-compose.yaml": "services:\n  db:\n    image: \"postgres:17.6\"\n  ls:\n    image: localstack/localstack:4.8 # emulator\n  app:\n    build: .\n  cache:\n    image: ${CACHE_IMAGE:-redis:7}\n",
		"mise.toml":                  "[tools]\nnode = \"24\"\n",
	})
	// node is capped at mise's 24, postgres and localstack follow no cap; Go images are the Go upgrade's.
	run(t, root, Planner{})
	if got, want := read(t, root, "Dockerfile"), "FROM --platform=$BUILDPLATFORM node:24-slim AS base\nFROM base\nFROM golang:1.20\nFROM node:24-slim@sha256:abc\nFROM node:latest\nARG V=1\nFROM node:${V}-slim\n"; got != want {
		t.Errorf("Dockerfile =\n%s\nwant\n%s", got, want)
	}
	if got, want := read(t, root, "docker/docker-compose.yaml"), "services:\n  db:\n    image: \"postgres:19.0\"\n  ls:\n    image: localstack/localstack:5.0 # emulator\n  app:\n    build: .\n  cache:\n    image: ${CACHE_IMAGE:-redis:7}\n"; got != want {
		t.Errorf("compose =\n%s\nwant\n%s", got, want)
	}
}

func TestVersionCapsAndPolicies(t *testing.T) {
	root := write(t, map[string]string{
		"compose.yaml": "services:\n  db:\n    image: postgres:18.1\n  ls:\n    image: localstack/localstack:4.8\n",
		"mise.toml":    "[tools]\n\"aqua:postgres/postgres\" = \"18\"\n",
	})
	// mise holds postgres on major 18, and localstack's policy keeps it on 4.
	run(t, root, Planner{Policies: map[string]string{"localstack/localstack": "minor"}})
	want := "services:\n  db:\n    image: postgres:18.3\n  ls:\n    image: localstack/localstack:4.9\n"
	if got := read(t, root, "compose.yaml"); got != want {
		t.Errorf("compose =\n%s\nwant\n%s", got, want)
	}

	// The config's versions entry beats mise.
	root = write(t, map[string]string{
		"compose.yaml": "services:\n  db:\n    image: postgres:17.6\n",
		"mise.toml":    "[tools]\npostgres = \"18\"\n",
	})
	run(t, root, Planner{Versions: map[string]string{"postgres": "17"}, Policies: map[string]string{"postgres": "pin"}})
	if got := read(t, root, "compose.yaml"); !strings.Contains(got, "postgres:17.6") {
		t.Errorf("a pinned image moved: %s", got)
	}
}

func TestAlpineAndVariantsMoveTogether(t *testing.T) {
	tags := published["postgres"]
	tests := []struct{ current, want string }{
		{"18.1-alpine3.22", "18.3-alpine3.23"},
		{"18.3-alpine3.22", "18.3-alpine3.23"},
		{"18.3-alpine3.23", ""},
		{"18.1-bookworm", "18.3-bookworm"},
		{"18", "19"},
		{"18.1", "19.0"},
	}
	for _, tt := range tests {
		if got := choose(tt.current, policy.Latest, "", tags); got != tt.want {
			t.Errorf("choose(%q) = %q, want %q", tt.current, got, tt.want)
		}
	}
	if got := choose("18.1", policy.Latest, "18", tags); got != "18.3" {
		t.Errorf("capped choose = %q, want 18.3", got)
	}
}

func TestCalendarVersionsStayApart(t *testing.T) {
	tags := published["localstack/localstack"]
	tests := []struct{ current, want string }{
		{"4.8", "5.0"},
		{"4.14.0", ""},
		{"2026.11", "2026.12"},
	}
	for _, tt := range tests {
		if got := choose(tt.current, policy.Latest, "", tags); got != tt.want {
			t.Errorf("choose(%q) = %q, want %q", tt.current, got, tt.want)
		}
	}
}

func TestChangesNameTheirImage(t *testing.T) {
	root := write(t, map[string]string{"compose.yaml": "services:\n  db:\n    image: postgres:17.6\n"})
	plan := run(t, root, Planner{})
	if len(plan.Changes) != 1 || plan.Changes[0].Image != "postgres" {
		t.Errorf("changes = %+v, want one naming postgres", plan.Changes)
	}
}

func TestUnknownPolicyFails(t *testing.T) {
	root := write(t, map[string]string{"compose.yaml": "services:\n  db:\n    image: postgres:17.6\n"})
	_, err := Planner{Root: root, Tags: published, ListFiles: pins.WalkFiles, Policies: map[string]string{"postgress": "minor"}}.Plan(context.Background())
	if err == nil || !strings.Contains(err.Error(), "postgress") {
		t.Errorf("err = %v, want the typo named", err)
	}
}
