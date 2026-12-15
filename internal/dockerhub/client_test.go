package dockerhub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSearchNormalizesOfficialAndCommunityReferencesAndCaches(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("query") != "nginx" || r.URL.Query().Get("page") != "1" || r.URL.Query().Get("page_size") != "10" {
			t.Errorf("query parameters = %v", r.URL.Query())
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing identifying user agent")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"count":3,"next":"https://hub.docker.com/next?page=2","results":[{"repo_name":"nginx","short_description":"Official image","star_count":10,"pull_count":1000,"repo_owner":"","is_automated":false,"is_official":true},{"repo_name":"bitnami/redis","short_description":"Community image","star_count":2,"pull_count":20,"repo_owner":"","is_automated":true,"is_official":false},{"repo_name":"bad path/with/extra","is_official":false}]}`))
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())
	first, err := client.Search(context.Background(), " nginx ", 1, 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if first.Query != "nginx" || first.Count != 3 || !first.HasNext || len(first.Results) != 2 {
		t.Fatalf("response = %#v", first)
	}
	if first.Results[0].Image != "docker.io/library/nginx" || !first.Results[0].Official || first.Results[0].Pulls != 1000 {
		t.Fatalf("official image = %#v", first.Results[0])
	}
	if first.Results[1].Image != "docker.io/bitnami/redis" || !first.Results[1].Automated {
		t.Fatalf("community image = %#v", first.Results[1])
	}
	second, err := client.Search(context.Background(), "nginx", 1, 10)
	if err != nil {
		t.Fatalf("cached search: %v", err)
	}
	if requests.Load() != 1 || len(second.Results) != 2 {
		t.Fatalf("cache miss: requests=%d results=%d", requests.Load(), len(second.Results))
	}
}

func TestSearchValidatesQueryAndPagination(t *testing.T) {
	client := newClient("http://127.0.0.1:1", &http.Client{})
	for name, args := range map[string]struct {
		query      string
		page, size int
	}{
		"empty query": {"", 1, 10},
		"too long":    {string(make([]byte, 101)), 1, 10},
		"page zero":   {"nginx", 0, 10},
		"page cap":    {"nginx", 26, 10},
		"size cap":    {"nginx", 1, 21},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := client.Search(context.Background(), args.query, args.page, args.size); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestSearchReturnsRateLimitMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer server.Close()
	client := newClient(server.URL, server.Client())
	if _, err := client.Search(context.Background(), "alpine", 1, 10); err == nil || err.Error() != "Docker Hub rate limit reached; wait briefly and try again" {
		t.Fatalf("rate limit error = %v", err)
	}
}
