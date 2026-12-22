//go:build !linux

package state

import (
	"runtime"
	"time"
)

func collectPlatformSystemMetrics(_ *metricSampleState, out *SystemMetrics, _ time.Time) {
	out.OSPretty = runtime.GOOS
	out.Kernel = runtime.GOARCH
}
