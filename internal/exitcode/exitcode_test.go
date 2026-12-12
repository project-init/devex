package exitcode

import (
	"errors"
	"fmt"
	"testing"
)

func TestMarkedFindsTheOutermostCode(t *testing.T) {
	inner := New(Auth, errors.New("JIRA_API_KEY is unset"))
	outer := New(Config, fmt.Errorf("load: %w", inner))
	if code, ok := Marked(fmt.Errorf("run: %w", outer)); !ok || code != Config {
		t.Errorf("Marked() = %d, %v, want Config", code, ok)
	}
	if code, ok := Marked(errors.New("plain")); ok || code != Failure {
		t.Errorf("Marked(plain) = %d, %v, want Failure, false", code, ok)
	}
}

func TestNewKeepsTheMessageAndNil(t *testing.T) {
	if New(Usage, nil) != nil {
		t.Error("New(nil) is not nil")
	}
	base := errors.New("boom")
	err := Newf(Usage, "--x: %w", base)
	if err.Error() != "--x: boom" || !errors.Is(err, base) {
		t.Errorf("Newf() = %v", err)
	}
}
