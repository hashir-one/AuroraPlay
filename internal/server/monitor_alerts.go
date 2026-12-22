package server

import (
	"context"
	"fmt"
	"sync"
	"time"

	"tg-dirl/internal/notify"
	"tg-dirl/internal/state"
)

type healthMonitorState struct {
	mu          sync.Mutex
	started     bool
	nodeDownAt  map[string]time.Time
	nodeAlerted map[string]bool
	lastAlertAt map[string]time.Time
	diskFreeFn  func(string) (uint64, float64, bool)
	nowFn       func() time.Time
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

// StartHealthMonitor launches a lightweight background telemetry sampler + Main-only alert evaluator
// dispatching to both Telegram Owner alerts and configured Gmail/SMTP email alerts.
func (s *Server) StartHealthMonitor(ctx context.Context) {
	if s == nil || s.cfg == nil {
		return
	}
	s.ensureMailer().Start(ctx)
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
		histTick := time.NewTicker(10 * time.Second)
		alertTick := time.NewTicker(60 * time.Second)
		defer histTick.Stop()
		defer alertTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-histTick.C:
				s.recordHistorySample()
			case <-alertTick.C:
				if !s.cfg.IsWorkerMode() {
					s.EvaluateHealthAlerts(ctx)
				}
			}
		}
	}()
}

func (s *Server) recordHistorySample() {
	if s == nil || s.history == nil {
		return
	}
	var liveBPS float64
	if s.state != nil && s.state.Bandwidth != nil {
		_, liveBPS = s.state.Bandwidth.Series(10)
	}
	tt := s.collectTransferTelemetry()
	sys := state.CollectSystemMetrics()
	ramPct := 0.0
	if sys.HostRAMTotMB > 0 {
		ramPct = (float64(sys.HostRAMUsedMB) / float64(sys.HostRAMTotMB)) * 100.0
	}
	lu := s.collectAggregatedLiveUsers(0)
	s.history.Record(state.MetricPoint{
		UnixSec: time.Now().UTC().Unix(),
		BPS:     liveBPS,
		TTFBMS:  float64(tt.EWMATTFBMS),
		CPUPct:  sys.CPUPct,
		RAMPct:  ramPct,
		NetBPS:  float64(sys.NetRXBPS + sys.NetTXBPS),
		Users:   lu.TotalUsers,
	})
}

type pendingAlert struct {
	event      string
	badge      string
	badgeColor string
	title      string
	body       string
	rows       [][2]string
}

// EvaluateHealthAlerts runs one alert-evaluation pass across cluster nodes, host resources, and MTProto faults.
func (s *Server) EvaluateHealthAlerts(ctx context.Context) {
	if s == nil || s.cfg == nil || s.cfg.IsWorkerMode() {
		return
	}
	if s.monitor == nil {
		s.monitor = newHealthMonitorState()
	}
	alerter, hasAlerter := s.apkPubFn.(OwnerDeployAlerter)
	mailEnabled, cooldownMin, rules := s.cfg.GetSMTPAlertRules()
	if (!hasAlerter || alerter == nil) && !mailEnabled {
		return
	}
	resCooldown := time.Duration(cooldownMin) * time.Minute
	if resCooldown <= 0 {
		resCooldown = 30 * time.Minute
	}

	now := s.monitor.nowFn().UTC()
	var pending []pendingAlert

	// 1. Worker offline, recovery, disk, RAM/swap, CPU, clock skew & TLS alerts.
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
					pending = append(pending, pendingAlert{
						event:      "node_offline",
						badge:      "RECOVERED",
						badgeColor: "ok",
						title:      "Worker Node Recovered",
						body:       fmt.Sprintf("Node %s (%s) is back online with %d/%d bots ready.", rn.NodeID, rn.URL, rn.BotReady, rn.BotTotal),
						rows:       [][2]string{{"Node", rn.NodeID}, {"URL", rn.URL}, {"Bots Ready", fmt.Sprintf("%d / %d", rn.BotReady, rn.BotTotal)}},
					})
				}
				delete(s.monitor.nodeDownAt, rn.URL)

				// Per-worker system vital alerts
				if rn.DiskUsedPct >= 90.0 && s.monitor.shouldAlertLocked("disk:"+rn.URL, now, 6*time.Hour) {
					pending = append(pending, pendingAlert{
						event:      "disk_ram_cpu",
						badge:      "LOW DISK",
						badgeColor: "err",
						title:      fmt.Sprintf("Low Disk on %s (%.1f%% used)", rn.NodeID, rn.DiskUsedPct),
						body:       fmt.Sprintf("Worker %s has only %.1f GiB free.", rn.NodeID, float64(rn.DiskFreeBytes)/(1024*1024*1024)),
						rows:       [][2]string{{"Node", rn.NodeID}, {"Disk Used", fmt.Sprintf("%.1f%%", rn.DiskUsedPct)}, {"Free", fmt.Sprintf("%.1f GiB", float64(rn.DiskFreeBytes)/(1024*1024*1024))}},
					})
				}
				if rn.Sys != nil {
					if rn.Sys.HostRAMTotMB > 0 {
						ramPct := (float64(rn.Sys.HostRAMUsedMB) / float64(rn.Sys.HostRAMTotMB)) * 100.0
						if ramPct >= 90.0 && s.monitor.shouldAlertLocked("ram:"+rn.URL, now, resCooldown) {
							pending = append(pending, pendingAlert{
								event:      "disk_ram_cpu",
								badge:      "HIGH RAM",
								badgeColor: "warn",
								title:      fmt.Sprintf("High RAM on %s (%.0f%%)", rn.NodeID, ramPct),
								body:       fmt.Sprintf("%d / %d MiB RAM used on %s.", rn.Sys.HostRAMUsedMB, rn.Sys.HostRAMTotMB, rn.NodeID),
								rows:       [][2]string{{"Node", rn.NodeID}, {"RAM Used", fmt.Sprintf("%d / %d MiB", rn.Sys.HostRAMUsedMB, rn.Sys.HostRAMTotMB)}},
							})
						}
					}
					if rn.Sys.SwapTotalMB > 0 {
						swapPct := (float64(rn.Sys.SwapUsedMB) / float64(rn.Sys.SwapTotalMB)) * 100.0
						if swapPct >= 75.0 && s.monitor.shouldAlertLocked("swap:"+rn.URL, now, resCooldown) {
							pending = append(pending, pendingAlert{
								event:      "disk_ram_cpu",
								badge:      "SWAP",
								badgeColor: "warn",
								title:      fmt.Sprintf("Elevated Swap on %s (%.0f%%)", rn.NodeID, swapPct),
								body:       fmt.Sprintf("%d / %d MiB swap used.", rn.Sys.SwapUsedMB, rn.Sys.SwapTotalMB),
								rows:       [][2]string{{"Node", rn.NodeID}, {"Swap Used", fmt.Sprintf("%d / %d MiB", rn.Sys.SwapUsedMB, rn.Sys.SwapTotalMB)}},
							})
						}
					}
					if rn.Sys.CPUCores > 0 && rn.Sys.Load1m > float64(rn.Sys.CPUCores)*1.8 && s.monitor.shouldAlertLocked("cpu:"+rn.URL, now, resCooldown) {
						pending = append(pending, pendingAlert{
							event:      "disk_ram_cpu",
							badge:      "HIGH LOAD",
							badgeColor: "warn",
							title:      fmt.Sprintf("High CPU Load on %s (%.2f)", rn.NodeID, rn.Sys.Load1m),
							body:       fmt.Sprintf("1m load %.2f exceeds 1.8x %d cores.", rn.Sys.Load1m, rn.Sys.CPUCores),
							rows:       [][2]string{{"Node", rn.NodeID}, {"Load 1m", fmt.Sprintf("%.2f", rn.Sys.Load1m)}, {"Cores", fmt.Sprintf("%d", rn.Sys.CPUCores)}},
						})
					}
				}
				if (rn.ClockSkewMS > 5000 || rn.ClockSkewMS < -5000) && s.monitor.shouldAlertLocked("skew:"+rn.URL, now, 6*time.Hour) {
					pending = append(pending, pendingAlert{
						event:      "clock_skew",
						badge:      "CLOCK SKEW",
						badgeColor: "warn",
						title:      fmt.Sprintf("Clock Skew on %s (%dms)", rn.NodeID, rn.ClockSkewMS),
						body:       "Drift exceeds 5s; sync NTP/chrony to keep HMAC heartbeats valid.",
						rows:       [][2]string{{"Node", rn.NodeID}, {"Skew", fmt.Sprintf("%d ms", rn.ClockSkewMS)}},
					})
				}
				if rn.TLSDaysLeft > 0 && rn.TLSDaysLeft <= 14 && s.monitor.shouldAlertLocked("tls:"+rn.URL, now, 24*time.Hour) {
					pending = append(pending, pendingAlert{
						event:      "tls_expiry",
						badge:      "TLS EXPIRY",
						badgeColor: "warn",
						title:      fmt.Sprintf("TLS Cert Expiring on %s (%dd)", rn.NodeID, rn.TLSDaysLeft),
						body:       fmt.Sprintf("Certificate expires in %d days.", rn.TLSDaysLeft),
						rows:       [][2]string{{"Node", rn.NodeID}, {"Days Left", fmt.Sprintf("%d days", rn.TLSDaysLeft)}},
					})
				}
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
					pending = append(pending, pendingAlert{
						event:      "node_offline",
						badge:      "OFFLINE",
						badgeColor: "err",
						title:      "Worker Node Offline",
						body:       fmt.Sprintf("Node %s (%s) has been unreachable for %ds: %s", rn.NodeID, rn.URL, int(now.Sub(firstDown).Seconds()), rn.Error),
						rows:       [][2]string{{"Node", rn.NodeID}, {"URL", rn.URL}, {"Error", rn.Error}},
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
				pending = append(pending, pendingAlert{
					event:      "disk_ram_cpu",
					badge:      "LOW DISK",
					badgeColor: "err",
					title:      "Low Disk Space Warning",
					body:       fmt.Sprintf("Host disk free space on %s dropped to %.1f GiB (%.1f%% free).", checkPath, float64(freeBytes)/float64(oneGiB), freePct),
					rows:       [][2]string{{"Path", checkPath}, {"Free", fmt.Sprintf("%.1f GiB (%.1f%%)", float64(freeBytes)/float64(oneGiB), freePct)}},
				})
			}
		}
	}

	// 3. Sustained MTProto FLOOD_WAIT spike (>= 5 waits/min, 30m cooldown).
	tt := s.collectTransferTelemetry()
	if tt.FloodWaits1m >= 5 && s.monitor.shouldAlert("flood_wait", now, resCooldown) {
		pending = append(pending, pendingAlert{
			event:      "flood_wait",
			badge:      "FLOOD_WAIT",
			badgeColor: "warn",
			title:      "High MTProto FLOOD_WAIT Spike",
			body:       fmt.Sprintf("Detected %d Telegram FLOOD_WAIT faults in the last minute (EWMA TTFB: %d ms).", tt.FloodWaits1m, tt.EWMATTFBMS),
			rows:       [][2]string{{"FLOOD_WAIT / 1m", fmt.Sprintf("%d", tt.FloodWaits1m)}, {"EWMA TTFB", fmt.Sprintf("%d ms", tt.EWMATTFBMS)}},
		})
	}

	adminURL := s.resolvedNotifyConfig().AdminURL
	for _, msg := range pending {
		if hasAlerter && alerter != nil {
			aCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_ = alerter.SendOwnerDeployAlert(aCtx, msg.title, msg.body)
			cancel()
		}
		if mailEnabled {
			send := false
			switch msg.event {
			case "node_offline":
				send = rules.NodeOffline
			case "disk_ram_cpu":
				send = rules.DiskRAMCPU
			case "clock_skew":
				send = rules.ClockSkew
			case "tls_expiry":
				send = rules.TLSExpiry
			case "flood_wait":
				send = rules.FloodWait
			}
			if send {
				s.ensureMailer().Enqueue(notify.EmailMessage{
					Event:       msg.event,
					Badge:       msg.badge,
					BadgeColor:  msg.badgeColor,
					Title:       msg.title,
					Subtitle:    msg.body,
					SubjectBody: msg.title,
					Rows:        msg.rows,
					CTAText:     "Open Control Plane",
					CTAURL:      adminURL,
				})
			}
		}
	}
}

func (m *healthMonitorState) shouldAlert(key string, now time.Time, cooldown time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shouldAlertLocked(key, now, cooldown)
}

func (m *healthMonitorState) shouldAlertLocked(key string, now time.Time, cooldown time.Duration) bool {
	if prev, ok := m.lastAlertAt[key]; ok && now.Sub(prev) < cooldown {
		return false
	}
	m.lastAlertAt[key] = now
	return true
}
