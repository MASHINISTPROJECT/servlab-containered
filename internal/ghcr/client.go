package ghcr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultAPIBase = "https://api.github.com"
	maxBodyBytes   = 2 << 20
	cacheTTL       = 45 * time.Second
)

var namespacePattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
var packageNamePattern = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9_]+)*$`)
var imageTagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

type Package struct {
	Name         string `json:"name"`
	Owner        string `json:"owner"`
	Image        string `json:"image"`
	Visibility   string `json:"visibility"`
	UpdatedAt    string `json:"updatedAt"`
	VersionCount int    `json:"versionCount"`
	URL          string `json:"url"`
}

type PackageResponse struct {
	Owner    string    `json:"owner"`
	Scope    string    `json:"scope"`
	Page     int       `json:"page"`
	PageSize int       `json:"pageSize"`
	HasNext  bool      `json:"hasNext"`
	Packages []Package `json:"packages"`
}

type TagVersion struct {
	ID        int64    `json:"id"`
	Digest    string   `json:"digest"`
	Tags      []string `json:"tags"`
	CreatedAt string   `json:"createdAt"`
}

type TagResponse struct {
	Owner       string       `json:"owner"`
	Scope       string       `json:"scope"`
	PackageName string       `json:"packageName"`
	Page        int          `json:"page"`
	PageSize    int          `json:"pageSize"`
	HasNext     bool         `json:"hasNext"`
	Versions    []TagVersion `json:"versions"`
}

type cacheEntry[T any] struct {
	value   T
	expires time.Time
}

type Client struct {
	httpClient *http.Client
	apiBase    string
	mu         sync.Mutex
	packages   map[string]cacheEntry[PackageResponse]
	tags       map[string]cacheEntry[TagResponse]
}

func NewClient() *Client { return newClient(defaultAPIBase, &http.Client{Timeout: 8 * time.Second}) }

func newClient(apiBase string, httpClient *http.Client) *Client {
	return &Client{httpClient: httpClient, apiBase: strings.TrimRight(apiBase, "/"), packages: make(map[string]cacheEntry[PackageResponse]), tags: make(map[string]cacheEntry[TagResponse])}
}

func (c *Client) ListPackages(ctx context.Context, owner, scope string, page, pageSize int) (PackageResponse, error) {
	owner = strings.TrimSpace(owner)
	scope = strings.ToLower(strings.TrimSpace(scope))
	if !namespacePattern.MatchString(owner) {
		return PackageResponse{}, errors.New("owner must be a valid GitHub username or organization")
	}
	if scope != "user" && scope != "org" {
		return PackageResponse{}, errors.New("scope must be user or org")
	}
	if page < 1 || page > 10 {
		return PackageResponse{}, errors.New("page must be between 1 and 10")
	}
	if pageSize < 1 || pageSize > 30 {
		return PackageResponse{}, errors.New("page size must be between 1 and 30")
	}
	key := fmt.Sprintf("%s:%s:%d:%d", scope, strings.ToLower(owner), page, pageSize)
	if cached, ok := c.getPackages(key); ok {
		return cached, nil
	}

	path := "/users/"
	if scope == "org" {
		path = "/orgs/"
	}
	query := url.Values{"package_type": {"container"}, "visibility": {"public"}, "page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(pageSize)}}
	request, err := c.newRequest(ctx, path+url.PathEscape(owner)+"/packages?"+query.Encode())
	if err != nil {
		return PackageResponse{}, err
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return PackageResponse{}, fmt.Errorf("GitHub Packages request failed: %w", err)
	}
	defer response.Body.Close()
	if err := checkResponse(response); err != nil {
		return PackageResponse{}, err
	}
	var payload []struct {
		Name         string `json:"name"`
		Visibility   string `json:"visibility"`
		UpdatedAt    string `json:"updated_at"`
		VersionCount int    `json:"version_count"`
		HTMLURL      string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBodyBytes)).Decode(&payload); err != nil {
		return PackageResponse{}, fmt.Errorf("decode GitHub package list: %w", err)
	}
	result := PackageResponse{Owner: owner, Scope: scope, Page: page, PageSize: pageSize, HasNext: hasNext(response.Header.Get("Link")), Packages: make([]Package, 0, len(payload))}
	for _, item := range payload {
		name := strings.ToLower(strings.TrimSpace(item.Name))
		if !packageNamePattern.MatchString(name) {
			continue
		}
		result.Packages = append(result.Packages, Package{Name: name, Owner: owner, Image: "ghcr.io/" + strings.ToLower(owner) + "/" + name, Visibility: item.Visibility, UpdatedAt: item.UpdatedAt, VersionCount: item.VersionCount, URL: item.HTMLURL})
	}
	c.putPackages(key, result)
	return result, nil
}

func (c *Client) ListTags(ctx context.Context, owner, scope, packageName string, page, pageSize int) (TagResponse, error) {
	owner = strings.TrimSpace(owner)
	scope = strings.ToLower(strings.TrimSpace(scope))
	packageName = strings.ToLower(strings.TrimSpace(packageName))
	if !namespacePattern.MatchString(owner) {
		return TagResponse{}, errors.New("owner must be a valid GitHub username or organization")
	}
	if scope != "user" && scope != "org" {
		return TagResponse{}, errors.New("scope must be user or org")
	}
	if !packageNamePattern.MatchString(packageName) {
		return TagResponse{}, errors.New("invalid package name")
	}
	if page < 1 || page > 10 {
		return TagResponse{}, errors.New("page must be between 1 and 10")
	}
	if pageSize < 1 || pageSize > 100 {
		return TagResponse{}, errors.New("page size must be between 1 and 100")
	}
	key := fmt.Sprintf("%s:%s:%s:%d:%d", scope, strings.ToLower(owner), packageName, page, pageSize)
	if cached, ok := c.getTags(key); ok {
		return cached, nil
	}

	path := "/users/"
	if scope == "org" {
		path = "/orgs/"
	}
	query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(pageSize)}}
	request, err := c.newRequest(ctx, path+url.PathEscape(owner)+"/packages/container/"+url.PathEscape(packageName)+"/versions?"+query.Encode())
	if err != nil {
		return TagResponse{}, err
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return TagResponse{}, fmt.Errorf("GitHub package versions request failed: %w", err)
	}
	defer response.Body.Close()
	if err := checkResponse(response); err != nil {
		return TagResponse{}, err
	}
	var payload []struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		CreatedAt string `json:"created_at"`
		Metadata  struct {
			Container struct {
				Tags []string `json:"tags"`
			} `json:"container"`
		} `json:"metadata"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBodyBytes)).Decode(&payload); err != nil {
		return TagResponse{}, fmt.Errorf("decode GitHub package versions: %w", err)
	}
	result := TagResponse{Owner: owner, Scope: scope, PackageName: packageName, Page: page, PageSize: pageSize, HasNext: hasNext(response.Header.Get("Link")), Versions: make([]TagVersion, 0, len(payload))}
	for _, item := range payload {
		tags := make([]string, 0, len(item.Metadata.Container.Tags))
		for _, tag := range item.Metadata.Container.Tags {
			tag = strings.TrimSpace(tag)
			if imageTagPattern.MatchString(tag) {
				tags = append(tags, tag)
			}
		}
		result.Versions = append(result.Versions, TagVersion{ID: item.ID, Digest: item.Name, Tags: tags, CreatedAt: item.CreatedAt})
	}
	c.putTags(key, result)
	return result, nil
}

func (c *Client) newRequest(ctx context.Context, path string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiBase+path, nil)
	if err != nil {
		return nil, fmt.Errorf("create GitHub request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	request.Header.Set("User-Agent", "ServLab-Containered/0.5.0")
	return request, nil
}

func checkResponse(response *http.Response) error {
	switch response.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return errors.New("public GitHub Container Registry package was not found")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return errors.New("GitHub API rate limit reached or access denied; wait briefly or try another public namespace")
	default:
		return fmt.Errorf("GitHub Packages returned HTTP %d", response.StatusCode)
	}
}

func hasNext(linkHeader string) bool {
	for _, part := range strings.Split(linkHeader, ",") {
		if strings.Contains(part, `rel="next"`) {
			return true
		}
	}
	return false
}

func (c *Client) getPackages(key string) (PackageResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.packages[key]
	if !ok {
		return PackageResponse{}, false
	}
	if time.Now().After(entry.expires) {
		delete(c.packages, key)
		return PackageResponse{}, false
	}
	entry.value.Packages = append([]Package(nil), entry.value.Packages...)
	return entry.value, true
}
func (c *Client) putPackages(key string, value PackageResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.packages) >= 128 {
		c.packages = make(map[string]cacheEntry[PackageResponse])
	}
	value.Packages = append([]Package(nil), value.Packages...)
	c.packages[key] = cacheEntry[PackageResponse]{value: value, expires: time.Now().Add(cacheTTL)}
}
func (c *Client) getTags(key string) (TagResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.tags[key]
	if !ok {
		return TagResponse{}, false
	}
	if time.Now().After(entry.expires) {
		delete(c.tags, key)
		return TagResponse{}, false
	}
	entry.value.Versions = cloneVersions(entry.value.Versions)
	return entry.value, true
}
func (c *Client) putTags(key string, value TagResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.tags) >= 256 {
		c.tags = make(map[string]cacheEntry[TagResponse])
	}
	value.Versions = cloneVersions(value.Versions)
	c.tags[key] = cacheEntry[TagResponse]{value: value, expires: time.Now().Add(cacheTTL)}
}
func cloneVersions(in []TagVersion) []TagVersion {
	out := make([]TagVersion, len(in))
	copy(out, in)
	for i := range out {
		out[i].Tags = append([]string(nil), out[i].Tags...)
	}
	return out
}
