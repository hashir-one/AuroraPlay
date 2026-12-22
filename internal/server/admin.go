package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	"tg-dirl/internal/db"
	"tg-dirl/internal/state"
	tginternal "tg-dirl/internal/tg"
	"tg-dirl/internal/version"
	"tg-dirl/internal/web"
)

const (
	adminCookieName   = "tgdirl_admin_session"
	adminSessionTTL   = 24 * time.Hour
	maxLoginFailures  = 10
	loginFailureReset = 5 * time.Minute
)

// AdminPool exposes worker diagnostics and cooldown controls to the Admin Panel.
type AdminPool interface {
	Snapshots() []tginternal.WorkerSnapshot
	PingWorkers(ctx context.Context) []tginternal.WorkerPing
	ClearWorkerCooldown(id string) bool
}

// CacheController exposes chunk cache telemetry and runtime resizing.
type CacheController interface {
	CacheStats() (entries int, capacityMB int, hits, misses int64)
	ResizeCache(maxMB int)
}

type loginAttempt struct {
	fails   int
	resetAt time.Time
}

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]loginAttempt
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: make(map[string]loginAttempt)}
}

func (l *loginLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.attempts[ip]
	if !ok || now.After(a.resetAt) {
		return true
	}
	return a.fails < maxLoginFailures
}

func (l *loginLimiter) record(ip string, success bool, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if success {
		delete(l.attempts, ip)
		return
	}
	a, ok := l.attempts[ip]
	if !ok || now.After(a.resetAt) {
		l.attempts[ip] = loginAttempt{fails: 1, resetAt: now.Add(loginFailureReset)}
		return
	}
	a.fails++
	l.attempts[ip] = a
}

// AttachAdmin wires live telemetry, worker management, remote nodes, and cache controls onto Server.
func (s *Server) AttachAdmin(st *state.Store, pool AdminPool, cacheCtrl CacheController, nodes ...*state.NodePool) {
	s.state = st
	s.adminPool = pool
	s.cacheCtrl = cacheCtrl
	if len(nodes) > 0 && nodes[0] != nil {
		s.nodes = nodes[0]
	}
}

// AttachKeepAlive attaches the background keep-alive pinger to Admin endpoints.
func (s *Server) AttachKeepAlive(ka *state.KeepAlivePinger) {
	s.keepAlive = ka
}

func (s *Server) hasValidAdminCookie(r *http.Request) (string, bool) {
	c, err := r.Cookie(adminCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return "", false
	}
	sub, err := s.signer.VerifyAdminSession(c.Value)
	if err != nil || strings.TrimSpace(sub) == "" {
		return "", false
	}
	return sub, true
}

func (s *Server) consumeSSONonce(nonce string, exp time.Time) bool {
	if nonce == "" {
		return false
	}
	now := time.Now()
	s.ssoMu.Lock()
	defer s.ssoMu.Unlock()
	if s.ssoUsed == nil {
		s.ssoUsed = make(map[string]time.Time)
	}
	for k, e := range s.ssoUsed {
		if now.After(e.Add(time.Minute)) {
			delete(s.ssoUsed, k)
		}
	}
	if _, alreadyUsed := s.ssoUsed[nonce]; alreadyUsed {
		return false
	}
	if exp.IsZero() {
		exp = now.Add(10 * time.Minute)
	}
	s.ssoUsed[nonce] = exp
	return true
}

func isPrefetchRequest(r *http.Request) bool {
	if r.Method == http.MethodHead || isPreviewCrawler(r.UserAgent()) {
		return true
	}
	if strings.EqualFold(r.Header.Get("Purpose"), "prefetch") ||
		strings.Contains(strings.ToLower(r.Header.Get("Sec-Purpose")), "prefetch") {
		return true
	}
	return false
}

func (s *Server) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	pageSlug, ok := web.ResolveAdminPageSlug(r.URL.Path)
	if !ok {
		s.writeClientOrHumorError(w, r, "Not found", http.StatusNotFound, web.HumorAdminTrap)
		return
	}
	if s.cfg.IsAdminStealth() {
		if _, ok := s.hasValidAdminCookie(r); !ok {
			s.writeClientOrHumorError(w, r, "Not found", http.StatusNotFound, web.HumorAdminTrap)
			return
		}
	}
	if s.cfg.IsWorkerMode() && !web.IsWorkerAdminPage(pageSlug) {
		base := strings.TrimRight(strings.TrimSpace(s.cfg.GetAdminPath()), "/")
		if base == "" {
			base = "/ops"
		}
		http.Redirect(w, r, base+"/overview", http.StatusFound)
		return
	}
	nodeMode := "full"
	if s.cfg.IsWorkerMode() {
		nodeMode = "worker"
	}
	pageBytes := web.AdminHTMLPageWithMode(pageSlug, s.cfg.GetAdminPath(), s.cfg.GetBrandName(), nodeMode)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pageBytes)
}

func (s *Server) handleDynamicAdminSSO(w http.ResponseWriter, r *http.Request) {
	if isPrefetchRequest(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	tok := strings.TrimSpace(r.PathValue("token"))
	sub, nonce, exp, err := s.signer.VerifyAdminSSO(tok)
	if err != nil || (!strings.HasPrefix(sub, "owner:") && !strings.HasPrefix(sub, "cli:")) {
		s.writeClientOrHumorError(w, r, "Invalid or expired dynamic SSO link. Run /admin in Telegram or aurora-admin on the VPS.", http.StatusForbidden, web.HumorSSOFailed)
		return
	}
	if !s.consumeSSONonce(nonce, exp) {
		s.writeClientOrHumorError(w, r, "This dynamic SSO link has already been used. Generate a new link via /admin or aurora-admin.", http.StatusForbidden, web.HumorSSOFailed)
		return
	}

	sessTok, err := s.signer.SignAdminSession(sub, adminSessionTTL)
	if err != nil {
		http.Error(w, "Failed to issue admin session", http.StatusInternalServerError)
		return
	}
	s.setAdminCookieAt(w, r, s.cfg.GetAdminPath(), sessTok, int(adminSessionTTL.Seconds()))
	http.Redirect(w, r, s.adminRedirectTarget(r.URL.Query().Get("next")), http.StatusFound)
}

func (s *Server) adminRedirectTarget(rawNext string) string {
	base := s.cfg.GetAdminPath()
	if slug, ok := web.ResolveAdminPageSlug(rawNext); ok && slug != "" && slug != "overview" {
		return base + "/" + slug
	}
	return base
}

func (s *Server) handleAdminSSO(w http.ResponseWriter, r *http.Request) {
	if isPrefetchRequest(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	tok := strings.TrimSpace(r.URL.Query().Get("token"))
	var sub string
	if ssoSub, nonce, exp, ssoErr := s.signer.VerifyAdminSSO(tok); ssoErr == nil {
		if !strings.HasPrefix(ssoSub, "owner:") && !strings.HasPrefix(ssoSub, "cli:") {
			s.writeClientOrHumorError(w, r, "Invalid SSO subject.", http.StatusForbidden, web.HumorSSOFailed)
			return
		}
		if !s.consumeSSONonce(nonce, exp) {
			s.writeClientOrHumorError(w, r, "This dynamic SSO link has already been used. Generate a new link.", http.StatusForbidden, web.HumorSSOFailed)
			return
		}
		sub = ssoSub
	} else {
		sessSub, err := s.signer.VerifyAdminSession(tok)
		if err != nil || (!strings.HasPrefix(sessSub, "owner:") && !strings.HasPrefix(sessSub, "cli:")) {
			s.writeClientOrHumorError(w, r, "Invalid or expired admin login link. Run /admin in Telegram or aurora-admin on the VPS.", http.StatusForbidden, web.HumorSSOFailed)
			return
		}
		sub = sessSub
	}

	sessTok, err := s.signer.SignAdminSession(sub, adminSessionTTL)
	if err != nil {
		http.Error(w, "Failed to issue admin session", http.StatusInternalServerError)
		return
	}
	s.setAdminCookieAt(w, r, s.cfg.GetAdminPath(), sessTok, int(adminSessionTTL.Seconds()))
	http.Redirect(w, r, s.adminRedirectTarget(r.URL.Query().Get("next")), http.StatusFound)
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsAdminStealth() {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	ip := extractClientIP(r)
	now := time.Now()
	if !s.loginLim.allow(ip, now) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many failed login attempts. Try again in 5 minutes."})
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}

	if !s.cfg.VerifyAdminCredentials(req.Username, req.Password) {
		s.loginLim.record(ip, false, now)
		s.log.Warn("Admin login failed", zap.String("ip", ip), zap.String("username", req.Username))
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Invalid username or password"})
		return
	}

	s.loginLim.record(ip, true, now)
	tok, err := s.signer.SignAdminSession("admin:"+strings.TrimSpace(req.Username), adminSessionTTL)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Session signing failed"})
		return
	}
	s.setAdminCookie(w, r, tok, int(adminSessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	s.setAdminCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(adminCookieName)
		if err != nil || c.Value == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}
		if _, err := s.signer.VerifyAdminSession(c.Value); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "session expired"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func (s *Server) setAdminCookie(w http.ResponseWriter, r *http.Request, val string, maxAge int) {
	s.setAdminCookieAt(w, r, s.cfg.GetAdminPath(), val, maxAge)
}

func (s *Server) setAdminCookieAt(w http.ResponseWriter, r *http.Request, cookiePath, val string, maxAge int) {
	if strings.TrimSpace(cookiePath) == "" {
		cookiePath = config.DefaultAdminPath
	}
	isHTTPS := r.TLS != nil ||
		strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") ||
		strings.HasPrefix(s.cfg.GetBaseURL(), "https://")
	http.SetCookie(w, &http.Cookie{
		Name:     adminCookieName,
		Value:    val,
		Path:     cookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	s.ipMu.Lock()
	type ipCount struct {
		IP    string `json:"ip"`
		Count int    `json:"count"`
	}
	activeIPs := make([]ipCount, 0, len(s.ipStreams))
	for ip, cnt := range s.ipStreams {
		if cnt > 0 {
			activeIPs = append(activeIPs, ipCount{IP: ip, Count: cnt})
		}
	}
	s.ipMu.Unlock()
	sort.Slice(activeIPs, func(i, j int) bool { return activeIPs[i].Count > activeIPs[j].Count })

	var workers []tginternal.WorkerSnapshot
	if s.adminPool != nil {
		workers = s.adminPool.Snapshots()
	}

	var bwSeries []state.BandwidthPoint
	var liveBPS float64
	if s.state != nil && s.state.Bandwidth != nil {
		bwSeries, liveBPS = s.state.Bandwidth.Series(60)
	}

	entries, capMB, hits, misses, chunkBytes, subHits, subMisses, hitPct, subHitPct := s.collectCacheMetrics()
	var remoteNodes []state.RemoteNodeStatus
	if s.nodes != nil {
		remoteNodes = s.nodes.Statuses()
	} else {
		remoteNodes = []state.RemoteNodeStatus{}
	}
	var kaSnap state.KeepAliveSnapshot
	if s.keepAlive != nil {
		kaSnap = s.keepAlive.Snapshot()
	} else {
		kaEnabled, kaInterval, _, _ := s.cfg.GetKeepAliveConfig()
		kaSnap = state.KeepAliveSnapshot{
			Enabled:     kaEnabled,
			IntervalSec: kaInterval,
			Targets:     s.cfg.GetKeepAliveTargets(),
			Statuses:    []state.KeepAliveStatus{},
		}
	}
	dbConnected := false
	if s.state != nil && s.state.HasDatabase() {
		dbConnected = s.state.DatabaseHealthy(r.Context())
	}
	rssMB, memLimitMB := state.ReadProcessMemoryMB()
	tt := s.collectTransferTelemetry()
	sys := state.CollectSystemMetrics()
	diskPath := s.cfg.DataDir
	if diskPath == "" {
		diskPath = "/"
	}
	diskTot, diskFree, diskUsedPct, diskOK := diskSpaceStats(diskPath)
	tlsDays := s.cachedTLSDaysLeft()
	lu := s.collectAggregatedLiveUsers(60)
	rangeParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("range")))
	if rangeParam == "" {
		rangeParam = "5m"
	}
	var historyPts []state.MetricPoint
	if s.history != nil {
		historyPts = s.history.Slice(rangeParam)
	}
	alerts := make([]map[string]any, 0, 8)
	if s.cfg.IsMaintenanceMode() {
		alerts = append(alerts, map[string]any{"sev": "warn", "node": s.cfg.NodeKey(), "title": "Maintenance mode active", "detail": "Public playback paused; owners only."})
	}
	if s.cfg.DatabaseURL != "" && !dbConnected {
		alerts = append(alerts, map[string]any{"sev": "err", "node": s.cfg.NodeKey(), "title": "PostgreSQL offline", "detail": "Health ping failed."})
	}
	if tt.FloodWaits1m > 0 {
		alerts = append(alerts, map[string]any{"sev": "warn", "node": s.cfg.NodeKey(), "title": fmt.Sprintf("FLOOD_WAIT active (%d/min)", tt.FloodWaits1m), "detail": "Automatic bot rotation engaged."})
	}
	if diskOK && diskUsedPct >= 90.0 {
		alerts = append(alerts, map[string]any{"sev": "err", "node": s.cfg.NodeKey(), "title": fmt.Sprintf("Low disk on %s (%.1f%% used)", s.cfg.NodeKey(), diskUsedPct), "detail": "Free space below 10%."})
	}
	for _, rn := range remoteNodes {
		if !rn.Healthy && !rn.Standby && rn.Error != "" {
			alerts = append(alerts, map[string]any{"sev": "err", "node": rn.NodeID, "title": rn.NodeID + " offline", "detail": rn.Error})
		} else if rn.DiskUsedPct >= 88.0 {
			alerts = append(alerts, map[string]any{"sev": "warn", "node": rn.NodeID, "title": fmt.Sprintf("%s disk %.1f%% used", rn.NodeID, rn.DiskUsedPct), "detail": "Below 12% free headroom."})
		} else if rn.ClockSkewMS > 5000 || rn.ClockSkewMS < -5000 {
			alerts = append(alerts, map[string]any{"sev": "warn", "node": rn.NodeID, "title": fmt.Sprintf("%s clock skew %dms", rn.NodeID, rn.ClockSkewMS), "detail": "HMAC signatures reject >60s drift."})
		}
	}
	smtpSnap := s.cfg.SnapshotRuntime().SMTP

	buildInfo := version.Current()
	writeJSON(w, http.StatusOK, map[string]any{
		"ready":                  s.isReady(),
		"uptime_sec":             int64(time.Since(s.startedAt).Seconds()),
		"brand_name":             s.cfg.GetBrandName(),
		"bot_mode":               map[bool]string{true: "worker", false: "full"}[s.cfg.IsWorkerMode()],
		"version":                buildInfo.Version,
		"commit":                 buildInfo.Commit,
		"version_label":          buildInfo.Label,
		"build_time":             buildInfo.BuildTime,
		"worker_routing_mode":    s.cfg.GetWorkerRoutingMode(),
		"maintenance_mode":       s.cfg.IsMaintenanceMode(),
		"max_concurrent_streams": s.cfg.GetMaxConcurrentStreams(),
		"max_streams_per_ip":     s.cfg.GetMaxStreamsPerIP(),
		"party_active_rooms":     s.party.activeCount(),
		"tls_days_left":          tlsDays,
		"range":                  rangeParam,
		"history":                historyPts,
		"live_users":             lu,
		"alerts":                 alerts,
		"smtp": map[string]any{
			"enabled":             smtpSnap.Enabled,
			"preset":              smtpSnap.Preset,
			"host":                smtpSnap.Host,
			"password_configured": smtpSnap.PasswordConfigured,
			"signup_mail":         smtpSnap.Rules.UserSignup,
		},
		"transfer_telemetry": map[string]any{
			"ewma_chunk_bps":  tt.EWMAChunkBPS,
			"ewma_ttfb_ms":    tt.EWMATTFBMS,
			"flood_waits_1m":  tt.FloodWaits1m,
			"error_rate_1m":   tt.ErrorRate1m,
			"inflight_chunks": tt.InflightChunks,
		},
		"disk": map[string]any{
			"ok":          diskOK,
			"total_bytes": diskTot,
			"free_bytes":  diskFree,
			"used_pct":    diskUsedPct,
		},
		"sys": sys,
		"database": map[string]any{
			"configured": s.cfg.DatabaseURL != "",
			"connected":  dbConnected,
			"mode":       s.cfg.GetBootSummary().DatabaseMode,
		},
		"stats": map[string]any{
			"active_streams":       s.activeStreams.Load(),
			"active_app_streams":   s.activeAppStreams.Load(),
			"active_watch_streams": s.activeWatchStreams.Load(),
			"active_downloads":     s.activeDownloads.Load(),
			"bytes_served":         s.bytesServed.Load(),
			"total_requests":       s.totalRequests.Load(),
		},
		"live_bps":         liveBPS,
		"bandwidth_series": bwSeries,
		"workers":          workers,
		"remote_workers":   remoteNodes,
		"bot_pool": func() any {
			if s.botCtrl == nil {
				return nil
			}
			return s.botCtrl.Summary(r.Context())
		}(),
		"keepalive":  kaSnap,
		"active_ips": activeIPs,
		"cache": map[string]any{
			"entries":         entries,
			"capacity_mb":     capMB,
			"hits":            hits,
			"misses":          misses,
			"chunk_bytes":     chunkBytes,
			"hit_rate_pct":    hitPct,
			"sub_hits":        subHits,
			"sub_misses":      subMisses,
			"subcache_hit_pct": subHitPct,
		},
		"runtime": map[string]any{
			"heap_alloc":   ms.HeapAlloc,
			"sys":          ms.Sys,
			"rss_mb":       rssMB,
			"mem_limit_mb": memLimitMB,
			"goroutines":   runtime.NumGoroutine(),
			"num_cpu":      runtime.NumCPU(),
			"gomaxprocs":   runtime.GOMAXPROCS(0),
		},
	})
}

func (s *Server) handleAdminGetSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version_label": version.Current().Label,
		"runtime":       s.cfg.SnapshotRuntime(),
		"boot":          s.cfg.GetBootSummary(),
		"env_export":    s.cfg.RenderEnvExport(),
	})
}

func (s *Server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var patch config.RuntimePatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&patch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON payload"})
		return
	}

	prevAdminPath := s.cfg.GetAdminPath()
	curSub, _ := s.hasValidAdminCookie(r)
	if curSub == "" {
		curSub = "owner:panel"
	}

	updated, err := s.cfg.ApplyRuntimePatch(patch)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if updated.AdminPath != prevAdminPath {
		if sessTok, sErr := s.signer.SignAdminSession(curSub, adminSessionTTL); sErr == nil {
			s.setAdminCookieAt(w, r, prevAdminPath, "", -1)
			s.setAdminCookieAt(w, r, updated.AdminPath, sessTok, int(adminSessionTTL.Seconds()))
		}
	}
	s.syncRuntimeDeps(updated, true)
	s.log.Info("Runtime settings updated via Admin Panel",
		zap.Int("prefetch", updated.StreamPrefetchChunks),
		zap.Bool("maintenance", updated.MaintenanceMode),
		zap.Bool("keepalive", updated.KeepAliveEnabled),
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"runtime":    updated,
		"boot":       s.cfg.GetBootSummary(),
		"env_export": s.cfg.RenderEnvExport(),
	})
}

func (s *Server) handleAdminResetSettings(w http.ResponseWriter, _ *http.Request) {
	updated, err := s.cfg.ResetToEnvDefaults()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.syncRuntimeDeps(updated, false)
	s.log.Info("Runtime settings reset to env defaults via Admin Panel")
	writeJSON(w, http.StatusOK, map[string]any{
		"runtime":    updated,
		"boot":       s.cfg.GetBootSummary(),
		"env_export": s.cfg.RenderEnvExport(),
	})
}

func (s *Server) handleAdminPingWorkers(w http.ResponseWriter, r *http.Request) {
	if s.adminPool == nil {
		writeJSON(w, http.StatusOK, map[string]any{"results": []any{}})
		return
	}
	res := s.adminPool.PingWorkers(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}

func (s *Server) syncRuntimeDeps(updated config.RuntimeSettings, immediate bool) {
	if s.cacheCtrl != nil {
		s.cacheCtrl.ResizeCache(updated.ChunkCacheMB)
	}
	if s.nodes != nil {
		borrowIdle, dlQuiet, _, prearmPct, spillPct := s.cfg.GetElasticPolicy()
		s.nodes.ConfigureElasticPolicy(borrowIdle, dlQuiet, prearmPct, spillPct)
		s.nodes.SetElasticNodes(
			s.cfg.GetStreamWorkerNodes(),
			s.cfg.GetEffectiveHybridWorkerNodes(),
			s.cfg.GetStandbyWorkerNodes(),
		)
		if immediate {
			go func() {
				pCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				s.nodes.ProbeAll(pCtx)
			}()
		}
	}
	if s.botCtrl != nil {
		s.botCtrl.Notify()
	}
	if rc, ok := s.provisioner.(interface{ SetGitHubRepo(string) }); ok {
		rc.SetGitHubRepo(updated.GitHubRepo)
	}
	if immediate && updated.TMDBAPIKey != "" && s.catalog != nil {
		if wake, ok := s.catalog.(interface{ TriggerTMDBEnricher() }); ok {
			wake.TriggerTMDBEnricher()
		}
	}
	if s.iptv != nil {
		s.iptv.WakeScheduler()
	}
	if s.keepAlive != nil {
		s.keepAlive.Configure(updated.KeepAliveEnabled, updated.KeepAliveIntervalSec, s.cfg.GetKeepAliveTargets())
		if immediate && updated.KeepAliveEnabled {
			go func() {
				kCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				s.keepAlive.PingNow(kCtx)
			}()
		}
	}
	if immediate {
		s.syncAutoUpdateHostEnvAndTimer(updated)
	}
}

func (s *Server) syncAutoUpdateHostEnvAndTimer(updated config.RuntimeSettings) {
	if s == nil || s.cfg == nil || s.cfg.IsWorkerMode() {
		return
	}
	envPath := strings.TrimSpace(s.cfg.EnvFilePath)
	if envPath == "" && runtime.GOOS != "windows" {
		if _, err := os.Stat("/etc/tg-dirl/tg-dirl.env"); err == nil {
			envPath = "/etc/tg-dirl/tg-dirl.env"
		}
	}
	if envPath != "" {
		_ = upsertEnvFileKeys(envPath, map[string]string{
			"AUTO_UPDATE_ENABLED": strconv.FormatBool(updated.AutoUpdateEnabled),
			"AUTO_UPDATE_FLEET":   strconv.FormatBool(updated.AutoUpdateFleet),
		})
	}
	syncFn := s.cdTimerSyncFn
	if syncFn == nil {
		syncFn = applySystemdAutoUpdateTimer
	}
	go func(enabled bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		syncFn(ctx, enabled)
	}(updated.AutoUpdateEnabled)
}

func upsertEnvFileKeys(path string, updates map[string]string) error {
	if path == "" || len(updates) == 0 {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	applied := make(map[string]bool, len(updates))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(strings.TrimPrefix(trimmed[:eq], "export "))
		if val, ok := updates[k]; ok {
			lines[i] = k + "=" + val
			applied[k] = true
		}
	}
	missing := make([]string, 0, len(updates))
	for k := range updates {
		if !applied[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	for _, k := range missing {
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines[len(lines)-1] = k + "=" + updates[k]
			lines = append(lines, "")
		} else {
			lines = append(lines, k+"="+updates[k])
		}
	}
	out := strings.Join(lines, "\n")
	dir := filepath.Dir(path)
	tmp, tErr := os.CreateTemp(dir, ".env-sync-*")
	if tErr != nil {
		return tErr
	}
	tmpName := tmp.Name()
	if _, wErr := tmp.WriteString(out); wErr != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return wErr
	}
	if cErr := tmp.Close(); cErr != nil {
		_ = os.Remove(tmpName)
		return cErr
	}
	if st, sErr := os.Stat(path); sErr == nil {
		_ = os.Chmod(tmpName, st.Mode().Perm())
	}
	if rErr := os.Rename(tmpName, path); rErr != nil {
		_ = os.Remove(tmpName)
		return rErr
	}
	return nil
}

func applySystemdAutoUpdateTimer(ctx context.Context, enabled bool) {
	if runtime.GOOS == "windows" {
		return
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return
	}
	if out, err := exec.CommandContext(ctx, "systemctl", "list-unit-files", "aurora-autoupdate.timer").Output(); err != nil || !strings.Contains(string(out), "aurora-autoupdate.timer") {
		return
	}
	if enabled {
		_ = exec.CommandContext(ctx, "systemctl", "enable", "--now", "aurora-autoupdate.timer").Run()
	} else {
		_ = exec.CommandContext(ctx, "systemctl", "disable", "--now", "aurora-autoupdate.timer").Run()
	}
}

func (s *Server) handleAdminProbeRemoteWorkers(w http.ResponseWriter, r *http.Request) {
	buildInfo := version.Current()
	if s.nodes == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"version":        buildInfo.Version,
			"commit":         buildInfo.Commit,
			"version_label":  buildInfo.Label,
			"remote_workers": []any{},
		})
		return
	}
	res := s.nodes.ProbeAll(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"version":        buildInfo.Version,
		"commit":         buildInfo.Commit,
		"version_label":  buildInfo.Label,
		"remote_workers": res,
	})
}

func (s *Server) handleAdminPingKeepAlive(w http.ResponseWriter, r *http.Request) {
	if s.keepAlive == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"keepalive": state.KeepAliveSnapshot{Statuses: []state.KeepAliveStatus{}},
		})
		return
	}
	enabled, intervalSec, _, _ := s.cfg.GetKeepAliveConfig()
	s.keepAlive.Configure(enabled, intervalSec, s.cfg.GetKeepAliveTargets())
	s.keepAlive.PingNow(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"keepalive": s.keepAlive.Snapshot()})
}

func (s *Server) handleAdminRemoteWorkerSSO(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimRight(strings.TrimSpace(r.URL.Query().Get("url")), "/")
	if target == "" {
		http.Error(w, "Missing url parameter", http.StatusBadRequest)
		return
	}
	allowed := false
	for _, configured := range append(
		append(s.cfg.GetEffectiveHybridWorkerNodes(), s.cfg.GetStreamWorkerNodes()...),
		s.cfg.GetStandbyWorkerNodes()...,
	) {
		if strings.EqualFold(configured, target) {
			allowed = true
			break
		}
	}
	if !allowed {
		http.Error(w, "Target URL is not in configured cluster nodes", http.StatusForbidden)
		return
	}

	tok, err := s.signer.SignAdminSSO("owner:panel", 5*time.Minute)
	if err != nil {
		http.Error(w, "Failed to sign SSO token", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, target+"/sso/"+url.PathEscape(tok), http.StatusFound)
}

func (s *Server) handleAdminClearCooldown(w http.ResponseWriter, r *http.Request) {
	if s.adminPool == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "pool unavailable"})
		return
	}
	id := r.PathValue("id")
	if !s.adminPool.ClearWorkerCooldown(id) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "worker not found"})
		return
	}
	s.log.Info("Worker cooldown cleared via Admin Panel", zap.String("worker", id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminListFiles(w http.ResponseWriter, _ *http.Request) {
	var files []state.RecentFile
	if s.state != nil {
		files = s.state.ListFiles()
	}
	if files == nil {
		files = []state.RecentFile{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleAdminDeleteFile(w http.ResponseWriter, r *http.Request) {
	msgID, err := strconv.Atoi(r.PathValue("msgID"))
	if err != nil || msgID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid msgID"})
		return
	}
	if s.state != nil && s.state.DeleteFile(msgID) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"error": "file not found"})
}

func (s *Server) handleAdminLogs(w http.ResponseWriter, r *http.Request) {
	level := strings.TrimSpace(r.URL.Query().Get("level"))
	var entries []state.LogEntry
	if s.state != nil && s.state.Logs != nil {
		entries = s.state.Logs.Entries(level, 250)
	}
	if entries == nil {
		entries = []state.LogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) handleAdminCatalogSync(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Catalog indexing requires full mode with PostgreSQL"})
		return
	}
	full := r.URL.Query().Get("full") != "0"
	sum, err := s.catalog.SyncChannelHistory(r.Context(), full)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.invalidateCatalogCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": sum})
}

func (s *Server) handleAdminListCatalogSources(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusOK, map[string]any{"sources": []any{}, "tmdb_pending": 0})
		return
	}
	sources, pending, err := s.catalog.ListSourceChannels(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources, "tmdb_pending": pending})
}

func (s *Server) handleAdminAddCatalogSource(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Catalog indexing requires full mode with PostgreSQL"})
		return
	}
	var req struct {
		Channel string `json:"channel"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	if strings.TrimSpace(req.Channel) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "channel ID or @username is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	src, err := s.catalog.AddSourceChannel(ctx, req.Channel)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "source": src})
}

func (s *Server) handleAdminSyncCatalogSource(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Catalog unavailable"})
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid source id"})
		return
	}
	if err := s.catalog.StartSourceSync(id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminPauseCatalogSource(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Catalog unavailable"})
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid source id"})
		return
	}
	if err := s.catalog.PauseSourceSync(id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteCatalogSource(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Catalog unavailable"})
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid source id"})
		return
	}
	if err := s.catalog.RemoveSourceChannel(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminListAppUsers(w http.ResponseWriter, r *http.Request) {
	if s.appDB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"users": []any{}})
		return
	}
	users, err := s.appDB.ListAppUsers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if users == nil {
		users = []db.AppUserRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleAdminToggleAppUser(w http.ResponseWriter, r *http.Request) {
	if s.appDB == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "PostgreSQL required"})
		return
	}
	uname := strings.TrimSpace(r.PathValue("username"))
	var req struct {
		Disabled bool `json:"disabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	updated, err := s.appDB.SetAppUserDisabled(r.Context(), uname, req.Disabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if !updated {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "user not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil && !errors.Is(err, context.Canceled) {
		return
	}
}
