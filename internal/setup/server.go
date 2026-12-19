package setup

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/provisioner"
	"tg-dirl/internal/web"
)

const setupSessionCookieName = "aurora_setup_sess"

// ApplyRequest contains the full validated configuration submitted at Wizard Step 4.
type ApplyRequest struct {
	ServerIP      string `json:"server_ip"`
	Domain        string `json:"domain"`
	Port          string `json:"port"`
	BrandName     string `json:"brand_name"`
	AdminUser     string `json:"admin_user"`
	AdminPassword string `json:"admin_password"`
	AppAccessKey  string `json:"app_access_key"`

	GitHubMode      string `json:"github_mode"`
	GitHubRepo      string `json:"github_repo"`
	GitHubToken     string `json:"github_token"`
	AutoUpdate      *bool  `json:"auto_update"`
	AutoUpdateFleet *bool  `json:"auto_update_fleet"`

	DBMode      string `json:"db_mode"`
	DatabaseURL string `json:"database_url"`

	APIID       int    `json:"api_id"`
	APIHash     string `json:"api_hash"`
	BotToken    string `json:"bot_token"`
	MultiTokens string `json:"multi_tokens"`
	LogChannel  string `json:"log_channel"`
	OwnerIDs    string `json:"owner_ids"`
	TMDBAPIKey  string `json:"tmdb_api_key"`
}

// ApplyResponse returns next-step transition URLs and step log after committing config.
type ApplyResponse struct {
	OK           bool     `json:"ok"`
	DryRun       bool     `json:"dry_run"`
	BaseURL      string   `json:"base_url"`
	HealthURL    string   `json:"health_url"`
	SSOURL       string   `json:"sso_url"`
	GitHubRepo      string   `json:"github_repo"`
	GitHubCustom    bool     `json:"github_custom"`
	AutoUpdate      bool     `json:"auto_update"`
	AutoUpdateFleet bool     `json:"auto_update_fleet"`
	DBMode          string   `json:"db_mode"`
	EnvOutPath   string   `json:"env_out_path"`
	Steps        []string `json:"steps"`
	Message      string   `json:"message"`
}

type authWindow struct {
	failures int
	resetAt  time.Time
}

// Server serves the Obsidian & Gold Web GUI Setup Wizard and applies Main Coordinator configuration.
type Server struct {
	opts       Options
	log        *zap.Logger
	setupToken string
	signer     *tgcrypto.Signer
	handler    http.Handler

	mu       sync.Mutex
	applying bool
	applied  bool
	attempts map[string]authWindow
}

// NewServer constructs an authenticated setup HTTP server ready to listen.
func NewServer(opts Options, log *zap.Logger) (*Server, error) {
	opts = opts.withDefaults()
	if log == nil {
		log = zap.NewNop()
	}
	tok := strings.TrimSpace(opts.SetupToken)
	if tok == "" {
		raw, err := os.ReadFile(opts.TokenFilePath)
		if err == nil {
			tok = strings.TrimSpace(string(raw))
		}
	}
	if tok == "" {
		gen, err := generateHexSecret(16)
		if err != nil {
			return nil, fmt.Errorf("generate setup token: %w", err)
		}
		tok = gen
		if !opts.DryRun {
			if wErr := writeFileAtomic(opts.TokenFilePath, "0600", []byte(tok+"\n")); wErr != nil {
				return nil, fmt.Errorf("write setup token file: %w", wErr)
			}
		}
	}

	ephemKey := make([]byte, 32)
	if _, err := rand.Read(ephemKey); err != nil {
		return nil, err
	}

	s := &Server{
		opts:       opts,
		log:        log.Named("setup"),
		setupToken: tok,
		signer:     tgcrypto.NewSigner(ephemKey),
		attempts:   make(map[string]authWindow),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /health", s.handleHealthz)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET /assets/icons/{name}", s.handleIcon)
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("POST /setup/api/auth", s.handleAuth)
	mux.HandleFunc("GET /setup/api/preflight", s.requireAuth(s.handlePreflight))
	mux.HandleFunc("POST /setup/api/check-domain", s.requireAuth(s.handleCheckDomain))
	mux.HandleFunc("POST /setup/api/check-github", s.requireAuth(s.handleCheckGitHub))
	mux.HandleFunc("POST /setup/api/test-db", s.requireAuth(s.handleTestDB))
	mux.HandleFunc("POST /setup/api/test-telegram", s.requireAuth(s.handleTestTelegram))
	mux.HandleFunc("POST /setup/api/apply", s.requireAuth(s.handleApply))

	s.handler = mux
	return s, nil
}

// Token returns the active one-time setup bootstrap token.
func (s *Server) Token() string {
	return s.setupToken
}

// Handler returns the http.Handler for ServeHTTP or ListenAndServe.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ListenAndServe binds the configured ListenAddr and blocks until ctx cancels or HTTP server fails.
func (s *Server) ListenAndServe(ctx context.Context) error {
	httpSrv := &http.Server{
		Addr:              s.opts.ListenAddr,
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	select {
	case <-ctx.Done():
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shCtx)
	case err := <-errCh:
		return err
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	applied := s.applied
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":     "ok",
		"mode":       "setup",
		"configured": false,
		"applied":    applied,
		"dry_run":    s.opts.DryRun,
	})
}

func (s *Server) handleFavicon(w http.ResponseWriter, _ *http.Request) {
	b, ct, ok := web.BrandIconAsset("auroraplay.ico")
	if !ok {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(b)
}

func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	b, ct, ok := web.BrandIconAsset(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(b)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if qTok := strings.TrimSpace(r.URL.Query().Get("token")); qTok != "" {
		ip := clientIPKey(r)
		if s.isLocked(ip) {
			http.Error(w, "Too many failed setup token attempts; wait 5 minutes.", http.StatusTooManyRequests)
			return
		}
		if s.matchesToken(qTok) {
			s.clearAttempts(ip)
			if err := s.setSessionCookie(w, r); err != nil {
				http.Error(w, "failed issuing setup session", http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		s.recordFailure(ip)
	}

	if !s.isAuthenticated(r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(setupGateHTML))
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(web.SetupHTML())
}

func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	ip := clientIPKey(r)
	if s.isLocked(ip) {
		writeSetupJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many failed setup token attempts. Wait 5 minutes."})
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}
	if !s.matchesToken(req.Token) {
		s.recordFailure(ip)
		writeSetupJSON(w, http.StatusUnauthorized, map[string]any{"error": "Invalid setup token. Run `sudo cat /etc/tg-dirl/setup.token` on your VPS."})
		return
	}
	s.clearAttempts(ip)
	if err := s.setSessionCookie(w, r); err != nil {
		writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed issuing setup session"})
		return
	}
	writeSetupJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePreflight(w http.ResponseWriter, r *http.Request) {
	info := InspectSystem(r.Context(), s.opts)
	writeSetupJSON(w, http.StatusOK, info)
}

func (s *Server) handleCheckDomain(w http.ResponseWriter, r *http.Request) {
	var req DomainCheckRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid domain check JSON"})
		return
	}
	res := CheckDomain(r.Context(), s.opts, req)
	writeSetupJSON(w, http.StatusOK, res)
}

func (s *Server) handleCheckGitHub(w http.ResponseWriter, r *http.Request) {
	var req GitHubCheckRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid GitHub check JSON"})
		return
	}
	res := CheckGitHubRepo(r.Context(), s.opts, req)
	writeSetupJSON(w, http.StatusOK, res)
}

func (s *Server) handleTestDB(w http.ResponseWriter, r *http.Request) {
	var req DBTestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid database test JSON"})
		return
	}
	res := TestDatabase(r.Context(), s.opts, req)
	writeSetupJSON(w, http.StatusOK, res)
}

func (s *Server) handleTestTelegram(w http.ResponseWriter, r *http.Request) {
	var req TelegramTestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid Telegram test JSON"})
		return
	}
	res := TestTelegram(r.Context(), s.opts, req)
	writeSetupJSON(w, http.StatusOK, res)
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	var req ApplyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid setup payload"})
		return
	}

	s.mu.Lock()
	if s.applying {
		s.mu.Unlock()
		writeSetupJSON(w, http.StatusConflict, map[string]any{"error": "installation already in progress"})
		return
	}
	if s.applied {
		s.mu.Unlock()
		writeSetupJSON(w, http.StatusConflict, map[string]any{"error": "setup already completed and transitioning to Main"})
		return
	}
	s.applying = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.applying = false
		s.mu.Unlock()
	}()

	ctx := r.Context()
	sys := InspectSystem(ctx, s.opts)
	if !sys.MeetsMinimums {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "Host does not meet minimum OS/RAM/disk requirements."})
		return
	}

	// 1. Validate Non-Proxied Domain + VPS Public IP.
	domRes := CheckDomain(ctx, s.opts, DomainCheckRequest{
		Domain:   req.Domain,
		ServerIP: req.ServerIP,
	})
	if !domRes.OK {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": domRes.Message, "remediation": domRes.Remediation})
		return
	}

	// 2. Validate GitHub Updates / CI/CD repository choice.
	ghMode := strings.ToLower(strings.TrimSpace(req.GitHubMode))
	if ghMode != "custom" {
		ghMode = "upstream"
	}
	ghRes := CheckGitHubRepo(ctx, s.opts, GitHubCheckRequest{
		Mode:  ghMode,
		Repo:  req.GitHubRepo,
		Token: req.GitHubToken,
	})
	if !ghRes.OK {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": ghRes.Message})
		return
	}

	// 3. Validate Telegram Credentials + Bot Admin Rights in LOG_CHANNEL.
	tgRes := TestTelegram(ctx, s.opts, TelegramTestRequest{
		APIID:       req.APIID,
		APIHash:     req.APIHash,
		BotToken:    req.BotToken,
		MultiTokens: req.MultiTokens,
		LogChannel:  req.LogChannel,
		OwnerIDs:    req.OwnerIDs,
	})
	if !tgRes.OK {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": tgRes.Message})
		return
	}

	owners, err := parseCommaInt64List(req.OwnerIDs)
	if err != nil {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "OWNER_IDS invalid: " + err.Error()})
		return
	}

	// 4. Validate Admin credentials.
	adminUser := cleanLine(req.AdminUser)
	if adminUser == "" {
		adminUser = "admin"
	}
	adminPass := cleanLine(req.AdminPassword)
	if len(adminPass) < 6 {
		writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": "Admin password must be at least 6 characters."})
		return
	}

	// 5. Provision or Verify Database.
	steps := []string{
		fmt.Sprintf("Verified non-proxied DNS %s -> %s", domRes.Domain, domRes.ServerIP),
		fmt.Sprintf("Verified GitHub repository %s", ghRes.Repo),
		tgRes.Message,
	}

	dbMode := normalizeDBMode(req.DBMode)
	dbURL := ""
	switch dbMode {
	case "local":
		dbCheck := TestDatabase(ctx, s.opts, DBTestRequest{Mode: "local"})
		if !dbCheck.OK {
			writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": dbCheck.Message})
			return
		}
		if s.opts.DryRun {
			dbURL = "postgres://auroraplay:dry-run@127.0.0.1:5432/auroraplay?sslmode=disable"
			steps = append(steps, "[dry-run] Would install local PostgreSQL and initialize database 'auroraplay'")
		} else {
			dsn, pgErr := provisionLocalPostgreSQL(ctx, s.opts, sys.RAMTotalMiB)
			if pgErr != nil {
				writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": pgErr.Error()})
				return
			}
			dbURL = dsn
			steps = append(steps, "Installed local PostgreSQL & verified schema migrations cleanly")
		}
	case "remote":
		dbCheck := TestDatabase(ctx, s.opts, DBTestRequest{Mode: "remote", DatabaseURL: req.DatabaseURL})
		if !dbCheck.OK {
			writeSetupJSON(w, http.StatusBadRequest, map[string]any{"error": dbCheck.Message})
			return
		}
		dbURL = cleanLine(req.DatabaseURL)
		steps = append(steps, "Verified external PostgreSQL connectivity & schema migrations")
	default:
		steps = append(steps, "Using Local JSON persistence (no PostgreSQL)")
	}

	// 6. Render & write config artifacts atomically.
	secretHex, err := generateHexSecret(32)
	if err != nil {
		writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed generating SECRET_KEY"})
		return
	}

	port := cleanLine(req.Port)
	if port == "" {
		port = defaultSetupPort
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum <= 0 || portNum > 65535 {
		port = defaultSetupPort
		portNum = 8080
	}

	ghToken := ""
	if ghMode == "custom" {
		ghToken = cleanLine(req.GitHubToken)
	}
	autoUpdate := true
	if req.AutoUpdate != nil {
		autoUpdate = *req.AutoUpdate
	}
	autoUpdateFleet := autoUpdate
	if req.AutoUpdateFleet != nil {
		autoUpdateFleet = autoUpdate && *req.AutoUpdateFleet
	}

	envContent := RenderMainEnvFile(RenderEnvParams{
		ServerIP:        domRes.ServerIP,
		Domain:          domRes.Domain,
		Port:            port,
		BrandName:       req.BrandName,
		AdminUser:       adminUser,
		AdminPassword:   adminPass,
		AppAccessKey:    req.AppAccessKey,
		SecretKeyHex:    secretHex,
		DatabaseURL:     dbURL,
		GitHubRepo:      ghRes.Repo,
		GitHubToken:     ghToken,
		AutoUpdate:      autoUpdate,
		AutoUpdateFleet: autoUpdateFleet,
		APIID:           req.APIID,
		APIHash:         req.APIHash,
		BotToken:        req.BotToken,
		MultiTokens:     splitCleanTokens(req.MultiTokens, req.BotToken),
		LogChannel:      req.LogChannel,
		OwnerIDs:        owners,
		TMDBAPIKey:      req.TMDBAPIKey,
		RAMTotalMiB:     sys.RAMTotalMiB,
	})
	caddyContent := provisioner.RenderCaddyfile(domRes.Domain, portNum)
	unitContent := RenderMainSystemdUnit(s.opts.EnvOutPath, sys.RAMTotalMiB, dbMode == "local")

	if err := writeFileAtomic(s.opts.EnvOutPath, "0600", []byte(envContent)); err != nil {
		writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": fmt.Sprintf("write %s: %v", s.opts.EnvOutPath, err)})
		return
	}
	steps = append(steps, fmt.Sprintf("Wrote %s (0600)", s.opts.EnvOutPath))

	if s.opts.DryRun {
		steps = append(steps, fmt.Sprintf("[dry-run] Would write Caddyfile (%s -> 127.0.0.1:%d) & tg-dirl.service (GOMEMLIMIT=%dMiB)", domRes.Domain, portNum, sys.GoMemLimitMiB))
	} else {
		if err := os.MkdirAll("/opt/tg-dirl/data/sessions", 0755); err != nil {
			writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if err := writeFileAtomic(s.opts.CaddyfilePath, "0644", []byte(caddyContent)); err != nil {
			writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": fmt.Sprintf("write %s: %v", s.opts.CaddyfilePath, err)})
			return
		}
		unitPath := filepath.Join(s.opts.SystemdDir, "tg-dirl.service")
		if err := writeFileAtomic(unitPath, "0644", []byte(unitContent)); err != nil {
			writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": fmt.Sprintf("write %s: %v", unitPath, err)})
			return
		}
		steps = append(steps, fmt.Sprintf("Configured Caddy HTTPS (%s) & tg-dirl.service (GOMEMLIMIT=%dMiB)", domRes.Domain, sys.GoMemLimitMiB))
	}

	// 7. Mint one-time Admin SSO redirect targeting /ops/onboarding.
	ssoTok, err := tgcrypto.NewSigner([]byte(secretHex)).SignAdminSSO("cli:setup", 30*time.Minute)
	if err != nil {
		writeSetupJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed signing admin SSO link"})
		return
	}
	baseURL := "https://" + domRes.Domain
	ssoURL := baseURL + "/sso/" + url.PathEscape(ssoTok) + "?next=onboarding"

	s.mu.Lock()
	s.applied = true
	s.mu.Unlock()

	if !s.opts.DryRun {
		steps = append(steps, "Launching tg-dirl.service & reloading Caddy Automatic HTTPS...")
		if s.opts.ScheduleCutover != nil {
			s.opts.ScheduleCutover(1500 * time.Millisecond)
		} else {
			go s.runSystemdCutover(1500*time.Millisecond, autoUpdate)
		}
	}

	writeSetupJSON(w, http.StatusOK, ApplyResponse{
		OK:              true,
		DryRun:          s.opts.DryRun,
		BaseURL:         baseURL,
		HealthURL:       baseURL + "/healthz",
		SSOURL:          ssoURL,
		GitHubRepo:      ghRes.Repo,
		GitHubCustom:    ghMode == "custom",
		AutoUpdate:      autoUpdate,
		AutoUpdateFleet: autoUpdateFleet,
		DBMode:          dbMode,
		EnvOutPath:   s.opts.EnvOutPath,
		Steps:        steps,
		Message:      "Configuration saved cleanly! Starting Main Coordinator and provisioning TLS...",
	})
}

func (s *Server) runSystemdCutover(delay time.Duration, autoUpdate bool) {
	time.Sleep(delay)

	setupUnitPath := filepath.Join(s.opts.SystemdDir, "tg-dirl-setup.service")
	cutoverScript := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
sleep 1
systemctl stop tg-dirl-setup.service >/dev/null 2>&1 || true
systemctl disable tg-dirl-setup.service >/dev/null 2>&1 || true
rm -f %s %s
systemctl daemon-reload
systemctl enable --now tg-dirl.service
if [ %t = true ]; then
  systemctl enable --now aurora-autoupdate.timer >/dev/null 2>&1 || true
else
  systemctl disable --now aurora-autoupdate.timer >/dev/null 2>&1 || true
fi
systemctl reload caddy 2>/dev/null || systemctl restart caddy
`, shellSingleQuote(s.opts.TokenFilePath), shellSingleQuote(setupUnitPath), autoUpdate)

	scriptPath := "/tmp/aurora-setup-cutover.sh"
	if err := writeFileAtomic(scriptPath, "0755", []byte(cutoverScript)); err != nil {
		s.log.Error("Failed writing cutover script", zap.Error(err))
		return
	}

	// Escape tg-dirl-setup.service cgroup via systemd-run so stopping setup unit never kills cutover.
	if _, err := exec.LookPath("systemd-run"); err == nil {
		cmd := exec.Command("systemd-run", "--no-block", "--unit=aurora-setup-cutover", "/bin/bash", scriptPath)
		if out, rErr := cmd.CombinedOutput(); rErr != nil {
			s.log.Error("systemd-run cutover failed; trying detached setsid", zap.Error(rErr), zap.ByteString("out", out))
		} else {
			return
		}
	}
	cmd := exec.Command("setsid", "/bin/bash", scriptPath)
	_ = cmd.Start()
}

func (s *Server) matchesToken(candidate string) bool {
	c := strings.TrimSpace(candidate)
	if len(c) == 0 || len(s.setupToken) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c), []byte(s.setupToken)) == 1
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request) error {
	tok, err := s.signer.SignAdminSession("setup:owner", 4*time.Hour)
	if err != nil {
		return err
	}
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     setupSessionCookieName,
		Value:    tok,
		Path:     "/",
		MaxAge:   int((4 * time.Hour).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
	})
	return nil
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	c, err := r.Cookie(setupSessionCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return false
	}
	sub, err := s.signer.VerifyAdminSession(c.Value)
	return err == nil && sub == "setup:owner"
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthenticated(r) {
			writeSetupJSON(w, http.StatusUnauthorized, map[string]any{"error": "setup session expired or missing; reload with your ?token=... link"})
			return
		}
		next(w, r)
	}
}

func (s *Server) isLocked(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.attempts[ip]
	if !ok {
		return false
	}
	if time.Now().After(w.resetAt) {
		delete(s.attempts, ip)
		return false
	}
	return w.failures >= 12
}

func (s *Server) recordFailure(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	w := s.attempts[ip]
	if now.After(w.resetAt) {
		w = authWindow{failures: 0, resetAt: now.Add(5 * time.Minute)}
	}
	w.failures++
	s.attempts[ip] = w
}

func (s *Server) clearAttempts(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.attempts, ip)
}

func clientIPKey(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first := strings.TrimSpace(strings.SplitN(xff, ",", 2)[0]); first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func writeSetupJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

const setupGateHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>AuroraPlay — Unlock Setup Wizard</title>
  <link rel="icon" href="/favicon.ico?v=prism" sizes="any">
  <style>
    * { box-sizing: border-box; }
    body {
      margin: 0; min-height: 100dvh; display: grid; place-items: center; padding: 20px;
      background: radial-gradient(700px 320px at 50% 0%, rgba(223,192,83,.14), transparent 65%), #05070e;
      color: #f1f5f9; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Inter, sans-serif;
    }
    .card {
      width: 100%; max-width: 440px; padding: 28px; border-radius: 18px;
      background: rgba(17,24,39,.86); border: 1px solid rgba(223,192,83,.28);
      box-shadow: 0 24px 60px rgba(0,0,0,.6);
    }
    .brand { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
    .brand img { width: 42px; height: 42px; border-radius: 10px; }
    h1 { margin: 0; font-size: 1.25rem; font-weight: 700; }
    p { margin: 0 0 18px; color: #94a3b8; font-size: .88rem; line-height: 1.5; }
    input {
      width: 100%; padding: 11px 13px; border-radius: 10px; border: 1px solid rgba(148,163,184,.25);
      background: rgba(15,23,42,.8); color: #f1f5f9; font-family: ui-monospace, monospace; font-size: .9rem;
      margin-bottom: 12px;
    }
    input:focus { outline: none; border-color: #dfc053; }
    button {
      width: 100%; padding: 11px 16px; border: 0; border-radius: 10px; cursor: pointer;
      background: linear-gradient(135deg, #dfc053, #c49c2f); color: #0b0e14;
      font-weight: 700; font-size: .92rem;
    }
    .err { color: #f87171; font-size: .84rem; margin-top: 10px; min-height: 1.2em; }
    code { color: #dfc053; }
  </style>
</head>
<body>
  <main class="card">
    <div class="brand">
      <img src="/assets/icons/auroraplay_128.png?v=prism" alt="">
      <div>
        <h1>AuroraPlay Setup Gate</h1>
        <div style="color:#94a3b8;font-size:.8rem;">Fresh VPS Bootstrap</div>
      </div>
    </div>
    <p>Open the tokenized URL printed in your SSH terminal, or paste the one-time token from <code>sudo cat /etc/tg-dirl/setup.token</code>.</p>
    <form id="f">
      <input id="tok" type="password" placeholder="Paste setup token..." autocomplete="off" required>
      <button type="submit">Unlock Setup Wizard</button>
      <div id="err" class="err"></div>
    </form>
  </main>
  <script>
    document.getElementById('f').addEventListener('submit', async (e) => {
      e.preventDefault();
      const errEl = document.getElementById('err');
      errEl.textContent = '';
      const res = await fetch('/setup/api/auth', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: document.getElementById('tok').value.trim() }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        errEl.textContent = data.error || 'Authentication failed';
        return;
      }
      window.location.href = '/';
    });
  </script>
</body>
</html>
`
