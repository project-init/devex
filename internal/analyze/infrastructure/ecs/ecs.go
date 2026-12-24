// Package ecs analyzes ECS task definitions declared in Terraform and OpenTofu files.
package ecs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/infrastructure/tf"
)

// Spec describes `devex analyze infrastructure ecs`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "ecs",
		Short: "Analyze ECS task definitions in Terraform: health checks, images, logging, privileges, and secrets",
		Run:   analyze,
	}
}

func analyze(_ context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	blocks, err := tf.Load(scope.Path)
	if err != nil {
		return nil, fmt.Errorf("read terraform files: %w", err)
	}
	var findings []analyzer.Finding
	defs := tf.OfType(blocks, "resource", "aws_ecs_task_definition")
	for _, b := range defs {
		for _, f := range checkTask(b) {
			if tf.Keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	if findings == nil {
		findings = []analyzer.Finding{}
	}
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d ECS task definitions; %d findings", len(defs), len(findings)),
		Findings: findings,
	}, nil
}

// containers decodes container_definitions, given as jsonencode(...) or JSON text. It returns
// nil when the value cannot be resolved.
func containers(b *tf.Block) ([]map[string]any, int, int) {
	attr := b.Attr("container_definitions")
	if attr == nil {
		return nil, 0, 0
	}
	v := tf.Value(attr.Expr)
	if s, ok := v.(string); ok {
		var decoded any
		if json.Unmarshal([]byte(s), &decoded) != nil {
			return nil, 0, 0
		}
		v = decoded
	}
	items, ok := v.([]any)
	if !ok {
		return nil, 0, 0
	}
	var out []map[string]any
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	line, end := tf.Span(attr.SrcRange)
	return out, line, end
}

func checkTask(b *tf.Block) []analyzer.Finding {
	list, line, end := containers(b)
	taskSized := b.Attr("cpu") != nil && b.Attr("memory") != nil
	var out []analyzer.Finding
	for _, c := range list {
		name, _ := c["name"].(string)
		if name == "" {
			name = "container"
		}
		add := func(sev analyzer.Severity, issue, rec string) {
			out = append(out, analyzer.Finding{
				Resource: b.Address(), File: b.File, Line: line, EndLine: end,
				Severity: sev, Issue: fmt.Sprintf("Container %q: %s", name, issue), Recommendation: rec,
			})
		}
		if essential, ok := c["essential"]; (!ok || essential == true) && c["healthCheck"] == nil {
			if _, present := c["healthCheck"]; !present {
				add(analyzer.SeverityMedium, "essential container has no healthCheck",
					"Add a healthCheck so ECS replaces the container when it stops responding.")
			}
		}
		if image, ok := c["image"].(string); ok && !strings.Contains(image, "${") && untagged(image) {
			add(analyzer.SeverityHigh, "image tag is latest or missing: "+image,
				"Pin the image to a version tag or digest.")
		}
		if _, ok := c["logConfiguration"]; !ok {
			add(analyzer.SeverityMedium, "no logConfiguration",
				"Add a logConfiguration, such as the awslogs driver, so output is kept.")
		}
		if c["privileged"] == true {
			add(analyzer.SeverityHigh, "container runs privileged",
				"Remove privileged and grant only the capabilities it needs.")
		}
		if env, ok := c["environment"].([]any); ok {
			for _, e := range env {
				m, ok := e.(map[string]any)
				if !ok {
					continue
				}
				n, ok := m["name"].(string)
				if !ok || strings.Contains(n, "${") {
					continue
				}
				if secretName(n) {
					add(analyzer.SeverityHigh, "environment variable "+n+" looks like a secret",
						"Move it to secrets and reference Secrets Manager or SSM Parameter Store.")
				}
			}
		}
		if !taskSized && (!has(c, "cpu") || !has(c, "memory")) {
			add(analyzer.SeverityMedium, "neither the task nor the container sets cpu and memory",
				"Set cpu and memory on the task definition or the container.")
		}
	}
	return out
}

func has(c map[string]any, key string) bool {
	_, ok := c[key]
	return ok
}

func secretName(name string) bool {
	upper := strings.ToUpper(name)
	for _, suffix := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD"} {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	return false
}

// untagged reports whether the image has no tag, or the tag latest. A digest counts as pinned.
func untagged(image string) bool {
	if strings.Contains(image, "@") {
		return false
	}
	last := image[strings.LastIndex(image, "/")+1:]
	_, tag, ok := strings.Cut(last, ":")
	return !ok || tag == "latest" || tag == ""
}
