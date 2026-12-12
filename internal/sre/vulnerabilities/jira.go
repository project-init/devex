package vulnerabilities

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/project-init/gommon/pkg/jiraclient"

	"github.com/project-init/devex/internal/exitcode"
)

const (
	// trackingLabel marks every ticket devex files, so one search finds them all.
	trackingLabel = "devex-vulnerability"
	// propertyKey names the issue property holding the key of the alert a ticket tracks.
	propertyKey = "devex.vulnerabilities"
)

// Ticket is the Jira issue tracking an alert.
type Ticket struct {
	Key     string `json:"key"`
	URL     string `json:"url"`
	Status  string `json:"status,omitempty"`
	Summary string `json:"summary,omitempty"`
	Created bool   `json:"created,omitempty"`
}

// stamp is the propertyKey value on a ticket.
type stamp struct {
	ID  string `json:"id"`
	URL string `json:"url,omitempty"`
}

// tracker finds and files vulnerability tickets in one Jira project.
type tracker struct {
	client   *jiraclient.Client
	settings jiraSettings
}

// credentialsSet reports whether the Jira credentials are in the environment.
func credentialsSet() bool {
	return os.Getenv("JIRA_EMAIL") != "" && os.Getenv("JIRA_API_KEY") != ""
}

func newTracker(settings jiraSettings) (*tracker, error) {
	if !credentialsSet() {
		return nil, exitcode.Newf(exitcode.Auth, "JIRA_EMAIL and JIRA_API_KEY environment variables must be set to read or create Jira tickets")
	}
	httpClient := &http.Client{Timeout: 30 * time.Second}
	return &tracker{
		client:   jiraclient.NewClient(httpClient, settings.BaseURL, os.Getenv("JIRA_EMAIL"), os.Getenv("JIRA_API_KEY")),
		settings: settings,
	}, nil
}

// tracked returns the tickets devex filed in the project, open or closed, by the key of the alert
// each tracks. A closed ticket still counts, so a run never refiles an alert someone closed.
func (t *tracker) tracked(ctx context.Context) (map[string]Ticket, error) {
	search := jiraclient.IssueSearch{
		JQL:        fmt.Sprintf(`project = %q AND labels = %q ORDER BY created ASC`, t.settings.ProjectKey, trackingLabel),
		Fields:     []string{"status", "summary"},
		Properties: []string{propertyKey},
		MaxResults: 100,
	}
	tickets := make(map[string]Ticket)
	for {
		result, err := t.client.SearchIssues(ctx, search)
		if err != nil {
			return nil, fmt.Errorf("search Jira project %s for vulnerability tickets: %w", t.settings.ProjectKey, err)
		}
		for _, issue := range result.Issues {
			raw, ok := issue.Properties[propertyKey]
			if !ok {
				continue
			}
			var value stamp
			if err := json.Unmarshal(raw, &value); err != nil || value.ID == "" {
				continue
			}
			// Results come oldest first, so a duplicate keeps the original ticket.
			if _, exists := tickets[value.ID]; exists {
				continue
			}
			tickets[value.ID] = Ticket{
				Key:     issue.Key,
				URL:     browseURL(t.settings.BaseURL, issue.Key),
				Status:  issueStatus(issue),
				Summary: issueSummary(issue),
			}
		}
		if result.IsLast || result.NextPageToken == "" {
			return tickets, nil
		}
		search.NextPageToken = result.NextPageToken
	}
}

// create files a ticket for alert.
func (t *tracker) create(ctx context.Context, alert Alert) (Ticket, error) {
	response, err := t.client.CreateIssue(ctx, issueBody(t.settings, alert))
	if err != nil {
		return Ticket{}, fmt.Errorf("create Jira ticket for %s: %w", alert.Key(), err)
	}
	return Ticket{Key: response.Key, URL: browseURL(t.settings.BaseURL, response.Key), Summary: ticketSummary(alert), Created: true}, nil
}

// browseURL links the issue key on the Jira site at baseURL, such as
// https://project-init.atlassian.net/jira/browse/INIT-1250.
func browseURL(baseURL, key string) string {
	return strings.TrimSuffix(baseURL, "/") + "/jira/browse/" + key
}

func issueStatus(issue jiraclient.Issue) string {
	var status struct {
		Name string `json:"name"`
	}
	if raw, ok := issue.Fields["status"]; ok {
		_ = json.Unmarshal(raw, &status)
	}
	return status.Name
}

func issueSummary(issue jiraclient.Issue) string {
	var summary string
	if raw, ok := issue.Fields["summary"]; ok {
		_ = json.Unmarshal(raw, &summary)
	}
	return summary
}

// issueBody is the Jira create-issue request for alert.
func issueBody(settings jiraSettings, alert Alert) map[string]any {
	fields := map[string]any{
		"project":     map[string]any{"key": settings.ProjectKey},
		"issuetype":   map[string]any{"name": settings.IssueType},
		"summary":     ticketSummary(alert),
		"description": jiraclient.ADFDescription(ticketDescription(alert), nil, ""),
		"labels":      ticketLabels(settings, alert),
	}
	if settings.Parent != "" {
		fields["parent"] = map[string]any{"key": settings.Parent}
	}
	if priority := settings.Priorities[alert.Severity]; priority != "" {
		fields["priority"] = map[string]any{"name": priority}
	}
	return map[string]any{
		"fields": fields,
		"properties": []map[string]any{
			{"key": propertyKey, "value": stamp{ID: alert.Key(), URL: alert.URL}},
		},
	}
}
