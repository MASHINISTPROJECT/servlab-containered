package podman

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/containers/podman/v5/libpod/define"
	"github.com/containers/podman/v5/pkg/bindings/containers"
)

type ContainerMetrics struct {
	ContainerID    string    `json:"containerId"`
	Name           string    `json:"name"`
	CPUPercent     float64   `json:"cpuPercent"`
	MemoryUsage    uint64    `json:"memoryUsage"`
	MemoryLimit    uint64    `json:"memoryLimit"`
	MemoryPercent  float64   `json:"memoryPercent"`
	NetworkRxBytes uint64    `json:"networkRxBytes"`
	NetworkTxBytes uint64    `json:"networkTxBytes"`
	PIDs           uint64    `json:"pids"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// StreamContainerStats forwards Podman's live stats for a single container.
// The supplied context cancels the Podman stream when the WebSocket closes.
func (c *Client) StreamContainerStats(ctx context.Context, id string, emit func(ContainerMetrics) error) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("container id is required")
	}
	connectionCtx, finish := c.requestContext(ctx)
	defer finish()
	stats, err := containers.Stats(connectionCtx, []string{id}, new(containers.StatsOptions).WithAll(false).WithStream(true).WithInterval(2))
	if err != nil {
		return fmt.Errorf("start Podman stats stream: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case report, ok := <-stats:
			if !ok {
				return errors.New("Podman stats stream ended")
			}
			if report.Error != nil {
				return fmt.Errorf("Podman stats stream: %w", report.Error)
			}
			for _, item := range report.Stats {
				if item.ContainerID != "" && !strings.HasPrefix(item.ContainerID, id) && !strings.HasPrefix(id, item.ContainerID) {
					continue
				}
				if err := emit(metricsFromPodmanStats(item)); err != nil {
					return err
				}
			}
		}
	}
}

func metricsFromPodmanStats(stats define.ContainerStats) ContainerMetrics {
	var rx, tx uint64
	for _, network := range stats.Network {
		rx = saturatingAdd(rx, network.RxBytes)
		tx = saturatingAdd(tx, network.TxBytes)
	}
	memoryPercent := stats.MemPerc
	if (!isFinite(memoryPercent) || memoryPercent == 0) && stats.MemLimit > 0 {
		memoryPercent = float64(stats.MemUsage) / float64(stats.MemLimit) * 100
	}
	cpuPercent := stats.CPU
	if !isFinite(cpuPercent) || cpuPercent < 0 {
		cpuPercent = 0
	}
	if !isFinite(memoryPercent) || memoryPercent < 0 {
		memoryPercent = 0
	}
	return ContainerMetrics{
		ContainerID:    stats.ContainerID,
		Name:           stats.Name,
		CPUPercent:     cpuPercent,
		MemoryUsage:    stats.MemUsage,
		MemoryLimit:    stats.MemLimit,
		MemoryPercent:  memoryPercent,
		NetworkRxBytes: rx,
		NetworkTxBytes: tx,
		PIDs:           stats.PIDs,
		UpdatedAt:      time.Now().UTC(),
	}
}

func saturatingAdd(a, b uint64) uint64 {
	if math.MaxUint64-a < b {
		return math.MaxUint64
	}
	return a + b
}

func isFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
