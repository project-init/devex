// Package rubysync plans a bundle update of every Gemfile.lock the repository tracks.
package rubysync

import (
	"path"
	"slices"

	"github.com/project-init/devex/internal/sre/dependencies/pins"
)

// Command is one bundle update, run in Dir relative to the repository root.
type Command struct {
	Dir  string
	Args []string
}

// Plan is every bundle update an upgrade runs.
type Plan struct {
	// Commands lists one bundle update per Gemfile.lock, sorted by path.
	Commands []Command
	// Warnings lists each Gemfile.lock that bundle update cannot run beside.
	Warnings []string
}

// Planner finds the Gemfile.lock files to update. It writes nothing.
type Planner struct {
	// Root is the repository directory.
	Root string
	// Exclude lists globs skipped on top of pins.DefaultExclude, such as dependencies.go.exclude.
	Exclude []string
	// ListFiles returns the repository's files relative to Root. Nil uses pins.GitFiles.
	ListFiles func(root string) ([]string, error)
}

// Plan returns one bundle update for each Gemfile.lock outside the excluded paths, with a
// Gemfile beside it, since bundle update reads that Gemfile.
func (p Planner) Plan() (Plan, error) {
	list := p.ListFiles
	if list == nil {
		list = pins.GitFiles
	}
	files, err := list(p.Root)
	if err != nil {
		return Plan{}, err
	}
	excluded, err := pins.Matcher(append(slices.Clone(pins.DefaultExclude), p.Exclude...))
	if err != nil {
		return Plan{}, err
	}

	present := make(map[string]bool, len(files))
	for _, f := range files {
		present[f] = true
	}
	slices.Sort(files)

	var plan Plan
	for _, f := range files {
		if path.Base(f) != "Gemfile.lock" || excluded(f) {
			continue
		}
		dir := path.Dir(f)
		if !present[path.Join(dir, "Gemfile")] {
			plan.Warnings = append(plan.Warnings, f+" has no Gemfile beside it, so bundle update cannot run there; skipped")

			continue
		}
		plan.Commands = append(plan.Commands, Command{Dir: dir, Args: []string{"bundle", "update"}})
	}

	return plan, nil
}
