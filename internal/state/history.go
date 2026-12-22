package state

import (
	"os"
	"runtime"
	"sync"
	"time"
)

// SystemMetrics carries lightweight host/OS/runtime telemetry collected with zero subprocess forks.
type SystemMetrics struct {
	Hostname      string  `json:"hostname,omitempty"`
	OSPretty      string  `json:"os_pretty,omitempty"`
	Kernel        string  `json:"kernel,omitempty"`
	Arch          string  `json:"arch,omitempty"`
	CPUCores      int     `json:"cpu_cores,omitempty"`
	CPUPct        float64 `json:"cpu_pct,omitempty"`
	Load1m        float64 `json:"load_1m,omitempty"`
	Load5m        float64 `json:"load_5m,omitempty"`
	Load15m       float64 `json:"load_15m,omitempty"`
	HostRAMTotMB  int64   `json:"host_ram_total_mb,omitempty"`
	HostRAMUsedMB int64   `json:"host_ram_used_mb,omitempty"`
	SwapTotalMB   int64   `json:"swap_total_mb,omitempty"`
	SwapUsedMB    int64   `json:"swap_used_mb,omitempty"`
	NetRXBPS      int64   `json:"net_rx_bps,omitempty"`
	NetTXBPS      int64   `json:"net_tx_bps,omitempty"`
	FDOpen        int     `json:"fd_open,omitempty"`
	FDLimit       int64   `json:"fd_limit,omitempty"`
	HostUptimeSec int64   `json:"host_uptime_sec,omitempty"`
	HeapAllocMB   float64 `json:"heap_alloc_mb,omitempty"`
	Goroutines    int     `json:"goroutines,omitempty"`
	GCPauseMS     float64 `json:"gc_pause_ms,omitempty"`
}

type metricSampleState struct {
	mu          sync.Mutex
	host        string
	osPretty    string
	kernel      string
	prevCPUIdle uint64
	prevCPUTot  uint64
	prevNetRX   uint64
	prevNetTX   uint64
	prevAt      time.Time
	cached      SystemMetrics
	lastAt      time.Time
}

var globalSysMetrics metricSampleState

// CollectSystemMetrics samples cached OS/hardware/runtime metrics (refreshed at most once per second).
func CollectSystemMetrics() SystemMetrics {
	now := time.Now()
	globalSysMetrics.mu.Lock()
	defer globalSysMetrics.mu.Unlock()

	if !globalSysMetrics.lastAt.IsZero() && now.Sub(globalSysMetrics.lastAt) < time.Second {
		return globalSysMetrics.cached
	}
	if globalSysMetrics.host == "" {
		if h, err := os.Hostname(); err == nil {
			globalSysMetrics.host = h
		}
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	gcMS := 0.0
	if ms.NumGC > 0 {
		idx := (ms.NumGC + 255) % 256
		gcMS = float64(ms.PauseNs[idx]) / 1e6
	}

	out := SystemMetrics{
		Hostname:    globalSysMetrics.host,
		Arch:        runtime.GOARCH,
		CPUCores:    runtime.NumCPU(),
		HeapAllocMB: float64(ms.HeapAlloc) / (1024 * 1024),
		Goroutines:  runtime.NumGoroutine(),
		GCPauseMS:   gcMS,
	}
	collectPlatformSystemMetrics(&globalSysMetrics, &out, now)
	globalSysMetrics.cached = out
	globalSysMetrics.lastAt = now
	return out
}

// MetricPoint stores one downsampled multi-metric snapshot for ?range=1m|5m|15m|1h charts.
type MetricPoint struct {
	UnixSec   int64   `json:"ts"`
	BPS       float64 `json:"bps"`
	TTFBMS    float64 `json:"ttfb_ms"`
	CPUPct    float64 `json:"cpu_pct"`
	RAMPct    float64 `json:"ram_pct"`
	NetBPS    float64 `json:"net_bps"`
	Users     int     `json:"users"`
}

// MetricHistory maintains a fixed-size in-memory ring buffer of 1s-sampled metrics
// and exposes 1m/5m/15m/1h downsampled slices (~60 points max) with zero DB writes.
type MetricHistory struct {
	mu      sync.Mutex
	samples []MetricPoint
	maxLen  int
}

// NewMetricHistory creates a 1-hour ring buffer sampled every ~5s (720 points).
func NewMetricHistory() *MetricHistory {
	return &MetricHistory{
		maxLen:  720,
		samples: make([]MetricPoint, 0, 720),
	}
}

// Record appends one telemetry snapshot (ignoring nil receivers safely).
func (h *MetricHistory) Record(pt MetricPoint) {
	if h == nil {
		return
	}
	if pt.UnixSec == 0 {
		pt.UnixSec = time.Now().UTC().Unix()
	}
	h.mu.Lock()
	if len(h.samples) > 0 && pt.UnixSec-h.samples[len(h.samples)-1].UnixSec < 2 {
		h.samples[len(h.samples)-1] = pt
		h.mu.Unlock()
		return
	}
	h.samples = append(h.samples, pt)
	if len(h.samples) > h.maxLen {
		drop := len(h.samples) - h.maxLen
		h.samples = append([]MetricPoint(nil), h.samples[drop:]...)
	}
	h.mu.Unlock()
}

// Slice returns up to 60 downsampled points covering the requested range label ("1m", "5m", "15m", "1h").
func (h *MetricHistory) Slice(rangeLabel string) []MetricPoint {
	if h == nil {
		return []MetricPoint{}
	}
	var window time.Duration
	switch rangeLabel {
	case "1m":
		window = time.Minute
	case "15m":
		window = 15 * time.Minute
	case "1h":
		window = time.Hour
	default:
		window = 5 * time.Minute
	}
	cutoff := time.Now().UTC().Add(-window).Unix()

	h.mu.Lock()
	var subset []MetricPoint
	for _, s := range h.samples {
		if s.UnixSec >= cutoff {
			subset = append(subset, s)
		}
	}
	if len(subset) == 0 && len(h.samples) > 0 {
		start := len(h.samples) - 24
		if start < 0 {
			start = 0
		}
		subset = append([]MetricPoint(nil), h.samples[start:]...)
	}
	h.mu.Unlock()

	const maxOut = 60
	if len(subset) <= maxOut {
		return subset
	}
	step := float64(len(subset)-1) / float64(maxOut-1)
	out := make([]MetricPoint, maxOut)
	for i := 0; i < maxOut; i++ {
		idx := int(float64(i)*step + 0.5)
		if idx >= len(subset) {
			idx = len(subset) - 1
		}
		out[i] = subset[idx]
	}
	return out
}
