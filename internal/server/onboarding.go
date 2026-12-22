package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"golang.org/x/crypto/ssh"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/provisioner"
	"tg-dirl/internal/state"
	tginternal "tg-dirl/internal/tg"
	"tg-dirl/internal/version"
)

// OnboardingStore persists encrypted VPS fleet records, promoter state, jobs, and pending bot promotions.
type OnboardingStore interface {
	UpsertClusterVPSNode(ctx context.Context, rec db.ClusterVPSNode) error
	ListClusterVPSNodes(ctx context.Context) ([]db.ClusterVPSNode, error)
	ListClusterVPSNodeViews(ctx context.Context) ([]db.ClusterVPSNodeView, error)
	GetClusterVPSNode(ctx context.Context, nodeURL string) (*db.ClusterVPSNode, error)
	UpdateClusterVPSNodeStatus(ctx context.Context, nodeURL, status, commit, ver, lastErr string) error
	DeleteClusterVPSNode(ctx context.Context, nodeURL string) (bool, error)
	CreateOnboardingJob(ctx context.Context, job db.OnboardingJob) error
	UpdateOnboardingJob(ctx context.Context, job db.OnboardingJob) error
	GetOnboardingJob(ctx context.Context, jobID string) (*db.OnboardingJob, error)
	ListOnboardingJobs(ctx context.Context, limit int) ([]db.OnboardingJob, error)
	MarkBotsPromoStatus(ctx context.Context, botIDs []string, promoStatus string, enabled bool) error
	ListPendingPromoBots(ctx context.Context) ([]db.ClusterBotRecord, error)
	ListCatalogSources(ctx context.Context) ([]db.CatalogSource, error)
	GetClusterBotToken(ctx context.Context, botID string) (*db.ClusterBotRecord, error)
	ListClusterBotTokens(ctx context.Context) ([]db.ClusterBotRecord, error)
}

// PromoterClient abstracts Telegram Bot API resolution + web MTProto owner session/promotion for testability.
type PromoterClient interface {
	Status(ctx context.Context) (db.PromoterStatusView, error)
	Disconnect(ctx context.Context) error
	StartPhoneAuth(ctx context.Context, phone string) (tginternal.AuthFlowStatus, error)
	SubmitCode(ctx context.Context, code string) (tginternal.AuthFlowStatus, error)
	SubmitPassword(ctx context.Context, password string) (tginternal.AuthFlowStatus, error)
	ImportSessionJSON(ctx context.Context, rawJSON []byte, createdAtHint *time.Time, skipLiveVerify bool) (db.PromoterStatusView, error)
	ListAdminChats(ctx context.Context) ([]tginternal.AdminChatTarget, error)
	ResolveTokens(ctx context.Context, tokens []string) []tginternal.ResolvedBot
	PromoteBotsInChats(ctx context.Context, chatRefs []string, bots []tginternal.ResolvedBot, delay time.Duration) (*tginternal.MultiChatPromoResult, error)
}

// VPSProvisionerClient abstracts SSH VPS provisioning, GitHub upgrades, and lifecycle controls for testability.
type VPSProvisionerClient interface {
	PreflightDomain(ctx context.Context, rawURL string) (provisioner.PreflightResult, error)
	PreflightVPS(ctx context.Context, req provisioner.ProvisionRequest) (provisioner.VPSPreflightReport, error)
	ProvisionNode(ctx context.Context, req provisioner.ProvisionRequest, onStep provisioner.StepCallback) (*provisioner.ProvisionOutcome, error)
	VerifyPublicHealthz(ctx context.Context, nodeURL string) (provisioner.HealthzPayload, error)
	UpgradeNodeFromGitHub(ctx context.Context, node db.ClusterVPSNode, sshPass string) (provisioner.HealthzPayload, string, error)
	UpgradeNodeWithCreds(ctx context.Context, node db.ClusterVPSNode, creds provisioner.SSHCredentials) (provisioner.HealthzPayload, string, error)
	RestartNodeService(ctx context.Context, node db.ClusterVPSNode, sshPass string) (provisioner.HealthzPayload, string, error)
	RestartNodeWithCreds(ctx context.Context, node db.ClusterVPSNode, creds provisioner.SSHCredentials) (provisioner.HealthzPayload, string, error)
	FetchNodeServiceLogs(ctx context.Context, node db.ClusterVPSNode, sshPass string, lines int) (string, error)
	FetchLogsWithCreds(ctx context.Context, node db.ClusterVPSNode, creds provisioner.SSHCredentials, lines int) (string, error)
	DecommissionNode(ctx context.Context, node db.ClusterVPSNode, creds provisioner.SSHCredentials) (string, error)
}

// VPSProvisionerWithOptions optionally extends VPSProvisionerClient with staged soak and commit checks.
type VPSProvisionerWithOptions interface {
	UpgradeNodeWithOptions(ctx context.Context, node db.ClusterVPSNode, creds provisioner.SSHCredentials, opts provisioner.UpgradeOptions) (provisioner.HealthzPayload, string, bool, error)
}

// OwnerDeployAlerter optionally delivers CD status summaries directly to bot owners on Telegram.
type OwnerDeployAlerter interface {
	SendOwnerDeployAlert(ctx context.Context, title, body string) error
}

// AttachOnboarding wires PostgreSQL fleet storage, Telegram promoter, and SSH VPS provisioner onto Server.
func (s *Server) AttachOnboarding(store OnboardingStore, promoter PromoterClient, prov VPSProvisionerClient) {
	if s == nil {
		return
	}
	s.onboardStore = store
	s.promoter = promoter
	s.provisioner = prov
}

func (s *Server) registerOnboardingRoutes(adminMux *http.ServeMux) {
	if adminMux == nil {
		return
	}
	adminMux.HandleFunc("GET /api/onboarding/promoter", s.requireAdmin(s.handleOnboardingPromoterStatus))
	adminMux.HandleFunc("POST /api/onboarding/promoter/start", s.requireAdmin(s.handleOnboardingPromoterStart))
	adminMux.HandleFunc("POST /api/onboarding/promoter/verify-code", s.requireAdmin(s.handleOnboardingPromoterVerifyCode))
	adminMux.HandleFunc("POST /api/onboarding/promoter/verify-password", s.requireAdmin(s.handleOnboardingPromoterVerifyPassword))
	adminMux.HandleFunc("POST /api/onboarding/promoter/import-session", s.requireAdmin(s.handleOnboardingPromoterImportSession))
	adminMux.HandleFunc("DELETE /api/onboarding/promoter", s.requireAdmin(s.handleOnboardingPromoterDisconnect))
	adminMux.HandleFunc("GET /api/onboarding/promoter/chats", s.requireAdmin(s.handleOnboardingPromoterChats))

	adminMux.HandleFunc("POST /api/onboarding/preflight", s.requireAdmin(s.handleOnboardingPreflight))
	adminMux.HandleFunc("POST /api/onboarding/start", s.requireAdmin(s.handleOnboardingStart))
	adminMux.HandleFunc("GET /api/onboarding/jobs", s.requireAdmin(s.handleOnboardingListJobs))
	adminMux.HandleFunc("GET /api/onboarding/jobs/{id}", s.requireAdmin(s.handleOnboardingGetJob))
	adminMux.HandleFunc("POST /api/onboarding/jobs/{id}/retry", s.requireAdmin(s.handleOnboardingRetryJob))
	adminMux.HandleFunc("POST /api/onboarding/retry-promote", s.requireAdmin(s.handleOnboardingRetryPendingPromote))

	adminMux.HandleFunc("GET /api/vps-fleet", s.requireAdmin(s.handleVPSFleetList))
	adminMux.HandleFunc("POST /api/vps-fleet/nodes", s.requireAdmin(s.handleVPSFleetAttachNode))
	adminMux.HandleFunc("PATCH /api/vps-fleet/nodes/{host}", s.requireAdmin(s.handleVPSFleetUpdateNode))
	adminMux.HandleFunc("POST /api/vps-fleet/upgrade-all", s.requireAdmin(s.handleVPSFleetUpgradeAll))
	adminMux.HandleFunc("POST /api/vps-fleet/nodes/{host}/upgrade", s.requireAdmin(s.handleVPSFleetUpgradeOne))
	adminMux.HandleFunc("POST /api/vps-fleet/nodes/{host}/restart", s.requireAdmin(s.handleVPSFleetRestartOne))
	adminMux.HandleFunc("GET /api/vps-fleet/nodes/{host}/logs", s.requireAdmin(s.handleVPSFleetLogsOne))
	adminMux.HandleFunc("DELETE /api/vps-fleet/nodes/{host}", s.requireAdmin(s.handleVPSFleetDeleteOne))
	adminMux.HandleFunc("POST /api/cd/notify", s.requireAdmin(s.handleAdminCDNotify))
}

func newOnboardingJobID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "job-" + hex.EncodeToString(b)
}

func randomASCIIPassword(byteLen int) string {
	b := make([]byte, byteLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func isPrintableASCII(b []byte) bool {
	for _, c := range b {
		if c < 33 || c > 126 {
			return false
		}
	}
	return len(b) > 0
}

func appendBoundedLogTail(existing, line string, maxLines, maxBytes int) string {
	var lines []string
	if existing != "" {
		lines = strings.Split(existing, "\n")
	}
	lines = append(lines, line)
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	joined := strings.Join(lines, "\n")
	for len(joined) > maxBytes && len(lines) > 1 {
		lines = lines[1:]
		joined = strings.Join(lines, "\n")
	}
	return joined
}

func (s *Server) defaultChatSuggestions(ctx context.Context) []map[string]any {
	seen := make(map[string]struct{})
	var out []map[string]any
	add := func(chatIDStr, title, kind string) {
		c := strings.TrimSpace(chatIDStr)
		if c == "" {
			return
		}
		if _, ok := seen[c]; ok {
			return
		}
		seen[c] = struct{}{}
		out = append(out, map[string]any{
			"chat_id": c,
			"title":   title,
			"kind":    kind,
			"default": true,
		})
	}
	if s.cfg != nil && strings.TrimSpace(s.cfg.LogChannel) != "" {
		add(s.cfg.LogChannel, "LOG_CHANNEL (Primary)", "log_channel")
	}
	if s.onboardStore != nil {
		if srcs, err := s.onboardStore.ListCatalogSources(ctx); err == nil {
			for _, src := range srcs {
				if src.ChannelID <= 0 {
					continue
				}
				fullID := fmt.Sprintf("-100%d", src.ChannelID)
				title := strings.TrimSpace(src.Title)
				if title == "" {
					title = src.ChannelRef
				}
				add(fullID, title+" (Archive)", "archive")
			}
		}
	}
	return out
}

func (s *Server) requireOnboardingDeps(w http.ResponseWriter) bool {
	if s.onboardStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "PostgreSQL onboarding store not active on this node (enable BOT_POOL_ENABLED with PostgreSQL on Main)"})
		return false
	}
	return true
}

// --- Promoter Handlers ---

func (s *Server) handleOnboardingPromoterStatus(w http.ResponseWriter, r *http.Request) {
	st := db.PromoterStatusView{Linked: false}
	if s.promoter != nil {
		var err error
		st, err = s.promoter.Status(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
	}
	pendingCount := 0
	if s.onboardStore != nil {
		if pending, err := s.onboardStore.ListPendingPromoBots(r.Context()); err == nil {
			pendingCount = len(pending)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":         s.promoter != nil,
		"status":             st,
		"default_chats":      s.defaultChatSuggestions(r.Context()),
		"pending_promo_bots": pendingCount,
	})
}

func (s *Server) handleOnboardingPromoterStart(w http.ResponseWriter, r *http.Request) {
	if s.promoter == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Telegram promoter unavailable (PostgreSQL required on Main)"})
		return
	}
	var req struct {
		Phone string `json:"phone"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	res, err := s.promoter.StartPhoneAuth(r.Context(), req.Phone)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "stage": res.Stage})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOnboardingPromoterVerifyCode(w http.ResponseWriter, r *http.Request) {
	if s.promoter == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Telegram promoter unavailable"})
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	res, err := s.promoter.SubmitCode(r.Context(), req.Code)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "stage": res.Stage})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOnboardingPromoterVerifyPassword(w http.ResponseWriter, r *http.Request) {
	if s.promoter == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Telegram promoter unavailable"})
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	res, err := s.promoter.SubmitPassword(r.Context(), req.Password)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "stage": res.Stage})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOnboardingPromoterImportSession(w http.ResponseWriter, r *http.Request) {
	if s.promoter == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Telegram promoter unavailable"})
		return
	}
	var req struct {
		SessionJSON string `json:"session_json"`
		CreatedAtMS int64  `json:"created_at_ms"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	var createdHint *time.Time
	if req.CreatedAtMS > 0 {
		t := time.UnixMilli(req.CreatedAtMS).UTC()
		createdHint = &t
	}
	st, err := s.promoter.ImportSessionJSON(r.Context(), []byte(req.SessionJSON), createdHint, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": st})
}

func (s *Server) handleOnboardingPromoterDisconnect(w http.ResponseWriter, r *http.Request) {
	if s.promoter == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": db.PromoterStatusView{Linked: false}})
		return
	}
	if err := s.promoter.Disconnect(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": db.PromoterStatusView{Linked: false}})
}

func (s *Server) handleOnboardingPromoterChats(w http.ResponseWriter, r *http.Request) {
	if s.promoter == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Telegram promoter unavailable"})
		return
	}
	chats, err := s.promoter.ListAdminChats(r.Context())
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, tginternal.ErrPromoterNotLinked) {
			code = http.StatusPreconditionFailed
		}
		writeJSON(w, code, map[string]any{"error": err.Error()})
		return
	}
	defaults := s.defaultChatSuggestions(r.Context())
	defaultMap := make(map[string]bool, len(defaults))
	for _, d := range defaults {
		if id, ok := d["chat_id"].(string); ok {
			defaultMap[id] = true
		}
	}
	type chatView struct {
		ChatID    string `json:"chat_id"`
		Title     string `json:"title"`
		Username  string `json:"username,omitempty"`
		Kind      string `json:"kind"`
		Role      string `json:"role"`
		IsDefault bool   `json:"is_default"`
	}
	views := make([]chatView, 0, len(chats))
	for _, c := range chats {
		cid := strconv.FormatInt(c.ChatID, 10)
		views = append(views, chatView{
			ChatID:    cid,
			Title:     c.Title,
			Username:  c.Username,
			Kind:      c.Kind,
			Role:      c.Role,
			IsDefault: defaultMap[cid],
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chats":         views,
		"default_chats": defaults,
	})
}

// --- Async Onboarding Wizard & Jobs ---

type startOnboardingRequest struct {
	Mode          string   `json:"mode"` // "bots_only" or "bots_and_vps"
	RawTokens     string   `json:"raw_tokens"`
	TargetChatIDs []string `json:"target_chat_ids"`
	SkipPromo     bool     `json:"skip_promo"`
	PinToNewNode  bool     `json:"pin_to_new_node"`
	Notes         string   `json:"notes"`
	NodeURL       string   `json:"node_url"`
	Role          string   `json:"role"` // "hybrid", "stream_app", "standby"
	SSHHost       string   `json:"ssh_host"`
	SSHPort       int      `json:"ssh_port"`
	SSHUser       string   `json:"ssh_user"`
	SSHPassword   string   `json:"ssh_password"`
	SSHPrivateKey string   `json:"ssh_private_key"`
}

// SafeOnboardingPayload holds ONLY redacted non-secret audit metadata inside PostgreSQL tg_onboarding_jobs.
type SafeOnboardingPayload struct {
	Mode          string   `json:"mode"`
	TokenCount    int      `json:"token_count"`
	BotIDs        []string `json:"bot_ids,omitempty"`
	TargetChatIDs []string `json:"target_chat_ids,omitempty"`
	SkipPromo     bool     `json:"skip_promo,omitempty"`
	PinToNewNode  bool     `json:"pin_to_new_node,omitempty"`
	NodeURL       string   `json:"node_url,omitempty"`
	Role          string   `json:"role,omitempty"`
	SSHHost       string   `json:"ssh_host,omitempty"`
	SSHPort       int      `json:"ssh_port,omitempty"`
	SSHUser       string   `json:"ssh_user,omitempty"`
	SSHAuthMode   string   `json:"ssh_auth_mode,omitempty"`
}

func buildInitialSteps(mode string, hasTokens bool, doPromo bool) []db.OnboardingStep {
	now := time.Now().UTC()
	var steps []db.OnboardingStep
	add := func(k, l, st string) {
		steps = append(steps, db.OnboardingStep{Key: k, Label: l, Status: st, UpdatedAt: now})
	}
	if hasTokens {
		add("validate_tokens", "Validate BotFather Tokens (getMe)", "pending")
		if doPromo {
			add("tg_promote", "Promote Bots as Admin in Telegram Chats", "pending")
		}
		add("import_pool", "Encrypt & Import Bots into Central Pool", "pending")
	}
	if mode == "bots_and_vps" {
		add("dns_preflight", "DNS & Cloudflare Grey-Cloud Preflight", "pending")
		add("ssh_connect", "SSH Auth (ubuntu -> root fallback) & Probe", "pending")
		add("system_prep", "Swap <=3GB, Dirs, Caddy & UFW Firewall", "pending")
		add("binary_install", "Install Static Release Binary + SHA256 Verify", "pending")
		add("config_caddy_systemd", "Configure Worker Env, Caddy TLS & Systemd", "pending")
		add("health_gate", "Verify Local :8080 & Public HTTPS /healthz", "pending")
		add("activate_cluster", "Register Live in Main Cluster & Reconcile Pool", "pending")
	}
	return steps
}

func (s *Server) handleOnboardingPreflight(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) || s.provisioner == nil {
		if s.provisioner == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "VPS provisioner not configured"})
		}
		return
	}
	var req struct {
		NodeURL       string `json:"node_url"`
		SSHHost       string `json:"ssh_host"`
		SSHPort       int    `json:"ssh_port"`
		SSHUser       string `json:"ssh_user"`
		SSHPassword   string `json:"ssh_password"`
		SSHPrivateKey string `json:"ssh_private_key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON payload"})
		return
	}
	nodeURL := strings.TrimRight(strings.TrimSpace(req.NodeURL), "/")
	sshHost := strings.TrimSpace(req.SSHHost)
	rawKey := strings.TrimSpace(req.SSHPrivateKey)
	if nodeURL == "" || sshHost == "" || (strings.TrimSpace(req.SSHPassword) == "" && rawKey == "") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node_url, ssh_host, and ssh_password or ssh_private_key are required"})
		return
	}
	if err := validateSSHPrivateKey(rawKey, req.SSHPassword); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if !strings.HasPrefix(strings.ToLower(nodeURL), "https://") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node_url must start with https://"})
		return
	}
	port := req.SSHPort
	if port <= 0 || port > 65535 {
		port = 22
	}
	user := strings.TrimSpace(req.SSHUser)
	if user == "" {
		user = "ubuntu"
	}
	pCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	rep, err := s.provisioner.PreflightVPS(pCtx, provisioner.ProvisionRequest{
		NodeURL:       nodeURL,
		SSHHost:       sshHost,
		SSHPort:       port,
		SSHUser:       user,
		SSHPassword:   req.SSHPassword,
		SSHPrivateKey: rawKey,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "report": rep})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}

func (s *Server) handleOnboardingStart(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	var req startOnboardingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON payload"})
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "bots_and_vps" {
		mode = "bots_only"
	}

	validTokens, invalidTokens := tginternal.ParseBotTokens(req.RawTokens)
	if len(invalidTokens) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": fmt.Sprintf("invalid bot token format for %d line(s) (expected <numeric_id>:<secret>)", len(invalidTokens)),
		})
		return
	}
	if mode == "bots_only" && len(validTokens) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "paste at least one BotFather token to onboard"})
		return
	}

	var chats []string
	seenChat := make(map[string]struct{})
	for _, c := range req.TargetChatIDs {
		tc := strings.TrimSpace(c)
		if tc == "" {
			continue
		}
		if _, ok := seenChat[tc]; !ok {
			seenChat[tc] = struct{}{}
			chats = append(chats, tc)
		}
	}
	doPromo := len(validTokens) > 0 && !req.SkipPromo && len(chats) > 0
	if doPromo {
		if s.promoter == nil {
			writeJSON(w, http.StatusPreconditionFailed, map[string]any{"error": "Telegram promoter unavailable"})
			return
		}
		st, err := s.promoter.Status(r.Context())
		if err != nil || !st.Linked {
			writeJSON(w, http.StatusPreconditionFailed, map[string]any{
				"error": "Link your owner Telegram account first so Main can promote bots automatically (or check Skip auto-promote).",
			})
			return
		}
	}

	nodeURL := strings.TrimRight(strings.TrimSpace(req.NodeURL), "/")
	role := db.NormalizeNodeRole(req.Role)
	sshHost := strings.TrimSpace(req.SSHHost)
	sshPort := req.SSHPort
	if sshPort <= 0 || sshPort > 65535 {
		sshPort = 22
	}
	sshUser := strings.TrimSpace(req.SSHUser)
	if sshUser == "" {
		sshUser = "ubuntu"
	}

	sshAuthMode := ""
	rawKey := strings.TrimSpace(req.SSHPrivateKey)
	if mode == "bots_and_vps" {
		if s.provisioner == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "VPS provisioner not configured"})
			return
		}
		if err := validateSSHPrivateKey(rawKey, req.SSHPassword); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if nodeURL == "" || sshHost == "" || (strings.TrimSpace(req.SSHPassword) == "" && rawKey == "") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node_url, ssh_host, and ssh_password or ssh_private_key are required for VPS provisioning"})
			return
		}
		if !strings.HasPrefix(strings.ToLower(nodeURL), "https://") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node_url must start with https://"})
			return
		}
		if rawKey != "" {
			if strings.TrimSpace(req.SSHPassword) != "" {
				sshAuthMode = "key_passphrase"
			} else {
				sshAuthMode = "key"
			}
		} else {
			sshAuthMode = "password"
		}
	}

	var botIDs []string
	for _, tok := range validTokens {
		if id, ok := tgcrypto.ParseBotIDFromToken(tok); ok {
			botIDs = append(botIDs, id)
		}
	}
	safePayload := SafeOnboardingPayload{
		Mode:          mode,
		TokenCount:    len(validTokens),
		BotIDs:        botIDs,
		TargetChatIDs: chats,
		SkipPromo:     req.SkipPromo,
		PinToNewNode:  req.PinToNewNode && mode == "bots_and_vps",
		NodeURL:       nodeURL,
		Role:          role,
		SSHHost:       sshHost,
		SSHPort:       sshPort,
		SSHUser:       sshUser,
		SSHAuthMode:   sshAuthMode,
	}
	payloadBytes, _ := json.Marshal(safePayload)

	job := db.OnboardingJob{
		JobID:       newOnboardingJobID(),
		JobType:     mode,
		Status:      "queued",
		PayloadJSON: payloadBytes,
		Steps:       buildInitialSteps(mode, len(validTokens) > 0, doPromo),
	}
	if err := s.onboardStore.CreateOnboardingJob(r.Context(), job); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	reqCopy := req
	reqCopy.Mode = mode
	reqCopy.TargetChatIDs = chats
	reqCopy.NodeURL = nodeURL
	reqCopy.Role = role
	reqCopy.SSHHost = sshHost
	reqCopy.SSHPort = sshPort
	reqCopy.SSHUser = sshUser
	reqCopy.SSHPrivateKey = rawKey

	go s.runOnboardingJob(job.JobID, safePayload, reqCopy, validTokens)
	if s.log != nil {
		s.log.Info("Started onboarding job",
			zap.String("job_id", job.JobID),
			zap.String("mode", mode),
			zap.Int("token_count", len(validTokens)),
			zap.String("node_url", nodeURL),
		)
	}

	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) runOnboardingJob(jobID string, safe SafeOnboardingPayload, req startOnboardingRequest, validTokens []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	var jobMu sync.Mutex
	steps := buildInitialSteps(safe.Mode, len(validTokens) > 0, len(validTokens) > 0 && !req.SkipPromo && len(req.TargetChatIDs) > 0)
	job := db.OnboardingJob{
		JobID:       jobID,
		JobType:     safe.Mode,
		Status:      "running",
		PayloadJSON: mustJSONRaw(safe),
		Steps:       steps,
	}
	saveJob := func(status, lastErr string) {
		jobMu.Lock()
		defer jobMu.Unlock()
		job.Status = status
		job.LastError = lastErr
		job.UpdatedAt = time.Now().UTC()
		_ = s.onboardStore.UpdateOnboardingJob(ctx, job)
	}
	setStep := func(key, st, msg string) {
		jobMu.Lock()
		defer jobMu.Unlock()
		now := time.Now().UTC()
		found := false
		for i := range job.Steps {
			if job.Steps[i].Key == key {
				job.Steps[i].Status = st
				job.Steps[i].Message = msg
				job.Steps[i].UpdatedAt = now
				found = true
				break
			}
		}
		if !found {
			job.Steps = append(job.Steps, db.OnboardingStep{Key: key, Label: key, Status: st, Message: msg, UpdatedAt: now})
		}
		job.UpdatedAt = now
		_ = s.onboardStore.UpdateOnboardingJob(ctx, job)
	}

	var lastLogFlush time.Time
	appendStepLog := func(key, line string) {
		clean := strings.TrimSpace(strings.ReplaceAll(line, "\r", ""))
		if clean == "" {
			return
		}
		stamped := time.Now().UTC().Format("15:04:05") + "  " + clean
		jobMu.Lock()
		defer jobMu.Unlock()
		now := time.Now().UTC()
		var target *db.OnboardingStep
		for i := range job.Steps {
			if job.Steps[i].Key == key {
				target = &job.Steps[i]
				break
			}
		}
		if target == nil {
			job.Steps = append(job.Steps, db.OnboardingStep{Key: key, Label: key, Status: "running", UpdatedAt: now})
			target = &job.Steps[len(job.Steps)-1]
		}
		target.Tail = appendBoundedLogTail(target.Tail, stamped, 70, 6144)
		target.UpdatedAt = now
		job.UpdatedAt = now
		if now.Sub(lastLogFlush) >= 650*time.Millisecond {
			lastLogFlush = now
			_ = s.onboardStore.UpdateOnboardingJob(ctx, job)
		}
	}

	saveJob("running", "")

	var resolvedValid []tginternal.ResolvedBot
	readySet := make(map[string]bool)
	pendingSet := make(map[string]bool)
	partialPromoWarning := ""

	if len(validTokens) > 0 {
		setStep("validate_tokens", "running", fmt.Sprintf("Checking %d bot token(s) via Telegram getMe...", len(validTokens)))
		if s.promoter == nil {
			setStep("validate_tokens", "failed", "Promoter service unavailable")
			saveJob("failed", "promoter service unavailable")
			return
		}
		resolvedAll := s.promoter.ResolveTokens(ctx, validTokens)
		var failedMsgs []string
		for _, rb := range resolvedAll {
			if rb.Valid {
				resolvedValid = append(resolvedValid, rb)
				readySet[rb.BotID] = true
			} else {
				failedMsgs = append(failedMsgs, fmt.Sprintf("%s (%s)", rb.BotID, rb.Error))
			}
		}
		if len(resolvedValid) == 0 {
			errTxt := "all bot tokens failed Telegram validation: " + strings.Join(failedMsgs, "; ")
			setStep("validate_tokens", "failed", errTxt)
			saveJob("failed", errTxt)
			return
		}
		msg := fmt.Sprintf("Validated %d/%d bot(s)", len(resolvedValid), len(validTokens))
		if len(failedMsgs) > 0 {
			msg += fmt.Sprintf(" (skipped invalid: %s)", strings.Join(failedMsgs, "; "))
		}
		setStep("validate_tokens", "done", msg)

		if !req.SkipPromo && len(req.TargetChatIDs) > 0 {
			setStep("tg_promote", "running", fmt.Sprintf("Promoting %d bot(s) across %d chat(s)...", len(resolvedValid), len(req.TargetChatIDs)))
			promoRes, pErr := s.promoter.PromoteBotsInChats(ctx, req.TargetChatIDs, resolvedValid, 1100*time.Millisecond)
			if pErr != nil {
				setStep("tg_promote", "failed", pErr.Error())
				saveJob("failed", "telegram promotion failed: "+pErr.Error())
				return
			}
			readySet = make(map[string]bool)
			for _, id := range promoRes.PromotedBotIDs {
				readySet[id] = true
			}
			for _, id := range promoRes.PendingPromoBotIDs {
				pendingSet[id] = true
			}
			for _, id := range promoRes.FailedBotIDs {
				pendingSet[id] = true
			}
			if promoRes.FreshSessionBlocked || len(promoRes.PendingPromoBotIDs) > 0 {
				partialPromoWarning = fmt.Sprintf("%d bot(s) promoted immediately; %d bot(s) queued as pending_promo (Telegram 24h anti-hijack cooldown or partial failure — click Retry Telegram Promote later).",
					len(promoRes.PromotedBotIDs), len(promoRes.PendingPromoBotIDs)+len(promoRes.FailedBotIDs))
				setStep("tg_promote", "warning", partialPromoWarning)
			} else {
				setStep("tg_promote", "done", fmt.Sprintf("All %d bot(s) confirmed admin across %d chat(s)", len(promoRes.PromotedBotIDs), len(promoRes.ResolvedChats)))
			}
		}

		setStep("import_pool", "running", fmt.Sprintf("Encrypting & importing %d bot(s) into Central Bot Pool...", len(resolvedValid)))
		if s.botCtrl == nil {
			setStep("import_pool", "failed", "Central Bot Pool controller not active on Main")
			saveJob("failed", "bot pool controller not active")
			return
		}
		pinNode := ""
		if safe.PinToNewNode {
			pinNode = safe.NodeURL
		}
		var readyIDs, pendIDs []string
		for _, rb := range resolvedValid {
			isReady := !pendingSet[rb.BotID] && (readySet[rb.BotID] || req.SkipPromo || len(req.TargetChatIDs) == 0)
			if _, uErr := s.botCtrl.UpsertPlaintextToken(ctx, rb.Token, rb.Username, pinNode, req.Notes, isReady); uErr != nil {
				setStep("import_pool", "failed", uErr.Error())
				saveJob("failed", uErr.Error())
				return
			}
			if isReady {
				readyIDs = append(readyIDs, rb.BotID)
			} else {
				pendIDs = append(pendIDs, rb.BotID)
			}
		}
		if len(readyIDs) > 0 {
			_ = s.onboardStore.MarkBotsPromoStatus(ctx, readyIDs, "ready", true)
		}
		if len(pendIDs) > 0 {
			_ = s.onboardStore.MarkBotsPromoStatus(ctx, pendIDs, "pending_promo", false)
		}
		if safe.Mode == "bots_only" {
			_ = s.botCtrl.ReconcileOnce(ctx)
		}
		setStep("import_pool", "done", fmt.Sprintf("Imported %d ready + %d pending_promo bot(s)", len(readyIDs), len(pendIDs)))
	}

	if safe.Mode == "bots_and_vps" {
		var encPass, encKey string
		if strings.TrimSpace(req.SSHPassword) != "" {
			ep, eErr := tgcrypto.EncryptSecretAESGCM(s.cfg.SecretKey, req.SSHPassword)
			if eErr != nil {
				saveJob("failed", "encrypt SSH password: "+eErr.Error())
				return
			}
			encPass = ep
		}
		if strings.TrimSpace(req.SSHPrivateKey) != "" {
			ek, eErr := tgcrypto.EncryptSecretAESGCM(s.cfg.SecretKey, strings.TrimSpace(req.SSHPrivateKey))
			if eErr != nil {
				saveJob("failed", "encrypt SSH private key: "+eErr.Error())
				return
			}
			encKey = ek
		}
		_ = s.onboardStore.UpsertClusterVPSNode(ctx, db.ClusterVPSNode{
			NodeURL:          safe.NodeURL,
			SSHHost:          safe.SSHHost,
			SSHPort:          safe.SSHPort,
			SSHUser:          safe.SSHUser,
			EncryptedSSHPass: encPass,
			EncryptedSSHKey:  encKey,
			Role:             safe.Role,
			ServiceName:      db.DefaultServiceNameForRole(safe.Role),
			Status:           "provisioning",
		})

		envParams := s.buildWorkerEnvParams(safe.NodeURL, safe.Role)
		provReq := provisioner.ProvisionRequest{
			NodeURL:       safe.NodeURL,
			Role:          safe.Role,
			SSHHost:       safe.SSHHost,
			SSHPort:       safe.SSHPort,
			SSHUser:       safe.SSHUser,
			SSHPassword:   req.SSHPassword,
			SSHPrivateKey: strings.TrimSpace(req.SSHPrivateKey),
			Env:           envParams,
			OnLog:         appendStepLog,
		}
		outcome, pErr := s.provisioner.ProvisionNode(ctx, provReq, setStep)
		req.SSHPassword = ""   // Wipe plaintext secret from memory promptly.
		req.SSHPrivateKey = "" // Wipe plaintext private key from memory promptly.

		if pErr != nil {
			if errors.Is(pErr, provisioner.ErrCloudFirewallBlocked) && outcome != nil {
				_ = s.onboardStore.UpsertClusterVPSNode(ctx, db.ClusterVPSNode{
					NodeURL:          safe.NodeURL,
					SSHHost:          safe.SSHHost,
					SSHPort:          safe.SSHPort,
					SSHUser:          outcome.SSHUser,
					Role:             safe.Role,
					ServiceName:      outcome.ServiceName,
					Arch:             outcome.Arch,
					InstalledCommit:  outcome.Commit,
					InstalledVersion: outcome.Version,
					Status:           "awaiting_firewall",
					LastError:        pErr.Error(),
				})
				saveJob("awaiting_firewall", pErr.Error())
				return
			}
			_ = s.onboardStore.UpdateClusterVPSNodeStatus(ctx, safe.NodeURL, "error", "", "", pErr.Error())
			saveJob("failed", pErr.Error())
			return
		}

		now := time.Now().UTC()
		_ = s.onboardStore.UpsertClusterVPSNode(ctx, db.ClusterVPSNode{
			NodeURL:          safe.NodeURL,
			SSHHost:          safe.SSHHost,
			SSHPort:          safe.SSHPort,
			SSHUser:          outcome.SSHUser,
			Role:             safe.Role,
			ServiceName:      outcome.ServiceName,
			Arch:             outcome.Arch,
			InstalledCommit:  outcome.Commit,
			InstalledVersion: outcome.Version,
			Status:           "ready",
			ProvisionedAt:    &now,
		})

		setStep("activate_cluster", "running", "Registering node in live Main cluster & reconciling bots...")
		if err := s.activateNodeInMain(ctx, safe.NodeURL, safe.Role); err != nil {
			setStep("activate_cluster", "failed", err.Error())
			saveJob("failed", "activate in Main: "+err.Error())
			return
		}
		if s.botCtrl != nil {
			_ = s.botCtrl.ReconcileOnce(ctx)
		}
		setStep("activate_cluster", "done", fmt.Sprintf("%s live as %s + Central Bot Pool reconciled", safe.NodeURL, safe.Role))
	}

	if partialPromoWarning != "" {
		saveJob("partial_pending_promo", partialPromoWarning)
		return
	}
	saveJob("completed", "")
	if s.log != nil {
		s.log.Info("Completed onboarding job", zap.String("job_id", jobID), zap.String("mode", safe.Mode), zap.String("node_url", safe.NodeURL))
	}
}

func (s *Server) buildWorkerEnvParams(nodeURL, role string) provisioner.WorkerEnvParams {
	secretEnv := strings.TrimSpace(os.Getenv("SECRET_KEY"))
	if secretEnv == "" && len(s.cfg.SecretKey) > 0 && isPrintableASCII(s.cfg.SecretKey) {
		secretEnv = string(s.cfg.SecretKey)
	}
	adminPass := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	if adminPass == "" {
		adminPass = strings.TrimSpace(s.cfg.AdminPassword)
	}
	if adminPass == "" {
		adminPass = randomASCIIPassword(12)
	}
	return provisioner.WorkerEnvParams{
		NodeURL:       nodeURL,
		Role:          role,
		MainBaseURL:   s.cfg.GetBaseURL(),
		APIID:         s.cfg.APIID,
		APIHash:       s.cfg.APIHash,
		SecretKeyHex:  secretEnv,
		LogChannel:    s.cfg.LogChannel,
		BrandName:     s.cfg.GetBrandName(),
		AdminUser:     s.cfg.AdminUser,
		AdminPassword: adminPass,
	}
}

// activateNodeInMain atomically registers nodeURL into the matching Main cluster tier and persists settings cleanly.
func (s *Server) activateNodeInMain(ctx context.Context, rawNodeURL, role string) error {
	if s.cfg == nil {
		return nil
	}
	nodeURL := strings.TrimRight(strings.TrimSpace(rawNodeURL), "/")
	if nodeURL == "" {
		return errors.New("empty node URL")
	}
	normRole := db.NormalizeNodeRole(role)
	rt := s.cfg.SnapshotRuntime()

	removeURL := func(list []string, target string) []string {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if strings.TrimRight(strings.TrimSpace(item), "/") != target {
				out = append(out, item)
			}
		}
		return out
	}
	appendUnique := func(list []string, target string) []string {
		for _, item := range list {
			if strings.TrimRight(strings.TrimSpace(item), "/") == target {
				return list
			}
		}
		return append(list, target)
	}

	hybrid := removeURL(rt.HybridWorkerNodes, nodeURL)
	stream := removeURL(rt.StreamWorkerNodes, nodeURL)
	standby := removeURL(rt.StandbyWorkerNodes, nodeURL)

	switch normRole {
	case "stream_app":
		stream = appendUnique(stream, nodeURL)
	case "standby":
		standby = appendUnique(standby, nodeURL)
	default:
		hybrid = appendUnique(hybrid, nodeURL)
	}

	updated, err := s.cfg.ApplyRuntimePatch(config.RuntimePatch{
		HybridWorkerNodes:  &hybrid,
		StreamWorkerNodes:  &stream,
		StandbyWorkerNodes: &standby,
	})
	if err != nil {
		return err
	}
	s.syncRuntimeDeps(updated, true)
	if s.nodes != nil {
		pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		_ = s.nodes.ProbeAll(pCtx)
	}
	return nil
}

func (s *Server) removeNodeFromMain(rawNodeURL string) error {
	if s.cfg == nil {
		return nil
	}
	target := strings.TrimRight(strings.TrimSpace(rawNodeURL), "/")
	rt := s.cfg.SnapshotRuntime()
	filterOut := func(list []string) []string {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if strings.TrimRight(strings.TrimSpace(item), "/") != target {
				out = append(out, item)
			}
		}
		return out
	}
	hybrid := filterOut(rt.HybridWorkerNodes)
	stream := filterOut(rt.StreamWorkerNodes)
	standby := filterOut(rt.StandbyWorkerNodes)
	legacy := filterOut(rt.WorkerNodes)
	ka := filterOut(rt.KeepAliveURLs)

	updated, err := s.cfg.ApplyRuntimePatch(config.RuntimePatch{
		WorkerNodes:        &legacy,
		HybridWorkerNodes:  &hybrid,
		StreamWorkerNodes:  &stream,
		StandbyWorkerNodes: &standby,
		KeepAliveURLs:      &ka,
	})
	if err != nil {
		return err
	}
	s.syncRuntimeDeps(updated, false)
	return nil
}

func mustJSONRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return json.RawMessage(b)
}

func (s *Server) handleOnboardingListJobs(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	jobs, err := s.onboardStore.ListOnboardingJobs(r.Context(), 20)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if jobs == nil {
		jobs = []db.OnboardingJob{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleOnboardingGetJob(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	jobID := strings.TrimSpace(r.PathValue("id"))
	job, err := s.onboardStore.GetOnboardingJob(r.Context(), jobID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if job == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "job not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job})
}

func (s *Server) handleOnboardingRetryJob(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	jobID := strings.TrimSpace(r.PathValue("id"))
	job, err := s.onboardStore.GetOnboardingJob(r.Context(), jobID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if job == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "job not found"})
		return
	}

	var req struct {
		Action        string   `json:"action"` // "retry_tls" or "retry_promote"
		TargetChatIDs []string `json:"target_chat_ids"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req)

	var safe SafeOnboardingPayload
	_ = json.Unmarshal(job.PayloadJSON, &safe)

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		if job.Status == "awaiting_firewall" {
			action = "retry_tls"
		} else {
			action = "retry_promote"
		}
	}

	switch action {
	case "retry_tls":
		if s.provisioner == nil || safe.NodeURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "job does not have a pending VPS URL"})
			return
		}
		hz, vErr := s.provisioner.VerifyPublicHealthz(r.Context(), safe.NodeURL)
		if vErr != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error": fmt.Sprintf("public HTTPS check still failed on %s: %v", safe.NodeURL, vErr),
			})
			return
		}
		_ = s.onboardStore.UpdateClusterVPSNodeStatus(r.Context(), safe.NodeURL, "ready", hz.Commit, hz.Version, "")
		if err := s.activateNodeInMain(r.Context(), safe.NodeURL, safe.Role); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if s.botCtrl != nil {
			_ = s.botCtrl.ReconcileOnce(r.Context())
		}
		now := time.Now().UTC()
		for i := range job.Steps {
			switch job.Steps[i].Key {
			case "health_gate":
				job.Steps[i].Status = "done"
				job.Steps[i].Message = fmt.Sprintf("Healthy! v%s (%s) over HTTPS", hz.Version, hz.Commit)
				job.Steps[i].UpdatedAt = now
			case "activate_cluster":
				job.Steps[i].Status = "done"
				job.Steps[i].Message = fmt.Sprintf("%s live as %s + Central Bot Pool reconciled", safe.NodeURL, safe.Role)
				job.Steps[i].UpdatedAt = now
			}
		}
		if pending, _ := s.onboardStore.ListPendingPromoBots(r.Context()); len(pending) > 0 && len(safe.BotIDs) > 0 {
			job.Status = "partial_pending_promo"
			job.LastError = fmt.Sprintf("%d bot(s) still awaiting Telegram admin promotion retry", len(pending))
		} else {
			job.Status = "completed"
			job.LastError = ""
		}
		_ = s.onboardStore.UpdateOnboardingJob(r.Context(), *job)
		writeJSON(w, http.StatusOK, map[string]any{"job": job, "health": hz})

	case "retry_promote":
		chats := req.TargetChatIDs
		if len(chats) == 0 {
			chats = safe.TargetChatIDs
		}
		res, pErr := s.executePendingBotPromotions(r.Context(), chats, safe.BotIDs)
		if pErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": pErr.Error()})
			return
		}
		now := time.Now().UTC()
		for i := range job.Steps {
			if job.Steps[i].Key == "tg_promote" {
				if len(res.PendingPromoBotIDs) > 0 || len(res.FailedBotIDs) > 0 {
					job.Steps[i].Status = "warning"
					job.Steps[i].Message = fmt.Sprintf("Promoted %d bot(s); %d still pending_promo", len(res.PromotedBotIDs), len(res.PendingPromoBotIDs)+len(res.FailedBotIDs))
				} else {
					job.Steps[i].Status = "done"
					job.Steps[i].Message = fmt.Sprintf("All %d pending bot(s) promoted as admin!", len(res.PromotedBotIDs))
				}
				job.Steps[i].UpdatedAt = now
			}
		}
		if len(res.PendingPromoBotIDs) > 0 || len(res.FailedBotIDs) > 0 {
			job.Status = "partial_pending_promo"
			job.LastError = "Some bots still awaiting Telegram admin promotion retry"
		} else {
			job.Status = "completed"
			job.LastError = ""
		}
		_ = s.onboardStore.UpdateOnboardingJob(r.Context(), *job)
		writeJSON(w, http.StatusOK, map[string]any{"job": job, "promotion": res})

	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported retry action"})
	}
}

func (s *Server) handleOnboardingRetryPendingPromote(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	var req struct {
		TargetChatIDs []string `json:"target_chat_ids"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req)

	res, err := s.executePendingBotPromotions(r.Context(), req.TargetChatIDs, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"promotion": res})
}

func (s *Server) executePendingBotPromotions(ctx context.Context, chats []string, filterIDs []string) (*tginternal.MultiChatPromoResult, error) {
	if s.promoter == nil {
		return nil, errors.New("Telegram promoter unavailable")
	}
	if len(chats) == 0 {
		for _, def := range s.defaultChatSuggestions(ctx) {
			if id, ok := def["chat_id"].(string); ok && id != "" {
				chats = append(chats, id)
			}
		}
	}
	if len(chats) == 0 {
		return nil, errors.New("select at least one Telegram channel or group first")
	}
	pending, err := s.onboardStore.ListPendingPromoBots(ctx)
	if err != nil {
		return nil, err
	}
	filterMap := make(map[string]bool, len(filterIDs))
	for _, id := range filterIDs {
		filterMap[id] = true
	}

	var bots []tginternal.ResolvedBot
	var missingUserTokens []string
	tokenIdxByID := make(map[string]int)

	for _, rec := range pending {
		if len(filterMap) > 0 && !filterMap[rec.BotID] {
			continue
		}
		rb := tginternal.ResolvedBot{
			BotID:    rec.BotID,
			Username: rec.Username,
			Valid:    true,
		}
		if rb.Username == "" && rec.EncryptedToken != "" && len(s.cfg.SecretKey) > 0 {
			if rawTok, dErr := tgcrypto.DecryptSecretAESGCM(s.cfg.SecretKey, rec.EncryptedToken); dErr == nil {
				missingUserTokens = append(missingUserTokens, rawTok)
				tokenIdxByID[rec.BotID] = len(bots)
			}
		}
		bots = append(bots, rb)
	}
	if len(bots) == 0 {
		return &tginternal.MultiChatPromoResult{}, nil
	}
	if len(missingUserTokens) > 0 {
		resolved := s.promoter.ResolveTokens(ctx, missingUserTokens)
		for _, r := range resolved {
			if idx, ok := tokenIdxByID[r.BotID]; ok && r.Valid && r.Username != "" {
				bots[idx].Username = r.Username
			}
		}
	}

	res, err := s.promoter.PromoteBotsInChats(ctx, chats, bots, 1100*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if len(res.PromotedBotIDs) > 0 {
		_ = s.onboardStore.MarkBotsPromoStatus(ctx, res.PromotedBotIDs, "ready", true)
		if s.botCtrl != nil {
			_ = s.botCtrl.ReconcileOnce(ctx)
		}
	}
	return res, nil
}

// --- VPS Fleet Handlers ---

type fleetNodeUpsertRequest struct {
	NodeURL           string `json:"node_url"`
	SSHHost           string `json:"ssh_host"`
	SSHPort           int    `json:"ssh_port"`
	SSHUser           string `json:"ssh_user"`
	SSHPassword       string `json:"ssh_password"`
	SSHPrivateKey     string `json:"ssh_private_key"`
	Role              string `json:"role"`
	ServiceName       string `json:"service_name"`
	RegisterInCluster bool   `json:"register_in_cluster"`
}

// FleetNodeView unifies PostgreSQL fleet metadata, live Main cluster membership, and bot lease telemetry.
type FleetNodeView struct {
	db.ClusterVPSNodeView
	Enrolled    bool   `json:"enrolled"`
	SSHLinked   bool   `json:"ssh_linked"`
	LiveHealthy bool   `json:"live_healthy"`
	LiveVersion string `json:"live_version,omitempty"`
	LiveCommit  string `json:"live_commit,omitempty"`
	LiveBots    string `json:"live_bots,omitempty"`
	LeasedBots  int    `json:"leased_bots"`
}

func hasSavedSSHCreds(n db.ClusterVPSNode) bool {
	return strings.TrimSpace(n.EncryptedSSHPass) != "" || strings.TrimSpace(n.EncryptedSSHKey) != ""
}

func validateSSHPrivateKey(keyPEM, passphrase string) error {
	trimmed := strings.TrimSpace(keyPEM)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "PuTTY-User-Key-File") {
		return errors.New("PuTTY .ppk key format is not supported directly; export OpenSSH PEM format in PuTTYgen (Conversions -> Export OpenSSH key)")
	}
	if _, err := ssh.ParsePrivateKey([]byte(trimmed)); err == nil {
		return nil
	} else if strings.TrimSpace(passphrase) != "" {
		if _, pErr := ssh.ParsePrivateKeyWithPassphrase([]byte(trimmed), []byte(passphrase)); pErr == nil {
			return nil
		}
		return fmt.Errorf("invalid SSH private key: %w", err)
	} else {
		return fmt.Errorf("invalid SSH private key: %w", err)
	}
}

func (s *Server) decryptNodeSSHCreds(n db.ClusterVPSNode) (provisioner.SSHCredentials, error) {
	var creds provisioner.SSHCredentials
	if len(s.cfg.SecretKey) == 0 {
		return creds, nil
	}
	if strings.TrimSpace(n.EncryptedSSHPass) != "" {
		p, err := tgcrypto.DecryptSecretAESGCM(s.cfg.SecretKey, n.EncryptedSSHPass)
		if err != nil {
			return creds, fmt.Errorf("decrypt stored SSH password: %w", err)
		}
		creds.Password = p
	}
	if strings.TrimSpace(n.EncryptedSSHKey) != "" {
		k, err := tgcrypto.DecryptSecretAESGCM(s.cfg.SecretKey, n.EncryptedSSHKey)
		if err != nil {
			return creds, fmt.Errorf("decrypt stored SSH private key: %w", err)
		}
		creds.PrivateKey = k
	}
	return creds, nil
}

func (s *Server) resolveFleetNodeByHostWithCreds(ctx context.Context, hostParam string) (*db.ClusterVPSNode, provisioner.SSHCredentials, error) {
	target := strings.ToLower(strings.TrimSpace(hostParam))
	if target == "" {
		return nil, provisioner.SSHCredentials{}, errors.New("missing node host")
	}
	nodes, err := s.onboardStore.ListClusterVPSNodes(ctx)
	if err != nil {
		return nil, provisioner.SSHCredentials{}, err
	}
	for i := range nodes {
		u, uErr := url.Parse(nodes[i].NodeURL)
		h := strings.ToLower(strings.TrimSpace(nodes[i].SSHHost))
		uh := ""
		if uErr == nil {
			uh = strings.ToLower(u.Hostname())
		}
		if target == uh || target == h || target == strings.ToLower(nodes[i].NodeURL) {
			cp := nodes[i]
			creds, dErr := s.decryptNodeSSHCreds(cp)
			if dErr != nil {
				return nil, provisioner.SSHCredentials{}, dErr
			}
			return &cp, creds, nil
		}
	}
	return nil, provisioner.SSHCredentials{}, nil
}

func (s *Server) resolveConfiguredClusterURLByHost(hostParam string) string {
	if s.cfg == nil {
		return ""
	}
	target := strings.ToLower(strings.TrimSpace(hostParam))
	if target == "" {
		return ""
	}
	var all []string
	all = append(all, s.cfg.GetStreamWorkerNodes()...)
	all = append(all, s.cfg.GetEffectiveHybridWorkerNodes()...)
	all = append(all, s.cfg.GetStandbyWorkerNodes()...)
	all = append(all, s.cfg.GetWorkerNodes()...)
	for _, raw := range all {
		clean := strings.TrimRight(strings.TrimSpace(raw), "/")
		if clean == "" {
			continue
		}
		if strings.EqualFold(clean, target) {
			return clean
		}
		if u, err := url.Parse(clean); err == nil && strings.EqualFold(u.Hostname(), target) {
			return clean
		}
	}
	return ""
}

func (s *Server) isURLInMainCluster(nodeURL string) bool {
	if s.cfg == nil {
		return false
	}
	target := strings.TrimRight(strings.TrimSpace(nodeURL), "/")
	for _, list := range [][]string{
		s.cfg.GetStreamWorkerNodes(),
		s.cfg.GetEffectiveHybridWorkerNodes(),
		s.cfg.GetStandbyWorkerNodes(),
		s.cfg.GetWorkerNodes(),
	} {
		for _, item := range list {
			if strings.EqualFold(strings.TrimRight(strings.TrimSpace(item), "/"), target) {
				return true
			}
		}
	}
	return false
}

func inferServiceNameForNode(nodeURL, _ string) string {
	if u, err := url.Parse(nodeURL); err == nil {
		h := strings.ToLower(u.Hostname())
		if strings.HasPrefix(h, "node3.") || h == "node3" {
			return "tg-dirl-node3.service"
		}
	}
	return "tg-dirl.service"
}

func (s *Server) handleVPSFleetList(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	dbNodes, err := s.onboardStore.ListClusterVPSNodes(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	liveMap := make(map[string]state.RemoteNodeStatus)
	if s.nodes != nil {
		for _, st := range s.nodes.Statuses() {
			k := strings.ToLower(strings.TrimRight(strings.TrimSpace(st.URL), "/"))
			if k != "" {
				liveMap[k] = st
			}
		}
	}
	leasedCounts := make(map[string]int)
	if s.botCtrl != nil {
		sum := s.botCtrl.Summary(r.Context())
		for _, tok := range sum.Tokens {
			if k := strings.ToLower(strings.TrimRight(strings.TrimSpace(tok.LeasedNode), "/")); k != "" {
				leasedCounts[k]++
			}
		}
	}

	merged := make(map[string]FleetNodeView, len(dbNodes)+8)
	for _, n := range dbNodes {
		key := strings.ToLower(strings.TrimRight(strings.TrimSpace(n.NodeURL), "/"))
		v := n.View()
		merged[key] = FleetNodeView{
			ClusterVPSNodeView: v,
			Enrolled:           true,
			SSHLinked:          v.HasSSHPass || v.HasSSHKey,
		}
	}

	// Automatically surface Main's VPS worker tiers (stream_app + hybrid) so nodes like node3..node6
	// appear in VPS Fleet even before SSH credentials are attached; Koyeb standby nodes remain separate.
	addConfiguredVPS := func(rawURL, role string) {
		clean := strings.TrimRight(strings.TrimSpace(rawURL), "/")
		if clean == "" {
			return
		}
		key := strings.ToLower(clean)
		if _, exists := merged[key]; exists {
			return
		}
		host := clean
		if u, uErr := url.Parse(clean); uErr == nil && u.Hostname() != "" {
			host = u.Hostname()
		}
		merged[key] = FleetNodeView{
			ClusterVPSNodeView: db.ClusterVPSNodeView{
				NodeURL:     clean,
				SSHHost:     host,
				SSHPort:     22,
				SSHUser:     "root",
				Role:        db.NormalizeNodeRole(role),
				ServiceName: inferServiceNameForNode(clean, role),
				Arch:        "amd64",
				Status:      "unlinked",
			},
			Enrolled:  false,
			SSHLinked: false,
		}
	}
	if s.cfg != nil {
		for _, u := range s.cfg.GetStreamWorkerNodes() {
			addConfiguredVPS(u, "stream_app")
		}
		for _, u := range s.cfg.GetEffectiveHybridWorkerNodes() {
			addConfiguredVPS(u, "hybrid")
		}
	}

	views := make([]FleetNodeView, 0, len(merged))
	for key, item := range merged {
		if st, ok := liveMap[key]; ok {
			item.LiveHealthy = st.Healthy
			item.LiveVersion = st.Version
			item.LiveCommit = st.Commit
			if st.BotTotal > 0 || st.BotReady > 0 {
				item.LiveBots = fmt.Sprintf("%d/%d", st.BotReady, st.BotTotal)
			}
			if item.InstalledVersion == "" {
				item.InstalledVersion = st.Version
			}
			if item.InstalledCommit == "" {
				item.InstalledCommit = st.Commit
			}
		}
		item.LeasedBots = leasedCounts[key]
		views = append(views, item)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].NodeURL < views[j].NodeURL })

	bi := version.Current()
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes":       views,
		"github_repo": s.cfg.GetGitHubRepo(),
		"primary": map[string]any{
			"node_url":      s.cfg.GetBaseURL(),
			"version":       bi.Version,
			"commit":        bi.Commit,
			"version_label": bi.Label,
		},
	})
}

func (s *Server) upsertFleetNodeFromRequest(ctx context.Context, existing *db.ClusterVPSNode, req fleetNodeUpsertRequest) (db.ClusterVPSNode, int, error) {
	nodeURL := strings.TrimRight(strings.TrimSpace(req.NodeURL), "/")
	if nodeURL == "" && existing != nil {
		nodeURL = existing.NodeURL
	}
	if !strings.HasPrefix(strings.ToLower(nodeURL), "https://") {
		return db.ClusterVPSNode{}, http.StatusBadRequest, errors.New("node_url must start with https://")
	}
	if strings.TrimSpace(req.SSHHost) == "" {
		if existing != nil && existing.SSHHost != "" {
			req.SSHHost = existing.SSHHost
		} else if u, err := url.Parse(nodeURL); err == nil {
			req.SSHHost = u.Hostname()
		}
	}
	if strings.TrimSpace(req.SSHHost) == "" {
		return db.ClusterVPSNode{}, http.StatusBadRequest, errors.New("ssh_host is required")
	}

	rawPass := req.SSHPassword
	rawKey := req.SSHPrivateKey
	if err := validateSSHPrivateKey(rawKey, rawPass); err != nil {
		return db.ClusterVPSNode{}, http.StatusBadRequest, err
	}
	hasExistingCreds := existing != nil && hasSavedSSHCreds(*existing)
	if strings.TrimSpace(rawPass) == "" && strings.TrimSpace(rawKey) == "" && !hasExistingCreds {
		return db.ClusterVPSNode{}, http.StatusBadRequest, errors.New("ssh_password or ssh_private_key is required")
	}

	var encPass, encKey string
	if strings.TrimSpace(rawPass) != "" {
		ep, err := tgcrypto.EncryptSecretAESGCM(s.cfg.SecretKey, rawPass)
		if err != nil {
			return db.ClusterVPSNode{}, http.StatusInternalServerError, err
		}
		encPass = ep
	}
	if strings.TrimSpace(rawKey) != "" {
		ek, err := tgcrypto.EncryptSecretAESGCM(s.cfg.SecretKey, strings.TrimSpace(rawKey))
		if err != nil {
			return db.ClusterVPSNode{}, http.StatusInternalServerError, err
		}
		encKey = ek
	}

	port := req.SSHPort
	if port <= 0 || port > 65535 {
		if existing != nil && existing.SSHPort > 0 {
			port = existing.SSHPort
		} else {
			port = 22
		}
	}
	user := strings.TrimSpace(req.SSHUser)
	if user == "" {
		if existing != nil && existing.SSHUser != "" {
			user = existing.SSHUser
		} else {
			user = "root"
		}
	}
	roleInput := strings.TrimSpace(req.Role)
	if roleInput == "" && existing != nil {
		roleInput = existing.Role
	}
	role := db.NormalizeNodeRole(roleInput)
	svcName := strings.TrimSpace(req.ServiceName)
	if svcName == "" {
		if existing != nil && existing.ServiceName != "" {
			svcName = existing.ServiceName
		} else {
			svcName = inferServiceNameForNode(nodeURL, role)
		}
	}

	ver := ""
	commit := ""
	status := "attached"
	lastErr := ""
	if existing != nil {
		ver = existing.InstalledVersion
		commit = existing.InstalledCommit
	}
	if s.provisioner != nil {
		if hz, hErr := s.provisioner.VerifyPublicHealthz(ctx, nodeURL); hErr == nil {
			ver = hz.Version
			commit = hz.Commit
			status = "ready"
		} else {
			lastErr = hErr.Error()
		}
	}

	rec := db.ClusterVPSNode{
		NodeURL:          nodeURL,
		SSHHost:          strings.TrimSpace(req.SSHHost),
		SSHPort:          port,
		SSHUser:          user,
		EncryptedSSHPass: encPass,
		EncryptedSSHKey:  encKey,
		Role:             role,
		ServiceName:      svcName,
		Arch:             "amd64",
		InstalledCommit:  commit,
		InstalledVersion: ver,
		Status:           status,
		LastError:        lastErr,
	}
	if err := s.onboardStore.UpsertClusterVPSNode(ctx, rec); err != nil {
		return db.ClusterVPSNode{}, http.StatusInternalServerError, err
	}
	if req.RegisterInCluster || s.isURLInMainCluster(nodeURL) {
		_ = s.activateNodeInMain(ctx, nodeURL, role)
		if s.botCtrl != nil {
			_ = s.botCtrl.ReconcileOnce(ctx)
		}
	}
	saved, err := s.onboardStore.GetClusterVPSNode(ctx, nodeURL)
	if err == nil && saved != nil {
		return *saved, http.StatusOK, nil
	}
	return rec, http.StatusOK, nil
}

func (s *Server) handleVPSFleetAttachNode(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	var req fleetNodeUpsertRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	saved, code, err := s.upsertFleetNodeFromRequest(r.Context(), nil, req)
	if err != nil {
		writeJSON(w, code, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": saved.View()})
}

func (s *Server) handleVPSFleetUpdateNode(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	existing, _, err := s.resolveFleetNodeByHostWithCreds(r.Context(), r.PathValue("host"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if existing == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "fleet node not found"})
		return
	}
	var req fleetNodeUpsertRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	req.NodeURL = existing.NodeURL
	saved, code, uErr := s.upsertFleetNodeFromRequest(r.Context(), existing, req)
	if uErr != nil {
		writeJSON(w, code, map[string]any{"error": uErr.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": saved.View()})
}

type fleetUpgradeRequest struct {
	Stage            string `json:"stage"`
	CanaryCount      int    `json:"canary_count"`
	ExpectedCommit   string `json:"expected_commit"`
	SoakSec          int    `json:"soak_sec"`
	VerifyTLS        bool   `json:"verify_tls"`
	SkipIfSameCommit bool   `json:"skip_if_same_commit"`
	SkipErrored      bool   `json:"skip_errored"`
	CircuitBreaker   *bool  `json:"circuit_breaker"`
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r == nil || r.Body == nil {
		return nil
	}
	err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16384)).Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func selectFleetUpgradeTargets(nodes []db.ClusterVPSNode, stage string, canaryCount int, skipErrored bool) ([]db.ClusterVPSNode, []string) {
	var tier2Ready, tier1Ready, errored []db.ClusterVPSNode
	for _, n := range nodes {
		if !hasSavedSSHCreds(n) || strings.TrimSpace(n.SSHHost) == "" {
			continue
		}
		switch {
		case strings.EqualFold(strings.TrimSpace(n.Status), "error"):
			errored = append(errored, n)
		case strings.EqualFold(strings.TrimSpace(n.Role), "stream_app"):
			tier1Ready = append(tier1Ready, n)
		default:
			tier2Ready = append(tier2Ready, n)
		}
	}
	sortByURL := func(s []db.ClusterVPSNode) {
		sort.Slice(s, func(i, j int) bool { return s[i].NodeURL < s[j].NodeURL })
	}
	sortByURL(tier2Ready)
	sortByURL(tier1Ready)
	sortByURL(errored)

	var skippedErrored []string
	if skipErrored {
		for _, n := range errored {
			skippedErrored = append(skippedErrored, n.NodeURL)
		}
	}

	healthyOrdered := append([]db.ClusterVPSNode(nil), tier2Ready...)
	healthyOrdered = append(healthyOrdered, tier1Ready...)

	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "canary":
		if canaryCount <= 0 {
			canaryCount = 1
		}
		if canaryCount > len(healthyOrdered) {
			canaryCount = len(healthyOrdered)
		}
		return healthyOrdered[:canaryCount], skippedErrored
	case "rest":
		if skipErrored {
			return healthyOrdered, skippedErrored
		}
		return append(healthyOrdered, errored...), nil
	default:
		if skipErrored {
			return healthyOrdered, skippedErrored
		}
		return append(healthyOrdered, errored...), nil
	}
}

func (s *Server) upgradeSingleFleetNode(ctx context.Context, node db.ClusterVPSNode, creds provisioner.SSHCredentials, opts provisioner.UpgradeOptions) (provisioner.HealthzPayload, string, bool, error) {
	if optProv, ok := s.provisioner.(VPSProvisionerWithOptions); ok {
		return optProv.UpgradeNodeWithOptions(ctx, node, creds, opts)
	}
	hz, svcName, err := s.provisioner.UpgradeNodeWithCreds(ctx, node, creds)
	return hz, svcName, false, err
}

// splitFleetWaves5050 partitions targets into a 50% first wave and 50% second wave.
// For a single target it returns (targets, nil); for odd N >= 3 it puts N/2 in wave1 so >=50% stays on N-1.
func splitFleetWaves5050(targets []db.ClusterVPSNode) (wave1, wave2 []db.ClusterVPSNode) {
	n := len(targets)
	if n == 0 {
		return nil, nil
	}
	if n == 1 {
		return targets[:1], nil
	}
	half := n / 2
	return targets[:half], targets[half:]
}

func (s *Server) runFleetWaveBatch(
	ctx context.Context,
	list []db.ClusterVPSNode,
	stepOffset int,
	upOpts provisioner.UpgradeOptions,
	j *db.OnboardingJob,
	jobMu *sync.Mutex,
	snapshot func() db.OnboardingJob,
) (totalFail int, nonErroredFail int) {
	if len(list) == 0 {
		return 0, 0
	}
	const maxWaveConcurrency = 4
	sem := make(chan struct{}, maxWaveConcurrency)
	var wg sync.WaitGroup
	var failMu sync.Mutex

	for i, node := range list {
		wg.Add(1)
		go func(localIdx int, n db.ClusterVPSNode) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			stepIdx := stepOffset + localIdx
			jobMu.Lock()
			j.Steps[stepIdx].Status = "running"
			j.Steps[stepIdx].Message = "Downloading GitHub Release latest & verifying SHA256..."
			j.Steps[stepIdx].Tail = appendBoundedLogTail(j.Steps[stepIdx].Tail, time.Now().UTC().Format("15:04:05")+"  [ssh] Checking "+n.NodeURL+" release & backing up binary...", 40, 4096)
			j.Steps[stepIdx].UpdatedAt = time.Now().UTC()
			startSnap := snapshot()
			jobMu.Unlock()
			_ = s.onboardStore.UpdateOnboardingJob(ctx, startSnap)

			creds, dErr := s.decryptNodeSSHCreds(n)
			if dErr != nil {
				failMu.Lock()
				totalFail++
				if !strings.EqualFold(n.Status, "error") {
					nonErroredFail++
				}
				failMu.Unlock()

				jobMu.Lock()
				j.Steps[stepIdx].Status = "failed"
				j.Steps[stepIdx].Message = dErr.Error()
				j.Steps[stepIdx].Tail = appendBoundedLogTail(j.Steps[stepIdx].Tail, time.Now().UTC().Format("15:04:05")+"  [err] "+dErr.Error(), 40, 4096)
				j.Steps[stepIdx].UpdatedAt = time.Now().UTC()
				errSnap := snapshot()
				jobMu.Unlock()
				_ = s.onboardStore.UpdateOnboardingJob(ctx, errSnap)
				return
			}

			hz, svcName, skippedSame, uErr := s.upgradeSingleFleetNode(ctx, n, creds, upOpts)
			creds = provisioner.SSHCredentials{}
			if uErr != nil {
				_ = s.onboardStore.UpdateClusterVPSNodeStatus(ctx, n.NodeURL, "error", "", "", uErr.Error())
				failMu.Lock()
				totalFail++
				if !strings.EqualFold(n.Status, "error") {
					nonErroredFail++
				}
				failMu.Unlock()

				jobMu.Lock()
				j.Steps[stepIdx].Status = "failed"
				j.Steps[stepIdx].Message = uErr.Error()
				j.Steps[stepIdx].Tail = appendBoundedLogTail(j.Steps[stepIdx].Tail, time.Now().UTC().Format("15:04:05")+"  [err] "+uErr.Error(), 40, 4096)
				j.Steps[stepIdx].UpdatedAt = time.Now().UTC()
				doneSnap := snapshot()
				jobMu.Unlock()
				_ = s.onboardStore.UpdateOnboardingJob(ctx, doneSnap)
				return
			}

			_ = s.onboardStore.UpdateClusterVPSNodeStatus(ctx, n.NodeURL, "ready", hz.Commit, hz.Version, "")
			jobMu.Lock()
			j.Steps[stepIdx].Status = "done"
			if skippedSame {
				j.Steps[stepIdx].Message = fmt.Sprintf("Already up-to-date on %s (%s)", svcName, hz.Commit)
				j.Steps[stepIdx].Tail = appendBoundedLogTail(j.Steps[stepIdx].Tail, fmt.Sprintf("%s  [skip] %s already healthy on commit %s", time.Now().UTC().Format("15:04:05"), svcName, hz.Commit), 40, 4096)
			} else {
				j.Steps[stepIdx].Message = fmt.Sprintf("Upgraded %s -> v%s (%s)", svcName, hz.Version, hz.Commit)
				j.Steps[stepIdx].Tail = appendBoundedLogTail(j.Steps[stepIdx].Tail, fmt.Sprintf("%s  [ok] %s restarted & verified v%s (%s)", time.Now().UTC().Format("15:04:05"), svcName, hz.Version, hz.Commit), 40, 4096)
			}
			j.Steps[stepIdx].UpdatedAt = time.Now().UTC()
			okSnap := snapshot()
			jobMu.Unlock()
			_ = s.onboardStore.UpdateOnboardingJob(ctx, okSnap)
		}(i, node)
	}
	wg.Wait()
	return totalFail, nonErroredFail
}

func (s *Server) handleVPSFleetUpgradeAll(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) || s.provisioner == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "fleet provisioner unavailable"})
		return
	}
	var req fleetUpgradeRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid fleet upgrade payload"})
		return
	}
	stage := strings.ToLower(strings.TrimSpace(req.Stage))
	if stage == "" {
		stage = "all"
	}
	circuitBreaker := true
	if req.CircuitBreaker != nil {
		circuitBreaker = *req.CircuitBreaker
	}
	if req.SoakSec <= 0 && stage == "canary" {
		req.SoakSec = 10
	}
	skipSame := req.SkipIfSameCommit || (strings.TrimSpace(req.ExpectedCommit) != "" && (stage == "rest" || stage == "split" || stage == "all"))

	nodes, err := s.onboardStore.ListClusterVPSNodes(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	targets, skippedErrored := selectFleetUpgradeTargets(nodes, stage, req.CanaryCount, req.SkipErrored)
	if len(targets) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no fleet nodes with saved SSH credentials to upgrade (link SSH first)"})
		return
	}

	useSplitWaves := stage != "canary"
	wave1, wave2 := targets, []db.ClusterVPSNode(nil)
	if useSplitWaves {
		wave1, wave2 = splitFleetWaves5050(targets)
	}

	now := time.Now().UTC()
	hasWaveSplit := useSplitWaves && len(wave2) > 0
	capSteps := len(targets)
	if hasWaveSplit {
		capSteps++
	}
	steps := make([]db.OnboardingStep, 0, capSteps)
	for _, n := range wave1 {
		lbl := "Upgrade " + n.NodeURL
		if hasWaveSplit {
			lbl = "Wave 1 (50%) • Upgrade " + n.NodeURL
		} else if stage == "canary" {
			lbl = "Canary • Upgrade " + n.NodeURL
		}
		steps = append(steps, db.OnboardingStep{
			Key:       n.NodeURL,
			Label:     lbl,
			Status:    "pending",
			UpdatedAt: now,
		})
	}
	if hasWaveSplit {
		steps = append(steps, db.OnboardingStep{
			Key:       "__wave1_gate__",
			Label:     fmt.Sprintf("Wave 1 Health Gate (%d node(s))", len(wave1)),
			Status:    "pending",
			Message:   "Waiting for Wave 1 nodes to pass /healthz & soak before Wave 2",
			UpdatedAt: now,
		})
		for _, n := range wave2 {
			steps = append(steps, db.OnboardingStep{
				Key:       n.NodeURL,
				Label:     "Wave 2 (50%) • Upgrade " + n.NodeURL,
				Status:    "pending",
				UpdatedAt: now,
			})
		}
	}

	payloadBytes, _ := json.Marshal(map[string]any{
		"node_count":            len(targets),
		"wave1_count":           len(wave1),
		"wave2_count":           len(wave2),
		"wave_split":            hasWaveSplit,
		"job_type":              "upgrade_all",
		"stage":                 stage,
		"expected_commit":       strings.TrimSpace(req.ExpectedCommit),
		"skipped_errored_nodes": skippedErrored,
	})
	job := db.OnboardingJob{
		JobID:       newOnboardingJobID(),
		JobType:     "upgrade_all",
		Status:      "running",
		PayloadJSON: payloadBytes,
		Steps:       steps,
	}
	if err := s.onboardStore.CreateOnboardingJob(r.Context(), job); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	opts := provisioner.UpgradeOptions{
		ExpectedCommit:   strings.TrimSpace(req.ExpectedCommit),
		SoakDuration:     time.Duration(req.SoakSec) * time.Second,
		VerifyPublicTLS:  req.VerifyTLS,
		SkipIfSameCommit: skipSame,
	}
	jobCopy := job
	jobCopy.Steps = append([]db.OnboardingStep(nil), job.Steps...)
	jobCopy.PayloadJSON = append(json.RawMessage(nil), job.PayloadJSON...)

	go func(j db.OnboardingJob, w1, w2 []db.ClusterVPSNode, upOpts provisioner.UpgradeOptions, useCB bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		var jobMu sync.Mutex
		var failures int
		var tripped bool

		snapshot := func() db.OnboardingJob {
			cp := j
			cp.Steps = append([]db.OnboardingStep(nil), j.Steps...)
			cp.PayloadJSON = append(json.RawMessage(nil), j.PayloadJSON...)
			return cp
		}

		// Execute Wave 1 (bounded concurrency <= 4 so N-1 50%/majority capacity remains online in Wave 2).
		w1Fail, w1NonErrFail := s.runFleetWaveBatch(ctx, w1, 0, upOpts, &j, &jobMu, snapshot)
		failures += w1Fail
		if useCB && w1NonErrFail > 0 {
			tripped = true
		}

		if len(w2) > 0 {
			gateIdx := len(w1)
			w2Offset := len(w1) + 1
			if w1Fail > 0 && (tripped || useCB) {
				jobMu.Lock()
				j.Steps[gateIdx].Status = "failed"
				j.Steps[gateIdx].Message = fmt.Sprintf("Wave 1 health gate halted: %d of %d Wave 1 node(s) failed/rolled back", w1Fail, len(w1))
				j.Steps[gateIdx].Tail = appendBoundedLogTail(j.Steps[gateIdx].Tail, fmt.Sprintf("%s  [gate] Wave 1 failed (%d node(s)); Wave 2 preserved on N-1", time.Now().UTC().Format("15:04:05"), w1Fail), 40, 4096)
				j.Steps[gateIdx].UpdatedAt = time.Now().UTC()
				for k := range w2 {
					stIdx := w2Offset + k
					j.Steps[stIdx].Status = "skipped"
					j.Steps[stIdx].Message = "Circuit breaker opened after Wave 1 failure/rollback"
					j.Steps[stIdx].UpdatedAt = time.Now().UTC()
				}
				snap := snapshot()
				jobMu.Unlock()
				_ = s.onboardStore.UpdateOnboardingJob(ctx, snap)
			} else {
				jobMu.Lock()
				j.Steps[gateIdx].Status = "running"
				j.Steps[gateIdx].Message = fmt.Sprintf("Verifying cluster health across %d Wave 1 node(s)...", len(w1))
				j.Steps[gateIdx].UpdatedAt = time.Now().UTC()
				snapGateStart := snapshot()
				jobMu.Unlock()
				_ = s.onboardStore.UpdateOnboardingJob(ctx, snapGateStart)

				if s.nodes != nil {
					pCtx, cancelProbe := context.WithTimeout(ctx, 8*time.Second)
					_ = s.nodes.ProbeAll(pCtx)
					cancelProbe()
				}

				jobMu.Lock()
				j.Steps[gateIdx].Status = "done"
				j.Steps[gateIdx].Message = fmt.Sprintf("All %d Wave 1 node(s) healthy & soak-verified; releasing Wave 2 (%d node(s))", len(w1), len(w2))
				j.Steps[gateIdx].Tail = appendBoundedLogTail(j.Steps[gateIdx].Tail, fmt.Sprintf("%s  [gate] Wave 1 healthy (%d/%d) -> releasing Wave 2 (%d node(s))", time.Now().UTC().Format("15:04:05"), len(w1)-w1Fail, len(w1), len(w2)), 40, 4096)
				j.Steps[gateIdx].UpdatedAt = time.Now().UTC()
				snapGateDone := snapshot()
				jobMu.Unlock()
				_ = s.onboardStore.UpdateOnboardingJob(ctx, snapGateDone)

				w2Fail, w2NonErrFail := s.runFleetWaveBatch(ctx, w2, w2Offset, upOpts, &j, &jobMu, snapshot)
				failures += w2Fail
				if useCB && w2NonErrFail > 0 {
					tripped = true
				}
			}
		}

		jobMu.Lock()
		if failures > 0 {
			j.Status = "failed"
			if tripped {
				j.LastError = fmt.Sprintf("%d node(s) failed rolling upgrade (circuit breaker opened)", failures)
			} else {
				j.LastError = fmt.Sprintf("%d node(s) failed rolling upgrade", failures)
			}
		} else {
			j.Status = "completed"
			j.LastError = ""
		}
		finalSnap := snapshot()
		jobMu.Unlock()
		_ = s.onboardStore.UpdateOnboardingJob(ctx, finalSnap)

		badgeTxt, badgeCol := "CONVERGED", "ok"
		titleTxt := fmt.Sprintf("Fleet 50/50 Rollout Passed (%d node(s))", len(w1)+len(w2))
		subTxt := fmt.Sprintf("All targeted worker nodes passed health checks cleanly on job %s.", finalSnap.JobID)
		if failures > 0 {
			badgeTxt, badgeCol = "ROLLOUT FAIL", "err"
			titleTxt = fmt.Sprintf("Fleet Rollout Failed (%d failure(s))", failures)
			subTxt = finalSnap.LastError
		}
		targetTag := upOpts.ExpectedCommit
		if targetTag == "" {
			targetTag = "latest"
		}
		s.notifyCDRolloutEmail(badgeTxt, badgeCol, titleTxt, subTxt, [][2]string{
			{"Job ID", finalSnap.JobID},
			{"Expected Commit", targetTag},
			{"Wave 1 / Wave 2", fmt.Sprintf("%d / %d node(s)", len(w1), len(w2))},
			{"Failures", fmt.Sprintf("%d", failures)},
			{"Circuit Breaker", map[bool]string{true: "Enabled", false: "Disabled"}[useCB]},
			{"Finished (UTC)", time.Now().UTC().Format("2006-01-02 15:04:05")},
		})

		if s.nodes != nil {
			pCtx, cancelProbe := context.WithTimeout(ctx, 8*time.Second)
			_ = s.nodes.ProbeAll(pCtx)
			cancelProbe()
		}
	}(jobCopy, wave1, wave2, opts, circuitBreaker)

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":                   job,
		"skipped_errored_nodes": skippedErrored,
	})
}

func (s *Server) handleVPSFleetUpgradeOne(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) || s.provisioner == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "fleet provisioner unavailable"})
		return
	}
	var req fleetUpgradeRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid upgrade options JSON"})
		return
	}
	node, creds, err := s.resolveFleetNodeByHostWithCreds(r.Context(), r.PathValue("host"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if node == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "fleet node not found"})
		return
	}
	if strings.TrimSpace(creds.Password) == "" && strings.TrimSpace(creds.PrivateKey) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node has no saved SSH credentials"})
		return
	}
	opts := provisioner.UpgradeOptions{
		ExpectedCommit:   strings.TrimSpace(req.ExpectedCommit),
		SoakDuration:     time.Duration(req.SoakSec) * time.Second,
		VerifyPublicTLS:  req.VerifyTLS,
		SkipIfSameCommit: req.SkipIfSameCommit,
	}
	hz, svcName, skipped, uErr := s.upgradeSingleFleetNode(r.Context(), *node, creds, opts)
	if uErr != nil {
		_ = s.onboardStore.UpdateClusterVPSNodeStatus(r.Context(), node.NodeURL, "error", "", "", uErr.Error())
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": uErr.Error()})
		return
	}
	node.ServiceName = svcName
	node.InstalledCommit = hz.Commit
	node.InstalledVersion = hz.Version
	node.Status = "ready"
	node.LastError = ""
	_ = s.onboardStore.UpsertClusterVPSNode(r.Context(), *node)
	if s.nodes != nil {
		go func() {
			pCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_ = s.nodes.ProbeAll(pCtx)
		}()
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": node.View(), "health": hz, "skipped": skipped})
}

func (s *Server) handleAdminCDNotify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid notification JSON"})
		return
	}
	lowTitle := strings.ToLower(req.Title + " " + req.Body)
	badgeTxt, badgeCol := "CD UPDATE", "ok"
	if strings.Contains(lowTitle, "fail") || strings.Contains(lowTitle, "error") || strings.Contains(lowTitle, "halt") {
		badgeTxt, badgeCol = "CD FAILED", "err"
	} else if strings.Contains(lowTitle, "rollback") || strings.Contains(lowTitle, "warn") {
		badgeTxt, badgeCol = "ROLLBACK", "warn"
	}
	mailQueued := s.notifyCDRolloutEmail(badgeTxt, badgeCol, req.Title, req.Body, [][2]string{
		{"Source", "aurora-update-main"},
		{"Timestamp (UTC)", time.Now().UTC().Format("2006-01-02 15:04:05")},
	})

	alerter, ok := s.apkPubFn.(OwnerDeployAlerter)
	if !ok || alerter == nil {
		if mailQueued {
			writeJSON(w, http.StatusOK, map[string]any{"sent": false, "email_queued": true})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "telegram deploy alerter unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := alerter.SendOwnerDeployAlert(ctx, req.Title, req.Body); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "email_queued": mailQueued})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": true, "email_queued": mailQueued})
}

func (s *Server) handleVPSFleetRestartOne(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) || s.provisioner == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "fleet provisioner unavailable"})
		return
	}
	node, creds, err := s.resolveFleetNodeByHostWithCreds(r.Context(), r.PathValue("host"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if node == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "fleet node not found"})
		return
	}
	if strings.TrimSpace(creds.Password) == "" && strings.TrimSpace(creds.PrivateKey) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node has no saved SSH credentials"})
		return
	}
	hz, svcName, rErr := s.provisioner.RestartNodeWithCreds(r.Context(), *node, creds)
	if rErr != nil {
		_ = s.onboardStore.UpdateClusterVPSNodeStatus(r.Context(), node.NodeURL, "error", "", "", rErr.Error())
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": rErr.Error()})
		return
	}
	_ = s.onboardStore.UpdateClusterVPSNodeStatus(r.Context(), node.NodeURL, "ready", hz.Commit, hz.Version, "")
	writeJSON(w, http.StatusOK, map[string]any{"service_name": svcName, "health": hz})
}

func (s *Server) handleVPSFleetLogsOne(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) || s.provisioner == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "fleet provisioner unavailable"})
		return
	}
	node, creds, err := s.resolveFleetNodeByHostWithCreds(r.Context(), r.PathValue("host"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if node == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "fleet node not found"})
		return
	}
	if strings.TrimSpace(creds.Password) == "" && strings.TrimSpace(creds.PrivateKey) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node has no saved SSH credentials"})
		return
	}
	lines := 120
	if lq, qErr := strconv.Atoi(r.URL.Query().Get("lines")); qErr == nil && lq > 0 {
		lines = lq
	}
	logs, lErr := s.provisioner.FetchLogsWithCreds(r.Context(), *node, creds, lines)
	if lErr != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": lErr.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node_url": node.NodeURL, "logs": logs})
}

func (s *Server) handleVPSFleetDeleteOne(w http.ResponseWriter, r *http.Request) {
	if !s.requireOnboardingDeps(w) {
		return
	}
	hostParam := r.PathValue("host")
	node, creds, err := s.resolveFleetNodeByHostWithCreds(r.Context(), hostParam)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	targetURL := ""
	if node != nil {
		targetURL = node.NodeURL
	} else {
		targetURL = s.resolveConfiguredClusterURLByHost(hostParam)
	}
	if targetURL == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "node not found in fleet or Main cluster routing"})
		return
	}

	q := r.URL.Query()
	removeCluster := q.Get("remove_from_cluster") != "false"
	drainBots := q.Get("drain_bots") != "false"
	stopService := q.Get("stop_service") == "true"

	stoppedSvc := ""
	if stopService {
		if node == nil || (strings.TrimSpace(creds.Password) == "" && strings.TrimSpace(creds.PrivateKey) == "") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "cannot stop VPS service remotely without saved SSH credentials"})
			return
		}
		if s.provisioner == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "provisioner unavailable"})
			return
		}
		svc, dErr := s.provisioner.DecommissionNode(r.Context(), *node, creds)
		if dErr != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error": fmt.Sprintf("stop service over SSH failed (%v) — uncheck Stop Service to force remove from cluster only", dErr),
			})
			return
		}
		stoppedSvc = svc
	}

	if removeCluster {
		_ = s.removeNodeFromMain(targetURL)
	}

	var drainedLeases, clearedPins int64
	if drainBots && s.botCtrl != nil {
		drainedLeases, clearedPins, _ = s.botCtrl.ReleaseAndUnpinNode(r.Context(), targetURL)
	}
	if node != nil {
		if _, dErr := s.onboardStore.DeleteClusterVPSNode(r.Context(), node.NodeURL); dErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": dErr.Error()})
			return
		}
	}
	if s.nodes != nil {
		go func() {
			pCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_ = s.nodes.ProbeAll(pCtx)
		}()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"removed":         targetURL,
		"service_stopped": stoppedSvc,
		"drained_leases":  drainedLeases,
		"cleared_pins":    clearedPins,
	})
}
