package api

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/MASHINISTPROJECT/servlab-containered/internal/podman"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/store"
	"github.com/gorilla/mux"
)

type updateEnvRequest struct {
	Env         map[string]string `json:"env"`
	ExpectedEnv map[string]string `json:"expectedEnv"`
	Confirmed   bool              `json:"confirmed"`
}

func (h *Handlers) UpdateContainerEnv(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(mux.Vars(r)["id"])
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	if h.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "rollback storage is not configured"})
		return
	}
	var request updateEnvRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if !request.Confirmed {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "explicit confirmation is required after reviewing the environment diff"})
		return
	}
	if request.Env == nil || request.ExpectedEnv == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "env and expectedEnv must be objects; use empty objects for no variables"})
		return
	}
	if err := validateEnvRequest(request.Env); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	current, err := h.podman.InspectContainer(r.Context(), id)
	if err != nil {
		h.internalError(w, "inspect container environment", err)
		return
	}
	if current.Config == nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Podman did not return container environment configuration"})
		return
	}
	actualEnv := envSliceToMap(current.Config.Env)
	if !sameEnv(actualEnv, request.ExpectedEnv) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "container environment changed since it was loaded; refresh and review the diff again"})
		return
	}
	changed := changedEnvKeys(actualEnv, request.Env)
	if len(changed) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"unchanged": true, "containerId": current.ID})
		return
	}
	updated, err := h.podman.UpdateContainerEnv(r.Context(), current.ID, request.Env)
	if err != nil {
		// Do not log the raw Podman error: some daemons may include container
		// config fragments in diagnostics. The authenticated caller gets it for
		// troubleshooting; environment values themselves are never logged here.
		h.logger.Error("update container environment failed", "container_id", current.ID, "error_type", fmt.Sprintf("%T", err))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	record := store.EnvBackup{
		CurrentContainerID: updated.ContainerID,
		BackupContainerID:  updated.BackupContainerID,
		BackupImage:        updated.BackupImage,
		BackupName:         updated.BackupName,
		OriginalName:       updated.OriginalName,
		WasRunning:         updated.WasRunning,
		WasPaused:          updated.WasPaused,
		CreatedAt:          time.Now().UTC(),
	}
	if err := h.store.SaveEnvBackup(r.Context(), record); err != nil {
		h.logger.Error("save environment rollback state", "container_id", updated.ContainerID, "error", err)
		_, rollbackErr := h.podman.RollbackContainerEnv(r.Context(), updated.ContainerID, podman.EnvBackupRecord{
			CurrentContainerID: record.CurrentContainerID,
			BackupContainerID:  record.BackupContainerID,
			BackupImage:        record.BackupImage,
			BackupName:         record.BackupName,
			OriginalName:       record.OriginalName,
			WasRunning:         record.WasRunning,
			WasPaused:          record.WasPaused,
		})
		if rollbackErr != nil {
			h.logger.Error("automatic rollback after persistence failure failed", "container_id", updated.ContainerID, "error", rollbackErr)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "environment was applied but rollback metadata could not be saved; automatic rollback also failed, use the retained backup image and inspect Podman before retrying"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "environment update was automatically rolled back because rollback metadata could not be saved"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"containerId": updated.ContainerID, "backupContainerId": updated.BackupContainerID,
		"backupImage": updated.BackupImage, "changedKeys": changed,
	})
}

func (h *Handlers) GetContainerEnvBackup(w http.ResponseWriter, r *http.Request) {
	if h.store == nil {
		writeJSON(w, http.StatusOK, map[string]any{"backup": nil})
		return
	}
	backup, exists, err := h.store.GetEnvBackup(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		h.logger.Error("read environment backup", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read rollback state"})
		return
	}
	if !exists {
		writeJSON(w, http.StatusOK, map[string]any{"backup": nil})
		return
	}
	// Return only fields needed for the UI; environment values are never stored here.
	available := false
	if previous, inspectErr := h.podman.InspectContainer(r.Context(), backup.BackupContainerID); inspectErr == nil {
		available = strings.TrimPrefix(previous.Name, "/") == backup.BackupName
	}
	writeJSON(w, http.StatusOK, map[string]any{"backup": map[string]any{
		"backupImage": backup.BackupImage,
		"createdAt":   backup.CreatedAt,
		"available":   available,
	}})
}

func (h *Handlers) RollbackContainerEnv(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(mux.Vars(r)["id"])
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	if h.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "rollback storage is not configured"})
		return
	}
	var request struct {
		Confirmed bool `json:"confirmed"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if !request.Confirmed {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "explicit rollback confirmation is required"})
		return
	}
	backup, exists, err := h.store.GetEnvBackup(r.Context(), id)
	if err != nil {
		h.logger.Error("read environment rollback state", "container_id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read rollback state"})
		return
	}
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no retained environment rollback exists for this container"})
		return
	}
	restoredID, err := h.podman.RollbackContainerEnv(r.Context(), id, podman.EnvBackupRecord{
		CurrentContainerID: backup.CurrentContainerID,
		BackupContainerID:  backup.BackupContainerID,
		BackupImage:        backup.BackupImage,
		BackupName:         backup.BackupName,
		OriginalName:       backup.OriginalName,
		WasRunning:         backup.WasRunning,
		WasPaused:          backup.WasPaused,
	})
	if err != nil {
		h.logger.Error("rollback container environment failed", "container_id", id, "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "rollback did not complete cleanly; review the container state and retained backup before retrying"})
		return
	}
	if err := h.store.DeleteEnvBackup(r.Context(), id); err != nil {
		h.logger.Error("delete consumed environment rollback state", "container_id", id, "error", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"containerId": restoredID, "backupImage": backup.BackupImage})
}

func validateEnvRequest(env map[string]string) error {
	if len(env) > 256 {
		return errors.New("environment contains more than 256 variables")
	}
	total := 0
	for key, value := range env {
		if strings.TrimSpace(key) != key || key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("invalid environment variable name or value for %q", key)
		}
		total += len(key) + len(value) + 1
	}
	if total > 128*1024 {
		return errors.New("environment exceeds the 128 KiB limit")
	}
	return nil
}

func envSliceToMap(items []string) map[string]string {
	result := make(map[string]string, len(items))
	for _, item := range items {
		key, value, _ := strings.Cut(item, "=")
		if key != "" {
			result[key] = value
		}
	}
	return result
}

func sameEnv(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if other, ok := b[key]; !ok || other != value {
			return false
		}
	}
	return true
}

func changedEnvKeys(oldEnv, newEnv map[string]string) []string {
	set := make(map[string]struct{})
	for key, oldValue := range oldEnv {
		newValue, exists := newEnv[key]
		if !exists || newValue != oldValue {
			set[key] = struct{}{}
		}
	}
	for key := range newEnv {
		if _, exists := oldEnv[key]; !exists {
			set[key] = struct{}{}
		}
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
