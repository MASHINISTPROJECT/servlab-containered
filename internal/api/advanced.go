package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
)

const maxFileUploadBytes = 64 << 20

func (h *Handlers) RunContainerCommand(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	var request struct {
		Command   []string `json:"command"`
		RunAsRoot bool     `json:"runAsRoot,omitempty"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if len(request.Command) == 0 || len(request.Command) > 128 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "command must contain between 1 and 128 arguments"})
		return
	}
	for _, arg := range request.Command {
		if len(arg) > 4096 || strings.ContainsRune(arg, '\x00') {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "command argument is invalid or too long"})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	result, err := h.podman.RunCommand(ctx, id, request.Command, request.RunAsRoot)
	if err != nil {
		h.internalError(w, "run container command", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handlers) ContainerTerminal(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	conn, err := h.ws.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Warn("terminal websocket upgrade failed", "error", err)
		return
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			h.logger.Debug("close terminal websocket", "error", closeErr)
		}
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	inputReader, inputWriter := io.Pipe()
	outputReader, outputWriter := io.Pipe()
	shell := r.URL.Query().Get("shell")
	if shell == "" {
		shell = "/bin/sh"
	}
	sessionID, done, err := h.podman.StartShell(ctx, id, shell, inputReader, outputWriter, outputWriter, r.URL.Query().Get("run_as_root") == "true")
	if err != nil {
		for _, closeErr := range []error{inputReader.CloseWithError(err), inputWriter.CloseWithError(err), outputReader.CloseWithError(err), outputWriter.CloseWithError(err)} {
			if closeErr != nil {
				h.logger.Debug("close failed terminal pipes", "error", closeErr)
			}
		}
		if writeErr := conn.WriteJSON(map[string]string{"error": err.Error()}); writeErr != nil {
			h.logger.Debug("write terminal startup error", "error", writeErr)
		}
		return
	}
	defer func() {
		cancel()
		if closeErr := inputWriter.Close(); closeErr != nil && !errors.Is(closeErr, io.ErrClosedPipe) {
			h.logger.Debug("close terminal input", "error", closeErr)
		}
		if closeErr := inputReader.Close(); closeErr != nil && !errors.Is(closeErr, io.ErrClosedPipe) {
			h.logger.Debug("close terminal input reader", "error", closeErr)
		}
		if closeErr := outputReader.Close(); closeErr != nil && !errors.Is(closeErr, io.ErrClosedPipe) {
			h.logger.Debug("close terminal output reader", "error", closeErr)
		}
		if closeErr := outputWriter.Close(); closeErr != nil && !errors.Is(closeErr, io.ErrClosedPipe) {
			h.logger.Debug("close terminal output writer", "error", closeErr)
		}
		if execErr, ok := <-done; ok && execErr != nil && !errors.Is(execErr, context.Canceled) {
			h.logger.Debug("container shell finished", "container", id, "session", sessionID, "error", execErr)
		}
	}()

	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		for {
			messageType, payload, readErr := conn.ReadMessage()
			if readErr != nil {
				// End the exec stdin with EOF on a client disconnect. Propagating the
				// WebSocket close error through CloseWithError makes Podman report a
				// failed stdin write even for a normal browser-side close.
				if closeErr := inputWriter.Close(); closeErr != nil && !errors.Is(closeErr, io.ErrClosedPipe) {
					h.logger.Debug("close terminal input after websocket ended", "error", closeErr)
				}
				if ctx.Err() == nil {
					time.AfterFunc(3*time.Second, cancel)
				}
				return
			}
			if messageType == websocket.TextMessage {
				var resize struct {
					Type   string `json:"type"`
					Width  int    `json:"width"`
					Height int    `json:"height"`
				}
				if json.Unmarshal(payload, &resize) == nil && resize.Type == "resize" {
					if resizeErr := h.podman.ResizeShell(ctx, sessionID, resize.Width, resize.Height); resizeErr != nil {
						h.logger.Debug("resize container shell", "container", id, "error", resizeErr)
					}
					continue
				}
			}
			if _, writeErr := inputWriter.Write(payload); writeErr != nil {
				if !errors.Is(writeErr, io.ErrClosedPipe) {
					h.logger.Debug("write terminal input", "error", writeErr)
				}
				cancel()
				return
			}
		}
	}()

	writer := websocketStreamWriter{conn: conn}
	if _, err := io.Copy(writer, outputReader); err != nil && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, context.Canceled) {
		h.logger.Debug("write terminal output", "container", id, "error", err)
		cancel()
	}
	cancel()
	if closeErr := conn.Close(); closeErr != nil {
		h.logger.Debug("close terminal websocket after shell exit", "error", closeErr)
	}
	if closeErr := inputWriter.Close(); closeErr != nil && !errors.Is(closeErr, io.ErrClosedPipe) {
		h.logger.Debug("close terminal input after shell exit", "error", closeErr)
	}
	<-inputDone
}

type websocketStreamWriter struct {
	conn *websocket.Conn
}

func (w websocketStreamWriter) Write(data []byte) (int, error) {
	if err := w.conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
		return 0, err
	}
	return len(data), nil
}

func (h *Handlers) ListContainerFiles(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	entries, err := h.podman.ListContainerFiles(r.Context(), id, r.URL.Query().Get("path"))
	if err != nil {
		h.internalError(w, "list container files", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": normalizedContainerPath(r.URL.Query().Get("path")), "entries": entries})
}

func (h *Handlers) DownloadContainerFile(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	var content bytes.Buffer
	filename, err := h.podman.DownloadContainerFile(r.Context(), id, r.URL.Query().Get("path"), &content)
	if err != nil {
		h.internalError(w, "download container file", err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Content-Length", strconv.Itoa(content.Len()))
	if _, err := w.Write(content.Bytes()); err != nil {
		h.logger.Warn("write container file response", "container", id, "error", err)
	}
}

func (h *Handlers) UploadContainerFile(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFileUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart upload or request exceeds limit"})
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			if err := r.MultipartForm.RemoveAll(); err != nil {
				h.logger.Warn("remove multipart upload temp files", "error", err)
			}
		}
	}()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file field is required"})
		return
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			h.logger.Debug("close uploaded container file", "error", closeErr)
		}
	}()
	if header.Size > maxFileUploadBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file exceeds the 64 MiB upload limit"})
		return
	}
	if err := h.podman.UploadContainerFile(r.Context(), id, r.FormValue("path"), header.Filename, file, header.Size); err != nil {
		h.internalError(w, "upload container file", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "uploaded", "name": path.Base(header.Filename)})
}

func (h *Handlers) ContainerFileAction(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container id is required"})
		return
	}
	var request struct {
		Action  string `json:"action"`
		Path    string `json:"path"`
		NewPath string `json:"newPath,omitempty"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	containerPath := normalizedContainerPath(request.Path)
	if containerPath == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "refusing to modify the container root"})
		return
	}
	var command []string
	switch request.Action {
	case "mkdir":
		command = []string{"mkdir", "-p", "--", containerPath}
	case "create":
		command = []string{"touch", "--", containerPath}
	case "delete":
		command = []string{"rm", "-rf", "--", containerPath}
	case "rename":
		newPath := normalizedContainerPath(request.NewPath)
		if newPath == "/" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid destination path"})
			return
		}
		command = []string{"mv", "--", containerPath, newPath}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "action must be create, mkdir, rename or delete"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	// File manager actions are administrative edits, so execute as container root;
	// otherwise paths such as /root or protected application directories fail.
	result, err := h.podman.RunCommand(ctx, id, command, true)
	if err != nil {
		h.internalError(w, "modify container files", err)
		return
	}
	if result.ExitCode != 0 {
		message := strings.TrimSpace(result.Stderr)
		if message == "" {
			message = fmt.Sprintf("container command exited with code %d", result.ExitCode)
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": message})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) InspectNetwork(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	report, err := h.podman.InspectNetwork(r.Context(), name)
	if err != nil {
		h.internalError(w, "inspect network", err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handlers) ConnectContainerToNetwork(w http.ResponseWriter, r *http.Request) {
	h.networkContainerAction(w, r, true)
}

func (h *Handlers) DisconnectContainerFromNetwork(w http.ResponseWriter, r *http.Request) {
	h.networkContainerAction(w, r, false)
}

func (h *Handlers) networkContainerAction(w http.ResponseWriter, r *http.Request, connect bool) {
	name := mux.Vars(r)["name"]
	var request struct {
		ContainerID string `json:"containerId"`
	}
	if err := decodeJSON(w, r, &request); err != nil || strings.TrimSpace(request.ContainerID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "containerId is required"})
		return
	}
	var err error
	if connect {
		err = h.podman.CreateNetworkConnection(r.Context(), name, request.ContainerID)
	} else {
		err = h.podman.RemoveNetworkConnection(r.Context(), name, request.ContainerID)
	}
	if err != nil {
		operation := "disconnect container from network"
		if connect {
			operation = "connect container to network"
		}
		h.internalError(w, operation, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func normalizedContainerPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return path.Clean(value)
}
