// Package exitcode names the process exit codes devex uses, so a script or CI job can tell a
// mistake in how devex was called from a failure it might retry. Mark an error with New or
// Newf where its cause is known; internal/root classifies the rest and prints each code's label
// beside the message.
package exitcode

import (
	"errors"
	"fmt"
)

// Code is a process exit code.
type Code int

const (
	// Success means the command did what it was asked.
	Success Code = 0
	// Failure is any error not given a more specific code, such as a failed git command or an
	// API rejecting a request.
	Failure Code = 1
	// Usage means the command line was wrong: an unknown command or flag, a bad flag value or
	// argument, flags that do not combine, or a prompt's flag missing off a terminal. Fix the
	// invocation; retrying it unchanged fails again.
	Usage Code = 2
	// Config means a configuration directory or file is missing, unreadable, or invalid. Fix the
	// file; retrying unchanged fails again.
	Config Code = 3
	// Auth means credentials are missing, rejected, or lack permission, such as an unset
	// JIRA_API_KEY or an HTTP 401 or 403.
	Auth Code = 4
	// Unavailable means a remote service was rate-limited, down, or timed out. Retrying later may
	// succeed.
	Unavailable Code = 5
	// Cancelled means the run was interrupted by Ctrl-C or SIGTERM, or left at a prompt. 130 is
	// the shell's code for a command stopped by SIGINT.
	Cancelled Code = 130
)

var labels = map[Code]string{
	Success:     "success",
	Failure:     "failure",
	Usage:       "usage",
	Config:      "config",
	Auth:        "auth",
	Unavailable: "unavailable",
	Cancelled:   "cancelled",
}

// Label names the code's category, such as "usage".
func (c Code) Label() string {
	if label, ok := labels[c]; ok {
		return label
	}
	return "failure"
}

// Error is an error marked with the exit code devex should end with.
type Error struct {
	Code Code
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// New marks err with code. It returns nil for a nil err, so it can wrap a call's result directly.
func New(code Code, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Code: code, Err: err}
}

// Newf formats an error marked with code, wrapping any %w operand like fmt.Errorf.
func Newf(code Code, format string, args ...any) error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// Marked returns the code of the outermost Error in err's chain, and whether there is one.
func Marked(err error) (Code, bool) {
	var marked *Error
	if errors.As(err, &marked) {
		return marked.Code, true
	}
	return Failure, false
}
