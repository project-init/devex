package release

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/ui"
)

type version struct {
	Major int
	Minor int
	Patch int
}

func (v version) String() string {
	return fmt.Sprintf("v%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// isAfter reports whether v is a higher version than other.
func (v version) isAfter(other version) bool {
	if v.Major != other.Major {
		return v.Major > other.Major
	}
	if v.Minor != other.Minor {
		return v.Minor > other.Minor
	}
	return v.Patch > other.Patch
}

type bumpType int

const (
	BumpMajor bumpType = iota
	BumpMinor
	BumpPatch
)

func (b bumpType) String() string {
	switch b {
	case BumpMajor:
		return "major"
	case BumpMinor:
		return "minor"
	case BumpPatch:
		return "patch"
	default:
		return "unknown"
	}
}

// versionAtTip returns the semver of the latest prefix+"v<digit>" tag on tip's first-parent
// history. prefix is "" for repo-wide releases and "<module>-" for a module, so a repo-wide run
// never reads a module's tags and a module never reads another's. baseline is that tag name.
// With no such tag, the version is v0.0.0 and baseline is empty.
func versionAtTip(ctx context.Context, tip, prefix string) (version, string, error) {
	out, err := gitOutput(ctx, "describe", "--tags", "--abbrev=0", "--first-parent", "--match", tagPattern(prefix), tip)
	if err != nil {
		if describeFoundNoTag(err) {
			return version{}, "", nil
		}
		return version{}, "", fmt.Errorf("failed to describe %s: %w", tip, err)
	}
	tag := strings.TrimSpace(out)
	v, err := parseVersion(strings.TrimPrefix(tag, prefix))
	if err != nil {
		return version{}, "", fmt.Errorf("tag %s: %w", tag, err)
	}
	return v, tag, nil
}

// tagPattern is the glob for prefix's version tags, such as v[0-9]* or aws/s3-v[0-9]*.
func tagPattern(prefix string) string {
	return prefix + "v[0-9]*"
}

// tagName is the tag for v under prefix, such as v1.2.3 or aws/s3-v1.2.3.
func tagName(prefix string, v version) string {
	return prefix + v.String()
}

// describeFoundNoTag reports the two messages git uses when no tag is reachable.
// Any other describe failure, such as a bad revision, must surface git's stderr.
func describeFoundNoTag(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "No names found, cannot describe anything") ||
		strings.Contains(msg, "No tags can describe")
}

// latestReleased returns the highest prefix version tagged anywhere on tip's history. Tags whose
// names are not versions, such as a key's name, are ignored, and so is a tag on a branch main
// never merged: it was never released from main.
func latestReleased(ctx context.Context, tip, prefix string) (version, error) {
	out, err := gitOutput(ctx, "tag", "--merged", tip, "--list", tagPattern(prefix))
	if err != nil {
		return version{}, fmt.Errorf("list tags merged into %s: %w", tip, err)
	}
	var latest version
	for _, name := range strings.Fields(out) {
		v, err := parseVersion(strings.TrimPrefix(name, prefix))
		if err != nil {
			continue
		}
		if v.isAfter(latest) {
			latest = v
		}
	}
	return latest, nil
}

func parseVersion(tag string) (version, error) {
	tag = strings.TrimPrefix(tag, "v")
	parts := strings.Split(tag, ".")
	if len(parts) != 3 {
		return version{}, fmt.Errorf("invalid version format: %s (expected vMAJOR.MINOR.PATCH)", tag)
	}

	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return version{}, fmt.Errorf("invalid major version: %s", parts[0])
	}

	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return version{}, fmt.Errorf("invalid minor version: %s", parts[1])
	}

	patch, err := strconv.Atoi(parts[2])
	if err != nil {
		return version{}, fmt.Errorf("invalid patch version: %s", parts[2])
	}

	return version{Major: major, Minor: minor, Patch: patch}, nil
}

func bump(v version, bump bumpType) version {
	switch bump {
	case BumpMajor:
		return version{Major: v.Major + 1, Minor: 0, Patch: 0}
	case BumpMinor:
		return version{Major: v.Major, Minor: v.Minor + 1, Patch: 0}
	case BumpPatch:
		return version{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}
	default:
		return v
	}
}

// guardNextVersion refuses a next version that is not above one already tagged on main's
// history. An out-of-order tag, such as a lower version pushed onto a newer commit, makes
// versionAtTip report the lower number, so the next patch would land behind a release that
// already happened. Which tag is wrong is a decision only a person can make.
func guardNextVersion(prefix string, next, released version) error {
	if next.isAfter(released) {
		return nil
	}
	return fmt.Errorf("origin already tags %s on main's history, so %s would be behind a released version: remove the out-of-order tag on origin, or create the tag you want by hand", tagName(prefix, released), tagName(prefix, next))
}

// parseBumpType parses a --bump value. major needs allowMajorVersionBump in the config.
func parseBumpType(value string, allowMajor bool) (bumpType, error) {
	switch value {
	case "patch":
		return BumpPatch, nil
	case "minor":
		return BumpMinor, nil
	case "major":
		if !allowMajor {
			return 0, exitcode.Newf(exitcode.Config, "--bump major needs release.allowMajorVersionBump: true in the sre config")
		}
		return BumpMajor, nil
	default:
		return 0, exitcode.Newf(exitcode.Usage, "--bump must be patch, minor, or major, got %q", value)
	}
}

// selectBumpType prompts for a version bump, preselecting and marking suggested. The major
// option appears only when the config allows it. The command validates --bump itself, before
// any network work.
func selectBumpType(ctx context.Context, u *ui.UI, title string, allowMajor bool, suggested bumpType) (bumpType, error) {
	options := []ui.Option{
		{Label: "patch (bug fixes, performance optimizations, code refactors)", Value: "patch"},
		{Label: "minor (new features, backward compatible)", Value: "minor"},
	}
	if allowMajor {
		options = append(options, ui.Option{Label: "major (breaking changes)", Value: "major"})
	}
	for index := range options {
		options[index].Suggested = options[index].Value == suggested.String()
	}
	choice, err := u.Select(ctx, title, options, suggested.String(), bumpFlag)
	if err != nil {
		return 0, err
	}
	return parseBumpType(choice, allowMajor)
}
