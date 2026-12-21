package gosync

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/project-init/devex/internal/sre/dependencies/lookup"
	"github.com/project-init/devex/internal/sre/dependencies/pins"
	"github.com/project-init/devex/internal/sre/dependencies/registry"
)

// imageKey names one image of one pin.
type imageKey struct{ pin, image int }

// alpineMoves moves the alpine release of every image tag that names one to the newest alpine
// release published for the tag's rewritten Go version, so golang:1.26.6-alpine3.24 becomes
// golang:1.26.8-alpine3.25 when both are published. It returns the pins with their images
// updated, the changes that rewrite the alpine versions, and which images moved. A registry
// that cannot list its tags leaves the alpine release as written, with a warning, and the
// pins are returned as given when Tags is nil.
func (p Planner) alpineMoves(ctx context.Context, from, to []pins.Pin) (moved []pins.Pin, changes []Change, which map[imageKey]bool, warnings []string) {
	moved, which = from, map[imageKey]bool{}
	if p.Tags == nil {
		return moved, nil, which, nil
	}

	var repositories []string
	for _, pin := range from {
		for _, img := range pin.Images {
			if img.Alpine != "" && !img.Unresolved {
				repositories = append(repositories, img.Repository)
			}
		}
	}
	if len(repositories) == 0 {
		return moved, nil, which, nil
	}
	listed := lookup.All(ctx, repositories, p.Tags.Tags)

	moved = slices.Clone(from)
	seen := map[string]bool{}
	warned := map[string]bool{}
	for i, pin := range from {
		moved[i].Images = slices.Clone(pin.Images)
		for j, img := range pin.Images {
			if img.Alpine == "" || img.Unresolved {
				continue
			}
			tags := listed[img.Repository]
			if tags.Err != nil {
				if !warned[img.Repository] {
					warned[img.Repository] = true
					warnings = append(warnings, alpineWarning(img.Repository, tags.Err))
				}
				continue
			}
			newest := newestAlpine(tags.Value, img.Tag(to[i].Version), img.Alpine)
			if newest == "" {
				continue
			}
			which[imageKey{i, j}] = true
			moved[i].Images[j].TagSuffix = strings.Replace(img.TagSuffix, "alpine"+img.Alpine, "alpine"+newest, 1)
			moved[i].Images[j].Alpine = newest
			// One ARG can feed several images; its text changes once.
			key := fmt.Sprintf("%s:%d", pin.File, img.AlpineSpan.Start)
			if seen[key] {
				continue
			}
			seen[key] = true
			changes = append(changes, Change{File: pin.File, Line: img.AlpineLine, Kind: pin.Kind, Span: img.AlpineSpan, From: img.Alpine, To: newest})
		}
	}

	return moved, changes, which, warnings
}

func alpineWarning(repository string, err error) string {
	switch {
	case errors.Is(err, registry.ErrAuthRequired):
		return fmt.Sprintf("%s needs registry credentials to list its tags; left its alpine version as is", repository)
	case errors.Is(err, registry.ErrNotFound):
		return fmt.Sprintf("%s lists no tags; left its alpine version as is", repository)
	default:
		return fmt.Sprintf("cannot list the tags of %s: %v; left its alpine version as is", repository, err)
	}
}

// newestAlpine returns the newest alpine release among tags that match tag in everything but its
// alpine version, or "" when none is newer than current.
func newestAlpine(tags []string, tag, current string) string {
	marker := "alpine" + current
	i := strings.Index(tag, marker)
	if i < 0 {
		return ""
	}
	match := regexp.MustCompile("^" + regexp.QuoteMeta(tag[:i]) + `alpine(\d+(?:\.\d+)*)` + regexp.QuoteMeta(tag[i+len(marker):]) + "$")
	newest := current
	for _, t := range tags {
		if m := match.FindStringSubmatch(t); m != nil && compareDotted(m[1], newest) > 0 {
			newest = m[1]
		}
	}
	if newest == current {
		return ""
	}

	return newest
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
