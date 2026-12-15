package ghcr

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestListPackagesUsesPublicNamespaceAndCaches(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/orgs/Acme/packages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("package_type") != "container" || r.URL.Query().Get("visibility") != "public" {
			t.Errorf("query = %v", r.URL.Query())
		}
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Link", `<https://api.github.test/orgs/Acme/packages?page=2>; rel="next"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"demo-image","visibility":"public","updated_at":"2026-11-02T12:00:00Z","version_count":4,"html_url":"https://github.com/orgs/Acme/packages/container/package/demo-image"},{"name":"BAD/NAME","visibility":"private"}]`))
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())
	result, err := client.ListPackages(context.Background(), "Acme", "org", 1, 20)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !result.HasNext || result.Owner != "Acme" || len(result.Packages) != 1 {
		t.Fatalf("result = %#v", result)
	}
	if result.Packages[0].Image != "ghcr.io/acme/demo-image" || result.Packages[0].VersionCount != 4 {
		t.Fatalf("package = %#v", result.Packages[0])
	}
	if _, err := client.ListPackages(context.Background(), "Acme", "org", 1, 20); err != nil {
		t.Fatalf("cached list: %v", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want 1", requests.Load())
	}
}

func TestListTagsExtractsTagsAndPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/octocat/packages/container/demo/versions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("per_page") != "50" {
			t.Errorf("query = %v", r.URL.Query())
		}
		w.Header().Set("Link", `<https://api.github.test/users/octocat/packages/container/demo/versions?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[{"id":42,"name":"sha256:abc123","created_at":"2026-10-01T00:00:00Z","metadata":{"container":{"tags":["latest","v1.2.3"]}}},{"id":43,"name":"sha256:def456","metadata":{"container":{"tags":[]}}}]`))
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())
	result, err := client.ListTags(context.Background(), "octocat", "user", "demo", 1, 50)
	if err != nil {
		t.Fatalf("list tags: %v", err)
	}
	if !result.HasNext || len(result.Versions) != 2 || len(result.Versions[0].Tags) != 2 || result.Versions[0].Tags[1] != "v1.2.3" || len(result.Versions[1].Tags) != 0 {
		t.Fatalf("result = %#v", result)
	}
}

func TestGHCRValidation(t *testing.T) {
	client := newClient("http://127.0.0.1:1", &http.Client{})
	for name, run := range map[string]func() error{
		"invalid namespace": func() error {
			_, err := client.ListPackages(context.Background(), "bad/name", "user", 1, 20)
			return err
		},
		"invalid scope": func() error {
			_, err := client.ListPackages(context.Background(), "octocat", "team", 1, 20)
			return err
		},
		"package page cap": func() error {
			_, err := client.ListPackages(context.Background(), "octocat", "user", 11, 20)
			return err
		},
		"bad package name": func() error {
			_, err := client.ListTags(context.Background(), "octocat", "user", "bad/name", 1, 50)
			return err
		},
		"tag page size cap": func() error {
			_, err := client.ListTags(context.Background(), "octocat", "user", "demo", 1, 101)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestGHCRNotFoundReturnsSafeMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer server.Close()
	client := newClient(server.URL, server.Client())
	_, err := client.ListPackages(context.Background(), "missing-user", "user", 1, 20)
	if err == nil || !strings.Contains(err.Error(), "public GitHub Container Registry package was not found") {
		t.Fatalf("error = %v", err)
	}
}
