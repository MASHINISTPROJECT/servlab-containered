package main

import (
	"strings"
	"testing"
	"time"
)

func TestFormatUptime(t *testing.T) {
	tests := []struct {
		seconds int64
		want    string
	}{
		{0, "00:00:00"},
		{3661, "01:01:01"},
		{90061, "1d 01:01:01"},
	}
	for _, test := range tests {
		if got := formatUptime(time.Duration(test.seconds) * time.Second); got != test.want {
			t.Errorf("formatUptime(%d seconds) = %q, want %q", test.seconds, got, test.want)
		}
	}
}

func TestFormatMetricBytes(t *testing.T) {
	if got := formatMetricBytes(1024); got != "1.0 KiB" {
		t.Errorf("formatMetricBytes(1024) = %q", got)
	}
	if got := formatMetricBytes(1024 * 1024); got != "1.0 MiB" {
		t.Errorf("formatMetricBytes(1 MiB) = %q", got)
	}
	if got := formatMetricBytes(0); !strings.Contains(got, "0 B") {
		t.Errorf("formatMetricBytes(0) = %q", got)
	}
}
