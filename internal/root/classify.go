package root

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/google/go-github/v74/github"
	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/ui"
	gerror "github.com/project-init/gommon/pkg/errors"
	"github.com/project-init/gommon/pkg/githubclient"
)

// classify picks the exit code for err, the error a run ended with. A cancelled run is always
// Cancelled; otherwise a code the error was marked with wins. An unmarked error before the root's
// PersistentPreRunE started is Cobra rejecting the command line, so it is Usage. The rest are
// recognized by the GitHub and Jira clients' error types and sentinels, and default to Failure.
func classify(ctx context.Context, err error, started bool) exitcode.Code {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, ui.ErrAborted) {
		return exitcode.Cancelled
	}
	if code, ok := exitcode.Marked(err); ok {
		return code
	}
	var missingFlag *ui.MissingFlagError
	if !started || errors.As(err, &missingFlag) {
		return exitcode.Usage
	}
	if isAuth(err) {
		return exitcode.Auth
	}
	if isUnavailable(err) {
		return exitcode.Unavailable
	}
	return exitcode.Failure
}

// isAuth reports credentials that are missing, rejected, or lack permission. Jira's client maps
// 401 to ErrPermissionDenied and 403 to ErrForbidden. GitHub reports a rate limit as its own
// error type rather than an ErrorResponse, so a 403 here is a permission problem.
func isAuth(err error) bool {
	if errors.Is(err, githubclient.ErrAuthUnavailable) || errors.Is(err, githubclient.ErrAuthTimedOut) ||
		errors.Is(err, gerror.ErrPermissionDenied) || errors.Is(err, gerror.ErrForbidden) {
		return true
	}
	var response *github.ErrorResponse
	if errors.As(err, &response) && response.Response != nil {
		status := response.Response.StatusCode
		return status == http.StatusUnauthorized || status == http.StatusForbidden
	}
	return false
}

// isUnavailable reports a remote service that was rate-limited, failing, or too slow, which a
// later retry may get past.
func isUnavailable(err error) bool {
	for _, sentinel := range []error{
		githubclient.ErrRateLimited,
		gerror.ErrTooManyRequests,
		gerror.ErrInternalServerError,
		gerror.ErrBadGateway,
		gerror.ErrServiceUnavailable,
		gerror.ErrTimeout,
		context.DeadlineExceeded,
	} {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	var rateLimit *github.RateLimitError
	var abuseLimit *github.AbuseRateLimitError
	if errors.As(err, &rateLimit) || errors.As(err, &abuseLimit) {
		return true
	}
	var response *github.ErrorResponse
	if errors.As(err, &response) && response.Response != nil {
		status := response.Response.StatusCode
		return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
