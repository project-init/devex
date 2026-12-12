package vulnerabilities

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/sre/config"
	"github.com/project-init/devex/internal/ui"
	"github.com/spf13/cobra"
)

const convertFlag = "convert-to-tickets"

// options are the command's behavior flags, beside the settings they override.
type options struct {
	Convert bool
	DryRun  bool
}

func Command() *cobra.Command {
	var flags overrides
	var opts options
	cmd := &cobra.Command{
		Use:     "vulnerabilities",
		Aliases: []string{"vulns"},
		Short:   "List open GitHub security alerts and file Jira tickets for them",
		Long: "List the open code scanning, Dependabot, and (optionally) secret scanning alerts in the repositories " +
			"under vulnerabilities.repositories in .sre/vulnerabilities.yaml, most severe first. When the config names " +
			"a Jira project and JIRA_EMAIL and JIRA_API_KEY are set, each alert shows its Jira ticket, and the command " +
			"offers to file tickets for alerts without one; --convert-to-tickets files them without asking. A ticket " +
			"is filed once per alert, even after it is closed. GitHub auth comes from GITHUB_TOKEN or `gh auth token`.",
		Example: "  devex sre vulnerabilities\n" +
			"  devex sre vulnerabilities --min-severity high\n" +
			"  devex sre vulnerabilities --repo project-init/infrastructure --source code-scanning\n" +
			"  devex sre vulnerabilities --convert-to-tickets --dry-run\n" +
			"  devex sre vulnerabilities --convert-to-tickets",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{config.OptionalAnnotation: "true", ui.JSONAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var cfg config.VulnerabilitiesConfiguration
			if loaded, ok := config.GetConfig(cmd.Context()); ok {
				cfg = loaded.Vulnerabilities
			}
			resolved, err := resolveSettings(cfg, flags)
			if err != nil {
				return err
			}
			return run(cmd.Context(), ui.New(cmd), resolved, opts)
		},
	}
	cmd.Flags().StringSliceVar(&flags.Repositories, "repo", nil,
		"repository to scan as owner/name, repeatable; replaces vulnerabilities.repositories")
	cmd.Flags().StringSliceVar(&flags.Sources, "source", nil,
		"alert source to read: code-scanning, dependabot, or secret-scanning, repeatable; replaces vulnerabilities.sources")
	cmd.Flags().StringVar(&flags.MinimumSeverity, "min-severity", "",
		"lowest severity to report: low, medium, high, or critical; replaces vulnerabilities.minimumSeverity")
	cmd.Flags().BoolVar(&opts.Convert, convertFlag, false,
		"file a Jira ticket for each listed alert without one, without asking")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false,
		"with --convert-to-tickets, show the tickets that would be filed without filing them")
	return cmd
}

// report is the --output json document.
type report struct {
	Alerts  []Alert   `json:"alerts"`
	Skipped []skipped `json:"skipped,omitempty"`
	// Planned lists the ticket summaries a --dry-run would file.
	Planned []planned `json:"planned,omitempty"`
}

type planned struct {
	Alert   string `json:"alert"`
	Summary string `json:"summary"`
}

func run(ctx context.Context, u *ui.UI, s settings, opts options) error {
	if opts.DryRun && !opts.Convert {
		return exitcode.Newf(exitcode.Usage, "--dry-run applies only with --%s", convertFlag)
	}
	if opts.Convert && s.Jira == nil {
		return exitcode.Newf(exitcode.Config, "--%s needs vulnerabilities.jira.baseUrl and vulnerabilities.jira.projectKey in .sre/vulnerabilities.yaml", convertFlag)
	}

	client, err := newGitHubClient()
	if err != nil {
		return err
	}
	progress := u.Progress("Reading GitHub security alerts", len(s.Repositories)*len(s.Sources))
	result, err := scan(ctx, client, s.Repositories, s.Sources, progress.Step)
	progress.Done()
	if err != nil {
		return err
	}
	for _, skip := range result.Skipped {
		u.Warn("%s: skipped %s: %s", skip.Repository, skip.Source.Label(), skip.Reason)
	}
	alerts := atOrAbove(result.Alerts, s.MinimumSeverity)

	// Tickets are looked up whenever Jira is configured and reachable, so the list shows which
	// alerts are already tracked; filing them needs the same credentials.
	var jira *tracker
	if s.Jira != nil && (opts.Convert || credentialsSet()) {
		if jira, err = newTracker(*s.Jira); err != nil {
			return err
		}
		var tickets map[string]Ticket
		err := u.Spin(ctx, "Reading Jira tickets in "+s.Jira.ProjectKey, func(ctx context.Context) error {
			var err error
			tickets, err = jira.tracked(ctx)
			return err
		})
		if err != nil {
			return err
		}
		for index := range alerts {
			if ticket, ok := tickets[alerts[index].Key()]; ok {
				alerts[index].Ticket = &ticket
			}
		}
	}
	untracked := withoutTicket(alerts)

	if u.JSON() {
		out := report{Alerts: alerts, Skipped: result.Skipped}
		if opts.Convert {
			if opts.DryRun {
				out.Planned = plan(untracked)
			} else if err := fileTickets(ctx, u, jira, alerts); err != nil {
				return err
			}
		}
		if out.Alerts == nil {
			out.Alerts = []Alert{}
		}
		return u.WriteJSON(out)
	}

	printAlerts(u, alerts, jira != nil)
	u.Status("%s", summarize(alerts, len(s.Repositories)))
	if len(alerts) == 0 {
		return nil
	}
	if jira == nil {
		if s.Jira != nil {
			u.Status("Set JIRA_EMAIL and JIRA_API_KEY to see and file Jira tickets for these alerts in %s.", s.Jira.ProjectKey)
		}
		return nil
	}

	if !opts.Convert {
		if len(untracked) == 0 {
			u.Success("Every alert already has a Jira ticket in %s; see the TICKET column.", s.Jira.ProjectKey)
			return nil
		}
		if !u.Interactive() && !u.Yes() {
			u.Status("%d alerts have no Jira ticket and %d already have one; pass --%s to file the missing ones in %s.",
				len(untracked), len(alerts)-len(untracked), convertFlag, s.Jira.ProjectKey)
			return nil
		}
		ok, err := u.Confirm(ctx, fmt.Sprintf("File %d Jira tickets in %s for the alerts without one?", len(untracked), s.Jira.where()))
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
	}
	if !opts.DryRun {
		if err := fileTickets(ctx, u, jira, alerts); err != nil {
			return err
		}
	}
	printTickets(u, alerts, s.Jira.where(), opts.DryRun)
	return nil
}

// fileTickets creates a ticket for each alert in alerts without one, setting its Ticket. On a
// failure it stops: the tickets already filed are found by the next run, so rerunning is safe.
func fileTickets(ctx context.Context, u *ui.UI, jira *tracker, alerts []Alert) error {
	total := len(withoutTicket(alerts))
	progress := u.Progress("Filing Jira tickets", total)
	defer progress.Done()
	filed := 0
	for index := range alerts {
		if alerts[index].Ticket != nil {
			continue
		}
		ticket, err := jira.create(ctx, alerts[index])
		if err != nil {
			if filed > 0 {
				return fmt.Errorf("%w (filed %d of %d tickets first; rerun to file the rest)", err, filed, total)
			}
			return err
		}
		alerts[index].Ticket = &ticket
		filed++
		progress.Step(ticket.Key)
	}
	return nil
}

func printAlerts(u *ui.UI, alerts []Alert, showTickets bool) {
	if len(alerts) == 0 {
		return
	}
	headers := []string{"SEVERITY", "REPOSITORY", "SOURCE", "ALERT", "TITLE", "WHERE"}
	if showTickets {
		headers = append(headers, "TICKET")
	}
	headers = append(headers, "URL")
	rows := make([][]string, 0, len(alerts))
	for _, alert := range alerts {
		row := []string{
			severityCell(u, alert.Severity),
			alert.Repository,
			string(alert.Source),
			"#" + strconv.Itoa(alert.Number),
			truncate(oneLine(alert.Title), 60),
			dash(truncate(alert.Where, 40)),
		}
		if showTickets {
			row = append(row, ticketCell(alert.Ticket))
		}
		rows = append(rows, append(row, alert.URL))
	}
	u.Table(headers, rows)
}

// printTickets lists every alert's ticket after filing, or after a dry run: the ones filed now
// (or that would be), and the ones that already had a ticket and were left alone, so a run that
// files fewer tickets than it lists alerts explains itself.
func printTickets(u *ui.UI, alerts []Alert, where string, dryRun bool) {
	newResult := "created"
	if dryRun {
		newResult = "would create"
	}
	rows := make([][]string, 0, len(alerts))
	fresh := 0
	for _, alert := range alerts {
		ticket := alert.Ticket
		switch {
		case ticket == nil:
			fresh++
			rows = append(rows, []string{alert.Key(), newResult, "-", ticketSummary(alert), "-"})
		case ticket.Created:
			fresh++
			rows = append(rows, []string{alert.Key(), newResult, ticket.Key, dash(ticket.Summary), ticket.URL})
		default:
			result := "already filed"
			if ticket.Status != "" {
				result += " (" + ticket.Status + ")"
			}
			rows = append(rows, []string{alert.Key(), result, ticket.Key, dash(truncate(ticket.Summary, 80)), ticket.URL})
		}
	}
	u.Printf("\n%s\n", u.Heading("Jira tickets in "+where))
	u.Table([]string{"ALERT", "RESULT", "TICKET", "SUMMARY", "URL"}, rows)

	existing := len(alerts) - fresh
	verb := "Filed"
	if dryRun {
		verb = "Would file"
	}
	message := fmt.Sprintf("%s %d new %s in %s.", verb, fresh, plural(fresh, "ticket", "tickets"), where)
	if existing > 0 {
		message += fmt.Sprintf(" %d %s already had a ticket and %s left alone: devex files each alert once, "+
			"even after its ticket is closed.", existing, plural(existing, "alert", "alerts"), plural(existing, "was", "were"))
	}
	if dryRun || fresh == 0 {
		u.Status("%s", message)
		return
	}
	u.Success("%s", message)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func severityCell(u *ui.UI, severity Severity) string {
	switch severity {
	case SeverityCritical, SeverityHigh:
		return u.Bad(severity.String())
	case SeverityMedium:
		return u.Warning(severity.String())
	}
	return severity.String()
}

func ticketCell(ticket *Ticket) string {
	if ticket == nil {
		return "-"
	}
	if ticket.Status != "" {
		return ticket.Key + " (" + ticket.Status + ")"
	}
	return ticket.Key
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func plan(alerts []Alert) []planned {
	out := make([]planned, 0, len(alerts))
	for _, alert := range alerts {
		out = append(out, planned{Alert: alert.Key(), Summary: ticketSummary(alert)})
	}
	return out
}

// atOrAbove returns the alerts at minimum severity or above. An alert whose severity GitHub did
// not report is always kept, since it cannot be ruled out.
func atOrAbove(alerts []Alert, minimum Severity) []Alert {
	kept := make([]Alert, 0, len(alerts))
	for _, alert := range alerts {
		if alert.Severity == SeverityUnknown || alert.Severity >= minimum {
			kept = append(kept, alert)
		}
	}
	return kept
}

func withoutTicket(alerts []Alert) []Alert {
	var untracked []Alert
	for _, alert := range alerts {
		if alert.Ticket == nil {
			untracked = append(untracked, alert)
		}
	}
	return untracked
}

// summarize counts alerts by severity, such as "7 open alerts in 3 repositories: 1 critical, 6 high".
func summarize(alerts []Alert, repositories int) string {
	noun := "repositories"
	if repositories == 1 {
		noun = "repository"
	}
	if len(alerts) == 0 {
		return fmt.Sprintf("No open alerts in %d %s.", repositories, noun)
	}
	counts := make(map[Severity]int)
	for _, alert := range alerts {
		counts[alert.Severity]++
	}
	var parts []string
	for severity := SeverityCritical; severity >= SeverityUnknown; severity-- {
		if counts[severity] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[severity], severity))
		}
	}
	alertNoun := "alerts"
	if len(alerts) == 1 {
		alertNoun = "alert"
	}
	return fmt.Sprintf("%d open %s in %d %s: %s.", len(alerts), alertNoun, repositories, noun, strings.Join(parts, ", "))
}
