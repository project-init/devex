// Package network analyzes network exposure declared in Terraform and OpenTofu files: ingress open
// to the internet, publicly accessible databases, and plain HTTP load balancer listeners.
package network

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/infrastructure/tf"
)

// Spec describes `devex analyze infrastructure network`.
func Spec() analyzer.Spec {
	return analyzer.Spec{
		Use:   "network",
		Short: "Analyze network exposure in Terraform: internet-open security groups and public endpoints",
		Run:   analyze,
	}
}

// sensitivePorts are admin, database, and debug ports that rate high when open to the internet.
var sensitivePorts = []int{22, 2375, 2376, 3306, 3389, 5432, 6060, 6379, 9200, 27017}

func analyze(_ context.Context, scope analyzer.Scope) (*analyzer.Report, error) {
	blocks, err := tf.Load(scope.Path)
	if err != nil {
		return nil, fmt.Errorf("read terraform files: %w", err)
	}
	names, err := tf.LoadNames(scope.Path)
	if err != nil {
		return nil, fmt.Errorf("read terraform files: %w", err)
	}
	c := &checker{names: names}
	checked := 0
	var findings []analyzer.Finding
	for _, b := range blocks {
		if b.Kind != "resource" {
			continue
		}
		var found []analyzer.Finding
		switch b.Type {
		case "aws_security_group":
			checked++
			for _, ing := range b.Blocks("ingress") {
				found = append(found, c.rule(b, ing.Body, ing.TypeRange.Start.Line, ing.CloseBraceRange.End.Line, "protocol")...)
			}
		case "aws_security_group_rule":
			checked++
			if t, _ := c.names.Resolve(b.Dir(), attrExpr(b.Block.Body, "type")).(string); t == "ingress" {
				found = c.rule(b, b.Block.Body, b.Line, b.EndLine, "protocol")
			}
		case "aws_vpc_security_group_ingress_rule":
			checked++
			found = c.rule(b, b.Block.Body, b.Line, b.EndLine, "ip_protocol")
		case "aws_db_instance", "aws_rds_cluster_instance":
			checked++
			found = c.database(b)
		case "aws_lb_listener", "aws_alb_listener":
			checked++
			found = c.listener(b)
		}
		for _, f := range found {
			if tf.Keep(scope, f) {
				findings = append(findings, f)
			}
		}
	}
	if findings == nil {
		findings = []analyzer.Finding{}
	}
	return &analyzer.Report{
		Summary:  fmt.Sprintf("Checked %d network resources; %d findings", checked, len(findings)),
		Findings: findings,
	}, nil
}

type checker struct{ names *tf.Names }

// attrExpr returns the expression of a body's attribute, or a null literal when absent.
func attrExpr(body *hclsyntax.Body, name string) hclsyntax.Expression {
	if a := body.Attributes[name]; a != nil {
		return a.Expr
	}
	return &hclsyntax.LiteralValueExpr{Val: cty.NullVal(cty.DynamicPseudoType)}
}

// open reports whether the body's source CIDRs include one open to the internet. CIDRs that
// cannot be resolved are ignored.
func (c *checker) open(dir string, body *hclsyntax.Body) bool {
	for _, name := range []string{"cidr_blocks", "ipv6_cidr_blocks", "cidr_ipv4", "cidr_ipv6"} {
		a := body.Attributes[name]
		if a == nil {
			continue
		}
		for _, cidr := range tf.Strings(c.names.Resolve(dir, a.Expr)) {
			if strings.Contains(cidr, "${") {
				continue
			}
			if cidr == "0.0.0.0/0" || cidr == "::/0" {
				return true
			}
		}
	}
	return false
}

// port resolves a port attribute to a number.
func (c *checker) port(dir string, body *hclsyntax.Body, name string) (int, bool) {
	a := body.Attributes[name]
	if a == nil {
		return 0, false
	}
	v := c.names.Resolve(dir, a.Expr)
	if tf.Unresolved(v) {
		return 0, false
	}
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return int(f), true
}

// rule checks one ingress rule held in body, located at line..end.
func (c *checker) rule(b *tf.Block, body *hclsyntax.Body, line, end int, protoAttr string) []analyzer.Finding {
	dir := b.Dir()
	if !c.open(dir, body) {
		return nil
	}
	at := func(sev analyzer.Severity, issue string) []analyzer.Finding {
		return []analyzer.Finding{{
			Resource: b.Address(), File: b.File, Line: line, EndLine: end, Severity: sev, Issue: issue,
			Recommendation: "Restrict the source to specific CIDRs or a security group, or put the service behind a load balancer.",
		}}
	}
	pa := body.Attributes[protoAttr]
	if pa == nil {
		return nil
	}
	pv := c.names.Resolve(dir, pa.Expr)
	proto, ok := pv.(string)
	if !ok || tf.Unresolved(pv) {
		// A numeric protocol such as -1 is read as a string; anything else is unresolved.
		return nil
	}
	proto = strings.ToLower(proto)
	switch proto {
	case "-1", "all":
		return at(analyzer.SeverityHigh, "Ingress allows all protocols and ports from the internet (0.0.0.0/0 or ::/0)")
	case "icmp", "icmpv6", "1", "58":
		return nil
	}
	from, ok1 := c.port(dir, body, "from_port")
	to, ok2 := c.port(dir, body, "to_port")
	if !ok1 || !ok2 {
		return nil
	}
	if from > to {
		from, to = to, from
	}
	if from <= 0 && to >= 65535 {
		return at(analyzer.SeverityHigh, "Ingress allows all ports from the internet (0.0.0.0/0 or ::/0)")
	}
	for _, p := range sensitivePorts {
		if from <= p && p <= to {
			return at(analyzer.SeverityHigh, fmt.Sprintf("Ingress opens port %d to the internet (0.0.0.0/0 or ::/0)", p))
		}
	}
	if from == to && (from == 80 || from == 443) {
		return nil
	}
	return at(analyzer.SeverityMedium, fmt.Sprintf("Ingress opens %s to the internet (0.0.0.0/0 or ::/0)", portText(from, to)))
}

func portText(from, to int) string {
	if from == to {
		return fmt.Sprintf("port %d", from)
	}
	return fmt.Sprintf("ports %d-%d", from, to)
}

// database flags a publicly accessible database instance.
func (c *checker) database(b *tf.Block) []analyzer.Finding {
	a := b.Attr("publicly_accessible")
	if a == nil {
		return nil
	}
	v := c.names.Resolve(b.Dir(), a.Expr)
	if s, ok := v.(string); ok && s == "true" {
		v = true
	}
	if pub, ok := v.(bool); !ok || !pub {
		return nil
	}
	l, e := tf.Span(a.SrcRange)
	return []analyzer.Finding{{
		Resource: b.Address(), File: b.File, Line: l, EndLine: e, Severity: analyzer.SeverityHigh,
		Issue:          "Database is publicly accessible (publicly_accessible = true)",
		Recommendation: "Set publicly_accessible = false and reach the database from inside the VPC.",
	}}
}

// listener flags an HTTP listener whose default action does not redirect to HTTPS.
func (c *checker) listener(b *tf.Block) []analyzer.Finding {
	pa := b.Attr("protocol")
	if pa == nil {
		return nil
	}
	proto, ok := c.names.Resolve(b.Dir(), pa.Expr).(string)
	if !ok || !strings.EqualFold(proto, "HTTP") {
		return nil
	}
	for _, blk := range b.Block.Body.Blocks {
		if blk.Type == "dynamic" {
			return nil
		}
	}
	for _, act := range b.Blocks("default_action") {
		tv := c.names.Resolve(b.Dir(), attrExpr(act.Body, "type"))
		if tf.Unresolved(tv) {
			return nil
		}
		if t, _ := tv.(string); t != "redirect" {
			continue
		}
		for _, r := range act.Body.Blocks {
			if r.Type != "redirect" {
				continue
			}
			rv := c.names.Resolve(b.Dir(), attrExpr(r.Body, "protocol"))
			if tf.Unresolved(rv) && r.Body.Attributes["protocol"] != nil {
				return nil
			}
			if s, _ := rv.(string); strings.EqualFold(s, "HTTPS") {
				return nil
			}
		}
	}
	l, e := tf.Span(pa.SrcRange)
	return []analyzer.Finding{{
		Resource: b.Address(), File: b.File, Line: l, EndLine: e, Severity: analyzer.SeverityMedium,
		Issue:          "Listener serves HTTP and its default action does not redirect to HTTPS",
		Recommendation: "Make the default action a redirect to HTTPS, or serve the listener over HTTPS.",
	}}
}
