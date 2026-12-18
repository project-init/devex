// Package iam analyzes IAM policies declared in Terraform and OpenTofu files.
package iam

import (
	"context"
	"fmt"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/infrastructure/tf"
)

// Spec describes `devex analyze infrastructure iam`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "iam",
		Short: "Analyze IAM policies in Terraform: wildcards and privilege escalation",
		Run:   analyze,
	}
}

// escalation lists actions that let a principal grant itself, or take on, more access.
var escalation = map[string]bool{
	"iam:passrole":                true,
	"iam:createpolicyversion":     true,
	"iam:setdefaultpolicyversion": true,
	"iam:attachuserpolicy":        true,
	"iam:attachrolepolicy":        true,
	"iam:attachgrouppolicy":       true,
	"iam:putuserpolicy":           true,
	"iam:putrolepolicy":           true,
	"iam:putgrouppolicy":          true,
	"iam:createaccesskey":         true,
	"iam:createloginprofile":      true,
	"iam:updateloginprofile":      true,
	"iam:updateassumerolepolicy":  true,
	"iam:addusertogroup":          true,
	"sts:assumerole":              true,
}

// policyAttrs are the resources that hold a policy document in an attribute.
var policyAttrs = map[string]string{
	"aws_iam_policy":       "policy",
	"aws_iam_role_policy":  "policy",
	"aws_iam_user_policy":  "policy",
	"aws_iam_group_policy": "policy",
}

func analyze(_ context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	blocks, err := tf.Load(scope.Path)
	if err != nil {
		return nil, fmt.Errorf("read terraform files: %w", err)
	}
	var findings []analyzer.Finding
	policies := 0
	add := func(b *tf.Block, statements []tf.Statement) {
		policies++
		for _, f := range checkStatements(b, statements) {
			if tf.Keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	for _, b := range blocks {
		switch {
		case b.Kind == "data" && b.Type == "aws_iam_policy_document":
			add(b, tf.DocumentStatements(b))
		case b.Kind == "resource" && policyAttrs[b.Type] != "":
			if a := b.Attr(policyAttrs[b.Type]); a != nil {
				add(b, tf.JSONStatements(a))
			}
		case b.Kind == "resource" && b.Type == "aws_iam_role":
			if a := b.Attr("assume_role_policy"); a != nil {
				policies++
				for _, f := range checkTrust(b, tf.JSONStatements(a)) {
					if tf.Keep(scope, f) {
						findings = append(findings, f)
					}
				}
			}
		}
	}
	if findings == nil {
		findings = []analyzer.Finding{}
	}
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d IAM policies; %d findings", policies, len(findings)),
		Findings: findings,
	}, nil
}

func checkStatements(b *tf.Block, statements []tf.Statement) []analyzer.Finding {
	var out []analyzer.Finding
	for _, st := range statements {
		if st.Effect != "Allow" {
			continue
		}
		add := func(sev analyzer.Severity, issue, rec string) {
			out = append(out, analyzer.Finding{
				Resource: b.Address(), File: b.File, Line: st.Line, EndLine: st.EndLine,
				Severity: sev, Issue: issue, Recommendation: rec,
			})
		}
		wildResource := tf.HasWildcard(st.Resources)
		var wildActions, serviceWild, escalating []string
		for _, action := range st.Actions {
			lower := strings.ToLower(action)
			switch {
			case action == "*" || action == "*:*":
				wildActions = append(wildActions, action)
			case strings.HasSuffix(action, ":*"):
				serviceWild = append(serviceWild, action)
			}
			if escalation[lower] {
				escalating = append(escalating, action)
			}
		}
		if len(wildActions) > 0 {
			sev := analyzer.SeverityHigh
			if wildResource {
				sev = analyzer.SeverityCritical
			}
			add(sev, "Statement allows every action (\"*\")", "List only the actions the workload calls.")
		}
		if len(serviceWild) > 0 {
			sev := analyzer.SeverityMedium
			for _, a := range serviceWild {
				if strings.EqualFold(a, "iam:*") {
					sev = analyzer.SeverityHigh
				}
			}
			add(sev, "Statement allows every action of a service: "+strings.Join(serviceWild, ", "),
				"List only the actions the workload calls.")
		}
		if wildResource && len(wildActions) == 0 && !readOnly(st.Actions) {
			add(analyzer.SeverityMedium, "Statement applies to every resource (\"*\")",
				"Scope the statement to the resource ARNs it needs.")
		}
		if wildResource && len(escalating) > 0 {
			add(analyzer.SeverityHigh,
				"Statement allows privilege escalation on every resource: "+strings.Join(escalating, ", "),
				"Scope the resource to specific ARNs, and add a condition such as iam:PassedToService.")
		}
	}
	return out
}

// readOnly reports whether every action only reads (Get, List, Describe), which a wildcard
// resource often has to allow.
func readOnly(actions []string) bool {
	if len(actions) == 0 {
		return false
	}
	for _, a := range actions {
		_, name, ok := strings.Cut(a, ":")
		if !ok || (!strings.HasPrefix(name, "Get") && !strings.HasPrefix(name, "List") && !strings.HasPrefix(name, "Describe")) {
			return false
		}
	}
	return true
}

// checkTrust flags a role anyone can assume.
func checkTrust(b *tf.Block, statements []tf.Statement) []analyzer.Finding {
	var out []analyzer.Finding
	for _, st := range statements {
		if st.Effect == "Allow" && !st.Condition && tf.HasWildcard(st.Principals) {
			out = append(out, analyzer.Finding{
				Resource: b.Address(), File: b.File, Line: st.Line, EndLine: st.EndLine,
				Severity:       analyzer.SeverityCritical,
				Issue:          "Role trust policy lets every principal (\"*\") assume it",
				Recommendation: "Name the trusted principals, or add a condition such as aws:PrincipalOrgID.",
			})
		}
	}
	return out
}
