package main

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type systemMetrics struct {
	CPU    cpuMetrics   `json:"cpu"`
	Memory usageMetrics `json:"memory"`
	Disk   usageMetrics `json:"disk"`
}

type cpuMetrics struct {
	UsedPercent  float64 `json:"usedPercent"`
	TotalPercent float64 `json:"totalPercent"`
	UsedCores    float64 `json:"usedCores"`
	TotalCores   int     `json:"totalCores"`
	Display      string  `json:"display"`
}

type usageMetrics struct {
	UsedBytes  uint64 `json:"usedBytes"`
	TotalBytes uint64 `json:"totalBytes"`
	Display    string `json:"display"`
}

type versionResponse struct {
	Version       string            `json:"version"`
	UptimeSeconds int64             `json:"uptimeSeconds"`
	Uptime        string            `json:"uptime"`
	Metrics       systemMetrics     `json:"metrics"`
	MetricsErrors map[string]string `json:"metricsErrors,omitempty"`
}

type cpuCounters struct {
	busy  uint64
	total uint64
}

func readCPUCounters() (cpuCounters, error) {
	file, err := os.Open("/proc/stat")
	if err != nil {
		return cpuCounters{}, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return cpuCounters{}, err
		}
		return cpuCounters{}, errors.New("/proc/stat has no CPU counters")
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuCounters{}, errors.New("invalid aggregate CPU counters in /proc/stat")
	}
	var values []uint64
	for _, field := range fields[1:] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return cpuCounters{}, fmt.Errorf("parse /proc/stat CPU counter: %w", err)
		}
		values = append(values, value)
	}
	var total uint64
	for _, value := range values {
		total += value
	}
	idle := values[3]
	if len(values) > 4 { // iowait is idle time too
		idle += values[4]
	}
	return cpuCounters{busy: total - idle, total: total}, nil
}

func collectCPUMetrics() (cpuMetrics, error) {
	before, err := readCPUCounters()
	if err != nil {
		return cpuMetrics{}, err
	}
	time.Sleep(100 * time.Millisecond)
	after, err := readCPUCounters()
	if err != nil {
		return cpuMetrics{}, err
	}
	totalCores := runtime.NumCPU()
	if after.total <= before.total || totalCores < 1 {
		return cpuMetrics{}, errors.New("CPU counters did not advance")
	}
	totalDelta := after.total - before.total
	busyDelta := after.busy - before.busy
	usedPercent := math.Min(100, math.Max(0, float64(busyDelta)*100/float64(totalDelta)))
	usedCores := usedPercent * float64(totalCores) / 100
	return cpuMetrics{
		UsedPercent:  math.Round(usedPercent*10) / 10,
		TotalPercent: 100,
		UsedCores:    math.Round(usedCores*100) / 100,
		TotalCores:   totalCores,
		Display:      fmt.Sprintf("%.1f%% / 100%%", usedPercent),
	}, nil
}

func collectMemoryMetrics() (usageMetrics, error) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return usageMetrics{}, err
	}
	defer file.Close()
	var total, available uint64
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		value, parseErr := strconv.ParseUint(fields[1], 10, 64)
		if parseErr != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total = value * 1024
		case "MemAvailable:":
			available = value * 1024
		}
	}
	if err := scanner.Err(); err != nil {
		return usageMetrics{}, err
	}
	if total == 0 || available > total {
		return usageMetrics{}, errors.New("could not read valid total/available memory from /proc/meminfo")
	}
	return newUsageMetrics(total-available, total), nil
}

func collectDiskMetrics() (usageMetrics, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/", &stat); err != nil {
		return usageMetrics{}, err
	}
	blockSize := uint64(stat.Bsize)
	total := stat.Blocks * blockSize
	free := stat.Bfree * blockSize
	if total == 0 || free > total {
		return usageMetrics{}, errors.New("could not read valid disk capacity for /")
	}
	return newUsageMetrics(total-free, total), nil
}

func newUsageMetrics(used, total uint64) usageMetrics {
	return usageMetrics{
		UsedBytes:  used,
		TotalBytes: total,
		Display:    fmt.Sprintf("%s / %s", formatMetricBytes(used), formatMetricBytes(total)),
	}
}

func formatMetricBytes(value uint64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := uint64(unit), 0
	for n := value / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}

func formatUptime(duration time.Duration) string {
	seconds := int64(duration.Seconds())
	if seconds < 0 {
		seconds = 0
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	remainingSeconds := seconds % 60
	if days > 0 {
		return fmt.Sprintf("%dd %02d:%02d:%02d", days, hours, minutes, remainingSeconds)
	}
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, remainingSeconds)
}
