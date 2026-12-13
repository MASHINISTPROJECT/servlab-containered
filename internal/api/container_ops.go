package api

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

func (h *Handlers) PauseContainer(w http.ResponseWriter, r *http.Request) {
	h.containerAction(w, r, "pause", h.podman.PauseContainer)
}

func (h *Handlers) UnpauseContainer(w http.ResponseWriter, r *http.Request) {
	h.containerAction(w, r, "unpause", h.podman.UnpauseContainer)
}

func (h *Handlers) RemoveContainer(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	if err := h.podman.RemoveContainer(r.Context(), id); err != nil {
		h.internalError(w, "remove container", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) RenameContainer(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	var request struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &request); err != nil || strings.TrimSpace(request.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	if err := h.podman.RenameContainer(r.Context(), id, request.Name); err != nil {
		h.internalError(w, "rename container", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) InspectContainer(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	inspect, err := h.podman.InspectContainer(r.Context(), id)
	if err != nil {
		h.internalError(w, "inspect container", err)
		return
	}
	writeJSON(w, http.StatusOK, inspect)
}
