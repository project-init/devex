package vulnerabilities

import (
	"slices"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/sre/config"
	"github.com/project-init/devex/internal/strictyaml"
)

func TestResolveSettingsDefaults(t *testing.T) {
	resolved, err := resolveSettings(config.VulnerabilitiesConfiguration{
		Repositories: []string{"project-init/devex", "project-init/infrastructure", "project-init/devex"},
	}, overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(resolved.Repositories, []string{"project-init/devex", "project-init/infrastructure"}) {
		t.Errorf("repositories = %v", resolved.Repositories)
	}
	if !slices.Equal(resolved.Sources, defaultSources) {
		t.Errorf("sources = %v", resolved.Sources)
	}
	if resolved.MinimumSeverity != SeverityLow || resolved.Jira != nil {
		t.Errorf("minimum = %s, jira = %v", resolved.MinimumSeverity, resolved.Jira)
	}
}

func TestResolveSettingsFlagsReplaceConfig(t *testing.T) {
	resolved, err := resolveSettings(config.VulnerabilitiesConfiguration{
		Repositories:    []string{"a/b"},
		Sources:         []string{"dependabot"},
		MinimumSeverity: "low",
	}, overrides{Repositories: []string{"c/d"}, Sources: []string{"secret-scanning"}, MinimumSeverity: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(resolved.Repositories, []string{"c/d"}) || !slices.Equal(resolved.Sources, []Source{SourceSecretScanning}) ||
		resolved.MinimumSeverity != SeverityHigh {
		t.Errorf("resolved = %+v", resolved)
	}
}

func TestResolveSettingsErrors(t *testing.T) {
	repo := []string{"a/b"}
	cases := map[string]struct {
		cfg   config.VulnerabilitiesConfiguration
		flags overrides
		want  string
		code  exitcode.Code
	}{
		"no repositories": {config.VulnerabilitiesConfiguration{}, overrides{}, "no repositories", exitcode.Usage},
		"bad repository in config": {
			config.VulnerabilitiesConfiguration{Repositories: []string{"devex"}}, overrides{}, "owner/name", exitcode.Config,
		},
		"bad repository flag": {
			config.VulnerabilitiesConfiguration{}, overrides{Repositories: []string{"devex"}}, "owner/name", exitcode.Usage,
		},
		"bad source in config": {
			config.VulnerabilitiesConfiguration{Repositories: repo, Sources: []string{"codeql"}}, overrides{}, "unknown source", exitcode.Config,
		},
		"bad source flag": {
			config.VulnerabilitiesConfiguration{Repositories: repo}, overrides{Sources: []string{"codeql"}}, "unknown source", exitcode.Usage,
		},
		"bad severity in config": {
			config.VulnerabilitiesConfiguration{Repositories: repo, MinimumSeverity: "urgent"}, overrides{}, "unknown severity", exitcode.Config,
		},
		"bad severity flag": {
			config.VulnerabilitiesConfiguration{Repositories: repo}, overrides{MinimumSeverity: "urgent"}, "unknown severity", exitcode.Usage,
		},
		"jira without project": {
			config.VulnerabilitiesConfiguration{
				Repositories: repo,
				Jira:         config.VulnerabilitiesJiraConfiguration{BaseURL: "https://example.atlassian.net"},
			}, overrides{}, "projectKey", exitcode.Config,
		},
		"jira parent not a key": {
			config.VulnerabilitiesConfiguration{
				Repositories: repo,
				Jira: config.VulnerabilitiesJiraConfiguration{
					BaseURL: "https://example.atlassian.net", ProjectKey: "SEC", Parent: "https://example.atlassian.net/browse/INIT-858",
				},
			}, overrides{}, "must be a Jira issue key", exitcode.Config,
		},
		"jira label with space": {
			config.VulnerabilitiesConfiguration{
				Repositories: repo,
				Jira: config.VulnerabilitiesJiraConfiguration{
					BaseURL: "https://example.atlassian.net", ProjectKey: "SEC", Labels: []string{"needs triage"},
				},
			}, overrides{}, "whitespace", exitcode.Config,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := resolveSettings(tc.cfg, tc.flags)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.want)
			}
			if code, _ := exitcode.Marked(err); code != tc.code {
				t.Errorf("code = %s, want %s", code.Label(), tc.code.Label())
			}
		})
	}
}

func TestExampleConfigDecodes(t *testing.T) {
	data := []byte(`vulnerabilities:
  repositories:
    - project-init/infrastructure
  sources: [code-scanning, dependabot, secret-scanning]
  minimumSeverity: medium
  jira:
    baseUrl: https://example.atlassian.net
    projectKey: SEC
    issueType: Task
    parent: INIT-858
    labels: [security]
    priorities:
      critical: Highest
      high: High
`)
	var cfg config.Configuration
	if err := strictyaml.Decode(data, &cfg); err != nil {
		t.Fatal(err)
	}
	resolved, err := resolveSettings(cfg.Vulnerabilities, overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Jira.IssueType != "Task" || resolved.Jira.Parent != "INIT-858" || resolved.Jira.Priorities[SeverityCritical] != "Highest" {
		t.Errorf("jira = %+v", resolved.Jira)
	}
}
