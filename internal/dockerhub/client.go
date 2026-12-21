package dockerhub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	defaultSearchEndpoint = "https://hub.docker.com/v2/search/repositories/"
	maxResponseBytes      = 2 << 20
	cacheTTL              = 45 * time.Second
)

var repositoryPathPattern = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)?$`)

type SearchResult struct {
	Image       string `json:"image"`
	Repository  string `json:"repository"`
	Description string `json:"description"`
	Stars       uint64 `json:"stars"`
	Pulls       uint64 `json:"pulls"`
	Official    bool   `json:"official"`
	Automated   bool   `json:"automated"`
	URL         string `json:"url"`
}

type SearchResponse struct {
	Query    string         `json:"query"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
	Count    int            `json:"count"`
	HasNext  bool           `json:"hasNext"`
	Results  []SearchResult `json:"results"`
}

type cacheEntry struct {
	response SearchResponse
	expires  time.Time
}

type Client struct {
	httpClient *http.Client
	endpoint   string
	mu         sync.Mutex
	cache      map[string]cacheEntry
}

func NewClient() *Client {
	return newClient(defaultSearchEndpoint, &http.Client{Timeout: 8 * time.Second})
}

func newClient(endpoint string, httpClient *http.Client) *Client {
	return &Client{httpClient: httpClient, endpoint: endpoint, cache: make(map[string]cacheEntry)}
}

func (c *Client) Search(ctx context.Context, query string, page, pageSize int) (SearchResponse, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return SearchResponse{}, errors.New("search query is required")
	}
	if len([]rune(query)) > 100 {
		return SearchResponse{}, errors.New("search query must be 100 characters or fewer")
	}
	for _, r := range query {
		if unicode.IsControl(r) {
			return SearchResponse{}, errors.New("search query contains unsupported control characters")
		}
	}
	if page < 1 || page > 25 {
		return SearchResponse{}, errors.New("page must be between 1 and 25")
	}
	if pageSize < 1 || pageSize > 20 {
		return SearchResponse{}, errors.New("page size must be between 1 and 20")
	}

	cacheKey := fmt.Sprintf("%s:%d:%d", strings.ToLower(query), page, pageSize)
	if cached, ok := c.readCache(cacheKey); ok {
		return cached, nil
	}

	endpoint, err := url.Parse(c.endpoint)
	if err != nil {
		return SearchResponse{}, fmt.Errorf("invalid Docker Hub endpoint: %w", err)
	}
	params := endpoint.Query()
	params.Set("query", query)
	params.Set("page", fmt.Sprint(page))
	params.Set("page_size", fmt.Sprint(pageSize))
	endpoint.RawQuery = params.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return SearchResponse{}, fmt.Errorf("create Docker Hub search request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "ServLab-Containered/0.5.0")

	response, err := c.httpClient.Do(request)
	if err != nil {
		return SearchResponse{}, fmt.Errorf("Docker Hub search request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return SearchResponse{}, errors.New("Docker Hub rate limit reached; wait briefly and try again")
	}
	if response.StatusCode != http.StatusOK {
		return SearchResponse{}, fmt.Errorf("Docker Hub search returned HTTP %d", response.StatusCode)
	}
	var payload struct {
		Count   int    `json:"count"`
		Next    string `json:"next"`
		Results []struct {
			RepoName         string `json:"repo_name"`
			ShortDescription string `json:"short_description"`
			StarCount        uint64 `json:"star_count"`
			PullCount        uint64 `json:"pull_count"`
			RepoOwner        string `json:"repo_owner"`
			IsAutomated      bool   `json:"is_automated"`
			IsOfficial       bool   `json:"is_official"`
		} `json:"results"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes))
	if err := decoder.Decode(&payload); err != nil {
		return SearchResponse{}, fmt.Errorf("decode Docker Hub search response: %w", err)
	}
	result := SearchResponse{Query: query, Page: page, PageSize: pageSize, Count: payload.Count, HasNext: payload.Next != "", Results: make([]SearchResult, 0, len(payload.Results))}
	for _, item := range payload.Results {
		repository, err := normalizeRepository(item.RepoName, item.RepoOwner, item.IsOfficial)
		if err != nil {
			continue
		}
		result.Results = append(result.Results, SearchResult{
			Image:       "docker.io/" + repository,
			Repository:  repository,
			Description: item.ShortDescription,
			Stars:       item.StarCount,
			Pulls:       item.PullCount,
			Official:    item.IsOfficial,
			Automated:   item.IsAutomated,
			URL:         "https://hub.docker.com/r/" + repository,
		})
	}
	c.writeCache(cacheKey, result)
	return result, nil
}

func normalizeRepository(repoName, owner string, official bool) (string, error) {
	repository := strings.Trim(strings.ToLower(strings.TrimSpace(repoName)), "/")
	owner = strings.Trim(strings.ToLower(strings.TrimSpace(owner)), "/")
	if repository == "" {
		return "", errors.New("empty repository name")
	}
	if !strings.Contains(repository, "/") {
		if owner != "" {
			repository = owner + "/" + repository
		} else if official {
			repository = "library/" + repository
		} else {
			return "", errors.New("unqualified non-official repository")
		}
	}
	if !repositoryPathPattern.MatchString(repository) {
		return "", errors.New("invalid Docker Hub repository path")
	}
	return repository, nil
}

func (c *Client) readCache(key string) (SearchResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[key]
	if !ok {
		return SearchResponse{}, false
	}
	if time.Now().After(entry.expires) {
		delete(c.cache, key)
		return SearchResponse{}, false
	}
	entry.response.Results = append([]SearchResult(nil), entry.response.Results...)
	return entry.response, true
}

func (c *Client) writeCache(key string, response SearchResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) >= 128 {
		for oldKey, entry := range c.cache {
			if time.Now().After(entry.expires) {
				delete(c.cache, oldKey)
			}
		}
		if len(c.cache) >= 128 {
			c.cache = make(map[string]cacheEntry)
		}
	}
	response.Results = append([]SearchResult(nil), response.Results...)
	c.cache[key] = cacheEntry{response: response, expires: time.Now().Add(cacheTTL)}
}
