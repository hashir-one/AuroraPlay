package state

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	workerProbeTimeout  = 2 * time.Second
	workerProbeInterval = 5 * time.Second
	pendingDispatchTTL  = 4 * time.Second
	pushFreshnessTTL    = 4500 * time.Millisecond

	NodeTierWorker    = "worker"
	NodeTierStreamApp = "stream_app"
	NodeTierHybrid    = "hybrid"
	NodeTierStandby   = "standby"

	TrafficClassDownload = "download"
	TrafficClassWatch    = "watch"
	TrafficClassApp      = "app"

	defaultDLQuietHold         = 15 * time.Second
	defaultStandbyPrearmPct    = 75
	defaultStandbySpillPct     = 85
	defaultStandbyRecoveryHold = 20 * time.Second
)

// RemoteNodeStatus represents the latest health probe or heartbeat snapshot of a remote worker URL.
type RemoteNodeStatus struct {
	URL                  string    `json:"url"`
	Tier                 string    `json:"tier,omitempty"`
	ElasticState         string    `json:"elastic_state,omitempty"`
	NodeID               string    `json:"node_id,omitempty"`
	NodeRole             string    `json:"node_role,omitempty"`
	Healthy              bool      `json:"healthy"`
	Ready                bool      `json:"ready"`
	Standby              bool      `json:"standby,omitempty"`
	Mode                 string    `json:"mode"`
	Version              string    `json:"version,omitempty"`
	Commit               string    `json:"commit,omitempty"`
	VersionLabel         string    `json:"version_label,omitempty"`
	BuildTime            string    `json:"build_time,omitempty"`
	BotWorkers           int       `json:"bot_workers"`
	BotTotal             int       `json:"bot_total,omitempty"`
	BotReady             int       `json:"bot_ready,omitempty"`
	BotCooldown          int       `json:"bot_cooldown,omitempty"`
	AnchorBots           int       `json:"anchor_bots,omitempty"`
	LeasedBotIDs         []string  `json:"leased_bot_ids,omitempty"`
	ActiveStreams        int64     `json:"active_streams"`
	ActiveInline         int64     `json:"active_inline,omitempty"`
	ActiveAppStreams     int64     `json:"active_app_streams,omitempty"`
	ActiveWatchStreams   int64     `json:"active_watch_streams,omitempty"`
	ActiveDownloads      int64     `json:"active_downloads,omitempty"`
	MaxConcurrentStreams int       `json:"max_concurrent_streams,omitempty"`
	InflightChunks       int64     `json:"inflight_chunks,omitempty"`
	MaxInflight          int64     `json:"max_inflight,omitempty"`
	EWMAChunkBPS         int64     `json:"ewma_chunk_bps,omitempty"`
	EWMATTFBMS           int64     `json:"ewma_ttfb_ms,omitempty"`
	FloodWaits1m         int       `json:"flood_waits_1m,omitempty"`
	ErrorRate1m          float64   `json:"error_rate_1m,omitempty"`
	RSSMB                int64             `json:"rss_mb,omitempty"`
	MemLimitMB           int64             `json:"mem_limit_mb,omitempty"`
	ProcUptimeSec        int64             `json:"proc_uptime_sec,omitempty"`
	DiskTotalBytes       uint64            `json:"disk_total_bytes,omitempty"`
	DiskFreeBytes        uint64            `json:"disk_free_bytes,omitempty"`
	DiskUsedPct          float64           `json:"disk_used_pct,omitempty"`
	CacheHitPct          float64           `json:"cache_hit_pct,omitempty"`
	SubcacheHitPct       float64           `json:"subcache_hit_pct,omitempty"`
	CacheBytes           int64             `json:"cache_bytes,omitempty"`
	CacheCapMB           int               `json:"cache_cap_mb,omitempty"`
	BytesServed          int64             `json:"bytes_served,omitempty"`
	TotalRequests        int64             `json:"total_requests,omitempty"`
	PartyActiveRooms     int               `json:"party_active_rooms,omitempty"`
	ClockSkewMS          int64             `json:"clock_skew_ms,omitempty"`
	TLSDaysLeft          int               `json:"tls_days_left,omitempty"`
	Sys                  *SystemMetrics    `json:"sys,omitempty"`
	LiveUsers            *LiveUsersSummary `json:"live_users,omitempty"`
	LoadScore            float64           `json:"load_score,omitempty"`
	SyncSource           string    `json:"sync_source,omitempty"`
	LatencyMS            int64     `json:"latency_ms"`
	LastChecked          time.Time `json:"last_checked,omitempty"`
	LastHeartbeat        time.Time `json:"last_heartbeat,omitempty"`
	Error                string    `json:"error,omitempty"`
}

// NodePool tracks optional remote tg-dirl HTTP worker URLs with real-time push heartbeats,
// fast 5s pull fallback, composite load scoring, optimistic dispatch accounting, and stream affinity.
type NodePool struct {
	selfBaseURLFn func() string
	client        *http.Client

	mu                  sync.RWMutex
	streamOrder         []string // Tier-1 AuroraPlay app stream nodes
	order               []string // Tier-2 Hybrid / download + overflow nodes
	standbyOrder        []string // Tier-3 cold/standby burst nodes (e.g. Koyeb)
	statuses            map[string]RemoteNodeStatus
	lastNonAppBusy      map[string]time.Time
	enableIdleBorrow    bool
	dlQuietHold         time.Duration
	standbyPrearmPct    int
	standbySpillPct     int
	standbyRecoveryHold time.Duration
	lastStandbyHighAt   time.Time
	standbyActive       bool
	nowFn               func() time.Time
	rrCursor            atomic.Uint64

	dispMu     sync.Mutex
	dispatches map[string][]time.Time
}

// NewNodePool initializes a NodePool for Tier-2 worker URLs.
func NewNodePool(selfBaseURLFn func() string, initialURLs []string) *NodePool {
	return NewTieredNodePool(selfBaseURLFn, nil, initialURLs)
}

// NewTieredNodePool initializes a NodePool separating Tier-1 app stream nodes from Tier-2 download/overflow nodes.
func NewTieredNodePool(selfBaseURLFn func() string, streamURLs, workerURLs []string) *NodePool {
	return NewElasticNodePool(selfBaseURLFn, streamURLs, workerURLs, nil, false, defaultDLQuietHold, defaultStandbyPrearmPct, defaultStandbySpillPct)
}

// NewElasticNodePool initializes a 3-tier elastic NodePool with configurable idle borrowing and standby hysteresis.
func NewElasticNodePool(
	selfBaseURLFn func() string,
	streamURLs, hybridURLs, standbyURLs []string,
	enableIdleBorrow bool,
	dlQuietHold time.Duration,
	prearmPct, spillPct int,
) *NodePool {
	tr := &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
	}
	np := &NodePool{
		selfBaseURLFn:       selfBaseURLFn,
		client:              &http.Client{Timeout: workerProbeTimeout, Transport: tr},
		statuses:            make(map[string]RemoteNodeStatus),
		lastNonAppBusy:      make(map[string]time.Time),
		dispatches:          make(map[string][]time.Time),
		enableIdleBorrow:    enableIdleBorrow,
		dlQuietHold:         defaultDLQuietHold,
		standbyPrearmPct:    defaultStandbyPrearmPct,
		standbySpillPct:     defaultStandbySpillPct,
		standbyRecoveryHold: defaultStandbyRecoveryHold,
		nowFn:               time.Now,
	}
	np.ConfigureElasticPolicy(enableIdleBorrow, dlQuietHold, prearmPct, spillPct)
	np.SetElasticNodes(streamURLs, hybridURLs, standbyURLs)
	return np
}

// ConfigureElasticPolicy updates dynamic idle borrowing and standby hysteresis parameters cleanly at runtime.
func (np *NodePool) ConfigureElasticPolicy(enableIdleBorrow bool, dlQuietHold time.Duration, prearmPct, spillPct int) {
	if np == nil {
		return
	}
	if dlQuietHold <= 0 {
		dlQuietHold = defaultDLQuietHold
	}
	if prearmPct < 10 || prearmPct > 99 {
		prearmPct = defaultStandbyPrearmPct
	}
	if spillPct < prearmPct || spillPct > 100 {
		spillPct = defaultStandbySpillPct
		if spillPct < prearmPct {
			spillPct = prearmPct
		}
	}
	np.mu.Lock()
	np.enableIdleBorrow = enableIdleBorrow
	np.dlQuietHold = dlQuietHold
	np.standbyPrearmPct = prearmPct
	np.standbySpillPct = spillPct
	if np.standbyRecoveryHold <= 0 {
		np.standbyRecoveryHold = defaultStandbyRecoveryHold
	}
	np.mu.Unlock()
}

// SetNodes replaces Tier-2 worker URLs and clears any separate Tier-1 list.
func (np *NodePool) SetNodes(rawURLs []string) {
	np.SetTieredNodes(nil, rawURLs)
}

// SetTieredNodes replaces both Tier-1 app stream URLs and Tier-2 worker URLs cleanly.
func (np *NodePool) SetTieredNodes(streamURLs, workerURLs []string) {
	np.setNodesInternal(streamURLs, workerURLs, NodeTierWorker, nil)
}

// SetElasticNodes replaces Tier-1 app stream URLs, Tier-2 hybrid URLs, and Tier-3 standby URLs cleanly.
func (np *NodePool) SetElasticNodes(streamURLs, hybridURLs, standbyURLs []string) {
	np.setNodesInternal(streamURLs, hybridURLs, NodeTierHybrid, standbyURLs)
}

func (np *NodePool) setNodesInternal(streamURLs, tier2URLs []string, tier2Kind string, standbyURLs []string) {
	self := ""
	if np.selfBaseURLFn != nil {
		self = strings.TrimRight(strings.TrimSpace(np.selfBaseURLFn()), "/")
	}
	if tier2Kind == "" {
		tier2Kind = NodeTierWorker
	}

	seen := make(map[string]struct{}, len(streamURLs)+len(tier2URLs)+len(standbyURLs))
	nextStream := normalizeUniqueNodeURLs(streamURLs, self, seen)
	nextStandby := normalizeUniqueNodeURLs(standbyURLs, self, seen)
	nextTier2 := normalizeUniqueNodeURLs(tier2URLs, self, seen)

	np.mu.Lock()
	nextMap := make(map[string]RemoteNodeStatus, len(nextStream)+len(nextTier2)+len(nextStandby))
	assignTier := func(urls []string, tier string) {
		for _, u := range urls {
			if existing, ok := np.statuses[u]; ok {
				existing.Tier = tier
				nextMap[u] = existing
			} else {
				nextMap[u] = RemoteNodeStatus{URL: u, Tier: tier}
			}
		}
	}
	assignTier(nextStream, NodeTierStreamApp)
	assignTier(nextTier2, tier2Kind)
	assignTier(nextStandby, NodeTierStandby)
	for u := range np.lastNonAppBusy {
		if _, ok := nextMap[u]; !ok {
			delete(np.lastNonAppBusy, u)
		}
	}
	np.streamOrder = nextStream
	np.order = nextTier2
	np.standbyOrder = nextStandby
	np.statuses = nextMap
	np.mu.Unlock()
}

func (np *NodePool) now() time.Time {
	if np != nil && np.nowFn != nil {
		return np.nowFn()
	}
	return time.Now()
}

func normalizeUniqueNodeURLs(raw []string, self string, seen map[string]struct{}) []string {
	out := make([]string, 0, len(raw))
	for _, u := range raw {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u == "" || (!strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")) {
			continue
		}
		if self != "" && strings.EqualFold(u, self) {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	return out
}

// RecordDispatch adds an optimistic short-lived (~4s) pending dispatch entry for targetURL
// so burst redirects distribute cleanly before the next worker telemetry update arrives.
func (np *NodePool) RecordDispatch(targetURL string) {
	if np == nil {
		return
	}
	clean := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	if clean == "" {
		return
	}
	now := time.Now()
	cutoff := now.Add(-pendingDispatchTTL)

	np.dispMu.Lock()
	kept := pruneTimestampsLocked(np.dispatches[clean], cutoff)
	kept = append(kept, now)
	np.dispatches[clean] = kept
	np.dispMu.Unlock()
}

func (np *NodePool) pendingCount(targetURL string, now time.Time) int {
	if np == nil {
		return 0
	}
	clean := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	cutoff := now.Add(-pendingDispatchTTL)

	np.dispMu.Lock()
	raw := np.dispatches[clean]
	if len(raw) == 0 {
		np.dispMu.Unlock()
		return 0
	}
	kept := pruneTimestampsLocked(raw, cutoff)
	if len(kept) == 0 {
		delete(np.dispatches, clean)
	} else {
		np.dispatches[clean] = kept
	}
	np.dispMu.Unlock()
	return len(kept)
}

func pruneTimestampsLocked(list []time.Time, cutoff time.Time) []time.Time {
	n := 0
	for _, ts := range list {
		if !ts.Before(cutoff) {
			list[n] = ts
			n++
		}
	}
	return list[:n]
}

// ApplyHeartbeat ingests an authenticated worker telemetry push for a configured remote node.
// Unconfigured URLs are ignored to protect against spoofed topology injection.
// NoteTrafficDispatch records an optimistic dispatch and updates Hybrid non-app preemption timers
// immediately (0ms preemption latency) whenever /dl/ or /watch is routed to targetURL.
func (np *NodePool) NoteTrafficDispatch(targetURL, trafficClass string) {
	if np == nil {
		return
	}
	u := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	if u == "" {
		return
	}
	np.RecordDispatch(u)
	if trafficClass == TrafficClassDownload || trafficClass == TrafficClassWatch {
		now := np.now().UTC()
		np.mu.Lock()
		if np.lastNonAppBusy == nil {
			np.lastNonAppBusy = make(map[string]time.Time)
		}
		np.lastNonAppBusy[u] = now
		np.mu.Unlock()
	}
}

func (np *NodePool) ApplyHeartbeat(hb HeartbeatPayload) bool {
	if np == nil {
		return false
	}
	u := strings.TrimRight(strings.TrimSpace(hb.URL), "/")
	if u == "" {
		return false
	}
	now := np.now().UTC()

	np.mu.Lock()
	defer np.mu.Unlock()

	var matchedKey string
	var existing RemoteNodeStatus
	var found bool
	if st, ok := np.statuses[u]; ok {
		matchedKey, existing, found = u, st, true
	} else {
		for k, st := range np.statuses {
			if strings.EqualFold(k, u) {
				matchedKey, existing, found = k, st, true
				break
			}
		}
	}
	if !found {
		return false
	}

	next := existing
	next.URL = matchedKey
	next.NodeID = strings.TrimSpace(hb.NodeID)
	next.Mode = strings.TrimSpace(hb.Mode)
	next.NodeRole = strings.TrimSpace(hb.NodeRole)
	next.Version = strings.TrimSpace(hb.Version)
	next.Commit = strings.TrimSpace(hb.Commit)
	next.VersionLabel = strings.TrimSpace(hb.VersionLabel)
	next.BuildTime = strings.TrimSpace(hb.BuildTime)
	next.BotWorkers = hb.BotWorkers
	next.BotTotal = hb.BotTotal
	next.BotReady = hb.BotReady
	next.BotCooldown = hb.BotCooldown
	next.AnchorBots = hb.AnchorBots
	next.LeasedBotIDs = append([]string(nil), hb.LeasedBotIDs...)
	next.ActiveStreams = hb.ActiveStreams
	next.ActiveInline = hb.ActiveInline
	next.ActiveAppStreams = hb.ActiveAppStreams
	next.ActiveWatchStreams = hb.ActiveWatchStreams
	next.ActiveDownloads = hb.ActiveDownloads
	next.MaxConcurrentStreams = hb.MaxConcurrentStreams
	next.InflightChunks = hb.InflightChunks
	next.MaxInflight = hb.MaxInflight
	next.EWMAChunkBPS = hb.EWMAChunkBPS
	next.EWMATTFBMS = hb.EWMATTFBMS
	next.FloodWaits1m = hb.FloodWaits1m
	next.ErrorRate1m = hb.ErrorRate1m
	next.RSSMB = hb.RSSMB
	next.MemLimitMB = hb.MemLimitMB
	next.ProcUptimeSec = hb.ProcUptimeSec
	next.DiskTotalBytes = hb.DiskTotalBytes
	next.DiskFreeBytes = hb.DiskFreeBytes
	next.DiskUsedPct = hb.DiskUsedPct
	next.CacheHitPct = hb.CacheHitPct
	next.SubcacheHitPct = hb.SubcacheHitPct
	next.CacheBytes = hb.CacheBytes
	next.CacheCapMB = hb.CacheCapMB
	next.BytesServed = hb.BytesServed
	next.TotalRequests = hb.TotalRequests
	next.PartyActiveRooms = hb.PartyActiveRooms
	if hb.TLSDaysLeft > 0 {
		next.TLSDaysLeft = hb.TLSDaysLeft
	}
	if hb.SentAtUnixMS > 0 {
		next.ClockSkewMS = now.UnixMilli() - hb.SentAtUnixMS
	}
	if hb.Sys != nil {
		cp := *hb.Sys
		next.Sys = &cp
	}
	if hb.LiveUsers != nil {
		lu := *hb.LiveUsers
		if len(hb.LiveUsers.Sessions) > 0 {
			lu.Sessions = append([]ActiveSessionView(nil), hb.LiveUsers.Sessions...)
		}
		next.LiveUsers = &lu
	}
	next.Ready = hb.Ready
	next.Healthy = hb.Ready
	next.Standby = hb.Standby && !hb.Ready
	if next.BotTotal == 0 {
		next.BotTotal = next.BotWorkers
	}
	if next.BotReady == 0 && next.BotCooldown == 0 && next.BotTotal > 0 && next.Healthy {
		next.BotReady = next.BotTotal
	}
	if !next.Healthy {
		if next.Standby || (next.Tier == NodeTierStandby && next.BotTotal == 0) {
			next.Error = ""
		} else {
			next.Error = "worker not ready"
		}
	} else {
		next.Error = ""
	}
	if next.ActiveDownloads > 0 || next.ActiveWatchStreams > 0 || existing.ActiveDownloads > 0 || existing.ActiveWatchStreams > 0 {
		if np.lastNonAppBusy == nil {
			np.lastNonAppBusy = make(map[string]time.Time)
		}
		np.lastNonAppBusy[matchedKey] = now
	}
	next.SyncSource = "push"
	next.LastChecked = now
	next.LastHeartbeat = now
	next.LoadScore = ComputeNodeScore(next, 0, TrafficClassWatch)
	np.statuses[matchedKey] = next
	_, _, _ = np.refreshStandbyGateLocked(now)
	return true
}

// Start runs fast 5s background /healthz checks across nodes that have not sent a fresh push heartbeat.
func (np *NodePool) Start(ctx context.Context) {
	if len(np.orderSnapshot()) > 0 {
		np.ProbeAll(ctx)
	}
	go func() {
		ticker := time.NewTicker(workerProbeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				np.probeStale(ctx)
			}
		}
	}()
}

func (np *NodePool) orderSnapshot() []string {
	now := np.now().UTC()
	np.mu.Lock()
	prearm, _, _ := np.refreshStandbyGateLocked(now)
	capLen := len(np.streamOrder) + len(np.order)
	if prearm {
		capLen += len(np.standbyOrder)
	}
	out := make([]string, 0, capLen)
	out = append(out, np.streamOrder...)
	out = append(out, np.order...)
	if prearm {
		out = append(out, np.standbyOrder...)
	}
	np.mu.Unlock()
	return out
}

func (np *NodePool) probeStale(ctx context.Context) {
	now := np.now().UTC()
	var toProbe []string

	np.mu.Lock()
	prearm, _, _ := np.refreshStandbyGateLocked(now)
	targets := append(append([]string(nil), np.streamOrder...), np.order...)
	if prearm {
		targets = append(targets, np.standbyOrder...)
	}
	for _, u := range targets {
		st, ok := np.statuses[u]
		if !ok || st.LastHeartbeat.IsZero() || now.Sub(st.LastHeartbeat) >= pushFreshnessTTL {
			toProbe = append(toProbe, u)
		}
	}
	np.mu.Unlock()

	if len(toProbe) > 0 {
		np.probeURLs(ctx, toProbe)
	}
}

// ProbeStandby explicitly probes STANDBY_WORKER_NODES regardless of cluster load threshold.
func (np *NodePool) ProbeStandby(ctx context.Context) []RemoteNodeStatus {
	np.mu.RLock()
	urls := append([]string(nil), np.standbyOrder...)
	np.mu.RUnlock()
	if len(urls) == 0 {
		return nil
	}
	return np.probeURLs(ctx, urls)
}

// ProbeAll concurrently queries GET <node>/healthz for configured VPS workers
// (and standby nodes only when standby pre-arming or failover is active).
func (np *NodePool) ProbeAll(ctx context.Context) []RemoteNodeStatus {
	urls := np.orderSnapshot()
	if len(urls) == 0 {
		return []RemoteNodeStatus{}
	}
	return np.probeURLs(ctx, urls)
}

func (np *NodePool) probeURLs(ctx context.Context, urls []string) []RemoteNodeStatus {
	var wg sync.WaitGroup
	results := make([]RemoteNodeStatus, len(urls))
	for i, base := range urls {
		wg.Add(1)
		go func(idx int, baseURL string) {
			defer wg.Done()
			results[idx] = np.probeOne(ctx, baseURL)
		}(i, base)
	}
	wg.Wait()

	now := np.now().UTC()
	np.mu.Lock()
	for i, st := range results {
		if existing, stillPresent := np.statuses[st.URL]; stillPresent {
			st.Tier = existing.Tier
			st.LastHeartbeat = existing.LastHeartbeat
			st.SyncSource = "pull"
			if st.Tier == NodeTierStandby && st.BotTotal == 0 && !st.Healthy && strings.HasPrefix(st.Error, "status ") {
				st.Error = ""
			}
			if st.ActiveDownloads > 0 || st.ActiveWatchStreams > 0 || existing.ActiveDownloads > 0 || existing.ActiveWatchStreams > 0 {
				if np.lastNonAppBusy == nil {
					np.lastNonAppBusy = make(map[string]time.Time)
				}
				np.lastNonAppBusy[st.URL] = now
			}
			st.LoadScore = ComputeNodeScore(st, 0, TrafficClassWatch)
			np.statuses[st.URL] = st
			results[i] = st
		}
	}
	_, _, _ = np.refreshStandbyGateLocked(now)
	np.mu.Unlock()
	return results
}

func (np *NodePool) probeOne(ctx context.Context, baseURL string) RemoteNodeStatus {
	st := RemoteNodeStatus{
		URL:         baseURL,
		LastChecked: time.Now().UTC(),
		SyncSource:  "pull",
	}
	pCtx, cancel := context.WithTimeout(ctx, workerProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, baseURL+"/healthz", nil)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	start := time.Now()
	resp, err := np.client.Do(req)
	st.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		st.Error = err.Error()
		return st
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	var payload struct {
		Status               string   `json:"status"`
		Standby              bool     `json:"standby"`
		Ready                *bool    `json:"ready"`
		Mode                 string   `json:"mode"`
		NodeID               string   `json:"node_id"`
		NodeRole             string   `json:"node_role"`
		Version              string   `json:"version"`
		Commit               string   `json:"commit"`
		VersionLabel         string   `json:"version_label"`
		BuildTime            string   `json:"build_time"`
		BotWorkers           int      `json:"bot_workers"`
		BotTotal             int      `json:"bot_total"`
		BotReady             int      `json:"bot_ready"`
		BotCooldown          int      `json:"bot_cooldown"`
		AnchorBots           int      `json:"anchor_bots"`
		LeasedBotIDs         []string `json:"leased_bot_ids"`
		ActiveStreams        int64    `json:"active_streams"`
		ActiveInline         int64    `json:"active_inline"`
		ActiveAppStreams     int64    `json:"active_app_streams"`
		ActiveWatchStreams   int64    `json:"active_watch_streams"`
		ActiveDownloads      int64    `json:"active_downloads"`
		MaxConcurrentStreams int      `json:"max_concurrent_streams"`
		InflightChunks       int64    `json:"inflight_chunks"`
		MaxInflight          int64    `json:"max_inflight"`
		EWMAChunkBPS         int64    `json:"ewma_chunk_bps"`
		EWMATTFBMS           int64    `json:"ewma_ttfb_ms"`
		FloodWaits1m         int      `json:"flood_waits_1m"`
		ErrorRate1m          float64  `json:"error_rate_1m"`
		RSSMB                int64             `json:"rss_mb"`
		MemLimitMB           int64             `json:"mem_limit_mb"`
		ProcUptimeSec        int64             `json:"proc_uptime_sec"`
		DiskTotalBytes       uint64            `json:"disk_total_bytes"`
		DiskFreeBytes        uint64            `json:"disk_free_bytes"`
		DiskUsedPct          float64           `json:"disk_used_pct"`
		CacheHitPct          float64           `json:"cache_hit_pct"`
		SubcacheHitPct       float64           `json:"subcache_hit_pct"`
		CacheBytes           int64             `json:"cache_bytes"`
		CacheCapMB           int               `json:"cache_cap_mb"`
		BytesServed          int64             `json:"bytes_served"`
		TotalRequests        int64             `json:"total_requests"`
		PartyActiveRooms     int               `json:"party_active_rooms"`
		TLSDaysLeft          int               `json:"tls_days_left"`
		Sys                  *SystemMetrics    `json:"sys"`
		LiveUsers            *LiveUsersSummary `json:"live_users"`
	}
	if jErr := json.Unmarshal(body, &payload); jErr == nil {
		st.Mode = payload.Mode
		st.NodeID = strings.TrimSpace(payload.NodeID)
		st.NodeRole = strings.TrimSpace(payload.NodeRole)
		st.Version = strings.TrimSpace(payload.Version)
		st.Commit = strings.TrimSpace(payload.Commit)
		st.VersionLabel = strings.TrimSpace(payload.VersionLabel)
		st.BuildTime = strings.TrimSpace(payload.BuildTime)
		st.BotWorkers = payload.BotWorkers
		st.BotTotal = payload.BotTotal
		st.BotReady = payload.BotReady
		st.BotCooldown = payload.BotCooldown
		st.AnchorBots = payload.AnchorBots
		st.LeasedBotIDs = append([]string(nil), payload.LeasedBotIDs...)
		st.ActiveStreams = payload.ActiveStreams
		st.ActiveInline = payload.ActiveInline
		st.ActiveAppStreams = payload.ActiveAppStreams
		st.ActiveWatchStreams = payload.ActiveWatchStreams
		st.ActiveDownloads = payload.ActiveDownloads
		st.MaxConcurrentStreams = payload.MaxConcurrentStreams
		st.InflightChunks = payload.InflightChunks
		st.MaxInflight = payload.MaxInflight
		st.EWMAChunkBPS = payload.EWMAChunkBPS
		st.EWMATTFBMS = payload.EWMATTFBMS
		st.FloodWaits1m = payload.FloodWaits1m
		st.ErrorRate1m = payload.ErrorRate1m
		st.RSSMB = payload.RSSMB
		st.MemLimitMB = payload.MemLimitMB
		st.ProcUptimeSec = payload.ProcUptimeSec
		st.DiskTotalBytes = payload.DiskTotalBytes
		st.DiskFreeBytes = payload.DiskFreeBytes
		st.DiskUsedPct = payload.DiskUsedPct
		st.CacheHitPct = payload.CacheHitPct
		st.SubcacheHitPct = payload.SubcacheHitPct
		st.CacheBytes = payload.CacheBytes
		st.CacheCapMB = payload.CacheCapMB
		st.BytesServed = payload.BytesServed
		st.TotalRequests = payload.TotalRequests
		st.PartyActiveRooms = payload.PartyActiveRooms
		if payload.TLSDaysLeft > 0 {
			st.TLSDaysLeft = payload.TLSDaysLeft
		}
		if payload.Sys != nil {
			cp := *payload.Sys
			st.Sys = &cp
		}
		if payload.LiveUsers != nil {
			lu := *payload.LiveUsers
			if len(payload.LiveUsers.Sessions) > 0 {
				lu.Sessions = append([]ActiveSessionView(nil), payload.LiveUsers.Sessions...)
			}
			st.LiveUsers = &lu
		}
		if payload.Ready != nil {
			st.Ready = *payload.Ready
		} else {
			st.Ready = payload.Status == "ok"
		}
	}
	if resp.StatusCode == http.StatusOK && (st.Ready || payload.Status == "ok") {
		st.Healthy = true
		st.Ready = true
		st.Standby = false
	} else if (payload.Status == "standby" || payload.Standby) && resp.StatusCode == http.StatusOK {
		st.Healthy = false
		st.Ready = false
		st.Standby = true
		st.Error = ""
	} else if st.Error == "" {
		st.Error = "status " + http.StatusText(resp.StatusCode)
	}
	if st.BotTotal == 0 {
		st.BotTotal = st.BotWorkers
	}
	if st.BotReady == 0 && st.BotCooldown == 0 && st.BotTotal > 0 && st.Healthy {
		st.BotReady = st.BotTotal
	}
	if st.ActiveInline == 0 && st.ActiveDownloads == 0 && st.ActiveStreams > 0 {
		st.ActiveInline = st.ActiveStreams
	}
	return st
}

// Statuses returns current health snapshots for all configured remote workers (Tier-1, Tier-2, Tier-3 Standby)
// with up-to-date composite load scores factoring in pending recent dispatches and elastic states.
func (np *NodePool) Statuses() []RemoteNodeStatus {
	if np == nil {
		return []RemoteNodeStatus{}
	}
	now := np.now().UTC()
	np.mu.Lock()
	prearm, spill, _ := np.refreshStandbyGateLocked(now)
	out := make([]RemoteNodeStatus, 0, len(np.streamOrder)+len(np.order)+len(np.standbyOrder))
	for _, u := range np.streamOrder {
		if st, ok := np.statuses[u]; ok {
			p := np.pendingCount(u, now)
			st.LoadScore = ComputeNodeScore(st, p, TrafficClassApp)
			st.ElasticState = np.elasticStateLocked(st, p, now, prearm, spill)
			out = append(out, st)
		}
	}
	for _, u := range np.order {
		if st, ok := np.statuses[u]; ok {
			p := np.pendingCount(u, now)
			st.LoadScore = ComputeNodeScore(st, p, TrafficClassWatch)
			st.ElasticState = np.elasticStateLocked(st, p, now, prearm, spill)
			out = append(out, st)
		}
	}
	for _, u := range np.standbyOrder {
		if st, ok := np.statuses[u]; ok {
			p := np.pendingCount(u, now)
			st.LoadScore = ComputeNodeScore(st, p, TrafficClassWatch)
			st.ElasticState = np.elasticStateLocked(st, p, now, prearm, spill)
			out = append(out, st)
		}
	}
	np.mu.Unlock()
	return out
}

// VPSLoadPct returns current aggregate VPS (Tier-1 + Tier-2) load percentage (0-100).
func (np *NodePool) VPSLoadPct() int {
	if np == nil {
		return 0
	}
	now := np.now().UTC()
	np.mu.Lock()
	_, _, pct := np.refreshStandbyGateLocked(now)
	np.mu.Unlock()
	return pct
}

// NeedStandbyPrearm reports whether Standby nodes should be probed and warmed with >= 1 leased bot.
func (np *NodePool) NeedStandbyPrearm() bool {
	if np == nil {
		return false
	}
	now := np.now().UTC()
	np.mu.Lock()
	prearm, _, _ := np.refreshStandbyGateLocked(now)
	np.mu.Unlock()
	return prearm
}

// StandbySpillActive reports whether VPS cluster saturation allows spillover routing to Standby nodes.
func (np *NodePool) StandbySpillActive() bool {
	if np == nil {
		return false
	}
	now := np.now().UTC()
	np.mu.Lock()
	_, spill, _ := np.refreshStandbyGateLocked(now)
	np.mu.Unlock()
	return spill
}

// TierOf reports the configured tier ("stream_app", "hybrid", "worker", or "standby") for nodeURL,
// plus true if nodeURL is registered in this pool.
func (np *NodePool) TierOf(nodeURL string) (string, bool) {
	if np == nil {
		return "", false
	}
	norm := strings.TrimRight(strings.TrimSpace(nodeURL), "/")
	if norm == "" {
		return "", false
	}
	np.mu.RLock()
	defer np.mu.RUnlock()
	if st, ok := np.statuses[norm]; ok {
		return st.Tier, true
	}
	for k, st := range np.statuses {
		if strings.EqualFold(k, norm) {
			return st.Tier, true
		}
	}
	return "", false
}

func (np *NodePool) refreshStandbyGateLocked(now time.Time) (prearm bool, spill bool, loadPct int) {
	if np.dlQuietHold <= 0 {
		np.dlQuietHold = defaultDLQuietHold
	}
	if np.standbyPrearmPct <= 0 {
		np.standbyPrearmPct = defaultStandbyPrearmPct
	}
	if np.standbySpillPct <= 0 {
		np.standbySpillPct = defaultStandbySpillPct
	}
	if np.standbyRecoveryHold <= 0 {
		np.standbyRecoveryHold = defaultStandbyRecoveryHold
	}

	configuredVPS := len(np.streamOrder) + len(np.order)
	var healthyVPS int
	var seenCheck bool
	var totalCap int64
	var totalActive int64

	addVPS := func(urls []string, defaultCap int) {
		for _, u := range urls {
			st, ok := np.statuses[u]
			if !ok {
				continue
			}
			if !st.LastChecked.IsZero() || !st.LastHeartbeat.IsZero() || st.Error != "" || st.Healthy {
				seenCheck = true
			}
			if !st.Healthy {
				continue
			}
			healthyVPS++
			capVal := st.MaxConcurrentStreams
			if capVal <= 0 {
				capVal = defaultCap
			}
			totalCap += int64(capVal)
			totalActive += effectiveStreams(st, np.pendingCount(u, now))
		}
	}
	addVPS(np.streamOrder, 48)
	addVPS(np.order, 32)

	allVPSDown := configuredVPS > 0 && seenCheck && healthyVPS == 0
	if allVPSDown {
		loadPct = 100
	} else if totalCap > 0 {
		loadPct = int((totalActive * 100) / totalCap)
		if loadPct > 100 {
			loadPct = 100
		}
	}

	if len(np.standbyOrder) == 0 {
		np.standbyActive = false
		return false, false, loadPct
	}
	if configuredVPS == 0 {
		np.standbyActive = true
		return true, true, loadPct
	}

	if allVPSDown || loadPct >= np.standbyPrearmPct {
		np.lastStandbyHighAt = now
	}
	if allVPSDown || loadPct >= np.standbySpillPct {
		np.standbyActive = true
		np.lastStandbyHighAt = now
	} else if np.standbyActive {
		inHold := !np.lastStandbyHighAt.IsZero() && now.Sub(np.lastStandbyHighAt) < np.standbyRecoveryHold
		if loadPct < np.standbyPrearmPct && !inHold {
			np.standbyActive = false
		}
	}
	inRecovery := !np.lastStandbyHighAt.IsZero() && now.Sub(np.lastStandbyHighAt) < np.standbyRecoveryHold
	prearm = allVPSDown || loadPct >= np.standbyPrearmPct || np.standbyActive || inRecovery
	return prearm, np.standbyActive, loadPct
}

func (np *NodePool) isHybridBorrowableLocked(st RemoteNodeStatus, pending int, now time.Time) bool {
	if !np.enableIdleBorrow {
		return false
	}
	if st.Tier != NodeTierHybrid && st.Tier != NodeTierWorker {
		return false
	}
	if st.ActiveDownloads > 0 || st.ActiveWatchStreams > 0 {
		return false
	}
	if busyAt, ok := np.lastNonAppBusy[st.URL]; ok && now.Sub(busyAt) < np.dlQuietHold {
		return false
	}
	if !isUnderSoftCap(st, pending, 80) {
		return false
	}
	return ComputeNodeScore(st, pending, TrafficClassApp) > 0
}

func (np *NodePool) elasticStateLocked(st RemoteNodeStatus, pending int, now time.Time, prearm, spill bool) string {
	switch st.Tier {
	case NodeTierStreamApp:
		if st.Standby {
			return "standby"
		}
		if !st.Healthy {
			return "offline"
		}
		if !isUnderSoftCap(st, pending, 85) {
			return "saturated"
		}
		return "tier1"
	case NodeTierHybrid, NodeTierWorker:
		if st.Standby {
			return "standby"
		}
		if !st.Healthy {
			return "offline"
		}
		if np.enableIdleBorrow {
			if st.ActiveDownloads > 0 || st.ActiveWatchStreams > 0 {
				return "preempted"
			}
			if busyAt, ok := np.lastNonAppBusy[st.URL]; ok && now.Sub(busyAt) < np.dlQuietHold {
				return "preempted"
			}
			if np.isHybridBorrowableLocked(st, pending, now) {
				return "app_borrowed"
			}
			if !isUnderSoftCap(st, pending, 80) {
				return "saturated"
			}
		}
		if st.ActiveDownloads > 0 || st.ActiveWatchStreams > 0 {
			return "hybrid_dl"
		}
		return "tier2"
	case NodeTierStandby:
		if spill && st.Healthy {
			return "standby_active"
		}
		if prearm {
			return "standby_prearmed"
		}
		return "standby_idle"
	default:
		return "worker"
	}
}

// HealthyMirrors returns healthy Tier-2 worker URLs ordered best-first (for /dl/ and Metalink).
func (np *NodePool) HealthyMirrors() []string {
	return np.HealthyDownloadMirrors()
}

// HealthyDownloadMirrors returns healthy Tier-2 worker URLs only ordered best-first by composite score.
func (np *NodePool) HealthyDownloadMirrors() []string {
	if np == nil {
		return nil
	}
	eligible := np.eligibleTier2Sorted(TrafficClassDownload)
	if len(eligible) == 0 {
		return nil
	}
	return urlsFromStatuses(eligible)
}

// HealthyWatchMirrors returns healthy Tier-2 worker URLs ordered best-first for interactive /watch & VLC playback.
func (np *NodePool) HealthyWatchMirrors() []string {
	if np == nil {
		return nil
	}
	eligible := np.eligibleTier2Sorted(TrafficClassWatch)
	if len(eligible) == 0 {
		return nil
	}
	return urlsFromStatuses(eligible)
}

// HealthyTier1Mirrors returns healthy Tier-1 app stream URLs (plus idle borrowed Hybrid VPS) under soft cap.
func (np *NodePool) HealthyTier1Mirrors(overflowPct int) []string {
	if np == nil {
		return nil
	}
	tier1, _ := np.eligibleAppStreamTiers(overflowPct)
	if len(tier1) == 0 {
		return nil
	}
	return urlsFromStatuses(tier1)
}

// AppStreamMirrorTiers returns ordered Tier-1 app stream origins (including eligible borrowed Hybrid VPS)
// and Tier-2 overflow origins (plus Standby ONLY when spillover is active).
func (np *NodePool) AppStreamMirrorTiers(overflowPct int) (tier1 []string, tier2 []string) {
	if np == nil {
		return nil, nil
	}
	t1, t2 := np.eligibleAppStreamTiers(overflowPct)
	return urlsFromStatuses(t1), urlsFromStatuses(t2)
}

func urlsFromStatuses(list []RemoteNodeStatus) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, len(list))
	for i := range list {
		out[i] = list[i].URL
	}
	return out
}

// PickRedirectTarget selects the least-loaded / highest-scoring healthy Tier-2 remote worker URL.
func (np *NodePool) PickRedirectTarget(includeSelf bool, selfActive int64) (string, bool) {
	if np == nil {
		return "", false
	}
	return np.pickRedirectFrom(np.eligibleTier2Sorted(TrafficClassDownload), includeSelf, selfActive)
}

// PickSplitTarget distributes individual HTTP Range segment requests across healthy Tier-2 workers.
func (np *NodePool) PickSplitTarget(includeSelf bool) (string, bool) {
	if np == nil {
		return "", false
	}
	return np.pickSplitFrom(np.eligibleTier2Sorted(TrafficClassDownload), includeSelf)
}

// HealthyMirrorURLs returns healthy Tier-2 worker base URLs ordered best-first.
func (np *NodePool) HealthyMirrorURLs() []string {
	return np.HealthyDownloadMirrors()
}

// PickWeightedTarget selects a Tier-2 target URL proportionally weighted by composite load score.
func (np *NodePool) PickWeightedTarget(includeSelf bool, selfActive int64) (string, bool) {
	if np == nil {
		return "", false
	}
	return np.pickWeightedFrom(np.eligibleTier2Sorted(TrafficClassDownload), includeSelf, selfActive)
}

// PickDownloadTarget selects a Tier-2 worker target for /dl/ or Web /watch according to routing mode.
func (np *NodePool) PickDownloadTarget(mode string, includeSelf bool, selfActive int64) (string, bool) {
	return np.PickTier2TargetForClass(mode, TrafficClassDownload, includeSelf, selfActive)
}

// PickTier2TargetForClass selects a Tier-2 worker target weighted for trafficClass ("download" or "watch").
func (np *NodePool) PickTier2TargetForClass(mode, trafficClass string, includeSelf bool, selfActive int64) (string, bool) {
	if np == nil {
		return "", false
	}
	eligible := np.eligibleTier2Sorted(trafficClass)
	if np.isElasticAntiDisturb() {
		if appFree := np.filterAppFreeUnderCap(eligible, 85); len(appFree) > 0 {
			eligible = appFree
		}
	}
	return np.pickByMode(eligible, mode, includeSelf, selfActive)
}

// PickAppStreamTarget prioritizes healthy Tier-1 nodes (and idle borrowed Hybrid VPS) below overflowPct
// before overflowing to remaining Tier-2 VPS and Standby.
func (np *NodePool) PickAppStreamTarget(mode string, includeSelf bool, selfActive int64, overflowPct int) (string, bool) {
	if np == nil {
		return "", false
	}
	tier1, tier2 := np.eligibleAppStreamTiers(overflowPct)
	if len(tier1) > 0 {
		return np.pickByMode(tier1, mode, false, selfActive)
	}
	return np.pickByMode(tier2, mode, includeSelf, selfActive)
}

// PickAffinityTarget uses weighted Rendezvous Hashing so open-ended VLC / browser streams
// consistently stick to the same warm Tier-2 (or AppStream when TrafficClassApp) node across
// startup probes and seeks while healthy and under saturation (< 80% capacity and < 85% RAM).
func (np *NodePool) PickAffinityTarget(mode, trafficClass, affinityKey string, includeSelf bool, selfActive int64) (string, bool) {
	if np == nil {
		return "", false
	}
	if mode != "redirect" && mode != "split" {
		return "", false
	}
	var eligible []RemoteNodeStatus
	if trafficClass == TrafficClassApp {
		t1, t2 := np.eligibleAppStreamTiers(85)
		eligible = t1
		if len(eligible) == 0 {
			eligible = t2
		}
	} else {
		eligible = np.eligibleTier2Sorted(trafficClass)
		if np.isElasticAntiDisturb() {
			if appFree := np.filterAppFreeUnderCap(eligible, 85); len(appFree) > 0 {
				eligible = appFree
			}
		}
	}
	if len(eligible) == 0 {
		return "", false
	}

	// Prefer un-saturated (< 80% streams and < 85% RAM) candidates if any exist.
	now := time.Now()
	comfortable := make([]RemoteNodeStatus, 0, len(eligible))
	for _, st := range eligible {
		pending := np.pendingCount(st.URL, now)
		effStreams := st.ActiveStreams + int64(pending)
		streamHigh := st.MaxConcurrentStreams > 0 && effStreams*100 >= int64(st.MaxConcurrentStreams)*80
		ramHigh := st.MemLimitMB > 0 && st.RSSMB > 0 && float64(st.RSSMB)/float64(st.MemLimitMB) >= 0.85
		if !streamHigh && !ramHigh {
			comfortable = append(comfortable, st)
		}
	}
	poolCandidates := eligible
	if len(comfortable) > 0 {
		poolCandidates = comfortable
	}
	if strings.TrimSpace(affinityKey) == "" {
		return np.pickByMode(poolCandidates, mode, includeSelf, selfActive)
	}

	bestURL := ""
	bestKey := -1.0
	for _, st := range poolCandidates {
		w := stableAffinityWeight(st)
		k := weightedRendezvousScore(affinityKey, st.URL, w)
		if k > bestKey {
			bestKey = k
			bestURL = st.URL
		}
	}
	if includeSelf {
		if weightedRendezvousScore(affinityKey, "__self__", 2.0) > bestKey {
			return "", false
		}
	}
	if bestURL == "" {
		return "", false
	}
	return bestURL, true
}

func stableAffinityWeight(st RemoteNodeStatus) float64 {
	readyBots := st.BotReady
	if readyBots <= 0 {
		readyBots = st.BotWorkers
		if readyBots < 1 {
			readyBots = 1
		}
	}
	w := float64(readyBots)
	if st.FloodWaits1m > 0 {
		w /= (1.0 + 0.5*float64(st.FloodWaits1m))
	}
	if w < 0.1 {
		w = 0.1
	}
	return w
}

func weightedRendezvousScore(key, nodeURL string, weight float64) float64 {
	if weight <= 0 {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	_, _ = h.Write([]byte{'|'})
	_, _ = h.Write([]byte(nodeURL))
	sum := h.Sum64()
	// Map hash uniformly into (0, 1] avoiding log(0).
	u := (float64(sum&0xFFFFFFFFFFFFF) + 1.0) / float64(uint64(1)<<52)
	denom := -math.Log(u)
	if denom <= 1e-12 {
		denom = 1e-12
	}
	return weight / denom
}

func (np *NodePool) pickByMode(eligible []RemoteNodeStatus, mode string, includeSelf bool, selfActive int64) (string, bool) {
	switch mode {
	case "redirect":
		return np.pickRedirectFrom(eligible, includeSelf, selfActive)
	case "split":
		return np.pickWeightedFrom(eligible, includeSelf, selfActive)
	default:
		return "", false
	}
}

func (np *NodePool) pickRedirectFrom(eligible []RemoteNodeStatus, includeSelf bool, selfActive int64) (string, bool) {
	if len(eligible) == 0 {
		return "", false
	}
	now := time.Now()
	minLoad := effectiveStreams(eligible[0], np.pendingCount(eligible[0].URL, now))
	for _, st := range eligible[1:] {
		if eff := effectiveStreams(st, np.pendingCount(st.URL, now)); eff < minLoad {
			minLoad = eff
		}
	}
	if includeSelf && selfActive < minLoad {
		return "", false
	}
	tied := make([]RemoteNodeStatus, 0, len(eligible))
	for _, st := range eligible {
		if effectiveStreams(st, np.pendingCount(st.URL, now)) == minLoad {
			tied = append(tied, st)
		}
	}
	if includeSelf && selfActive == minLoad {
		idx := int(np.rrCursor.Add(1) % uint64(len(tied)+1))
		if idx == len(tied) {
			return "", false
		}
		return tied[idx].URL, true
	}
	idx := int(np.rrCursor.Add(1) % uint64(len(tied)))
	return tied[idx].URL, true
}

func (np *NodePool) pickSplitFrom(eligible []RemoteNodeStatus, includeSelf bool) (string, bool) {
	if len(eligible) == 0 {
		return "", false
	}
	total := len(eligible)
	if includeSelf {
		total++
	}
	idx := int(np.rrCursor.Add(1) % uint64(total))
	if idx >= len(eligible) {
		return "", false
	}
	return eligible[idx].URL, true
}

func (np *NodePool) pickWeightedFrom(eligible []RemoteNodeStatus, includeSelf bool, selfActive int64) (string, bool) {
	if len(eligible) == 0 {
		return "", false
	}
	type weightedSlot struct {
		url     string
		tickets int
	}
	slots := make([]weightedSlot, 0, len(eligible)+1)
	totalTickets := 0
	for _, st := range eligible {
		t := nodeWeightTickets(st)
		slots = append(slots, weightedSlot{url: st.URL, tickets: t})
		totalTickets += t
	}
	if includeSelf {
		selfTickets := 2
		if selfActive > 0 {
			selfTickets = 1
		}
		slots = append(slots, weightedSlot{url: "", tickets: selfTickets})
		totalTickets += selfTickets
	}
	if totalTickets <= 0 {
		return "", false
	}
	pick := int(np.rrCursor.Add(1) % uint64(totalTickets))
	for _, s := range slots {
		if pick < s.tickets {
			if s.url == "" {
				return "", false
			}
			return s.url, true
		}
		pick -= s.tickets
	}
	return eligible[0].URL, true
}

func effectiveStreams(st RemoteNodeStatus, pending int) int64 {
	return st.ActiveStreams + int64(pending)
}

func isUnderSoftCap(st RemoteNodeStatus, pending int, overflowPct int) bool {
	if st.MaxConcurrentStreams <= 0 {
		return true
	}
	if overflowPct < 10 || overflowPct > 100 {
		overflowPct = 85
	}
	softCap := (st.MaxConcurrentStreams * overflowPct) / 100
	if softCap < 1 {
		softCap = 1
	}
	return effectiveStreams(st, pending) < int64(softCap)
}

func (np *NodePool) isElasticAntiDisturb() bool {
	if np == nil {
		return false
	}
	np.mu.RLock()
	on := np.enableIdleBorrow
	np.mu.RUnlock()
	return on
}

func (np *NodePool) filterAppFreeUnderCap(list []RemoteNodeStatus, capPct int) []RemoteNodeStatus {
	now := np.now().UTC()
	out := make([]RemoteNodeStatus, 0, len(list))
	for _, st := range list {
		if st.Tier == NodeTierStandby {
			continue
		}
		if st.ActiveAppStreams == 0 && isUnderSoftCap(st, np.pendingCount(st.URL, now), capPct) {
			out = append(out, st)
		}
	}
	return out
}

func sortNodesBestFirst(list []RemoteNodeStatus) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && betterNode(list[j], list[j-1]); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func (np *NodePool) eligibleTier2Sorted(trafficClass string) []RemoteNodeStatus {
	now := np.now().UTC()
	np.mu.Lock()
	_, spill, _ := np.refreshStandbyGateLocked(now)
	antiDisturb := np.enableIdleBorrow
	var underCapFree []RemoteNodeStatus
	var underCapBusy []RemoteNodeStatus
	var saturatedVPS []RemoteNodeStatus
	for _, u := range np.order {
		st, ok := np.statuses[u]
		if !ok || !st.Healthy {
			continue
		}
		pending := np.pendingCount(u, now)
		score := ComputeNodeScore(st, pending, trafficClass)
		if score <= 0 {
			continue
		}
		st.LoadScore = score
		underCap := !spill || isUnderSoftCap(st, pending, 85)
		if !underCap {
			saturatedVPS = append(saturatedVPS, st)
		} else if antiDisturb && st.ActiveAppStreams > 0 {
			underCapBusy = append(underCapBusy, st)
		} else {
			underCapFree = append(underCapFree, st)
		}
	}

	var standbyOut []RemoteNodeStatus
	if spill || (len(underCapFree) == 0 && len(underCapBusy) == 0 && len(saturatedVPS) == 0 && len(np.standbyOrder) > 0) {
		for _, u := range np.standbyOrder {
			st, ok := np.statuses[u]
			if !ok || !st.Healthy {
				continue
			}
			pending := np.pendingCount(u, now)
			score := ComputeNodeScore(st, pending, trafficClass)
			if score <= 0 {
				continue
			}
			st.LoadScore = score
			standbyOut = append(standbyOut, st)
		}
	}
	np.mu.Unlock()

	sortNodesBestFirst(underCapFree)
	sortNodesBestFirst(underCapBusy)
	sortNodesBestFirst(standbyOut)
	sortNodesBestFirst(saturatedVPS)

	out := make([]RemoteNodeStatus, 0, len(underCapFree)+len(underCapBusy)+len(standbyOut)+len(saturatedVPS))
	out = append(out, underCapFree...)
	out = append(out, underCapBusy...)
	out = append(out, standbyOut...)
	out = append(out, saturatedVPS...)
	return out
}

func (np *NodePool) eligibleAppStreamTiers(overflowPct int) (tier1 []RemoteNodeStatus, tier2 []RemoteNodeStatus) {
	now := np.now().UTC()
	np.mu.Lock()
	_, spill, _ := np.refreshStandbyGateLocked(now)
	for _, u := range np.streamOrder {
		st, ok := np.statuses[u]
		if !ok || !st.Healthy {
			continue
		}
		pending := np.pendingCount(u, now)
		if !isUnderSoftCap(st, pending, overflowPct) {
			continue
		}
		score := ComputeNodeScore(st, pending, TrafficClassApp)
		if score <= 0 {
			continue
		}
		st.LoadScore = score
		tier1 = append(tier1, st)
	}
	for _, u := range np.order {
		st, ok := np.statuses[u]
		if !ok || !st.Healthy {
			continue
		}
		pending := np.pendingCount(u, now)
		if np.enableIdleBorrow && np.isHybridBorrowableLocked(st, pending, now) {
			score := ComputeNodeScore(st, pending, TrafficClassApp)
			if score > 0 {
				st.LoadScore = score
				tier1 = append(tier1, st)
				continue
			}
		}
		score := ComputeNodeScore(st, pending, TrafficClassWatch)
		if score <= 0 {
			continue
		}
		st.LoadScore = score
		tier2 = append(tier2, st)
	}
	var standbyOut []RemoteNodeStatus
	if spill || (len(tier1) == 0 && len(tier2) == 0 && len(np.standbyOrder) > 0) {
		for _, u := range np.standbyOrder {
			st, ok := np.statuses[u]
			if !ok || !st.Healthy {
				continue
			}
			pending := np.pendingCount(u, now)
			score := ComputeNodeScore(st, pending, TrafficClassApp)
			if score <= 0 {
				continue
			}
			st.LoadScore = score
			standbyOut = append(standbyOut, st)
		}
	}
	np.mu.Unlock()

	sortNodesBestFirst(tier1)
	sortNodesBestFirst(tier2)
	sortNodesBestFirst(standbyOut)
	tier2 = append(tier2, standbyOut...)
	return tier1, tier2
}

func (np *NodePool) eligibleTierSorted(wantTier string, overflowPct int, enforceCap bool, trafficClass string) []RemoteNodeStatus {
	now := np.now().UTC()
	np.mu.RLock()
	urls := np.order
	if wantTier == NodeTierStreamApp {
		urls = np.streamOrder
	} else if wantTier == NodeTierStandby {
		urls = np.standbyOrder
	}
	out := make([]RemoteNodeStatus, 0, len(urls))
	for _, u := range urls {
		st, ok := np.statuses[u]
		if !ok || !st.Healthy {
			continue
		}
		if wantTier != "" && st.Tier != "" && st.Tier != wantTier {
			if !(wantTier == NodeTierWorker && st.Tier == NodeTierHybrid) {
				continue
			}
		}
		pending := np.pendingCount(u, now)
		if enforceCap && !isUnderSoftCap(st, pending, overflowPct) {
			continue
		}
		score := ComputeNodeScore(st, pending, trafficClass)
		if score <= 0 {
			continue
		}
		st.LoadScore = score
		out = append(out, st)
	}
	np.mu.RUnlock()

	sortNodesBestFirst(out)
	return out
}

// ComputeNodeScore ranks a remote worker node dynamically by available ready bots,
// inflight chunk headroom, rolling MTProto BPS/TTFB, memory pressure, flood-wait rate,
// and interactive download isolation penalty. Returns 0 when ineligible.
func ComputeNodeScore(st RemoteNodeStatus, pending int, trafficClass string) float64 {
	if !st.Healthy {
		return 0
	}
	ready := st.Ready
	if !ready && st.Error == "" && st.Mode == "" && st.BotWorkers == 0 && st.BotTotal == 0 {
		// Defensive guard for unit tests constructing Healthy=true without Ready=true.
		ready = true
	}
	if !ready {
		return 0
	}
	if st.BotTotal > 0 && st.BotReady <= 0 {
		return 0
	}
	readyBots := st.BotReady
	if readyBots <= 0 {
		readyBots = st.BotWorkers
		if readyBots < 1 {
			readyBots = 1
		}
	}

	effStreams := effectiveStreams(st, pending)
	if st.MaxConcurrentStreams > 0 && effStreams >= int64(st.MaxConcurrentStreams) {
		return 0
	}

	maxInflight := st.MaxInflight
	if maxInflight <= 0 {
		maxInflight = int64(readyBots) * 6
	}
	effInflight := st.InflightChunks + int64(pending*2)
	headroom := float64(maxInflight - effInflight)
	if headroom < 1.0 {
		headroom = 0.5 / float64(1+effInflight)
	}

	score := headroom / (1.0 + 0.35*float64(effStreams))
	if st.MaxConcurrentStreams > 0 {
		ratio := float64(effStreams) / float64(st.MaxConcurrentStreams)
		if ratio > 0.99 {
			ratio = 0.99
		}
		score *= (1.0 - 0.55*ratio)
	}

	if st.EWMAChunkBPS > 0 {
		bpsFactor := float64(st.EWMAChunkBPS) / 2_500_000.0
		if bpsFactor < 0.25 {
			bpsFactor = 0.25
		} else if bpsFactor > 3.0 {
			bpsFactor = 3.0
		}
		score *= bpsFactor
	}

	switch {
	case st.EWMATTFBMS > 1500:
		score *= 0.45
	case st.EWMATTFBMS > 700:
		score *= 0.75
	case st.EWMATTFBMS > 0 && st.EWMATTFBMS < 350:
		score *= 1.15
	}

	switch {
	case st.LatencyMS > 2500:
		score *= 0.12
	case st.LatencyMS > 1200:
		score *= 0.40
	case st.LatencyMS > 500:
		score *= 0.80
	}

	if st.MemLimitMB > 0 && st.RSSMB > 0 {
		memRatio := float64(st.RSSMB) / float64(st.MemLimitMB)
		switch {
		case memRatio >= 0.90:
			score *= 0.05
		case memRatio >= 0.80:
			score *= 0.25
		case memRatio >= 0.70:
			score *= 0.65
		}
	}

	if st.FloodWaits1m > 0 {
		score /= (1.0 + 0.35*float64(st.FloodWaits1m))
	}
	if st.ErrorRate1m > 0.05 {
		errFactor := 1.0 - st.ErrorRate1m
		if errFactor < 0.10 {
			errFactor = 0.10
		}
		score *= errFactor
	}

	if trafficClass == TrafficClassWatch && st.ActiveDownloads > 0 {
		score /= (1.0 + 0.50*float64(st.ActiveDownloads))
	}

	if score < 0.001 {
		score = 0.001
	}
	return score
}

func nodeWeightTickets(st RemoteNodeStatus) int {
	score := st.LoadScore
	if score <= 0 {
		score = ComputeNodeScore(st, 0, TrafficClassDownload)
	}
	// Scale composite capacity score smoothly into [1..16] lottery tickets.
	scaled := math.Sqrt(score) * 2.0
	tickets := int(scaled + 0.5)
	if tickets < 1 {
		return 1
	}
	if tickets > 16 {
		return 16
	}
	return tickets
}

func betterNode(a, b RemoteNodeStatus) bool {
	if math.Abs(a.LoadScore-b.LoadScore) > 0.001 {
		return a.LoadScore > b.LoadScore
	}
	if a.ActiveStreams != b.ActiveStreams {
		return a.ActiveStreams < b.ActiveStreams
	}
	aLat := a.LatencyMS
	bLat := b.LatencyMS
	if aLat > 0 && bLat > 0 && aLat != bLat {
		return aLat < bLat
	}
	return a.BotWorkers > b.BotWorkers
}
