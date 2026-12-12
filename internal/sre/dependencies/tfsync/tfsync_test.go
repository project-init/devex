package tfsync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/sre/dependencies/edit"
)

type fakeRegistry map[string][]string

func (f fakeRegistry) Versions(_ context.Context, _ Kind, _, address string) ([]string, error) {
	return f[address], nil
}

const sample = `terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.1"
    }
    local = { source = "hashicorp/local", version = "2.4.0" }
  }
}

module "vpc" {
  source  = "terraform-aws-modules/vpc/aws"
  version = "~> 5.1"
}

module "queue" {
  version = "1.0.0" # exact
  source  = "project-init/sqs/aws"
}

module "git" {
  source  = "git::https://github.com/project-init/infrastructure.git//modules/aws/s3?ref=v0.0.4"
  version = "1.0.0"
}

module "local" {
  source = "./local"
}

module "ranged" {
  source  = "terraform-aws-modules/rds/aws"
  version = ">= 6.0, < 7.0"
}
`

func plan(t *testing.T, p Planner) (string, Plan) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "env"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "env", "main.tf"), []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	p.Root = root
	p.ListFiles = func(string) ([]string, error) { return []string{"env/main.tf"}, nil }
	p.Registry = fakeRegistry{
		"terraform-aws-modules/vpc/aws": {"5.1.0", "5.9.2", "6.0.0", "6.1.0-beta"},
		"project-init/sqs/aws":          {"1.0.0", "1.2.0"},
		"hashicorp/aws":                 {"5.1.0", "5.40.0", "6.2.0"},
		"hashicorp/local":               {"2.4.0", "2.5.1"},
		"terraform-aws-modules/rds/aws": {"6.0.0", "8.0.0"},
	}
	got, err := p.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.Apply(root, got.Changes); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(root, "env", "main.tf"))
	if err != nil {
		t.Fatal(err)
	}

	return string(out), got
}

func TestPlanModules(t *testing.T) {
	out, got := plan(t, Planner{Policies: map[string]string{"terraform-aws-modules/vpc/aws": "minor"}})
	want := strings.NewReplacer(
		`version = "~> 5.1"
}

module "queue"`, `version = "~> 5.9"
}

module "queue"`,
		`"1.0.0" # exact`, `"~> 1.2.0" # exact`,
	).Replace(sample)
	if out != want {
		t.Errorf("rewritten file:\n%s\nwant:\n%s", out, want)
	}
	if len(got.Changes) != 2 {
		t.Errorf("changes = %+v, want two: providers stay put, and so do git, local, and range constraints", got.Changes)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "range") {
		t.Errorf("warnings = %v, want one about the range", got.Warnings)
	}
}

func TestPlanProvidersAndKeep(t *testing.T) {
	out, _ := plan(t, Planner{Providers: true, Constraint: ConstraintKeep, Policies: map[string]string{
		"hashicorp/aws":                 "minor",
		"project-init/sqs/aws":          "pin",
		"terraform-aws-modules/vpc/aws": "pin",
	}})
	for _, want := range []string{`version = "~> 5.40"`, `version = "2.5.1" }`, `version = "1.0.0" # exact`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
