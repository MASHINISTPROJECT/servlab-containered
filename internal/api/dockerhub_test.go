package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchDockerHubRejectsInvalidParameters(t *testing.T) {
	handler := &Handlers{}
	for _, test := range []struct {
		name  string
		query string
	}{
		{name: "missing query", query: ""},
		{name: "too-long query", query: "q=" + strings.Repeat("x", 101)},
		{name: "control character", query: "q=nginx%0A"},
		{name: "invalid page", query: "q=nginx&page=0"},
		{name: "oversized page size", query: "q=nginx&page_size=21"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "/api/dockerhub/search?"+test.query, nil)
			response := httptest.NewRecorder()
			handler.SearchDockerHub(response, request)
			if response.Code != 400 {
				t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
			}
		})
	}
}
