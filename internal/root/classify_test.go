package root

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-github/v74/github"
	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/ui"
	gerror "github.com/project-init/gommon/pkg/errors"
	"github.com/project-init/gommon/pkg/githubclient"
)

func githubStatus(status int) error {
	return fmt.Errorf("list alerts: %w", &github.ErrorResponse{Response: &http.Response{StatusCode: status}, Message: "nope"})
}

func TestClassify(t *testing.T) {
	cases := map[string]struct {
		err     error
		started bool
		want    exitcode.Code
	}{
		"plain failure":           {errors.New("git push failed"), true, exitcode.Failure},
		"before hooks":            {errors.New(`unknown command "x" for "devex"`), false, exitcode.Usage},
		"marked":                  {exitcode.Newf(exitcode.Config, "bad yaml"), true, exitcode.Config},
		"marked before hooks":     {exitcode.Newf(exitcode.Config, "bad yaml"), false, exitcode.Config},
		"missing flag":            {fmt.Errorf("pick: %w", &ui.MissingFlagError{Flag: "yes"}), true, exitcode.Usage},
		"aborted at prompt":       {fmt.Errorf("pick: %w", ui.ErrAborted), true, exitcode.Cancelled},
		"github auth unavailable": {fmt.Errorf("token: %w", githubclient.ErrAuthUnavailable), true, exitcode.Auth},
		"jira 401":                {fmt.Errorf("search: %w", gerror.ErrPermissionDenied), true, exitcode.Auth},
		"jira 403":                {fmt.Errorf("create: %w", gerror.ErrForbidden), true, exitcode.Auth},
		"github 401":              {githubStatus(http.StatusUnauthorized), true, exitcode.Auth},
		"github 403":              {githubStatus(http.StatusForbidden), true, exitcode.Auth},
		"github 404":              {githubStatus(http.StatusNotFound), true, exitcode.Failure},
		"github 502":              {githubStatus(http.StatusBadGateway), true, exitcode.Unavailable},
		"github rate limit":       {fmt.Errorf("list: %w", &github.RateLimitError{Message: "limit"}), true, exitcode.Unavailable},
		"gommon rate limit":       {fmt.Errorf("list: %w", githubclient.ErrRateLimited), true, exitcode.Unavailable},
		"jira 503":                {fmt.Errorf("search: %w", gerror.ErrServiceUnavailable), true, exitcode.Unavailable},
		"timeout":                 {fmt.Errorf("fetch: %w", context.DeadlineExceeded), true, exitcode.Unavailable},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := classify(context.Background(), tc.err, tc.started); got != tc.want {
				t.Errorf("classify() = %s, want %s", got.Label(), tc.want.Label())
			}
		})
	}
}

func TestClassifyCancelledContextWins(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := classify(ctx, exitcode.Newf(exitcode.Config, "half-read"), true); got != exitcode.Cancelled {
		t.Errorf("classify() = %s, want cancelled", got.Label())
	}
}

func TestRunReportsCodeAndCategory(t *testing.T) {
	cases := map[string]struct {
		args []string
		code exitcode.Code
		want []string
	}{
		"unknown command": {[]string{"nosuch"}, exitcode.Usage, []string{"Error (usage, exit 2): unknown command", "Run 'devex --help' for usage."}},
		"unknown flag":    {[]string{"sre", "keygen", "--bogus"}, exitcode.Usage, []string{"unknown flag: --bogus", "Run 'devex sre keygen --help'"}},
		"bad flag value":  {[]string{"sre", "keygen", "--length", "abc"}, exitcode.Usage, []string{"invalid argument"}},
		"bad output":      {[]string{"version", "--output", "yaml"}, exitcode.Usage, []string{"--output must be text or json"}},
		"missing config dir": {
			[]string{"sre", "keygen", "--config-dir", "/devex-test-no-such-dir"}, exitcode.Config,
			[]string{"Error (config, exit 3): config dir"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(context.Background(), tc.args, &stderr)
			if code != int(tc.code) {
				t.Errorf("exit code = %d, want %d; stderr:\n%s", code, tc.code, stderr.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
				}
			}
		})
	}
}

func TestReportKeepsPlainFailures(t *testing.T) {
	var stderr bytes.Buffer
	report(&stderr, nil, errors.New("git push failed"), exitcode.Failure)
	if stderr.String() != "Error: git push failed\n" {
		t.Errorf("report() = %q", stderr.String())
	}
}
