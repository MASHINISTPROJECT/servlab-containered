package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/MASHINISTPROJECT/servlab-containered/internal/dockerhub"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/ghcr"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/podman"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/store"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
)

type Handlers struct {
	podman *podman.Client
	hub    *dockerhub.Client
	ghcr   *ghcr.Client
	store  *store.Store
	logger *slog.Logger
	ws     websocket.Upgrader
}

func NewHandlers(client *podman.Client, logger *slog.Logger, state ...*store.Store) *Handlers {
	h := &Handlers{
		podman: client,
		hub:    dockerhub.NewClient(),
		ghcr:   ghcr.NewClient(),
		logger: logger,
		ws: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin: func(r *http.Request) bool {
				// Only accept same-origin browser websocket connections.
				origin := r.Header.Get("Origin")
				return origin == "" || strings.EqualFold(origin, "http://"+r.Host) || strings.EqualFold(origin, "https://"+r.Host)
			},
		},
	}
	if len(state) > 0 {
		h.store = state[0]
	}
	return h
}

// BearerAuth protects the API. Browser WebSocket clients may pass the same token
// as access_token because the browser WebSocket API cannot set Authorization headers.
func BearerAuth(token string) mux.MiddlewareFunc {
	return BearerAuthProvider(func() string { return token })
}

// BearerAuthProvider supports credentials initialized at runtime, such as the
// token entered on the first-run setup page.
func BearerAuthProvider(tokenProvider func() string) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := tokenProvider()
			provided := ""
			if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
				provided = strings.TrimPrefix(header, "Bearer ")
			} else if websocket.IsWebSocketUpgrade(r) {
				provided = r.URL.Query().Get("access_token")
			}
			if token == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handlers) Health(w http.ResponseWriter, r *http.Request) {
	if err := h.podman.Ping(r.Context()); err != nil {
		h.logger.Error("Podman health check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "error": "Podman did not respond"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) ListContainers(w http.ResponseWriter, r *http.Request) {
	containers, err := h.podman.ListContainers(r.Context(), "")
	if err != nil {
		h.internalError(w, "list containers", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"containers": containers})
}

type createRequest struct {
	Image       string   `json:"image"`
	Name        string   `json:"name,omitempty"`
	Ports       []string `json:"ports,omitempty"` // host:container[/tcp|udp]
	MemoryBytes int64    `json:"memoryBytes,omitempty"`
	CPUQuota    int64    `json:"cpuQuota,omitempty"` // microseconds per 100ms period
}

func (h *Handlers) CreateContainer(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Image) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "image is required"})
		return
	}
	if req.MemoryBytes < 0 || req.CPUQuota < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "resource limits cannot be negative"})
		return
	}
	created, err := h.podman.CreateContainer(r.Context(), podman.CreateOptions{
		Image: req.Image, Name: req.Name, Ports: req.Ports,
		MemoryBytes: req.MemoryBytes, CPUQuota: req.CPUQuota,
	})
	if err != nil {
		h.internalError(w, "create container", err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handlers) StartContainer(w http.ResponseWriter, r *http.Request) {
	h.containerAction(w, r, "start", h.podman.StartContainer)
}
func (h *Handlers) StopContainer(w http.ResponseWriter, r *http.Request) {
	h.containerAction(w, r, "stop", h.podman.StopContainer)
}
func (h *Handlers) RestartContainer(w http.ResponseWriter, r *http.Request) {
	h.containerAction(w, r, "restart", h.podman.RestartContainer)
}

// containerAction deliberately keeps the HTTP methods POST-only via route registration.
func (h *Handlers) containerAction(w http.ResponseWriter, r *http.Request, action string, fn func(ctx context.Context, id string) error) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	if err := fn(r.Context(), id); err != nil {
		h.internalError(w, action+" container", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) ContainerLogs(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	conn, err := h.ws.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Warn("websocket upgrade failed", "error", err)
		return
	}
	defer func() {
		if err := conn.Close(); err != nil {
			h.logger.Debug("close logs websocket", "error", err)
		}
	}()

	writeErr := h.podman.StreamLogs(r.Context(), id, func(line string) error {
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.TextMessage, []byte(line))
	})
	if writeErr != nil && !errors.Is(writeErr, context.Canceled) {
		h.logger.Warn("container log stream ended", "container", id, "error", writeErr)
	}
}

func (h *Handlers) ListImages(w http.ResponseWriter, r *http.Request) {
	images, err := h.podman.ListImages(r.Context())
	if err != nil {
		h.internalError(w, "list images", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"images": images})
}

func (h *Handlers) PullImage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Image string `json:"image"`
	}
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Image) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "image is required"})
		return
	}
	if err := h.podman.PullImage(r.Context(), req.Image); err != nil {
		h.internalError(w, "pull image", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "pulled", "image": req.Image})
}

func (h *Handlers) RemoveImage(w http.ResponseWriter, r *http.Request) {
	if err := h.podman.RemoveImage(r.Context(), mux.Vars(r)["id"]); err != nil {
		h.internalError(w, "remove image", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) ListVolumes(w http.ResponseWriter, r *http.Request) {
	volumes, err := h.podman.ListVolumes(r.Context())
	if err != nil {
		h.internalError(w, "list volumes", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"volumes": volumes})
}

func (h *Handlers) CreateVolume(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	volume, err := h.podman.CreateVolume(r.Context(), req.Name)
	if err != nil {
		h.internalError(w, "create volume", err)
		return
	}
	writeJSON(w, http.StatusCreated, volume)
}

func (h *Handlers) RemoveVolume(w http.ResponseWriter, r *http.Request) {
	if err := h.podman.RemoveVolume(r.Context(), mux.Vars(r)["name"]); err != nil {
		h.internalError(w, "remove volume", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) ListNetworks(w http.ResponseWriter, r *http.Request) {
	networks, err := h.podman.ListNetworks(r.Context())
	if err != nil {
		h.internalError(w, "list networks", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"networks": networks})
}

func (h *Handlers) CreateNetwork(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Driver      string `json:"driver,omitempty"`
		Subnet      string `json:"subnet,omitempty"`
		Gateway     string `json:"gateway,omitempty"`
		Internal    bool   `json:"internal,omitempty"`
		IPv6Enabled bool   `json:"ipv6Enabled,omitempty"`
		DNSEnabled  bool   `json:"dnsEnabled,omitempty"`
	}
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	network, err := h.podman.CreateNetwork(r.Context(), podman.CreateNetworkOptions{
		Name: req.Name, Driver: req.Driver, Subnet: req.Subnet, Gateway: req.Gateway,
		Internal: req.Internal, IPv6Enabled: req.IPv6Enabled, DNSEnabled: req.DNSEnabled,
	})
	if err != nil {
		h.internalError(w, "create network", err)
		return
	}
	writeJSON(w, http.StatusCreated, network)
}

func (h *Handlers) RemoveNetwork(w http.ResponseWriter, r *http.Request) {
	if err := h.podman.RemoveNetwork(r.Context(), mux.Vars(r)["name"]); err != nil {
		h.internalError(w, "remove network", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) internalError(w http.ResponseWriter, operation string, err error) {
	h.logger.Error(operation+" failed", "error", err)
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("%s failed", operation)})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain a single JSON value")
		}
		return fmt.Errorf("invalid trailing JSON data: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("write JSON response", "error", err)
	}
}
