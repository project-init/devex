// Package dockersync plans an upgrade of the image tags Dockerfiles and compose files pin. It
// moves a versioned tag to the newest tag of the same variant that the image's policy and
// version cap allow, and edits only the tag text.
package dockersync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/parser"
	"github.com/project-init/devex/internal/sre/dependencies/edit"
	"github.com/project-init/devex/internal/sre/dependencies/lookup"
	"github.com/project-init/devex/internal/sre/dependencies/misesync"
	"github.com/project-init/devex/internal/sre/dependencies/pins"
	"github.com/project-init/devex/internal/sre/dependencies/policy"
	"github.com/project-init/devex/internal/sre/dependencies/registry"
	"gopkg.in/yaml.v3"
)

// Planner computes a Plan.
type Planner struct {
	// Root is the repository directory.
	Root string
	// Policies maps an image to a policy name.
	Policies map[string]string
	// Versions caps an image at a version.
	Versions map[string]string
	// Exclude lists globs skipped on top of pins.DefaultExclude.
	Exclude []string
	// GoImages lists the images the Go upgrade owns, which this plan leaves alone.
	GoImages []string
	// Tags lists the tags an image publishes.
	Tags registry.TagLister
	// ListFiles returns the repository's files relative to Root. Nil uses pins.GitFiles.
	ListFiles func(root string) ([]string, error)
}

// Plan is every tag rewrite an upgrade makes.
type Plan struct {
	Changes  []edit.Change
	Warnings []string
}

// ref is one image reference in a file.
type ref struct {
	file string
	line int
	repo string
	tag  string
	span pins.Span
}

// composeName matches compose file names: compose.yaml, docker-compose.yml, and variants such as
// docker-compose.override.yaml.
var composeName = regexp.MustCompile(`^(?:docker-)?compose(?:[.-][A-Za-z0-9._-]+)?\.ya?ml$`)

func isCompose(p string) bool { return composeName.MatchString(path.Base(p)) }

// Plan reads every Dockerfile and compose file and picks a new tag for each versioned image. It
// writes nothing.
func (p Planner) Plan(ctx context.Context) (Plan, error) {
	policies, err := policy.ParseAll("docker.policies", p.Policies)
	if err != nil {
		return Plan{}, err
	}
	for _, key := range slices.Sorted(maps.Keys(p.Versions)) {
		if policy.Components(p.Versions[key]) == 0 {
			return Plan{}, fmt.Errorf("docker.versions.%s: %q is not a release version", key, p.Versions[key])
		}
	}
	excluded, err := pins.Matcher(p.Exclude)
	if err != nil {
		return Plan{}, err
	}
	files, err := pins.ReadFiles(p.Root, p.ListFiles, func(f string) bool {
		return (pins.IsDockerfile(f) || isCompose(f)) && !excluded(f)
	})
	if err != nil {
		return Plan{}, err
	}

	var plan Plan
	var refs []ref
	for _, f := range files {
		var found []ref
		var warnings []string
		if pins.IsDockerfile(f.Path) {
			found, warnings = scanDockerfile(f.Path, f.Data)
		} else {
			found, warnings = scanCompose(f.Path, f.Data)
		}
		refs = append(refs, found...)
		plan.Warnings = append(plan.Warnings, warnings...)
	}

	tools, err := p.miseVersions()
	if err != nil {
		return Plan{}, err
	}

	seen := map[string]bool{}
	var repos []string
	var candidates []ref
	for _, r := range refs {
		if pins.MatchImage(p.GoImages, r.repo) {
			continue
		}
		if key := match(slices.Collect(maps.Keys(policies)), r.repo); key != "" {
			seen[key] = true
		}
		if key := match(slices.Collect(maps.Keys(p.Versions)), r.repo); key != "" {
			seen["versions:"+key] = true
		}
		if _, ok := parseTag(r.tag); !ok || p.policy(policies, r.repo) == policy.Pin {
			continue
		}
		candidates = append(candidates, r)
		repos = append(repos, r.repo)
	}
	if unknown := policy.Unknown(policies, seen); len(unknown) > 0 {
		return Plan{}, fmt.Errorf("docker.policies names no image in a Dockerfile or compose file: %s", strings.Join(unknown, ", "))
	}
	var unknownVersions []string
	for _, key := range slices.Sorted(maps.Keys(p.Versions)) {
		if !seen["versions:"+key] {
			unknownVersions = append(unknownVersions, key)
		}
	}
	if len(unknownVersions) > 0 {
		return Plan{}, fmt.Errorf("docker.versions names no image in a Dockerfile or compose file: %s", strings.Join(unknownVersions, ", "))
	}

	listed := lookup.All(ctx, repos, p.Tags.Tags)
	warned := map[string]bool{}
	taken := map[string]bool{}
	for _, r := range candidates {
		tags := listed[r.repo]
		if tags.Err != nil {
			if !warned[r.repo] {
				warned[r.repo] = true
				plan.Warnings = append(plan.Warnings, listWarning(r.repo, tags.Err))
			}
			continue
		}
		next := choose(r.tag, p.policy(policies, r.repo), p.capFor(tools, r.repo), tags.Value)
		key := fmt.Sprintf("%s:%d", r.file, r.span.Start)
		if next == "" || taken[key] {
			continue
		}
		taken[key] = true
		plan.Changes = append(plan.Changes, edit.Change{File: r.file, Line: r.line, Image: r.repo, Span: r.span, From: r.tag, To: next})
	}

	return plan, nil
}

func listWarning(repo string, err error) string {
	switch {
	case errors.Is(err, registry.ErrAuthRequired):
		return fmt.Sprintf("%s needs registry credentials to list its tags; left it as is", repo)
	case errors.Is(err, registry.ErrNotFound):
		return fmt.Sprintf("%s lists no tags; left it as is", repo)
	default:
		return fmt.Sprintf("cannot list the tags of %s: %v; left it as is", repo, err)
	}
}

// match returns the key that names repo: the key equal to it, else the first sorted key that
// matches it by last path segment, or by the whole repository when the key has a slash.
func match(keys []string, repo string) string {
	if slices.Contains(keys, repo) {
		return repo
	}
	for _, key := range slices.Sorted(slices.Values(keys)) {
		if pins.MatchImage([]string{key}, repo) {
			return key
		}
	}

	return ""
}

func (p Planner) policy(policies map[string]policy.Policy, repo string) policy.Policy {
	if key := match(slices.Collect(maps.Keys(policies)), repo); key != "" {
		return policies[key]
	}

	return policy.Latest
}

// miseVersions returns the version each mise tool pins, by the tool's name. A tool whose pin is
// not a release version, such as latest, is left out.
func (p Planner) miseVersions() (map[string]string, error) {
	files, err := pins.ReadFiles(p.Root, p.ListFiles, pins.IsMiseConfig)
	if err != nil {
		return nil, err
	}
	tools := map[string]string{}
	for _, f := range files {
		for _, tool := range pins.MiseTools(f.Path, f.Data) {
			name := misesync.ToolName(tool.Key)
			if _, ok := tools[name]; !ok && policy.Components(tool.Version) > 0 {
				tools[name] = tool.Version
			}
		}
	}

	return tools, nil
}

// capFor returns the version repo may not leave: its docker.versions entry, else the version of
// the mise tool named like the image.
func (p Planner) capFor(tools map[string]string, repo string) string {
	if key := match(slices.Collect(maps.Keys(p.Versions)), repo); key != "" {
		return p.Versions[key]
	}

	return tools[path.Base(repo)]
}

// tag is a versioned image tag: an optional v, a release version, and a variant suffix.
type tag struct {
	prefix  string
	version string
	// variant is the suffix with its alpine release removed, such as "-alpine" or "-slim".
	variant string
	// alpine is the alpine release in the suffix, or "".
	alpine string
	suffix string
}

var (
	tagPattern    = regexp.MustCompile(`^(v?)(\d+(?:\.\d+){0,2})(-[A-Za-z0-9._-]+)?$`)
	alpinePattern = regexp.MustCompile(`alpine(\d+(?:\.\d+)*)`)
)

// calendar reports whether the tag's major is a year, as in 2026.12.0.
func (t tag) calendar() bool {
	major, _, _ := strings.Cut(t.version, ".")
	return len(major) == 4
}

// parseTag splits s into its version and variant. It reports false for tags with no release
// version, such as latest or bookworm, and for date-like numbers.
func parseTag(s string) (tag, bool) {
	m := tagPattern.FindStringSubmatch(s)
	if m == nil {
		return tag{}, false
	}
	if major, _, _ := strings.Cut(m[2], "."); len(major) > 4 {
		return tag{}, false
	}
	t := tag{prefix: m[1], version: m[2], suffix: m[3], variant: m[3]}
	if a := alpinePattern.FindStringSubmatch(m[3]); a != nil {
		t.alpine = a[1]
		t.variant = strings.Replace(m[3], "alpine"+a[1], "alpine", 1)
	}

	return t, true
}

// choose returns the newest tag in tags to replace current, or "" when none is newer: the
// highest version the policy and cap allow among tags of the same variant and precision, and the
// newest alpine release published for that version.
func choose(current string, pol policy.Policy, versionCap string, tags []string) string {
	cur, ok := parseTag(current)
	if !ok {
		return ""
	}
	byVersion := map[string][]tag{}
	byTag := map[string]string{}
	for _, s := range tags {
		t, ok := parseTag(s)
		if !ok || t.prefix != cur.prefix || t.variant != cur.variant || strings.Count(t.version, ".") != strings.Count(cur.version, ".") {
			continue
		}
		// A switch between release numbers and calendar versions, as localstack made from 4.14
		// to 2026.1, changes the numbering scheme rather than the release, so it never counts.
		if t.calendar() != cur.calendar() {
			continue
		}
		if !withinCap(t.version, versionCap) {
			continue
		}
		byVersion[t.version] = append(byVersion[t.version], t)
		byTag[s] = t.version
	}

	version := cur.version
	if best := pol.Pick(cur.version, slices.Collect(maps.Keys(byVersion))); best != "" {
		version = best
	}
	var bestTag, bestAlpine string
	for _, s := range slices.Sorted(maps.Keys(byTag)) {
		if byTag[s] != version {
			continue
		}
		// Sorted order breaks a tie, as between 18 and 18.0, the same way every run.
		if t, _ := parseTag(s); bestTag == "" || compareDotted(t.alpine, bestAlpine) > 0 {
			bestTag, bestAlpine = s, t.alpine
		}
	}
	if bestTag == "" || bestTag == current {
		return ""
	}
	// On the same version, only a newer alpine release is worth a change.
	if version == cur.version && compareDotted(bestAlpine, cur.alpine) <= 0 {
		return ""
	}

	return bestTag
}

// withinCap reports whether version stays inside the version cap: it must agree with the cap in
// every component both write. An empty cap allows everything.
func withinCap(version, versionCap string) bool {
	if versionCap == "" {
		return true
	}
	have := strings.Split(version, ".")
	want := strings.Split(strings.TrimPrefix(versionCap, "v"), ".")
	for i := range min(len(have), len(want)) {
		if compareDotted(have[i], want[i]) != 0 {
			return false
		}
	}

	return true
}

// compareDotted compares dotted release numbers, so "3.9" sorts below "3.10".
func compareDotted(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			if x < y {
				return -1
			}

			return 1
		}
	}

	return 0
}

// splitRef splits an image reference into its repository and tag. It reports false for a
// reference with a digest, a build arg, or no tag, which the plan leaves alone.
func splitRef(s string) (repo, tag string, ok bool) {
	if strings.ContainsAny(s, "@$") {
		return "", "", false
	}
	i := strings.LastIndex(s, ":")
	if i < 0 || i < strings.LastIndex(s, "/") {
		return "", "", false
	}

	return s[:i], s[i+1:], true
}

// scanDockerfile finds the image reference of each FROM line.
func scanDockerfile(file string, data []byte) ([]ref, []string) {
	res, err := parser.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: parse Dockerfile: %v", file, err)}
	}
	offsets := pins.LineOffsets(data)
	stages := map[string]bool{}
	var refs []ref
	for _, n := range res.AST.Children {
		if !strings.EqualFold(n.Value, "from") || n.Next == nil {
			continue
		}
		image := n.Next.Value
		fromStage := stages[strings.ToLower(image)]
		if as := n.Next.Next; as != nil && strings.EqualFold(as.Value, "as") && as.Next != nil {
			stages[strings.ToLower(as.Next.Value)] = true
		}
		if fromStage {
			continue
		}
		repo, tag, ok := splitRef(image)
		if !ok {
			continue
		}
		start := offsets[n.StartLine]
		end := len(data)
		if n.EndLine+1 < len(offsets) {
			end = offsets[n.EndLine+1]
		}
		idx := bytes.Index(data[start:end], []byte(image))
		if idx < 0 {
			continue
		}
		tagStart := start + idx + len(repo) + 1
		refs = append(refs, ref{file: file, line: n.StartLine, repo: repo, tag: tag, span: pins.Span{Start: tagStart, End: tagStart + len(tag)}})
	}

	return refs, nil
}

// scanCompose finds the image of each service in a compose file.
func scanCompose(file string, data []byte) ([]ref, []string) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, []string{fmt.Sprintf("%s: parse compose file: %v", file, err)}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, nil
	}
	services := mapValue(doc.Content[0], "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return nil, nil
	}
	offsets := pins.LineOffsets(data)
	var refs []ref
	for i := 1; i < len(services.Content); i += 2 {
		node := mapValue(services.Content[i], "image")
		if node == nil || node.Kind != yaml.ScalarNode {
			continue
		}
		repo, tag, ok := splitRef(node.Value)
		if !ok || node.Line >= len(offsets) {
			continue
		}
		lineStart := offsets[node.Line]
		lineEnd := len(data)
		if node.Line+1 < len(offsets) {
			lineEnd = offsets[node.Line+1]
		}
		from := min(max(node.Column-1, 0), lineEnd-lineStart)
		idx := bytes.Index(data[lineStart+from:lineEnd], []byte(node.Value))
		if idx < 0 {
			continue
		}
		tagStart := lineStart + from + idx + len(repo) + 1
		refs = append(refs, ref{file: file, line: node.Line, repo: repo, tag: tag, span: pins.Span{Start: tagStart, End: tagStart + len(tag)}})
	}

	return refs, nil
}

// mapValue returns the value of key in a mapping node, or nil.
func mapValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}

	return nil
}
