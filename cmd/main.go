package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/MASHINISTPROJECT/servlab-containered/internal/api"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/podman"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/store"
	webassets "github.com/MASHINISTPROJECT/servlab-containered/web"
	"github.com/gorilla/mux"
)

var version = "dev"
var processStartedAt = time.Now()

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	portDefault := envOr("SERVLAB_PORT", "8080")
	socketDefault := envOr("PODMAN_SOCKET", defaultPodmanSocket())
	addrDefault := envOr("SERVLAB_ADDR", "0.0.0.0")
	dbDefault, err := defaultDatabasePath()
	if err != nil {
		return err
	}
	dbDefault = envOr("SERVLAB_DB_PATH", dbDefault)
	port := flag.String("port", portDefault, "HTTP listen port (or SERVLAB_PORT)")
	addr := flag.String("addr", addrDefault, "HTTP bind address (or SERVLAB_ADDR)")
	socket := flag.String("podman-socket", socketDefault, "Podman API socket path/URI (or PODMAN_SOCKET)")
	dbPath := flag.String("db", dbDefault, "SQLite database path (or SERVLAB_DB_PATH)")
	flag.Parse()
	if strings.TrimSpace(*port) == "" {
		return errors.New("port must not be empty")
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	appStore, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := appStore.Close(); closeErr != nil {
			logger.Error("close SQLite database", "error", closeErr)
		}
	}()

	token := strings.TrimSpace(os.Getenv("SERVLAB_TOKEN"))
	if token != "" {
		if err := appStore.SaveAPIToken(context.Background(), token); err != nil {
			return err
		}
		logger.Info("API token loaded from SERVLAB_TOKEN and saved to SQLite", "database", appStore.Path())
	} else {
		token, err = appStore.GetAPIToken(context.Background())
		if errors.Is(err, store.ErrTokenNotFound) {
			token = ""
			logger.Info("First-run setup is required", "database", appStore.Path())
		} else if err != nil {
			return err
		} else {
			logger.Info("API bearer token loaded from SQLite", "database", appStore.Path())
		}
	}
	projectName, err := appStore.GetProjectName(context.Background())
	if err != nil {
		return err
	}
	var currentToken atomic.Value
	currentToken.Store(token)
	var currentProjectName atomic.Value
	currentProjectName.Store(projectName)

	podmanClient, err := podman.NewClient(*socket)
	if err != nil {
		return err
	}

	handlers := api.NewHandlers(podmanClient, logger, appStore)
	router := mux.NewRouter()
	router.HandleFunc("/api/setup-status", func(w http.ResponseWriter, r *http.Request) {
		writeJSONResponse(w, logger, http.StatusOK, map[string]any{
			"configured":  currentToken.Load().(string) != "",
			"projectName": currentProjectName.Load().(string),
			"version":     version,
		})
	}).Methods(http.MethodGet)
	router.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		uptime := time.Since(processStartedAt).Round(time.Second)
		response := versionResponse{
			Version: version, UptimeSeconds: int64(uptime.Seconds()), Uptime: formatUptime(uptime),
			Metrics: systemMetrics{},
		}
		if response.MetricsErrors == nil {
			response.MetricsErrors = make(map[string]string)
		}
		if cpu, err := collectCPUMetrics(); err == nil {
			response.Metrics.CPU = cpu
		} else {
			response.MetricsErrors["cpu"] = err.Error()
		}
		if memory, err := collectMemoryMetrics(); err == nil {
			response.Metrics.Memory = memory
		} else {
			response.MetricsErrors["memory"] = err.Error()
		}
		if disk, err := collectDiskMetrics(); err == nil {
			response.Metrics.Disk = disk
		} else {
			response.MetricsErrors["disk"] = err.Error()
		}
		if len(response.MetricsErrors) == 0 {
			response.MetricsErrors = nil
		}
		writeJSONResponse(w, logger, http.StatusOK, response)
	}).Methods(http.MethodGet)
	router.HandleFunc("/api/setup", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Token       string `json:"token"`
			ProjectName string `json:"projectName"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeJSONResponse(w, logger, http.StatusBadRequest, map[string]string{"error": "invalid setup request"})
			return
		}
		request.Token = strings.TrimSpace(request.Token)
		request.ProjectName = strings.TrimSpace(request.ProjectName)
		if len(request.Token) < 24 {
			writeJSONResponse(w, logger, http.StatusBadRequest, map[string]string{"error": "token must contain at least 24 characters"})
			return
		}
		if utf8.RuneCountInString(request.ProjectName) > 64 {
			writeJSONResponse(w, logger, http.StatusBadRequest, map[string]string{"error": "project name must be 64 characters or fewer"})
			return
		}
		if err := appStore.CompleteSetup(r.Context(), request.Token, request.ProjectName); err != nil {
			if errors.Is(err, store.ErrAlreadySetup) {
				writeJSONResponse(w, logger, http.StatusConflict, map[string]string{"error": "initial setup has already been completed"})
				return
			}
			logger.Error("complete initial setup", "error", err)
			writeJSONResponse(w, logger, http.StatusInternalServerError, map[string]string{"error": "could not save initial settings"})
			return
		}
		if request.ProjectName == "" {
			request.ProjectName = store.DefaultProjectName
		}
		currentToken.Store(request.Token)
		currentProjectName.Store(request.ProjectName)
		logger.Info("Initial setup completed", "project", request.ProjectName, "database", appStore.Path())
		writeJSONResponse(w, logger, http.StatusOK, map[string]any{"configured": true, "projectName": request.ProjectName})
	}).Methods(http.MethodPost)

	apiRouter := router.PathPrefix("/api").Subrouter()
	apiRouter.Use(api.BearerAuthProvider(func() string { return currentToken.Load().(string) }))
	apiRouter.HandleFunc("/health", handlers.Health).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers", handlers.ListContainers).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers", handlers.CreateContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}", handlers.InspectContainer).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers/{id}/env", handlers.UpdateContainerEnv).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/env-backup", handlers.GetContainerEnvBackup).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers/{id}/env-rollback", handlers.RollbackContainerEnv).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}", handlers.RemoveContainer).Methods(http.MethodDelete)
	apiRouter.HandleFunc("/containers/{id}/rename", handlers.RenameContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/pause", handlers.PauseContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/unpause", handlers.UnpauseContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/start", handlers.StartContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/stop", handlers.StopContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/restart", handlers.RestartContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/stats", handlers.ContainerStats).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers/{id}/logs", handlers.ContainerLogs).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers/{id}/terminal", handlers.ContainerTerminal).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers/{id}/exec", handlers.RunContainerCommand).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/files", handlers.ListContainerFiles).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers/{id}/files/download", handlers.DownloadContainerFile).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers/{id}/files/upload", handlers.UploadContainerFile).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/files/action", handlers.ContainerFileAction).Methods(http.MethodPost)
	apiRouter.HandleFunc("/dockerhub/search", handlers.SearchDockerHub).Methods(http.MethodGet)
	apiRouter.HandleFunc("/ghcr/packages", handlers.ListGHCRPackages).Methods(http.MethodGet)
	apiRouter.HandleFunc("/ghcr/packages/{owner}/{name}/tags", handlers.ListGHCRTags).Methods(http.MethodGet)
	apiRouter.HandleFunc("/images", handlers.ListImages).Methods(http.MethodGet)
	apiRouter.HandleFunc("/images/pull", handlers.PullImage).Methods(http.MethodPost)
	apiRouter.HandleFunc("/images/{id}", handlers.RemoveImage).Methods(http.MethodDelete)
	apiRouter.HandleFunc("/volumes", handlers.ListVolumes).Methods(http.MethodGet)
	apiRouter.HandleFunc("/volumes", handlers.CreateVolume).Methods(http.MethodPost)
	apiRouter.HandleFunc("/volumes/{name}", handlers.RemoveVolume).Methods(http.MethodDelete)
	apiRouter.HandleFunc("/networks", handlers.ListNetworks).Methods(http.MethodGet)
	apiRouter.HandleFunc("/networks", handlers.CreateNetwork).Methods(http.MethodPost)
	apiRouter.HandleFunc("/networks/{name}", handlers.InspectNetwork).Methods(http.MethodGet)
	apiRouter.HandleFunc("/networks/{name}", handlers.RemoveNetwork).Methods(http.MethodDelete)
	apiRouter.HandleFunc("/networks/{name}/connect", handlers.ConnectContainerToNetwork).Methods(http.MethodPost)
	apiRouter.HandleFunc("/networks/{name}/disconnect", handlers.DisconnectContainerFromNetwork).Methods(http.MethodPost)
	router.PathPrefix("/").Handler(http.HandlerFunc(serveSPA))

	server := &http.Server{
		Addr:              *addr + ":" + *port,
		Handler:           securityHeaders(router),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("HTTP server listening", "version", version, "address", server.Addr)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		logger.Info("HTTP server shut down")
		return nil
	}
}

func serveSPA(w http.ResponseWriter, r *http.Request) {
	static, err := fs.Sub(webassets.Assets, ".")
	if err != nil {
		http.Error(w, "static assets unavailable", http.StatusInternalServerError)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "." || name == "" {
		name = "index.html"
	}
	data, err := fs.ReadFile(static, name)
	if err != nil {
		name = "index.html"
		data, err = fs.ReadFile(static, name)
		if err != nil {
			http.Error(w, "index.html not found", http.StatusInternalServerError)
			return
		}
	}
	if contentType := mime.TypeByExtension(filepath.Ext(name)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func defaultPodmanSocket() string {
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
		return filepath.Join(runtimeDir, "podman", "podman.sock")
	}
	return "/run/podman/podman.sock"
}

func defaultDatabasePath() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find executable path for database: %w", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return "", fmt.Errorf("resolve executable path for database: %w", err)
	}
	return filepath.Join(filepath.Dir(executable), "servlab.db"), nil
}

func writeJSONResponse(w http.ResponseWriter, logger *slog.Logger, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		logger.Warn("write JSON response", "error", err)
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
