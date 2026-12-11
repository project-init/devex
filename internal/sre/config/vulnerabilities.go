package config

// VulnerabilitiesConfiguration configures devex sre vulnerabilities.
type VulnerabilitiesConfiguration struct {
	// Repositories lists the GitHub repositories to scan, each as owner/name.
	Repositories []string `yaml:"repositories"`
	// Sources lists the GitHub alert kinds to read: code-scanning, dependabot, and
	// secret-scanning. Empty means code-scanning and dependabot.
	Sources []string `yaml:"sources"`
	// MinimumSeverity is the lowest severity reported: low, medium, high, or critical. Empty
	// means low, so every open alert is reported.
	MinimumSeverity string `yaml:"minimumSeverity"`
	// Jira names where --convert-to-tickets files tickets. Empty means no ticket conversion.
	Jira VulnerabilitiesJiraConfiguration `yaml:"jira"`
}

// VulnerabilitiesJiraConfiguration names the Jira project vulnerability tickets go to.
type VulnerabilitiesJiraConfiguration struct {
	// BaseURL is the Jira site, such as https://example.atlassian.net.
	BaseURL string `yaml:"baseUrl"`
	// ProjectKey is the project tickets are created in, such as SEC.
	ProjectKey string `yaml:"projectKey"`
	// IssueType is the issue type of each ticket. Empty means Bug.
	IssueType string `yaml:"issueType"`
	// Parent is the key of the issue new tickets are filed under, such as an epic like INIT-858.
	// Empty files them without a parent.
	Parent string `yaml:"parent"`
	// Labels are added to every ticket, beside the devex-vulnerability label devex uses to find
	// the tickets it created.
	Labels []string `yaml:"labels"`
	// Priorities maps an alert severity (low, medium, high, critical) to a Jira priority name.
	// A severity without an entry leaves the ticket at the project's default priority.
	Priorities map[string]string `yaml:"priorities"`
}
