package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	"syscall"
	"time"

	"github.com/MASHINISTPROJECT/servlab-containered/internal/api"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/podman"
	"github.com/MASHINISTPROJECT/servlab-containered/internal/store"
	webassets "github.com/MASHINISTPROJECT/servlab-containered/web"
	"github.com/gorilla/mux"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	portDefault := envOr("SERVLAB_PORT", "8080")
	socketDefault := envOr("PODMAN_SOCKET", defaultPodmanSocket())
	addrDefault := envOr("SERVLAB_ADDR", "127.0.0.1")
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
			token, err = randomToken()
			if err != nil {
				return err
			}
			if err := appStore.SaveAPIToken(context.Background(), token); err != nil {
				return err
			}
			logger.Warn("Generated API bearer token and saved it to SQLite; keep this value", "token", token, "database", appStore.Path())
		} else if err != nil {
			return err
		} else {
			logger.Info("API bearer token loaded from SQLite", "database", appStore.Path())
		}
	}

	podmanClient, err := podman.NewClient(*socket)
	if err != nil {
		return err
	}

	handlers := api.NewHandlers(podmanClient, logger)
	router := mux.NewRouter()
	apiRouter := router.PathPrefix("/api").Subrouter()
	apiRouter.Use(api.BearerAuth(token))
	apiRouter.HandleFunc("/health", handlers.Health).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers", handlers.ListContainers).Methods(http.MethodGet)
	apiRouter.HandleFunc("/containers", handlers.CreateContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/start", handlers.StartContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/stop", handlers.StopContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/restart", handlers.RestartContainer).Methods(http.MethodPost)
	apiRouter.HandleFunc("/containers/{id}/logs", handlers.ContainerLogs).Methods(http.MethodGet)
	apiRouter.HandleFunc("/images", handlers.ListImages).Methods(http.MethodGet)
	apiRouter.HandleFunc("/images/pull", handlers.PullImage).Methods(http.MethodPost)
	apiRouter.HandleFunc("/images/{id}", handlers.RemoveImage).Methods(http.MethodDelete)
	apiRouter.HandleFunc("/volumes", handlers.ListVolumes).Methods(http.MethodGet)
	apiRouter.HandleFunc("/volumes", handlers.CreateVolume).Methods(http.MethodPost)
	apiRouter.HandleFunc("/volumes/{name}", handlers.RemoveVolume).Methods(http.MethodDelete)
	apiRouter.HandleFunc("/networks", handlers.ListNetworks).Methods(http.MethodGet)
	apiRouter.HandleFunc("/networks", handlers.CreateNetwork).Methods(http.MethodPost)
	apiRouter.HandleFunc("/networks/{name}", handlers.RemoveNetwork).Methods(http.MethodDelete)
	router.PathPrefix("/").Handler(http.HandlerFunc(serveSPA))

	server := &http.Server{
		Addr:              *addr + ":" + *port,
		Handler:           securityHeaders(router),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("HTTP server listening", "address", server.Addr)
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

func randomToken() (string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
