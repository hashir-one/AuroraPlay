package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tg-dirl/internal/notify"
	"tg-dirl/internal/state"
)

func (s *Server) resolvedNotifyConfig() notify.Config {
	res := s.cfg.GetResolvedSMTP()
	snap := res.Snapshot
	adminURL := strings.TrimRight(s.cfg.GetBaseURL(), "/") + s.cfg.GetAdminPath()
	return notify.Config{
		Enabled:       snap.Enabled,
		Preset:        snap.Preset,
		Host:          snap.Host,
		Port:          snap.Port,
		TLSMode:       snap.TLSMode,
		Username:      snap.Username,
		Password:      res.Password,
		FromName:      snap.FromName,
		FromEmail:     snap.FromEmail,
		Recipients:    notify.ParseRecipients(snap.Recipients),
		SubjectPrefix: snap.SubjectPrefix,
		CooldownMin:   snap.CooldownMin,
		BrandName:     s.cfg.GetBrandName(),
		AdminURL:      adminURL,
	}
}

func (s *Server) ensureMailer() *notify.Mailer {
	if s.mailer == nil {
		s.mailer = notify.NewMailer(s.resolvedNotifyConfig)
	}
	return s.mailer
}

func (s *Server) collectCacheMetrics() (entries, capMB int, hits, misses, chunkBytes, subHits, subMisses int64, hitPct, subHitPct float64) {
	type cacheStatProvider interface {
		CacheStats() (entries int, capacityMB int, hits, misses int64)
	}
	var cs cacheStatProvider
	if s.cacheCtrl != nil {
		cs = s.cacheCtrl
	} else if sp, ok := s.streamer.(cacheStatProvider); ok {
		cs = sp
	}
	if cs == nil {
		return
	}
	entries, capMB, hits, misses = cs.CacheStats()
	if hits+misses > 0 {
		hitPct = (float64(hits) / float64(hits+misses)) * 100.0
	}
	if bp, ok := cs.(cacheByteStatsProvider); ok {
		chunkBytes, subHits, subMisses, _ = bp.CacheByteStats()
		if subHits+subMisses > 0 {
			subHitPct = (float64(subHits) / float64(subHits+subMisses)) * 100.0
		}
	}
	return
}

func (s *Server) cachedTLSDaysLeft() int {
	base := strings.TrimSpace(s.cfg.GetBaseURL())
	if !strings.HasPrefix(strings.ToLower(base), "https://") {
		return 0
	}
	s.tlsMu.Lock()
	if !s.tlsCheckedAt.IsZero() && time.Since(s.tlsCheckedAt) < 6*time.Hour {
		d := s.tlsDaysLeft
		s.tlsMu.Unlock()
		return d
	}
	s.tlsCheckedAt = time.Now()
	prev := s.tlsDaysLeft
	s.tlsMu.Unlock()

	go func() {
		u, err := url.Parse(base)
		if err != nil || u.Hostname() == "" {
			return
		}
		port := u.Port()
		if port == "" {
			port = "443"
		}
		dialer := &net.Dialer{Timeout: 3 * time.Second}
		conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(u.Hostname(), port), &tls.Config{
			ServerName: u.Hostname(),
		})
		if err != nil {
			return
		}
		defer conn.Close()
		certs := conn.ConnectionState().PeerCertificates
		if len(certs) == 0 {
			return
		}
		days := int(time.Until(certs[0].NotAfter).Hours() / 24)
		if days < 0 {
			days = 0
		}
		s.tlsMu.Lock()
		s.tlsDaysLeft = days
		s.tlsMu.Unlock()
	}()
	return prev
}

func (s *Server) collectAggregatedLiveUsers(limit int) state.LiveUsersSummary {
	local := s.sessions.Snapshot(limit)
	if s.nodes == nil {
		return local
	}
	allRows := append([]state.ActiveSessionView(nil), local.Sessions...)
	uniqAll := make(map[string]struct{})
	uniqApp := make(map[string]struct{})
	uniqWatch := make(map[string]struct{})
	uniqDL := make(map[string]struct{})
	uniqMusic := make(map[string]struct{})
	totalThreads := local.TotalThreads

	addSess := func(sv state.ActiveSessionView) {
		id := strings.ToLower(sv.User)
		if sv.IsGuest && sv.ClientIP != "" {
			id = "ip:" + sv.ClientIP
		}
		uniqAll[id] = struct{}{}
		switch sv.Class {
		case "app":
			uniqApp[id] = struct{}{}
		case "download":
			uniqDL[id] = struct{}{}
		case "music":
			uniqMusic[id] = struct{}{}
		default:
			uniqWatch[id] = struct{}{}
		}
	}
	for _, sv := range local.Sessions {
		addSess(sv)
	}
	for _, rn := range s.nodes.Statuses() {
		if rn.LiveUsers == nil {
			continue
		}
		totalThreads += rn.LiveUsers.TotalThreads
		if len(rn.LiveUsers.Sessions) == 0 {
			// Older or summary-only worker node payload
			continue
		}
		for _, sv := range rn.LiveUsers.Sessions {
			if sv.NodeID == "" {
				sv.NodeID = rn.NodeID
			}
			addSess(sv)
			allRows = append(allRows, sv)
		}
	}
	if limit > 0 && len(allRows) > limit {
		allRows = allRows[:limit]
	}
	return state.LiveUsersSummary{
		TotalUsers:     len(uniqAll),
		StreamingApp:   len(uniqApp),
		StreamingWatch: len(uniqWatch),
		Downloading:    len(uniqDL),
		Music:          len(uniqMusic),
		TotalThreads:   totalThreads,
		Sessions:       allRows,
	}
}

func summarizeClientUA(ua string) string {
	low := strings.ToLower(ua)
	switch {
	case strings.Contains(low, "auroraplay-desktop"), strings.Contains(low, "auroraplay desktop"), strings.Contains(low, "qt6"):
		return "Desktop App"
	case strings.Contains(low, "auroraplay"), strings.Contains(low, "auroraflix"), strings.Contains(low, "okhttp"), strings.Contains(low, "exoplayer"):
		return "Android App"
	case strings.Contains(low, "idm"), strings.Contains(low, "internet download manager"):
		return "IDM"
	case strings.Contains(low, "aria2"):
		return "aria2"
	case strings.Contains(low, "vlc"):
		return "VLC"
	case strings.Contains(low, "curl"):
		return "curl"
	case strings.Contains(low, "edg/"):
		return "Edge"
	case strings.Contains(low, "chrome/"):
		return "Chrome"
	case strings.Contains(low, "firefox/"):
		return "Firefox"
	case strings.Contains(low, "safari/"):
		return "Safari"
	case strings.TrimSpace(ua) == "":
		return "Client"
	default:
		if len(ua) > 24 {
			return ua[:24]
		}
		return ua
	}
}

// notifyUserSignupEmail sends an immediate async email (and optional Telegram owner ping) on every new signup.
func (s *Server) notifyUserSignupEmail(ctx context.Context, userKey, displayName, ip, userAgent string) {
	if s == nil || s.cfg == nil || s.cfg.IsWorkerMode() {
		return
	}
	enabled, _, rules := s.cfg.GetSMTPAlertRules()
	if !enabled || !rules.UserSignup {
		return
	}
	display := strings.TrimSpace(displayName)
	if display == "" {
		display = userKey
	}
	clientLabel := summarizeClientUA(userAgent)
	totalUsers := "-"
	if s.appDB != nil {
		qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if users, err := s.appDB.ListAppUsers(qCtx); err == nil {
			totalUsers = fmt.Sprintf("%d accounts", len(users))
		}
		cancel()
	}
	adminURL := strings.TrimRight(s.cfg.GetBaseURL(), "/") + s.cfg.GetAdminPath() + "/users"
	s.ensureMailer().Enqueue(notify.EmailMessage{
		Event:       "user_signup",
		Badge:       "NEW SIGNUP",
		BadgeColor:  "brand",
		Title:       fmt.Sprintf("%s (@%s) joined %s", display, userKey, s.cfg.GetBrandName()),
		Subtitle:    "A new viewer account just registered via POST /api/app/register.",
		SubjectBody: fmt.Sprintf("New User Signup: @%s (%s)", userKey, clientLabel),
		Rows: [][2]string{
			{"Username", "@" + userKey},
			{"Display Name", display},
			{"Client", clientLabel},
			{"Source IP", ip},
			{"Total Accounts", totalUsers},
			{"Registered (UTC)", time.Now().UTC().Format("2006-01-02 15:04:05")},
		},
		CTAText: "Manage Users",
		CTAURL:  adminURL,
	})
}

// notifyCDRolloutEmail sends an async CD rollout/rollback digest email when SMTP + cd_rollout rule are enabled.
func (s *Server) notifyCDRolloutEmail(badge, badgeColor, title, subtitle string, rows [][2]string) bool {
	if s == nil || s.cfg == nil || s.cfg.IsWorkerMode() {
		return false
	}
	enabled, _, rules := s.cfg.GetSMTPAlertRules()
	if !enabled || !rules.CDRollout {
		return false
	}
	adminURL := strings.TrimRight(s.cfg.GetBaseURL(), "/") + s.cfg.GetAdminPath() + "/updates"
	return s.ensureMailer().Enqueue(notify.EmailMessage{
		Event:       "cd_rollout",
		Badge:       badge,
		BadgeColor:  badgeColor,
		Title:       title,
		Subtitle:    subtitle,
		SubjectBody: title,
		Rows:        rows,
		CTAText:     "Open Rollouts & CD",
		CTAURL:      adminURL,
	})
}

func (s *Server) handleAdminLiveUsers(w http.ResponseWriter, r *http.Request) {
	lu := s.collectAggregatedLiveUsers(120)
	writeJSON(w, http.StatusOK, map[string]any{
		"live_users":         lu,
		"party_active_rooms": s.party.activeCount(),
		"stats": map[string]any{
			"active_streams":       s.activeStreams.Load(),
			"active_app_streams":   s.activeAppStreams.Load(),
			"active_watch_streams": s.activeWatchStreams.Load(),
			"active_downloads":     s.activeDownloads.Load(),
		},
		"bandwidth_live_bps": func() float64 {
			if s.state != nil && s.state.Bandwidth != nil {
				_, bps := s.state.Bandwidth.Series(10)
				return bps
			}
			return 0
		}(),
	})
}

func (s *Server) handleAdminMailLog(w http.ResponseWriter, _ *http.Request) {
	snap := s.cfg.SnapshotRuntime().SMTP
	logs := s.ensureMailer().Logs()
	writeJSON(w, http.StatusOK, map[string]any{
		"smtp": snap,
		"logs": logs,
	})
}

func (s *Server) handleAdminMailTest(w http.ResponseWriter, r *http.Request) {
	var draft struct {
		Preset        string `json:"preset"`
		Host          string `json:"host"`
		Port          int    `json:"port"`
		TLSMode       string `json:"tls_mode"`
		Username      string `json:"username"`
		Password      string `json:"password"`
		FromName      string `json:"from_name"`
		FromEmail     string `json:"from_email"`
		Recipients    string `json:"recipients"`
		SubjectPrefix string `json:"subject_prefix"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&draft)
	}
	cfg := s.resolvedNotifyConfig()
	if strings.TrimSpace(draft.Preset) != "" {
		cfg.Preset = draft.Preset
	}
	if strings.TrimSpace(draft.Host) != "" {
		cfg.Host = draft.Host
	}
	if draft.Port > 0 && draft.Port <= 65535 {
		cfg.Port = draft.Port
	}
	if strings.TrimSpace(draft.TLSMode) != "" {
		cfg.TLSMode = draft.TLSMode
	}
	if strings.TrimSpace(draft.Username) != "" {
		cfg.Username = draft.Username
	}
	if strings.TrimSpace(draft.Password) != "" {
		cfg.Password = notify.NormalizeAppPassword(draft.Password)
	}
	if strings.TrimSpace(draft.FromName) != "" {
		cfg.FromName = draft.FromName
	}
	if strings.TrimSpace(draft.FromEmail) != "" {
		cfg.FromEmail = draft.FromEmail
	}
	if strings.TrimSpace(draft.Recipients) != "" {
		cfg.Recipients = notify.ParseRecipients(draft.Recipients)
	}
	if strings.TrimSpace(draft.SubjectPrefix) != "" {
		cfg.SubjectPrefix = draft.SubjectPrefix
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	steps, err := s.ensureMailer().SendSync(ctx, cfg, notify.EmailMessage{
		Event:       "smtp_test",
		Badge:       "TEST",
		BadgeColor:  "ok",
		Title:       "SMTP Test Delivery Successful",
		Subtitle:    "Your Gmail App Password / SMTP relay is configured and ready for signup & node alerts.",
		SubjectBody: "SMTP Test Email",
		Rows: [][2]string{
			{"Host", fmt.Sprintf("%s:%d (%s)", cfg.Host, cfg.Port, cfg.TLSMode)},
			{"From", cfg.FromEmail},
			{"Timestamp (UTC)", time.Now().UTC().Format("2006-01-02 15:04:05")},
		},
		CTAText: "Open Mail & Signups",
		CTAURL:  cfg.AdminURL + "/mail",
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":    false,
			"error": err.Error(),
			"steps": steps,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"steps": steps,
	})
}
