package api

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

func (h *Handlers) ListGHCRPackages(w http.ResponseWriter, r *http.Request) {
	owner := strings.TrimSpace(r.URL.Query().Get("owner"))
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	if owner == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "owner is required"})
		return
	}
	page, err := queryInt(r, "page", 1)
	if err != nil || page < 1 || page > 10 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "page must be between 1 and 10"})
		return
	}
	pageSize, err := queryInt(r, "per_page", 20)
	if err != nil || pageSize < 1 || pageSize > 30 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "per_page must be between 1 and 30"})
		return
	}
	result, err := h.ghcr.ListPackages(r.Context(), owner, scope, page, pageSize)
	if err != nil {
		h.logger.Warn("GitHub Container Registry package listing failed", "owner_length", len(owner), "error_type", errorType(err))
		writeGHCRError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handlers) ListGHCRTags(w http.ResponseWriter, r *http.Request) {
	owner := mux.Vars(r)["owner"]
	name := mux.Vars(r)["name"]
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	page, err := queryInt(r, "page", 1)
	if err != nil || page < 1 || page > 10 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "page must be between 1 and 10"})
		return
	}
	pageSize, err := queryInt(r, "per_page", 50)
	if err != nil || pageSize < 1 || pageSize > 100 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "per_page must be between 1 and 100"})
		return
	}
	result, err := h.ghcr.ListTags(r.Context(), owner, scope, name, page, pageSize)
	if err != nil {
		h.logger.Warn("GitHub Container Registry tag listing failed", "owner_length", len(owner), "error_type", errorType(err))
		writeGHCRError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeGHCRError(w http.ResponseWriter, err error) {
	message := err.Error()
	lower := strings.ToLower(message)
	status := http.StatusBadGateway
	if strings.Contains(lower, "must be") || strings.Contains(lower, "invalid") || strings.Contains(lower, "scope must") {
		status = http.StatusBadRequest
	}
	if strings.Contains(lower, "rate limit") || strings.Contains(lower, "access denied") {
		status = http.StatusTooManyRequests
	}
	if strings.Contains(lower, "not found") {
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]string{"error": message})
}
