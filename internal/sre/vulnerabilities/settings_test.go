package vulnerabilities

import (
	"slices"
	"strings"
	"testing"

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
	cases := map[string]struct {
		cfg  config.VulnerabilitiesConfiguration
		want string
	}{
		"no repositories": {config.VulnerabilitiesConfiguration{}, "no repositories"},
		"bad repository":  {config.VulnerabilitiesConfiguration{Repositories: []string{"devex"}}, "owner/name"},
		"bad source": {
			config.VulnerabilitiesConfiguration{Repositories: []string{"a/b"}, Sources: []string{"codeql"}}, "unknown source",
		},
		"bad severity": {
			config.VulnerabilitiesConfiguration{Repositories: []string{"a/b"}, MinimumSeverity: "urgent"}, "unknown severity",
		},
		"jira without project": {
			config.VulnerabilitiesConfiguration{
				Repositories: []string{"a/b"},
				Jira:         config.VulnerabilitiesJiraConfiguration{BaseURL: "https://example.atlassian.net"},
			}, "projectKey",
		},
		"jira parent not a key": {
			config.VulnerabilitiesConfiguration{
				Repositories: []string{"a/b"},
				Jira: config.VulnerabilitiesJiraConfiguration{
					BaseURL: "https://example.atlassian.net", ProjectKey: "SEC", Parent: "https://example.atlassian.net/browse/INIT-858",
				},
			}, "must be a Jira issue key",
		},
		"jira label with space": {
			config.VulnerabilitiesConfiguration{
				Repositories: []string{"a/b"},
				Jira: config.VulnerabilitiesJiraConfiguration{
					BaseURL: "https://example.atlassian.net", ProjectKey: "SEC", Labels: []string{"needs triage"},
				},
			}, "whitespace",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := resolveSettings(tc.cfg, overrides{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one mentioning %q", err, tc.want)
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
