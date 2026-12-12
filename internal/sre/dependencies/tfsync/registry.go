package tfsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// ErrNotFound reports a module or provider the registry does not list.
var ErrNotFound = errors.New("not found")

const (
	terraformRegistry = "registry.terraform.io"
	opentofuRegistry  = "registry.opentofu.org"
	maxBody           = 32 << 20
)

// Client lists versions from the Terraform and OpenTofu registry APIs. It is safe for
// concurrent use.
type Client struct {
	// HTTP is the client used for every request. Nil uses http.DefaultClient.
	HTTP *http.Client
}

// Versions implements Registry. With no host it asks registry.terraform.io, then
// registry.opentofu.org when the first does not list the address.
func (c Client) Versions(ctx context.Context, kind Kind, host, address string) ([]string, error) {
	if host != "" {
		return c.versions(ctx, kind, host, address)
	}
	versions, err := c.versions(ctx, kind, terraformRegistry, address)
	if errors.Is(err, ErrNotFound) {
		return c.versions(ctx, kind, opentofuRegistry, address)
	}

	return versions, err
}

func (c Client) versions(ctx context.Context, kind Kind, host, address string) ([]string, error) {
	u := url.URL{Scheme: "https", Host: host, Path: "/v1/" + string(kind) + "s/" + address + "/versions"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, fmt.Errorf("%s on %s: %w", address, host, ErrNotFound)
	default:
		return nil, fmt.Errorf("%s on %s: registry returned %s", address, host, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}

	return parseVersions(kind, body)
}

type versionEntry struct {
	Version string `json:"version"`
}

// parseVersions reads the two response shapes: a module's list sits under modules[0].versions,
// a provider's under versions.
func parseVersions(kind Kind, body []byte) ([]string, error) {
	var doc struct {
		Modules []struct {
			Versions []versionEntry `json:"versions"`
		} `json:"modules"`
		Versions []versionEntry `json:"versions"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	entries := doc.Versions
	if kind == Module {
		entries = nil
		for _, m := range doc.Modules {
			entries = append(entries, m.Versions...)
		}
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Version
	}

	return out, nil
}
