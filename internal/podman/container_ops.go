package podman

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/containers/podman/v5/libpod/define"
	"github.com/containers/podman/v5/pkg/bindings/containers"
)

func (c *Client) PauseContainer(ctx context.Context, id string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	if err := containers.Pause(connectionCtx, id, nil); err != nil {
		return fmt.Errorf("pause container %q: %w", id, err)
	}
	return nil
}

func (c *Client) UnpauseContainer(ctx context.Context, id string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	if err := containers.Unpause(connectionCtx, id, nil); err != nil {
		return fmt.Errorf("unpause container %q: %w", id, err)
	}
	return nil
}

func (c *Client) RenameContainer(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " /\\\x00") {
		return errors.New("container name is invalid")
	}
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	if err := containers.Rename(connectionCtx, id, new(containers.RenameOptions).WithName(name)); err != nil {
		return fmt.Errorf("rename container %q: %w", id, err)
	}
	return nil
}

func (c *Client) RemoveContainer(ctx context.Context, id string) error {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	force := false
	removeVolumes := false
	reports, err := containers.Remove(connectionCtx, id, &containers.RemoveOptions{Force: &force, Volumes: &removeVolumes})
	if err != nil {
		return fmt.Errorf("remove container %q: %w", id, err)
	}
	for _, report := range reports {
		if report != nil && report.Err != nil {
			return fmt.Errorf("remove container %q: %w", id, report.Err)
		}
	}
	return nil
}

func (c *Client) InspectContainer(ctx context.Context, id string) (*define.InspectContainerData, error) {
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	inspect, err := containers.Inspect(connectionCtx, id, nil)
	if err != nil {
		return nil, fmt.Errorf("inspect container %q: %w", id, err)
	}
	return inspect, nil
}
