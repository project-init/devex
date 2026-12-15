package analyze

import (
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/ui"
)

// listFlag prints the analyzer tree instead of running anything.
const listFlag = "list"

// Node is one group or analyzer in the listing.
type Node struct {
	// Name is the canonical name: the first word of the spec's Use.
	Name string `json:"name"`
	// Path is the canonical name below `devex analyze`, such as "infrastructure s3".
	Path     string   `json:"path"`
	Kind     string   `json:"kind"` // "group" or "analyzer"
	Aliases  []string `json:"aliases"`
	Short    string   `json:"short"`
	Children []Node   `json:"children,omitempty"`
}

// Listing is the analyzer tree `devex analyze --list` writes.
type Listing struct {
	Analyzers []Node `json:"analyzers"`
}

// list describes specs and their children without running any analyzer.
func list(specs []analyzer.Spec) Listing {
	return Listing{Analyzers: nodes(specs, "")}
}

func nodes(specs []analyzer.Spec, prefix string) []Node {
	out := make([]Node, 0, len(specs))
	for _, spec := range specs {
		name := spec.Use
		if fields := strings.Fields(spec.Use); len(fields) > 0 {
			name = fields[0]
		}
		node := Node{
			Name:    name,
			Path:    strings.TrimSpace(prefix + " " + name),
			Kind:    "analyzer",
			Aliases: append([]string{}, spec.Aliases...),
			Short:   spec.Short,
		}
		if spec.Run == nil {
			node.Kind = "group"
			node.Children = nodes(spec.Children, node.Path)
		}
		out = append(out, node)
	}
	return out
}

// renderListing writes the listing as JSON, or as an indented tree of names and aliases.
func renderListing(u *ui.UI, l Listing) error {
	if u.JSON() {
		return u.WriteJSON(l)
	}
	writeNodes(u, l.Analyzers, 0)
	return nil
}

func writeNodes(u *ui.UI, ns []Node, depth int) {
	for _, n := range ns {
		line := n.Name
		if len(n.Aliases) > 0 {
			line += " (" + strings.Join(n.Aliases, ", ") + ")"
		}
		u.Printf("%s%s - %s\n", strings.Repeat("  ", depth), line, n.Short)
		writeNodes(u, n.Children, depth+1)
	}
}
