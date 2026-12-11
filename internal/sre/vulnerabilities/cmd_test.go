package vulnerabilities

import (
	"bytes"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/ui"
)

func ticketAlerts() []Alert {
	return []Alert{
		{Repository: "o/r", Source: SourceDependabot, Number: 1, Severity: SeverityHigh, Title: "New one"},
		{
			Repository: "o/r", Source: SourceCodeScanning, Number: 5, Severity: SeverityHigh,
			Ticket: &Ticket{Key: "SEC-7", URL: "https://example.atlassian.net/jira/browse/SEC-7", Status: "Done", Summary: "Old ticket"},
		},
	}
}

func TestPrintTicketsDryRunShowsExistingTickets(t *testing.T) {
	var out, errOut bytes.Buffer
	u := ui.NewWithStreams(strings.NewReader(""), &out, &errOut, ui.Options{})
	printTickets(u, ticketAlerts(), "SEC under INIT-858", true)

	for _, want := range []string{
		"o/r/dependabot/1", "would create", "[o/r] high dependabot alert #1: New one",
		"o/r/code-scanning/5", "already filed (Done)", "SEC-7", "Old ticket",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, out.String())
		}
	}
	if want := "Would file 1 new ticket in SEC under INIT-858. 1 alert already had a ticket and was left alone"; !strings.Contains(errOut.String(), want) {
		t.Errorf("stderr lacks %q:\n%s", want, errOut.String())
	}
}

func TestPrintTicketsAfterFiling(t *testing.T) {
	alerts := ticketAlerts()
	alerts[0].Ticket = &Ticket{Key: "SEC-9", URL: "https://example.atlassian.net/jira/browse/SEC-9", Summary: "New one", Created: true}
	var out, errOut bytes.Buffer
	u := ui.NewWithStreams(strings.NewReader(""), &out, &errOut, ui.Options{})
	printTickets(u, alerts, "SEC", false)

	if !strings.Contains(out.String(), "created") || !strings.Contains(out.String(), "SEC-9") {
		t.Errorf("stdout lacks the created ticket:\n%s", out.String())
	}
	if want := "Filed 1 new ticket in SEC. 1 alert already had a ticket"; !strings.Contains(errOut.String(), want) {
		t.Errorf("stderr lacks %q:\n%s", want, errOut.String())
	}
}
