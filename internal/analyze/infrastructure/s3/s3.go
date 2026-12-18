// Package s3 analyzes S3 buckets declared in Terraform and OpenTofu files.
package s3

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/infrastructure/tf"
)

// Spec describes `devex analyze infrastructure s3`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "s3",
		Short: "Analyze S3 buckets in Terraform: public access, encryption, and lifecycle",
		Run:   analyze,
	}
}

var publicAccessFlags = []string{"block_public_acls", "block_public_policy", "ignore_public_acls", "restrict_public_buckets"}

func analyze(_ context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	blocks, err := tf.Load(scope.Path)
	if err != nil {
		return nil, fmt.Errorf("read terraform files: %w", err)
	}
	var findings []analyzer.Finding
	buckets := tf.OfType(blocks, "resource", "aws_s3_bucket")
	for _, bucket := range buckets {
		for _, f := range checkBucket(bucket, blocks) {
			if tf.Keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	for _, f := range checkPolicies(blocks) {
		if tf.Keep(scope, f) {
			findings = append(findings, f)
		}
	}
	if findings == nil {
		findings = []analyzer.Finding{}
	}
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d S3 buckets; %d findings", len(buckets), len(findings)),
		Findings: findings,
	}, nil
}

// companions returns the blocks of type typ that point at the bucket.
func companions(blocks []*tf.Block, typ string, bucket *tf.Block) []*tf.Block {
	var out []*tf.Block
	for _, b := range tf.OfType(blocks, "resource", typ) {
		if a := b.Attr("bucket"); a != nil && tf.References(a.Expr, bucket.Type, bucket.Name) {
			out = append(out, b)
		}
	}
	return out
}

func checkBucket(bucket *tf.Block, blocks []*tf.Block) []analyzer.Finding {
	var out []analyzer.Finding
	at := func(line, end int, sev analyzer.Severity, issue, rec string) {
		out = append(out, analyzer.Finding{
			Resource: bucket.Address(), File: bucket.File, Line: line, EndLine: end,
			Severity: sev, Issue: issue, Recommendation: rec,
		})
	}
	whole := func(sev analyzer.Severity, issue, rec string) { at(bucket.Line, bucket.EndLine, sev, issue, rec) }

	// Public access.
	blocksFor := companions(blocks, "aws_s3_bucket_public_access_block", bucket)
	if len(blocksFor) == 0 {
		whole(analyzer.SeverityHigh, "Bucket has no public access block",
			"Add an aws_s3_bucket_public_access_block that sets all four settings to true.")
	}
	for _, pab := range blocksFor {
		for _, flag := range publicAccessFlags {
			a := pab.Attr(flag)
			if a == nil {
				out = append(out, finding(pab, bucket, pab.Line, pab.EndLine, analyzer.SeverityHigh,
					flag+" is not set on the public access block (it defaults to false)", "Set "+flag+" = true."))
			} else if v, ok := tf.Value(a.Expr).(bool); ok && !v {
				l, e := tf.Span(a.SrcRange)
				out = append(out, finding(pab, bucket, l, e, analyzer.SeverityHigh,
					flag+" is false on the public access block", "Set "+flag+" = true."))
			}
		}
	}
	if a := bucket.Attr("acl"); a != nil {
		if acl, _ := tf.Value(a.Expr).(string); isPublicACL(acl) {
			l, e := tf.Span(a.SrcRange)
			at(l, e, analyzer.SeverityHigh, "Bucket ACL is "+acl, "Use the private ACL and grant access with policies.")
		}
	}
	for _, aclBlock := range companions(blocks, "aws_s3_bucket_acl", bucket) {
		if a := aclBlock.Attr("acl"); a != nil {
			if acl, _ := tf.Value(a.Expr).(string); isPublicACL(acl) {
				l, e := tf.Span(a.SrcRange)
				out = append(out, finding(aclBlock, bucket, l, e, analyzer.SeverityHigh,
					"Bucket ACL is "+acl, "Use the private ACL and grant access with policies."))
			}
		}
	}

	// Encryption.
	if len(bucket.Blocks("server_side_encryption_configuration")) == 0 &&
		len(companions(blocks, "aws_s3_bucket_server_side_encryption_configuration", bucket)) == 0 {
		whole(analyzer.SeverityMedium, "Bucket has no server-side encryption configuration",
			"Add an aws_s3_bucket_server_side_encryption_configuration, with a KMS key for sensitive data.")
	}

	// Lifecycle.
	if len(bucket.Blocks("lifecycle_rule")) == 0 &&
		len(companions(blocks, "aws_s3_bucket_lifecycle_configuration", bucket)) == 0 {
		whole(analyzer.SeverityLow, "Bucket has no lifecycle rules",
			"Add an aws_s3_bucket_lifecycle_configuration that expires old objects and incomplete multipart uploads.")
	}
	return out
}

func finding(in, bucket *tf.Block, line, end int, sev analyzer.Severity, issue, rec string) analyzer.Finding {
	return analyzer.Finding{
		Resource: bucket.Address(), File: in.File, Line: line, EndLine: end,
		Severity: sev, Issue: issue, Recommendation: rec,
	}
}

func isPublicACL(acl string) bool {
	return acl == "public-read" || acl == "public-read-write" || acl == "authenticated-read"
}

// checkPolicies flags bucket policies that allow everyone without a condition.
func checkPolicies(blocks []*tf.Block) []analyzer.Finding {
	var out []analyzer.Finding
	add := func(b *tf.Block, statements []tf.Statement) {
		for _, st := range statements {
			if st.Effect == "Allow" && !st.Condition && tf.HasWildcard(st.Principals) {
				out = append(out, analyzer.Finding{
					Resource: b.Address(), File: b.File, Line: st.Line, EndLine: st.EndLine,
					Severity:       analyzer.SeverityCritical,
					Issue:          "Bucket policy allows every principal (\"*\") with no condition: " + strings.Join(st.Actions, ", "),
					Recommendation: "Name the principals, or add a condition such as aws:SourceVpce or aws:PrincipalOrgID.",
				})
			}
		}
	}
	for _, b := range tf.OfType(blocks, "resource", "aws_s3_bucket_policy") {
		a := b.Attr("policy")
		if a == nil {
			continue
		}
		if ref := documentRef(blocks, a); ref != nil {
			// The statements live in a policy document; report at the document.
			add(ref, tf.DocumentStatements(ref))
			continue
		}
		add(b, tf.JSONStatements(a))
	}
	return out
}

// documentRef finds the data.aws_iam_policy_document an attribute points at, if any.
func documentRef(blocks []*tf.Block, a *hclsyntax.Attribute) *tf.Block {
	for _, d := range tf.OfType(blocks, "data", "aws_iam_policy_document") {
		if tf.ReferencesData(a.Expr, d.Type, d.Name) {
			return d
		}
	}
	return nil
}
