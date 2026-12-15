package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

func (h *Handlers) SearchDockerHub(w http.ResponseWriter, r *http.Request) {
	rawQuery := r.URL.Query().Get("q")
	for _, r := range rawQuery {
		if unicode.IsControl(r) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "q contains unsupported control characters"})
			return
		}
	}
	query := strings.TrimSpace(rawQuery)
	if query == "" || len([]rune(query)) > 100 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "q is required and must be 100 characters or fewer"})
		return
	}
	page, err := queryInt(r, "page", 1)
	if err != nil || page < 1 || page > 25 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "page must be between 1 and 25"})
		return
	}
	pageSize, err := queryInt(r, "page_size", 10)
	if err != nil || pageSize < 1 || pageSize > 20 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "page_size must be between 1 and 20"})
		return
	}
	result, err := h.hub.Search(r.Context(), query, page, pageSize)
	if err != nil {
		h.logger.Warn("Docker Hub search failed", "query_length", len([]rune(query)), "error_type", errorType(err))
		status := http.StatusBadGateway
		if strings.Contains(strings.ToLower(err.Error()), "rate limit") {
			status = http.StatusTooManyRequests
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func queryInt(r *http.Request, key string, fallback int) (int, error) {
	value := strings.TrimSpace(r.URL.Query().Get(key))
	if value == "" {
		return fallback, nil
	}
	return strconv.Atoi(value)
}

func errorType(err error) string { return fmt.Sprintf("%T", err) }
