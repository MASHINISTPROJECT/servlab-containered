package podman

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	nettypes "github.com/containers/common/libnetwork/types"
	"github.com/containers/podman/v5/pkg/bindings"
	"github.com/containers/podman/v5/pkg/bindings/containers"
	bindingImages "github.com/containers/podman/v5/pkg/bindings/images"
	bindingNetworks "github.com/containers/podman/v5/pkg/bindings/network"
	bindingVolumes "github.com/containers/podman/v5/pkg/bindings/volumes"
	entitytypes "github.com/containers/podman/v5/pkg/domain/entities/types"
	"github.com/containers/podman/v5/pkg/specgen"
	"github.com/opencontainers/runtime-spec/specs-go"
)

const managedLabelKey = "io.servlab.managed"

// Client retains the connection context returned by Podman's bindings package.
// Podman v5's NewConnection returns context.Context; it does not expose a
// *bindings.Connection type.
type Client struct {
	connection context.Context
	execSlots  chan struct{}
}

type CreateOptions struct {
	Image       string
	Name        string
	Ports       []string // host:container[/tcp|udp]
	MemoryBytes int64
	CPUQuota    int64 // microseconds per 100ms period
}

type CreatedContainer struct {
	ID string `json:"id"`
}

// NewClient creates a remote Podman bindings connection over its Unix socket.
// socketPath may be a filesystem path or a unix:// URI.
func NewClient(socketPath string) (*Client, error) {
	if strings.TrimSpace(socketPath) == "" {
		return nil, errors.New("Podman socket path is empty")
	}
	uri := socketPath
	if !strings.Contains(uri, "://") {
		uri = "unix://" + uri
	}
	ctx, err := bindings.NewConnection(context.Background(), uri)
	if err != nil {
		return nil, fmt.Errorf("connect to Podman at %q: %w", uri, err)
	}
	return &Client{connection: ctx, execSlots: make(chan struct{}, 1)}, nil
}

func (c *Client) Ping(ctx context.Context) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	_, err := containers.List(connectionCtx, new(containers.ListOptions).WithAll(false))
	if err != nil {
		return fmt.Errorf("Podman API ping: %w", err)
	}
	return nil
}

// ListContainers lists all containers when label is empty, or filters by the supplied label.
func (c *Client) ListContainers(ctx context.Context, label string) ([]entitytypes.ListContainer, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	options := new(containers.ListOptions).WithAll(true)
	if strings.TrimSpace(label) != "" {
		options.WithFilters(map[string][]string{"label": {label}})
	}
	listed, err := containers.List(connectionCtx, options)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	// Internal rollback containers are retained by the Env editor but are not
	// presented as ordinary user containers in the dashboard.
	visible := listed[:0]
	for _, item := range listed {
		internalBackup := false
		for _, name := range item.Names {
			name = strings.TrimPrefix(name, "/")
			if strings.HasPrefix(name, envBackupContainerPrefix) || strings.HasPrefix(name, "servlab-env-current-") {
				internalBackup = true
				break
			}
		}
		if !internalBackup {
			visible = append(visible, item)
		}
	}
	return visible, nil
}

func (c *Client) CreateContainer(ctx context.Context, options CreateOptions) (CreatedContainer, error) {
	image := strings.TrimSpace(options.Image)
	if image == "" {
		return CreatedContainer{}, errors.New("image is required")
	}
	spec := specgen.NewSpecGenerator(image, false)
	spec.Name = strings.TrimSpace(options.Name)
	spec.Labels = map[string]string{managedLabelKey: "true"}

	ports, err := parsePorts(options.Ports)
	if err != nil {
		return CreatedContainer{}, err
	}
	spec.PortMappings = ports
	if options.MemoryBytes > 0 || options.CPUQuota > 0 {
		resources := &specs.LinuxResources{}
		if options.MemoryBytes > 0 {
			limit := options.MemoryBytes
			resources.Memory = &specs.LinuxMemory{Limit: &limit}
		}
		if options.CPUQuota > 0 {
			quota := options.CPUQuota
			period := uint64(100000)
			resources.CPU = &specs.LinuxCPU{Quota: &quota, Period: &period}
		}
		spec.ResourceLimits = resources
	}

	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	response, err := containers.CreateWithSpec(connectionCtx, spec, nil)
	if err != nil {
		return CreatedContainer{}, fmt.Errorf("create container from image %q: %w", image, err)
	}
	return CreatedContainer{ID: response.ID}, nil
}

func (c *Client) StartContainer(ctx context.Context, id string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	return containers.Start(connectionCtx, id, nil)
}
func (c *Client) StopContainer(ctx context.Context, id string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	return containers.Stop(connectionCtx, id, nil)
}
func (c *Client) RestartContainer(ctx context.Context, id string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	return containers.Restart(connectionCtx, id, nil)
}

// StreamLogs forwards stdout and stderr lines to emit until the stream ends or
// the request context is cancelled.
func (c *Client) StreamLogs(ctx context.Context, id string, emit func(string) error) error {
	stdout := make(chan string, 32)
	stderr := make(chan string, 32)
	done := make(chan error, 1)
	streamCtx, finish := c.requestContext(ctx)
	defer finish()
	go func() {
		done <- containers.Logs(streamCtx, id, new(containers.LogOptions).
			WithFollow(true).WithStdout(true).WithStderr(true), stdout, stderr)
	}()

	for {
		select {
		case line := <-stdout:
			if err := emit(line); err != nil {
				return err
			}
		case line := <-stderr:
			if err := emit(line); err != nil {
				return err
			}
		case err := <-done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// requestContext preserves the private Podman connection values while linking
// cancellation from the incoming HTTP request.
func (c *Client) requestContext(requestCtx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(c.connection)
	stop := context.AfterFunc(requestCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (c *Client) ListImages(ctx context.Context) ([]*entitytypes.ImageSummary, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	all := true
	listed, err := bindingImages.List(connectionCtx, &bindingImages.ListOptions{All: &all})
	if err != nil {
		return nil, fmt.Errorf("list images: %w", err)
	}
	return listed, nil
}

func (c *Client) PullImage(ctx context.Context, image string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	quiet := true
	if _, err := bindingImages.Pull(connectionCtx, strings.TrimSpace(image), &bindingImages.PullOptions{Quiet: &quiet}); err != nil {
		return fmt.Errorf("pull image %q: %w", image, err)
	}
	return nil
}

func (c *Client) RemoveImage(ctx context.Context, id string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	force := false
	_, errs := bindingImages.Remove(connectionCtx, []string{id}, &bindingImages.RemoveOptions{Force: &force})
	if len(errs) > 0 {
		return fmt.Errorf("remove image %q: %w", id, errors.Join(errs...))
	}
	return nil
}

func (c *Client) ListVolumes(ctx context.Context) ([]*entitytypes.VolumeListReport, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	listed, err := bindingVolumes.List(connectionCtx, nil)
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	return listed, nil
}

func (c *Client) CreateVolume(ctx context.Context, name string) (*entitytypes.VolumeConfigResponse, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	volume, err := bindingVolumes.Create(connectionCtx, entitytypes.VolumeCreateOptions{Name: strings.TrimSpace(name)}, nil)
	if err != nil {
		return nil, fmt.Errorf("create volume %q: %w", name, err)
	}
	return volume, nil
}

func (c *Client) RemoveVolume(ctx context.Context, name string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	force := false
	if err := bindingVolumes.Remove(connectionCtx, name, &bindingVolumes.RemoveOptions{Force: &force}); err != nil {
		return fmt.Errorf("remove volume %q: %w", name, err)
	}
	return nil
}

func (c *Client) ListNetworks(ctx context.Context) ([]nettypes.Network, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	listed, err := bindingNetworks.List(connectionCtx, nil)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	return listed, nil
}

type CreateNetworkOptions struct {
	Name        string
	Driver      string
	Subnet      string
	Gateway     string
	Internal    bool
	IPv6Enabled bool
	DNSEnabled  bool
}

func (c *Client) CreateNetwork(ctx context.Context, options CreateNetworkOptions) (nettypes.Network, error) {
	name := strings.TrimSpace(options.Name)
	if name == "" || strings.ContainsAny(name, " /\\\x00") {
		return nettypes.Network{}, errors.New("network name is invalid")
	}
	driver := strings.TrimSpace(options.Driver)
	if driver == "" {
		driver = "bridge"
	}
	if len(driver) > 64 || strings.ContainsRune(driver, '\x00') {
		return nettypes.Network{}, errors.New("network driver is invalid")
	}
	networkConfig := &nettypes.Network{
		Name: name, Driver: driver, Internal: options.Internal,
		IPv6Enabled: options.IPv6Enabled, DNSEnabled: options.DNSEnabled,
	}
	subnetText := strings.TrimSpace(options.Subnet)
	gatewayText := strings.TrimSpace(options.Gateway)
	if subnetText == "" && gatewayText != "" {
		return nettypes.Network{}, errors.New("a gateway requires a subnet")
	}
	if subnetText != "" {
		ip, cidr, err := net.ParseCIDR(subnetText)
		if err != nil {
			return nettypes.Network{}, fmt.Errorf("invalid network subnet: %w", err)
		}
		cidr.IP = ip
		subnet := nettypes.Subnet{Subnet: nettypes.IPNet{IPNet: *cidr}}
		if gatewayText != "" {
			gateway := net.ParseIP(gatewayText)
			if gateway == nil || !cidr.Contains(gateway) {
				return nettypes.Network{}, errors.New("gateway must be an IP address inside the configured subnet")
			}
			subnet.Gateway = gateway
		}
		networkConfig.Subnets = []nettypes.Subnet{subnet}
	}
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	network, err := bindingNetworks.Create(connectionCtx, networkConfig)
	if err != nil {
		return nettypes.Network{}, fmt.Errorf("create network %q: %w", name, err)
	}
	return network, nil
}

func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	if _, err := bindingNetworks.Remove(connectionCtx, name, nil); err != nil {
		return fmt.Errorf("remove network %q: %w", name, err)
	}
	return nil
}

func parsePorts(values []string) ([]nettypes.PortMapping, error) {
	ports := make([]nettypes.PortMapping, 0, len(values))
	for _, value := range values {
		mapping := strings.TrimSpace(value)
		if mapping == "" {
			continue
		}
		protocol := "tcp"
		if before, after, found := strings.Cut(mapping, "/"); found {
			mapping, protocol = before, strings.ToLower(after)
		}
		if protocol != "tcp" && protocol != "udp" && protocol != "sctp" {
			return nil, fmt.Errorf("invalid protocol in port mapping %q", value)
		}
		host, container, found := strings.Cut(mapping, ":")
		if !found || strings.Contains(container, ":") {
			return nil, fmt.Errorf("port %q must use host:container[/tcp|udp|sctp] format", value)
		}
		hostPort, err := strconv.ParseUint(host, 10, 16)
		if err != nil || hostPort == 0 {
			return nil, fmt.Errorf("invalid host port in %q", value)
		}
		containerPort, err := strconv.ParseUint(container, 10, 16)
		if err != nil || containerPort == 0 {
			return nil, fmt.Errorf("invalid container port in %q", value)
		}
		ports = append(ports, nettypes.PortMapping{
			HostPort: uint16(hostPort), ContainerPort: uint16(containerPort), Protocol: protocol,
		})
	}
	return ports, nil
}
