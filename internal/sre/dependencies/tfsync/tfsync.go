// Package tfsync plans an upgrade of the versions Terraform and OpenTofu configuration pins: the
// registry modules every .tf file calls and, when asked, the providers it requires. It edits only
// the version text of .tf files and runs nothing.
package tfsync

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/project-init/devex/internal/sre/dependencies/edit"
	"github.com/project-init/devex/internal/sre/dependencies/lookup"
	"github.com/project-init/devex/internal/sre/dependencies/pins"
	"github.com/project-init/devex/internal/sre/dependencies/policy"
)

// Constraint styles for a version written without an operator.
const (
	// ConstraintPessimistic rewrites an exact version to a ~> constraint. It is the default.
	ConstraintPessimistic = "~>"
	// ConstraintKeep leaves an exact version exact.
	ConstraintKeep = "keep"
)

// Public registries a source without a host resolves against.
const (
	// RegistryTerraform asks registry.terraform.io, then registry.opentofu.org when the first does
	// not list the address. It is the default.
	RegistryTerraform = "terraform"
	// RegistryOpenTofu asks registry.opentofu.org, then registry.terraform.io when the first does
	// not list the address.
	RegistryOpenTofu = "opentofu"
	// RegistryBoth asks both and merges their versions, so the newest release on either wins.
	RegistryBoth = "both"
)

// Kind is the kind of registry entry a version pins.
type Kind string

const (
	Module   Kind = "module"
	Provider Kind = "provider"
)

// Registry lists the published versions of a module or provider.
type Registry interface {
	// Versions returns every version the registry at host lists for address: namespace/name/system
	// for a module, namespace/type for a provider. It returns an error wrapping ErrNotFound when
	// the registry does not list the address.
	Versions(ctx context.Context, kind Kind, host, address string) ([]string, error)
}

// Planner computes a Plan.
type Planner struct {
	// Root is the repository directory.
	Root string
	// Policies maps a source address, as a .tf file writes it, to a policy name.
	Policies map[string]string
	// Providers also upgrades required_providers versions.
	Providers bool
	// Constraint is ConstraintPessimistic or ConstraintKeep. Empty means ConstraintPessimistic.
	Constraint string
	// Exclude lists globs skipped on top of pins.DefaultExclude.
	Exclude []string
	// PublicRegistry is RegistryTerraform, RegistryOpenTofu, or RegistryBoth: where a source
	// without a host resolves. Empty means RegistryTerraform.
	PublicRegistry string
	Registry       Registry
	// ListFiles returns the repository's files relative to Root. Nil uses pins.GitFiles.
	ListFiles func(root string) ([]string, error)
}

// Plan is every version rewrite an upgrade makes.
type Plan struct {
	Changes  []edit.Change
	Warnings []string
}

// ref is one version constraint in a .tf file, with the source it applies to.
type ref struct {
	file       string
	line       int
	kind       Kind
	source     string // as written
	host       string
	address    string
	constraint string
	span       pins.Span
}

// Plan reads every tracked .tf file and resolves each registry version it finds. It writes
// nothing, so an error leaves the repository untouched.
func (p Planner) Plan(ctx context.Context) (Plan, error) {
	policies, err := policy.ParseAll("terraform.policies", p.Policies)
	if err != nil {
		return Plan{}, err
	}
	style := p.Constraint
	switch style {
	case "":
		style = ConstraintPessimistic
	case ConstraintPessimistic, ConstraintKeep:
	default:
		return Plan{}, fmt.Errorf("terraform.constraint %q is unknown; valid values are %q and %q", style, ConstraintPessimistic, ConstraintKeep)
	}
	public, err := publicHosts(p.PublicRegistry)
	if err != nil {
		return Plan{}, err
	}
	excluded, err := pins.Matcher(p.Exclude)
	if err != nil {
		return Plan{}, err
	}
	files, err := pins.ReadFiles(p.Root, p.ListFiles, func(f string) bool { return path.Ext(f) == ".tf" && !excluded(f) })
	if err != nil {
		return Plan{}, err
	}

	var plan Plan
	var refs []ref
	for _, f := range files {
		found := scan(f.Path, string(f.Data), p.Providers)
		refs = append(refs, found...)
	}

	seen := map[string]bool{}
	type key struct {
		kind          Kind
		host, address string
	}
	var keys []key
	for _, r := range refs {
		seen[r.source] = true
		if policies[r.source] == policy.Pin {
			continue
		}
		keys = append(keys, key{r.kind, r.host, r.address})
	}
	if unknown := policy.Unknown(policies, seen); len(unknown) > 0 {
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("terraform.policies names %s, which no .tf file uses as a source", strings.Join(unknown, ", ")))
	}

	versions := lookup.All(ctx, keys, func(ctx context.Context, k key) ([]string, error) {
		if k.host != "" {
			return p.Registry.Versions(ctx, k.kind, k.host, k.address)
		}
		if p.PublicRegistry == RegistryBoth {
			return merged(ctx, p.Registry, k.kind, public, k.address)
		}
		return fallback(ctx, p.Registry, k.kind, public, k.address)
	})
	failed := map[string]bool{}
	for _, r := range refs {
		pol := policies[r.source]
		if pol == policy.Pin {
			continue
		}
		res := versions[key{r.kind, r.host, r.address}]
		if res.Err != nil {
			if !failed[r.source] {
				failed[r.source] = true
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("cannot list versions of %s: %v; left unchanged", r.source, res.Err))
			}
			continue
		}
		to, warning := newConstraint(r.constraint, pol, style, res.Value)
		if warning != "" {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s:%d: %s %s: %s", r.file, r.line, r.source, r.constraint, warning))
		}
		if to == "" || to == r.constraint {
			continue
		}
		plan.Changes = append(plan.Changes, edit.Change{File: r.file, Line: r.line, Span: r.span, From: r.constraint, To: to})
	}
	slices.SortFunc(plan.Changes, func(a, b edit.Change) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return a.Span.Start - b.Span.Start
	})

	return plan, nil
}

// publicHosts returns the registry hosts a source without a host resolves against, in the
// order to ask them.
func publicHosts(name string) ([]string, error) {
	switch name {
	case "", RegistryTerraform, RegistryBoth:
		return []string{terraformRegistry, opentofuRegistry}, nil
	case RegistryOpenTofu:
		return []string{opentofuRegistry, terraformRegistry}, nil
	default:
		return nil, fmt.Errorf("terraform.registry %q is unknown; valid values are %q, %q, and %q", name, RegistryTerraform, RegistryOpenTofu, RegistryBoth)
	}
}

// fallback returns the versions the first host that lists address has.
func fallback(ctx context.Context, r Registry, kind Kind, hosts []string, address string) ([]string, error) {
	var err error
	for _, host := range hosts {
		var versions []string
		versions, err = r.Versions(ctx, kind, host, address)
		if !errors.Is(err, ErrNotFound) {
			return versions, err
		}
	}

	return nil, err
}

// merged returns every version any host lists, once each. A host that does not list address
// adds nothing; any other failure fails the lookup, so a partial list never looks complete.
func merged(ctx context.Context, r Registry, kind Kind, hosts []string, address string) ([]string, error) {
	var out []string
	found := false
	var notFound error
	for _, host := range hosts {
		versions, err := r.Versions(ctx, kind, host, address)
		if errors.Is(err, ErrNotFound) {
			notFound = err
			continue
		}
		if err != nil {
			return nil, err
		}
		found = true
		for _, v := range versions {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	if !found {
		return nil, notFound
	}

	return out, nil
}

var constraintPattern = regexp.MustCompile(`^(~>|=)?\s*(v?\d+(?:\.\d+){0,2})$`)

// newConstraint returns the constraint to write for current, or "" to leave it. The warning
// explains a constraint it cannot move.
func newConstraint(current string, pol policy.Policy, style string, versions []string) (to, warning string) {
	trimmed := strings.TrimSpace(current)
	m := constraintPattern.FindStringSubmatch(trimmed)
	if m == nil {
		// Ranges such as ">= 1.0, < 2.0" and bounds such as "< 2" say what the author allows.
		if strings.ContainsAny(trimmed, ",") || strings.HasPrefix(trimmed, "<") || strings.HasPrefix(trimmed, "!=") {
			return "", "constraint is a range or an upper bound, so it was left unchanged"
		}
		return "", ""
	}
	op, base := m[1], m[2]
	next := pol.Pick(base, versions)
	if next == "" {
		return "", ""
	}
	if op == "" || op == "=" {
		if style == ConstraintKeep {
			// An exact pin stays exact, written in full.
			if op == "=" {
				return "= " + strings.TrimPrefix(next, "v"), ""
			}
			return strings.TrimPrefix(next, "v"), ""
		}
		op = ConstraintPessimistic
	}

	return op + " " + policy.Format(base, next), ""
}

var (
	moduleOpen    = regexp.MustCompile(`^\s*module\s+"[^"]*"\s*\{`)
	providersOpen = regexp.MustCompile(`^\s*required_providers\s*\{`)
	entryOpen     = regexp.MustCompile(`^\s*[A-Za-z_][\w-]*\s*=\s*\{`)
	attribute     = regexp.MustCompile(`\b(source|version)\s*=\s*"([^"]*)"`)
	quoted        = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
)

type frameKind int

const (
	other frameKind = iota
	moduleFrame
	providersFrame
	entryFrame
)

// frame is one open brace. A module or provider entry frame collects its source and version.
type frame struct {
	kind    frameKind
	source  string
	version string
	span    pins.Span
	line    int
}

// scan finds the versioned registry sources in one .tf file. It follows braces line by line
// rather than parsing HCL, which is enough because it looks only at source and version
// attributes directly inside module blocks and required_providers entries.
func scan(file, text string, providers bool) []ref {
	var refs []ref
	var stack []frame
	offset := 0
	for n, line := range strings.SplitAfter(text, "\n") {
		code := quoted.ReplaceAllString(line, `""`)
		if i := strings.Index(code, "#"); i >= 0 {
			code = code[:i]
		}
		if i := strings.Index(code, "//"); i >= 0 {
			code = code[:i]
		}
		opens, closes := strings.Count(code, "{"), strings.Count(code, "}")

		top := other
		if len(stack) > 0 {
			top = stack[len(stack)-1].kind
		}
		opened := other
		switch {
		case top == providersFrame && providers && entryOpen.MatchString(line):
			opened = entryFrame
		case moduleOpen.MatchString(line):
			opened = moduleFrame
		case providersOpen.MatchString(line):
			opened = providersFrame
		}

		// target is the frame whose attributes this line writes, and from is where they start:
		// after the brace on the line that opens the block.
		target, from := -1, 0
		if opened != other {
			from = strings.Index(line, "{") + 1
		} else if opens == 0 && (top == moduleFrame || top == entryFrame) {
			target = len(stack) - 1
		}
		for i := range opens {
			kind := other
			if i == 0 {
				kind = opened
				if opened == moduleFrame || opened == entryFrame {
					target = len(stack)
				}
			}
			stack = append(stack, frame{kind: kind})
		}
		if target >= 0 {
			for _, m := range attribute.FindAllStringSubmatchIndex(line[from:], -1) {
				name, valStart, valEnd := line[from+m[2]:from+m[3]], from+m[4], from+m[5]
				f := &stack[target]
				switch name {
				case "source":
					f.source = line[valStart:valEnd]
				case "version":
					f.version = line[valStart:valEnd]
					f.span = pins.Span{Start: offset + valStart, End: offset + valEnd}
					f.line = n + 1
				}
			}
		}
		for range closes {
			if len(stack) == 0 {
				break
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if r, ok := f.ref(file); ok {
				refs = append(refs, r)
			}
		}
		offset += len(line)
	}

	return refs
}

// ref returns the versioned registry source the frame collected, if it holds one.
func (f frame) ref(file string) (ref, bool) {
	if f.version == "" || f.source == "" {
		return ref{}, false
	}
	switch f.kind {
	case moduleFrame:
		host, address, ok := registryModule(f.source)
		return ref{file: file, line: f.line, kind: Module, source: f.source, host: host, address: address, constraint: f.version, span: f.span}, ok
	case entryFrame:
		host, address, ok := registryProvider(f.source)
		return ref{file: file, line: f.line, kind: Provider, source: f.source, host: host, address: address, constraint: f.version, span: f.span}, ok
	}

	return ref{}, false
}

// registryModule splits a module source into its registry host and address, or reports that the
// source is not a registry module: a local path, a git or other URL, or a subdirectory.
func registryModule(source string) (host, address string, ok bool) {
	if strings.ContainsAny(source, ":?@") || strings.Contains(source, "//") || strings.HasPrefix(source, ".") {
		return "", "", false
	}
	parts := strings.Split(source, "/")
	switch {
	case len(parts) == 3 && !strings.Contains(parts[0], "."):
		return "", source, true
	case len(parts) == 4 && strings.Contains(parts[0], "."):
		return parts[0], strings.Join(parts[1:], "/"), true
	}

	return "", "", false
}

// registryProvider splits a required_providers source the same way.
func registryProvider(source string) (host, address string, ok bool) {
	if strings.ContainsAny(source, ":?@") || strings.Contains(source, "//") || strings.HasPrefix(source, ".") {
		return "", "", false
	}
	parts := strings.Split(source, "/")
	switch {
	case len(parts) == 2:
		return "", source, true
	case len(parts) == 3 && strings.Contains(parts[0], "."):
		return parts[0], strings.Join(parts[1:], "/"), true
	}

	return "", "", false
}
