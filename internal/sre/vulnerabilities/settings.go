package vulnerabilities

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/sre/config"
)

const defaultIssueType = "Bug"

// issueKeyPattern matches a Jira issue key, such as INIT-858.
var issueKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-[0-9]+$`)

// settings is a run's configuration: the config file's vulnerabilities section with the
// command's flags applied over it.
type settings struct {
	Repositories    []string
	Sources         []Source
	MinimumSeverity Severity
	// Jira is nil when the config names no Jira project.
	Jira *jiraSettings
}

type jiraSettings struct {
	BaseURL    string
	ProjectKey string
	IssueType  string
	Parent     string
	Labels     []string
	Priorities map[Severity]string
}

// overrides are the flags that replace config values when set.
type overrides struct {
	Repositories    []string
	Sources         []string
	MinimumSeverity string
}

// resolveSettings applies flags over cfg. An invalid value is a usage error when a flag gave it
// and a config error when the config file did.
func resolveSettings(cfg config.VulnerabilitiesConfiguration, flags overrides) (settings, error) {
	var resolved settings
	var err error

	repositories, code := cfg.Repositories, exitcode.Config
	if len(flags.Repositories) > 0 {
		repositories, code = flags.Repositories, exitcode.Usage
	}
	if resolved.Repositories, err = parseRepositories(repositories); err != nil {
		if len(repositories) == 0 {
			code = exitcode.Usage // nothing was given anywhere; --repo or the config both fix it
		}
		return settings{}, exitcode.New(code, err)
	}

	sources, code := cfg.Sources, exitcode.Config
	if len(flags.Sources) > 0 {
		sources, code = flags.Sources, exitcode.Usage
	}
	if resolved.Sources, err = parseSources(sources); err != nil {
		return settings{}, exitcode.New(code, err)
	}

	resolved.MinimumSeverity = SeverityLow
	minimum, code := cfg.MinimumSeverity, exitcode.Config
	if flags.MinimumSeverity != "" {
		minimum, code = flags.MinimumSeverity, exitcode.Usage
	}
	if minimum != "" {
		if resolved.MinimumSeverity, err = parseSeverity(minimum); err != nil {
			return settings{}, exitcode.Newf(code, "minimum severity: %w", err)
		}
	}

	if resolved.Jira, err = parseJira(cfg.Jira); err != nil {
		return settings{}, exitcode.New(exitcode.Config, err)
	}
	return resolved, nil
}

func parseRepositories(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, errors.New("no repositories to scan: list them under vulnerabilities.repositories in .sre/vulnerabilities.yaml, or pass --repo owner/name")
	}
	repositories := make([]string, 0, len(values))
	for _, value := range values {
		repository := strings.TrimSpace(value)
		owner, name, ok := strings.Cut(repository, "/")
		if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
			return nil, fmt.Errorf("repository %q must be owner/name", value)
		}
		repositories = append(repositories, repository)
	}
	slices.Sort(repositories)
	return slices.Compact(repositories), nil
}

func parseSources(values []string) ([]Source, error) {
	if len(values) == 0 {
		return slices.Clone(defaultSources), nil
	}
	var sources []Source
	for _, value := range values {
		source, err := parseSource(value)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
	}
	return sources, nil
}

// where names the project, and the parent when there is one, such as "SEC under INIT-858".
func (j jiraSettings) where() string {
	if j.Parent == "" {
		return j.ProjectKey
	}
	return j.ProjectKey + " under " + j.Parent
}

func parseJira(cfg config.VulnerabilitiesJiraConfiguration) (*jiraSettings, error) {
	if cfg.BaseURL == "" && cfg.ProjectKey == "" {
		if cfg.IssueType != "" || len(cfg.Labels) > 0 || len(cfg.Priorities) > 0 {
			return nil, errors.New("vulnerabilities.jira needs baseUrl and projectKey")
		}
		return nil, nil
	}
	if cfg.BaseURL == "" || cfg.ProjectKey == "" {
		return nil, errors.New("vulnerabilities.jira needs both baseUrl and projectKey")
	}
	if parsed, err := url.Parse(cfg.BaseURL); err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, fmt.Errorf("vulnerabilities.jira.baseUrl %q must be an https URL, such as https://example.atlassian.net", cfg.BaseURL)
	}
	if cfg.Parent != "" && !issueKeyPattern.MatchString(cfg.Parent) {
		return nil, fmt.Errorf("vulnerabilities.jira.parent %q must be a Jira issue key, such as INIT-858", cfg.Parent)
	}
	resolved := &jiraSettings{
		BaseURL:    cfg.BaseURL,
		ProjectKey: cfg.ProjectKey,
		IssueType:  cfg.IssueType,
		Parent:     cfg.Parent,
		Priorities: make(map[Severity]string, len(cfg.Priorities)),
	}
	if resolved.IssueType == "" {
		resolved.IssueType = defaultIssueType
	}
	for _, label := range cfg.Labels {
		if label == "" || strings.ContainsFunc(label, unicode.IsSpace) {
			return nil, fmt.Errorf("vulnerabilities.jira.labels: %q is not a Jira label, which cannot be empty or contain whitespace", label)
		}
		resolved.Labels = append(resolved.Labels, label)
	}
	for name, priority := range cfg.Priorities {
		severity, err := parseSeverity(name)
		if err != nil {
			return nil, fmt.Errorf("vulnerabilities.jira.priorities: %w", err)
		}
		resolved.Priorities[severity] = priority
	}
	return resolved, nil
}
