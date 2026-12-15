package podman

import (
	"math"
	"testing"

	"github.com/containers/podman/v5/libpod/define"
)

func TestMetricsFromPodmanStatsAggregatesNetworksAndSanitizes(t *testing.T) {
	got := metricsFromPodmanStats(define.ContainerStats{
		ContainerID: "container-id",
		Name:        "web",
		CPU:         142.4,
		MemUsage:    256,
		MemLimit:    1024,
		MemPerc:     25,
		Network: map[string]define.ContainerNetworkStats{
			"eth0": {RxBytes: 100, TxBytes: 200},
			"eth1": {RxBytes: 300, TxBytes: 400},
		},
		PIDs: 7,
	})
	if got.CPUPercent != 142.4 || got.MemoryPercent != 25 || got.NetworkRxBytes != 400 || got.NetworkTxBytes != 600 || got.PIDs != 7 {
		t.Fatalf("metrics = %#v", got)
	}
	if got.UpdatedAt.IsZero() {
		t.Fatal("metrics timestamp was not set")
	}

	invalid := metricsFromPodmanStats(define.ContainerStats{CPU: math.NaN(), MemPerc: math.Inf(1), MemUsage: 1, MemLimit: 2})
	if invalid.CPUPercent != 0 || invalid.MemoryPercent != 50 {
		t.Fatalf("invalid metrics were not normalized: %#v", invalid)
	}
}

func TestSaturatingAdd(t *testing.T) {
	if got := saturatingAdd(math.MaxUint64-1, 2); got != math.MaxUint64 {
		t.Fatalf("saturated sum = %d", got)
	}
}
