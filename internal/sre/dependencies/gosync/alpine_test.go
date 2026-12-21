package gosync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/sre/config"
	"github.com/project-init/devex/internal/sre/dependencies/edit"
)

type fakeTags map[string][]string

func (f fakeTags) Tags(_ context.Context, image string) ([]string, error) { return f[image], nil }

func TestGoUpgradeMovesAlpineToNewestForTheNewGoVersion(t *testing.T) {
	root := writeTree(t, map[string]string{
		"go.mod":                "module app\n\ngo 1.26.0\n",
		"mise.toml":             "[tools]\ngo = \"1.26.6\"\n",
		"Dockerfile":            "FROM golang:1.26.6-alpine3.24 AS build\nFROM alpine:3.24\n",
		"docker/api/Dockerfile": "ARG GO_IMAGE_TAG=1.26.6-alpine3.24\nFROM golang:${GO_IMAGE_TAG}\nFROM golang:${GO_IMAGE_TAG}\n",
	})
	reg := &fakeRegistry{digests: map[string]string{
		"golang:1.26.9-alpine3.25": "sha256:a",
		"golang:1.26.9-alpine3.24": "sha256:b",
	}}
	// Go 1.27 tags exist, but the target stays on 1.26.9, and 3.26 exists only for 1.27.
	tags := fakeTags{"golang": {"1.26.9-alpine3.24", "1.26.9-alpine3.25", "1.26.9-alpine3.9", "1.27.1-alpine3.26", "1.26.9-bookworm"}}
	plan, err := Planner{Settings: settings(t, root, config.GoDependenciesConfiguration{}), Resolver: releases, Registry: reg, Tags: tags}.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.Apply(root, plan.Changes); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		"Dockerfile":            "FROM golang:1.26.9-alpine3.25 AS build\nFROM alpine:3.24\n",
		"docker/api/Dockerfile": "ARG GO_IMAGE_TAG=1.26.9-alpine3.25\nFROM golang:${GO_IMAGE_TAG}\nFROM golang:${GO_IMAGE_TAG}\n",
	} {
		got, _ := os.ReadFile(filepath.Join(root, file))
		if string(got) != want {
			t.Errorf("%s =\n%s\nwant\n%s", file, got, want)
		}
	}
}

func TestAlpineNeverGoesBackwardsOrLeavesTheVariant(t *testing.T) {
	tag := "1.26.9-alpine3.24"
	if got := newestAlpine([]string{"1.26.9-alpine3.23", "1.26.9-alpine3.24", "1.26.9-slim"}, tag, "3.24"); got != "" {
		t.Errorf("newestAlpine = %q, want no change", got)
	}
	if got := newestAlpine([]string{"1.26.9-alpine3.10", "1.26.9-alpine3.9"}, "1.26.9-alpine3.9", "3.9"); got != "3.10" {
		t.Errorf("newestAlpine = %q, want 3.10 above 3.9", got)
	}
}

func TestAlpineWarnsWhenTagsCannotBeListed(t *testing.T) {
	root := writeTree(t, map[string]string{
		"go.mod":     "module app\n\ngo 1.26.0\n",
		"Dockerfile": "FROM golang:1.26.6-alpine3.24\n",
	})
	reg := &fakeRegistry{digests: map[string]string{"golang:1.26.9-alpine3.24": "sha256:b"}}
	plan, err := Planner{Settings: settings(t, root, config.GoDependenciesConfiguration{}), Resolver: releases, Registry: reg, Tags: failingTags{}}.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "left its alpine version as is") {
		t.Errorf("warnings = %q", plan.Warnings)
	}
}

type failingTags struct{}

func (failingTags) Tags(context.Context, string) ([]string, error) {
	return nil, os.ErrDeadlineExceeded
}
