package vulnerabilities

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/go-github/v74/github"
)

func TestPaginateFollowsPagesAndCursors(t *testing.T) {
	var calls []string
	responses := []*github.Response{
		{NextPage: 2},
		{After: "cursor-1"},
		{After: "cursor-1"}, // a repeated cursor ends the listing rather than looping
	}
	alerts, err := paginate(context.Background(), func(page int, after string) ([]Alert, *github.Response, error) {
		calls = append(calls, after)
		response := responses[len(calls)-1]
		return []Alert{{Number: len(calls)}}, response, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 3 || len(calls) != 3 || calls[2] != "cursor-1" {
		t.Errorf("alerts = %d, calls = %v", len(alerts), calls)
	}
}

func TestUnavailable(t *testing.T) {
	forbidden := &github.ErrorResponse{
		Response: &http.Response{StatusCode: http.StatusForbidden},
		Message:  "Advanced Security must be enabled for this repository to use code scanning.",
	}
	if reason, ok := unavailable(forbidden); !ok || reason != forbidden.Message+" (HTTP 403)" {
		t.Errorf("unavailable(403) = %q, %v", reason, ok)
	}
	serverError := &github.ErrorResponse{Response: &http.Response{StatusCode: http.StatusInternalServerError}}
	if _, ok := unavailable(serverError); ok {
		t.Error("a server error was treated as a turned-off source")
	}
	if _, ok := unavailable(errors.New("dial tcp: timeout")); ok {
		t.Error("a transport error was treated as a turned-off source")
	}
}
