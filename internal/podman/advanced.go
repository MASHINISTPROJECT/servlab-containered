package podman

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/containers/common/libnetwork/types"
	"github.com/containers/podman/v5/pkg/api/handlers"
	"github.com/containers/podman/v5/pkg/bindings/containers"
	bindingNetwork "github.com/containers/podman/v5/pkg/bindings/network"
	entitytypes "github.com/containers/podman/v5/pkg/domain/entities/types"
	dockerTypes "github.com/docker/docker/api/types"
)

const (
	maxFileArchiveBytes = 64 << 20
	maxCommandOutput    = 1 << 20
)

type FileEntry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	Mode    int64     `json:"mode"`
	IsDir   bool      `json:"isDir"`
	IsLink  bool      `json:"isLink"`
	ModTime time.Time `json:"modTime"`
}

type CommandResult struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	ExitCode  int    `json:"exitCode"`
	Truncated bool   `json:"truncated"`
}

func wrapIfError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}

type boundedBuffer struct {
	mu        sync.Mutex
	buffer    bytes.Buffer
	max       int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.max - b.buffer.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.buffer.Write(p[:remaining])
			b.truncated = true
		} else {
			_, _ = b.buffer.Write(p)
		}
	}
	if len(p) > remaining {
		b.truncated = true
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func (b *boundedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// RunCommand executes argv directly in the container; it does not invoke a host shell.
func (c *Client) RunCommand(ctx context.Context, id string, argv []string, runAsRoot ...bool) (CommandResult, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return CommandResult{}, errors.New("command is required")
	}
	release, err := c.acquireExec(ctx)
	if err != nil {
		return CommandResult{}, err
	}
	defer release()
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()

	execUser := ""
	if len(runAsRoot) > 0 && runAsRoot[0] {
		execUser = "0"
	}
	config := &handlers.ExecCreateConfig{ExecConfig: dockerTypes.ExecConfig{
		Cmd: argv, User: execUser, AttachStdout: true, AttachStderr: true, AttachStdin: false, Tty: false,
	}}
	sessionID, err := containers.ExecCreate(connectionCtx, id, config)
	if err != nil {
		return CommandResult{}, fmt.Errorf("create exec session: %w", err)
	}
	stdout := &boundedBuffer{max: maxCommandOutput}
	stderr := &boundedBuffer{max: maxCommandOutput}
	options := new(containers.ExecStartAndAttachOptions).
		WithOutputStream(stdout).
		WithErrorStream(stderr).
		WithAttachOutput(true).
		WithAttachError(true).
		WithAttachInput(false)
	attachErr := containers.ExecStartAndAttach(connectionCtx, sessionID, options)
	if attachErr != nil {
		removeErr := containers.ExecRemove(connectionCtx, sessionID, nil)
		return CommandResult{}, errors.Join(fmt.Errorf("attach exec session: %w", attachErr), removeErr)
	}
	inspect, inspectErr := containers.ExecInspect(connectionCtx, sessionID, nil)
	removeErr := containers.ExecRemove(connectionCtx, sessionID, nil)
	if inspectErr != nil || removeErr != nil {
		return CommandResult{}, errors.Join(wrapIfError("inspect exec session", inspectErr), wrapIfError("remove exec session", removeErr))
	}
	return CommandResult{
		Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: inspect.ExitCode,
		Truncated: stdout.Truncated() || stderr.Truncated(),
	}, nil
}

func (c *Client) acquireExec(ctx context.Context) (func(), error) {
	select {
	case c.execSlots <- struct{}{}:
		return func() { <-c.execSlots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// StartShell creates an interactive shell exec session and attaches its streams.
func (c *Client) StartShell(ctx context.Context, id, shell string, stdin io.Reader, stdout, stderr io.Writer, runAsRoot ...bool) (string, <-chan error, error) {
	if shell != "/bin/sh" && shell != "/bin/bash" && shell != "/bin/ash" {
		return "", nil, errors.New("shell must be /bin/sh, /bin/bash or /bin/ash")
	}
	release, err := c.acquireExec(ctx)
	if err != nil {
		return "", nil, err
	}
	connectionCtx, finish := c.requestContext(ctx)
	execUser := ""
	if len(runAsRoot) > 0 && runAsRoot[0] {
		execUser = "0"
	}
	config := &handlers.ExecCreateConfig{ExecConfig: dockerTypes.ExecConfig{
		Cmd: []string{shell}, User: execUser, Env: []string{"TERM=xterm-256color"}, AttachStdout: true, AttachStderr: true, AttachStdin: true, Tty: true,
	}}
	sessionID, err := containers.ExecCreate(connectionCtx, id, config)
	if err != nil {
		finish()
		release()
		return "", nil, fmt.Errorf("create shell session: %w", err)
	}
	input, ok := stdin.(*bufio.Reader)
	if !ok {
		input = bufio.NewReader(stdin)
	}
	options := new(containers.ExecStartAndAttachOptions).
		WithInputStream(*input).
		WithOutputStream(stdout).
		WithErrorStream(stderr).
		WithAttachInput(true).
		WithAttachOutput(true).
		WithAttachError(true)
	done := make(chan error, 1)
	go func() {
		defer finish()
		defer release()
		attachErr := containers.ExecStartAndAttach(connectionCtx, sessionID, options)
		removeErr := containers.ExecRemove(connectionCtx, sessionID, nil)
		var closeErr error
		if closer, ok := stdout.(io.Closer); ok {
			closeErr = closer.Close()
		}
		done <- errors.Join(wrapIfError("attach shell session", attachErr), wrapIfError("remove shell session", removeErr), wrapIfError("close shell output", closeErr))
		close(done)
	}()
	return sessionID, done, nil
}

func (c *Client) ResizeShell(ctx context.Context, sessionID string, width, height int) error {
	if width < 20 || width > 500 || height < 5 || height > 300 {
		return errors.New("terminal size is outside allowed limits")
	}
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	return containers.ResizeExecTTY(connectionCtx, sessionID, new(containers.ResizeExecTTYOptions).WithWidth(width).WithHeight(height))
}

func (c *Client) ListContainerFiles(ctx context.Context, id, requestedPath string) ([]FileEntry, error) {
	cleanPath, err := cleanContainerPath(requestedPath)
	if err != nil {
		return nil, err
	}
	var result []FileEntry
	err = c.streamContainerArchive(ctx, id, cleanPath, func(tr *tar.Reader) error {
		var parseErr error
		result, parseErr = parseContainerArchiveEntries(tr, cleanPath)
		return parseErr
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func parseContainerArchiveEntries(tr *tar.Reader, cleanPath string) ([]FileEntry, error) {
	entries := make(map[string]FileEntry)
	for {
		header, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("read container archive: %w", nextErr)
		}
		name, nested := archiveEntryName(header.Name, cleanPath)
		if name == "" || name == "." {
			continue
		}
		if nested {
			if _, exists := entries[name]; !exists {
				entries[name] = FileEntry{Name: name, Path: path.Join(cleanPath, name), IsDir: true}
			}
			continue
		}
		entries[name] = FileEntry{
			Name: name, Path: path.Join(cleanPath, name), Size: header.Size,
			Mode: header.Mode, IsDir: header.Typeflag == tar.TypeDir,
			IsLink:  header.Typeflag == tar.TypeSymlink || header.Typeflag == tar.TypeLink,
			ModTime: header.ModTime,
		}
	}
	result := make([]FileEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry)
	}
	return result, nil
}

// streamContainerArchive parses file metadata without buffering the directory's file contents.
func (c *Client) streamContainerArchive(ctx context.Context, id, containerPath string, visit func(*tar.Reader) error) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	reader, writer := io.Pipe()
	copyFn, err := containers.CopyToArchive(connectionCtx, id, containerPath, writer)
	if err != nil {
		closeErr := errors.Join(reader.Close(), writer.Close())
		return errors.Join(fmt.Errorf("read container path %q: %w", containerPath, err), closeErr)
	}
	copyDone := make(chan error, 1)
	go func() {
		copyErr := copyFn()
		closeErr := writer.CloseWithError(copyErr)
		copyDone <- errors.Join(copyErr, closeErr)
	}()
	visitErr := visit(tar.NewReader(reader))
	readCloseErr := reader.Close()
	copyErr := <-copyDone
	if visitErr != nil {
		// Closing the reader after a parse error can make the writer report
		// ErrClosedPipe; the parse error is the useful failure to return.
		return visitErr
	}
	if copyErr != nil {
		return fmt.Errorf("copy container archive: %w", copyErr)
	}
	if readCloseErr != nil {
		return fmt.Errorf("close container archive reader: %w", readCloseErr)
	}
	return nil
}

func (c *Client) DownloadContainerFile(ctx context.Context, id, requestedPath string, dst io.Writer) (string, error) {
	cleanPath, err := cleanContainerPath(requestedPath)
	if err != nil {
		return "", err
	}
	data, err := c.readContainerArchive(ctx, id, cleanPath)
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		header, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			return "", errors.New("file not found in container archive")
		}
		if nextErr != nil {
			return "", fmt.Errorf("read container archive: %w", nextErr)
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if header.Typeflag == tar.TypeSymlink || header.Typeflag == tar.TypeLink {
			return "", errors.New("downloading symbolic links is not supported")
		}
		if header.Size > maxFileArchiveBytes {
			return "", errors.New("file exceeds the 64 MiB download limit")
		}
		if _, err := io.CopyN(dst, tr, header.Size); err != nil {
			return "", fmt.Errorf("read container file: %w", err)
		}
		return path.Base(cleanPath), nil
	}
}

func (c *Client) UploadContainerFile(ctx context.Context, id, requestedDir, filename string, src io.Reader, size int64) error {
	dir, err := cleanContainerPath(requestedDir)
	if err != nil {
		return err
	}
	name := path.Base(strings.TrimSpace(filename))
	if name == "" || name == "." || name == ".." || name == "/" || strings.ContainsAny(name, "\\/\x00") {
		return errors.New("invalid filename")
	}
	if size < 0 || size > maxFileArchiveBytes {
		return errors.New("file exceeds the 64 MiB upload limit")
	}
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: size, ModTime: time.Now(), Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		return fmt.Errorf("create upload archive header: %w", err)
	}
	if _, err := io.CopyN(tw, src, size); err != nil {
		return fmt.Errorf("read uploaded file: %w", err)
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("finish upload archive: %w", err)
	}
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	copyFn, err := containers.CopyFromArchive(connectionCtx, id, dir, bytes.NewReader(archive.Bytes()))
	if err != nil {
		return fmt.Errorf("prepare container file upload: %w", err)
	}
	if err := copyFn(); err != nil {
		return fmt.Errorf("upload file into container: %w", err)
	}
	return nil
}

func (c *Client) CreateNetworkConnection(ctx context.Context, networkName, containerID string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	if err := bindingNetwork.Connect(connectionCtx, networkName, containerID, (*types.PerNetworkOptions)(nil)); err != nil {
		return fmt.Errorf("connect container to network: %w", err)
	}
	return nil
}

func (c *Client) RemoveNetworkConnection(ctx context.Context, networkName, containerID string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	if err := bindingNetwork.Disconnect(connectionCtx, networkName, containerID, nil); err != nil {
		return fmt.Errorf("disconnect container from network: %w", err)
	}
	return nil
}

func (c *Client) InspectNetwork(ctx context.Context, name string) (entitytypes.NetworkInspectReport, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	report, err := bindingNetwork.Inspect(connectionCtx, name, nil)
	if err != nil {
		return entitytypes.NetworkInspectReport{}, fmt.Errorf("inspect network %q: %w", name, err)
	}
	return report, nil
}

func (c *Client) readContainerArchive(ctx context.Context, id, containerPath string) ([]byte, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	reader, writer := io.Pipe()
	copyFn, err := containers.CopyToArchive(connectionCtx, id, containerPath, writer)
	if err != nil {
		closeErr := errors.Join(reader.Close(), writer.Close())
		return nil, errors.Join(fmt.Errorf("read container path %q: %w", containerPath, err), closeErr)
	}
	copyDone := make(chan error, 1)
	go func() {
		copyErr := copyFn()
		closeErr := writer.CloseWithError(copyErr)
		copyDone <- errors.Join(copyErr, closeErr)
	}()
	data, readErr := io.ReadAll(io.LimitReader(reader, maxFileArchiveBytes+1))
	readCloseErr := reader.Close()
	copyErr := <-copyDone
	if int64(len(data)) > maxFileArchiveBytes {
		return nil, errors.Join(errors.New("container archive exceeds the 64 MiB limit"), copyErr, readCloseErr)
	}
	if readErr != nil && !errors.Is(readErr, io.ErrClosedPipe) {
		return nil, errors.Join(fmt.Errorf("read container archive: %w", readErr), copyErr, readCloseErr)
	}
	if copyErr != nil && !errors.Is(copyErr, io.ErrClosedPipe) {
		return nil, errors.Join(fmt.Errorf("copy container archive: %w", copyErr), readCloseErr)
	}
	if readCloseErr != nil && !errors.Is(readCloseErr, io.ErrClosedPipe) {
		return nil, fmt.Errorf("close container archive reader: %w", readCloseErr)
	}
	return data, nil
}

func cleanContainerPath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "/"
	}
	if strings.ContainsRune(value, '\x00') {
		return "", errors.New("path contains a null byte")
	}
	if !path.IsAbs(value) {
		value = "/" + value
	}
	return path.Clean(value), nil
}

func archiveEntryName(archiveName, requestedPath string) (string, bool) {
	name := strings.TrimPrefix(path.Clean(archiveName), "/")
	base := strings.TrimPrefix(path.Clean(requestedPath), "/")
	if name == "." || name == base {
		return "", false
	}
	if base != "" && strings.HasPrefix(name, base+"/") {
		name = strings.TrimPrefix(name, base+"/")
	}
	name = strings.TrimPrefix(name, "./")
	if name == "" || name == "." {
		return "", false
	}
	first, _, nested := strings.Cut(name, "/")
	return first, nested
}
