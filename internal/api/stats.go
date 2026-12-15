package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/MASHINISTPROJECT/servlab-containered/internal/podman"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
)

func (h *Handlers) ContainerStats(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(mux.Vars(r)["id"])
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	conn, err := h.ws.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Warn("stats websocket upgrade failed", "error", err)
		return
	}
	defer func() {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		_ = conn.Close()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	conn.SetReadLimit(1024)
	go func() {
		for {
			if _, _, readErr := conn.ReadMessage(); readErr != nil {
				cancel()
				return
			}
		}
	}()

	streamErr := h.podman.StreamContainerStats(ctx, id, func(metrics podman.ContainerMetrics) error {
		if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return err
		}
		return conn.WriteJSON(metrics)
	})
	if streamErr != nil && !errors.Is(streamErr, context.Canceled) {
		h.logger.Warn("container stats stream ended", "container_id", id, "error", streamErr)
		if ctx.Err() == nil {
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			_ = conn.WriteJSON(map[string]string{"type": "error", "error": "metrics_unavailable"})
		}
	}
}
