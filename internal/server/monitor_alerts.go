package server

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type healthMonitorState struct {
	mu           sync.Mutex
	started      bool
	nodeDownAt   map[string]time.Time
	nodeAlerted  map[string]bool
	lastAlertAt  map[string]time.Time
	diskFreeFn   func(string) (uint64, float64, bool)
	nowFn        func() time.Time
}

func newHealthMonitorState() *healthMonitorState {
	return &healthMonitorState{
		nodeDownAt:  make(map[string]time.Time),
		nodeAlerted: make(map[string]bool),
		lastAlertAt: make(map[string]time.Time),
		diskFreeFn:  freeDiskSpace,
		nowFn:       time.Now,
	}
}

// StartHealthMonitor launches a lightweight Main-only background monitor checking disk headroom,
// sustained worker-offline faults, and FLOOD_WAIT spikes every 60s and alerting Owners on Telegram.
func (s *Server) StartHealthMonitor(ctx context.Context) {
	if s == nil || s.cfg == nil || s.cfg.IsWorkerMode() {
		return
	}
	if s.monitor == nil {
		s.monitor = newHealthMonitorState()
	}
	s.monitor.mu.Lock()
	if s.monitor.started {
		s.monitor.mu.Unlock()
		return
	}
	s.monitor.started = true
	s.monitor.mu.Unlock()

	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(45 * time.Second):
		}
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			s.EvaluateHealthAlerts(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// EvaluateHealthAlerts runs one alert-evaluation pass across disk space, remote workers, and FLOOD_WAIT spikes.
func (s *Server) EvaluateHealthAlerts(ctx context.Context) {
	if s == nil || s.cfg == nil || s.cfg.IsWorkerMode() {
		return
	}
	if s.monitor == nil {
		s.monitor = newHealthMonitorState()
	}
	alerter, hasAlerter := s.apkPubFn.(OwnerDeployAlerter)
	if !hasAlerter || alerter == nil {
		return
	}

	now := s.monitor.nowFn().UTC()
	var pending [][2]string

	// 1. Worker offline & recovery transitions (standby workers never trigger offline alerts).
	if s.nodes != nil {
		s.monitor.mu.Lock()
		seen := make(map[string]bool)
		for _, rn := range s.nodes.Statuses() {
			if rn.Standby || rn.ElasticState == "standby" || rn.ElasticState == "standby_idle" || rn.ElasticState == "standby_prearmed" {
				delete(s.monitor.nodeDownAt, rn.URL)
				s.monitor.nodeAlerted[rn.URL] = false
				continue
			}
			seen[rn.URL] = true
			if rn.Healthy {
				if s.monitor.nodeAlerted[rn.URL] {
					s.monitor.nodeAlerted[rn.URL] = false
					pending = append(pending, [2]string{
						"🟢 Worker Node Recovered",
						fmt.Sprintf("Node %s (%s) is back online with %d/%d bots ready.", rn.NodeID, rn.URL, rn.BotReady, rn.BotTotal),
					})
				}
				delete(s.monitor.nodeDownAt, rn.URL)
				continue
			}
			if rn.Error != "" {
				firstDown, exists := s.monitor.nodeDownAt[rn.URL]
				if !exists {
					s.monitor.nodeDownAt[rn.URL] = now
					continue
				}
				if !s.monitor.nodeAlerted[rn.URL] && now.Sub(firstDown) >= 90*time.Second {
					s.monitor.nodeAlerted[rn.URL] = true
					pending = append(pending, [2]string{
						"🔴 Worker Node Offline",
						fmt.Sprintf("Node %s (%s) has been unreachable for %ds: %s", rn.NodeID, rn.URL, int(now.Sub(firstDown).Seconds()), rn.Error),
					})
				}
			}
		}
		for u := range s.monitor.nodeDownAt {
			if !seen[u] {
				delete(s.monitor.nodeDownAt, u)
				delete(s.monitor.nodeAlerted, u)
			}
		}
		s.monitor.mu.Unlock()
	}

	// 2. Host disk low check (< 10% or < 1 GiB free, 6h cooldown).
	checkPath := s.cfg.DataDir
	if checkPath == "" {
		checkPath = "/"
	}
	if freeBytes, freePct, ok := s.monitor.diskFreeFn(checkPath); ok {
		const oneGiB uint64 = 1024 * 1024 * 1024
		if freePct < 10.0 || freeBytes < oneGiB {
			if s.monitor.shouldAlert("disk", now, 6*time.Hour) {
				pending = append(pending, [2]string{
					"💾 Low Disk Space Warning",
					fmt.Sprintf("Host disk free space on %s dropped to %.1f GiB (%.1f%% free).", checkPath, float64(freeBytes)/float64(oneGiB), freePct),
				})
			}
		}
	}

	// 3. Sustained MTProto FLOOD_WAIT spike (>= 5 waits/min, 30m cooldown).
	tt := s.collectTransferTelemetry()
	if tt.FloodWaits1m >= 5 && s.monitor.shouldAlert("flood_wait", now, 30*time.Minute) {
		pending = append(pending, [2]string{
			"⚠️ High MTProto FLOOD_WAIT Spike",
			fmt.Sprintf("Detected %d Telegram FLOOD_WAIT faults in the last minute (EWMA TTFB: %d ms).", tt.FloodWaits1m, tt.EWMATTFBMS),
		})
	}

	for _, msg := range pending {
		aCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_ = alerter.SendOwnerDeployAlert(aCtx, msg[0], msg[1])
		cancel()
	}
}

func (m *healthMonitorState) shouldAlert(key string, now time.Time, cooldown time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.lastAlertAt[key]; ok && now.Sub(prev) < cooldown {
		return false
	}
	m.lastAlertAt[key] = now
	return true
}
