package vulnerabilities

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/google/go-github/v74/github"
	"github.com/project-init/gommon/pkg/githubclient"
	"golang.org/x/sync/errgroup"

	"github.com/project-init/devex/internal/exitcode"
)

// scanConcurrency bounds the alert listings in flight, which GitHub counts toward its secondary
// rate limits.
const scanConcurrency = 4

const perPage = 100

func newGitHubClient() (*github.Client, error) {
	token, err := githubclient.ResolveToken()
	if err != nil {
		if errors.Is(err, githubclient.ErrAuthUnavailable) {
			return nil, exitcode.Newf(exitcode.Auth, "GitHub auth required (run `gh auth login` or set GITHUB_TOKEN)")
		}
		return nil, err
	}
	return githubclient.New(token, "")
}

// skipped is a repository and source the scan could not read, such as one with code scanning
// turned off.
type skipped struct {
	Repository string `json:"repository"`
	Source     Source `json:"source"`
	Reason     string `json:"reason"`
}

// scanResult is every open alert the scan found, and what it had to skip.
type scanResult struct {
	Alerts  []Alert
	Skipped []skipped
}

// scan lists the open alerts of each source in each repository. A source GitHub refuses for one
// repository, because it is turned off or the token cannot read it, is skipped rather than
// failing the scan; step is called as each listing finishes.
func scan(ctx context.Context, client *github.Client, repositories []string, sources []Source, step func(string)) (scanResult, error) {
	var (
		mu     sync.Mutex
		result scanResult
	)
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(scanConcurrency)
	for _, repository := range repositories {
		owner, name, _ := strings.Cut(repository, "/")
		for _, source := range sources {
			group.Go(func() error {
				alerts, err := listAlerts(ctx, client, owner, name, source)
				defer step(repository + " " + string(source))
				mu.Lock()
				defer mu.Unlock()
				if reason, ok := unavailable(err); ok {
					result.Skipped = append(result.Skipped, skipped{Repository: repository, Source: source, Reason: reason})
					return nil
				}
				if err != nil {
					return fmt.Errorf("list %s alerts for %s: %w", source.Label(), repository, err)
				}
				result.Alerts = append(result.Alerts, alerts...)
				return nil
			})
		}
	}
	if err := group.Wait(); err != nil {
		return scanResult{}, err
	}
	sortAlerts(result.Alerts)
	return result, nil
}

func listAlerts(ctx context.Context, client *github.Client, owner, name string, source Source) ([]Alert, error) {
	repository := owner + "/" + name
	switch source {
	case SourceCodeScanning:
		return paginate(ctx, func(page int, after string) ([]Alert, *github.Response, error) {
			options := &github.AlertListOptions{State: "open", ListOptions: github.ListOptions{Page: page, PerPage: perPage}}
			options.After = after
			found, response, err := client.CodeScanning.ListAlertsForRepo(ctx, owner, name, options)
			return convert(found, func(a *github.Alert) Alert { return fromCodeScanning(repository, a) }), response, err
		})
	case SourceDependabot:
		return paginate(ctx, func(page int, after string) ([]Alert, *github.Response, error) {
			options := &github.ListAlertsOptions{State: github.Ptr("open"), ListOptions: github.ListOptions{Page: page, PerPage: perPage}}
			options.After = after
			found, response, err := client.Dependabot.ListRepoAlerts(ctx, owner, name, options)
			return convert(found, func(a *github.DependabotAlert) Alert { return fromDependabot(repository, a) }), response, err
		})
	case SourceSecretScanning:
		return paginate(ctx, func(page int, after string) ([]Alert, *github.Response, error) {
			options := &github.SecretScanningAlertListOptions{State: "open", ListOptions: github.ListOptions{Page: page, PerPage: perPage}}
			options.After = after
			found, response, err := client.SecretScanning.ListAlertsForRepo(ctx, owner, name, options)
			return convert(found, func(a *github.SecretScanningAlert) Alert { return fromSecretScanning(repository, a) }), response, err
		})
	}
	return nil, fmt.Errorf("unknown source %q", source)
}

// paginate calls list until GitHub reports no further page. GitHub pages alert listings by page
// number or, for some endpoints, by an after cursor in the Link header; paginate follows either.
func paginate(ctx context.Context, list func(page int, after string) ([]Alert, *github.Response, error)) ([]Alert, error) {
	var all []Alert
	page, after := 0, ""
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		alerts, response, err := list(page, after)
		if err != nil {
			return nil, err
		}
		all = append(all, alerts...)
		switch {
		case response.NextPage != 0:
			page, after = response.NextPage, ""
		case response.After != "" && response.After != after:
			page, after = 0, response.After
		default:
			return all, nil
		}
	}
}

func convert[T any](found []T, fn func(T) Alert) []Alert {
	alerts := make([]Alert, 0, len(found))
	for _, item := range found {
		alerts = append(alerts, fn(item))
	}
	return alerts
}

// unavailable reports whether err is GitHub refusing a listing because the feature is off for
// the repository, or the token cannot read it, and returns GitHub's reason.
func unavailable(err error) (string, bool) {
	var response *github.ErrorResponse
	if !errors.As(err, &response) || response.Response == nil {
		return "", false
	}
	switch response.Response.StatusCode {
	case http.StatusForbidden, http.StatusNotFound:
		reason := response.Message
		if reason == "" {
			reason = http.StatusText(response.Response.StatusCode)
		}
		return fmt.Sprintf("%s (HTTP %d)", reason, response.Response.StatusCode), true
	}
	return "", false
}
