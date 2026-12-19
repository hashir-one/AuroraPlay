package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
)

type fleetUpgradeCLIOptions struct {
	EnvPath        string
	BaseURL        string
	Stage          string
	CanaryCount    int
	ExpectedCommit string
	Soak           time.Duration
	Timeout        time.Duration
	FleetStrict    bool
}

type localAdminClient struct {
	baseURL       string
	adminBase     string
	sessionCookie *http.Cookie
	http          *http.Client
}

type fleetNodeListItem struct {
	NodeURL         string `json:"node_url"`
	SSHHost         string `json:"ssh_host"`
	HasSSHPass      bool   `json:"has_ssh_pass"`
	HasSSHKey       bool   `json:"has_ssh_key"`
	SSHLinked       bool   `json:"ssh_linked"`
	Role            string `json:"role"`
	Status          string `json:"status"`
	InstalledCommit string `json:"installed_commit"`
	LiveHealthy     bool   `json:"live_healthy"`
	LiveCommit      string `json:"live_commit"`
}

type remoteHealthzResp struct {
	Status      string  `json:"status"`
	Ready       *bool   `json:"ready,omitempty"`
	Standby     bool    `json:"standby,omitempty"`
	Version     string  `json:"version"`
	Commit      string  `json:"commit"`
	BotReady    int     `json:"bot_ready"`
	UptimeSec   int64   `json:"uptime_sec"`
	ErrorRate1m float64 `json:"error_rate_1m"`
}

func resolveCLIEnvPath(envPath string) string {
	if envPath == ".env" || strings.TrimSpace(envPath) == "" {
		envPath = ".env"
		if _, stErr := os.Stat(envPath); errors.Is(stErr, os.ErrNotExist) {
			const systemdEnv = "/etc/tg-dirl/tg-dirl.env"
			if _, sysErr := os.Stat(systemdEnv); sysErr == nil {
				return systemdEnv
			}
		}
	}
	return envPath
}

func loadLocalAdminConfig(envPath string) (*config.Config, error) {
	resolved := resolveCLIEnvPath(envPath)
	cfg, err := config.Load(resolved)
	if err != nil {
		return nil, err
	}
	if cfg.DatabaseURL != "" {
		dbCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		if pgStore, dbErr := db.Open(dbCtx, cfg.DatabaseURL, zap.NewNop()); dbErr == nil {
			_ = cfg.AttachSettingsBackend(dbCtx, pgStore)
			pgStore.Close()
		}
		cancel()
	}
	if len(cfg.SecretKey) == 0 {
		return nil, errors.New("SECRET_KEY is not configured or persisted yet; start server once first")
	}
	return cfg, nil
}

func openLocalAdminSession(ctx context.Context, envPath, baseOverride string) (*localAdminClient, error) {
	cfg, err := loadLocalAdminConfig(envPath)
	if err != nil {
		return nil, err
	}
	baseURL := strings.TrimRight(strings.TrimSpace(baseOverride), "/")
	if baseURL == "" {
		port := strings.TrimSpace(cfg.Port)
		if port == "" {
			port = "8080"
		}
		baseURL = "http://127.0.0.1:" + port
	}

	tok, err := tgcrypto.NewSigner(cfg.SecretKey).SignAdminSSO("cli:cd", 2*time.Minute)
	if err != nil {
		return nil, err
	}

	noRedirectHTTP := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/sso/"+url.PathEscape(tok), nil)
	if err != nil {
		return nil, err
	}
	resp, err := noRedirectHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("local SSO exchange failed: %w", err)
	}
	_ = resp.Body.Close()

	var sessCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Value != "" {
			sessCookie = c
			break
		}
	}
	if sessCookie == nil {
		return nil, fmt.Errorf("local SSO returned status %d without admin session cookie", resp.StatusCode)
	}

	adminBase := cfg.GetAdminPath()
	if loc := strings.TrimSpace(resp.Header.Get("Location")); loc != "" {
		if parsed, pErr := url.Parse(loc); pErr == nil && parsed.Path != "" {
			adminBase = parsed.Path
		}
	}
	adminBase = "/" + strings.Trim(strings.TrimSpace(adminBase), "/")
	if adminBase == "/" {
		adminBase = "/ops"
	}

	return &localAdminClient{
		baseURL:       baseURL,
		adminBase:     adminBase,
		sessionCookie: sessCookie,
		http:          &http.Client{Timeout: 4 * time.Minute},
	}, nil
}

func (c *localAdminClient) doJSON(ctx context.Context, method, path string, reqBody, dst any) (int, []byte, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+c.adminBase+path, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.sessionCookie != nil {
		req.AddCookie(c.sessionCookie)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	_ = resp.Body.Close()
	if dst != nil && len(rawResp) > 0 && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(rawResp, dst); err != nil {
			return resp.StatusCode, rawResp, err
		}
	}
	return resp.StatusCode, rawResp, nil
}

func commitMatchesCLI(got, want string) bool {
	g := strings.ToLower(strings.TrimSpace(got))
	w := strings.ToLower(strings.TrimSpace(want))
	if g == "" || w == "" {
		return false
	}
	return g == w || strings.HasPrefix(g, w) || strings.HasPrefix(w, g)
}

func hasNodeSSH(n fleetNodeListItem) bool {
	return (n.SSHLinked || n.HasSSHPass || n.HasSSHKey) && strings.TrimSpace(n.SSHHost) != ""
}

func selectCanaryNodes(nodes []fleetNodeListItem, count int) []fleetNodeListItem {
	var tier2, tier1 []fleetNodeListItem
	for _, n := range nodes {
		if !hasNodeSSH(n) || strings.EqualFold(strings.TrimSpace(n.Status), "error") {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(n.Role), "stream_app") {
			tier1 = append(tier1, n)
		} else {
			tier2 = append(tier2, n)
		}
	}
	sort.Slice(tier2, func(i, j int) bool { return tier2[i].NodeURL < tier2[j].NodeURL })
	sort.Slice(tier1, func(i, j int) bool { return tier1[i].NodeURL < tier1[j].NodeURL })
	ordered := append(tier2, tier1...)
	if count <= 0 {
		count = 1
	}
	if count > len(ordered) {
		count = len(ordered)
	}
	return ordered[:count]
}

func extractNodeHostParam(rawURL string) string {
	if u, err := url.Parse(strings.TrimSpace(rawURL)); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rawURL), "https://"), "http://")
	trimmed = strings.SplitN(trimmed, "/", 2)[0]
	return trimmed
}

func fetchPublicNodeHealthz(ctx context.Context, client *http.Client, nodeURL string) (remoteHealthzResp, error) {
	target := strings.TrimRight(strings.TrimSpace(nodeURL), "/") + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return remoteHealthzResp{}, err
	}
	req.Header.Set("User-Agent", "AuroraPlay-CD/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return remoteHealthzResp{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return remoteHealthzResp{}, fmt.Errorf("HTTP %d from %s", resp.StatusCode, target)
	}
	var hz remoteHealthzResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&hz); err != nil {
		return remoteHealthzResp{}, err
	}
	return hz, nil
}

func verifyCanaryNodeHealth(ctx context.Context, client *localAdminClient, nodeURL, expectedCommit string, soak time.Duration) error {
	pubHTTP := &http.Client{Timeout: 8 * time.Second}
	var firstHZ remoteHealthzResp
	deadline := time.Now().Add(45 * time.Second)
	var lastErr error
	for {
		hz, err := fetchPublicNodeHealthz(ctx, pubHTTP, nodeURL)
		if err == nil {
			readyOK := strings.EqualFold(hz.Status, "ok") && (hz.Ready == nil || *hz.Ready)
			if readyOK && (expectedCommit == "" || commitMatchesCLI(hz.Commit, expectedCommit)) {
				firstHZ = hz
				lastErr = nil
				break
			}
			lastErr = fmt.Errorf("status=%q ready=%v commit=%q (want %q)", hz.Status, hz.Ready, hz.Commit, expectedCommit)
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("canary public /healthz failed on %s: %v", nodeURL, lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}

	if soak > 0 {
		fmt.Printf("[cd-canary] Waiting %s post-boot soak on %s (commit %s)...\n", soak, nodeURL, firstHZ.Commit)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(soak):
		}
		soakHZ, err := fetchPublicNodeHealthz(ctx, pubHTTP, nodeURL)
		if err != nil {
			return fmt.Errorf("canary soak probe failed on %s: %w", nodeURL, err)
		}
		if !strings.EqualFold(soakHZ.Status, "ok") || (soakHZ.Ready != nil && !*soakHZ.Ready) {
			return fmt.Errorf("canary soak readiness lost on %s: status=%q", nodeURL, soakHZ.Status)
		}
		if expectedCommit != "" && !commitMatchesCLI(soakHZ.Commit, expectedCommit) {
			return fmt.Errorf("canary soak commit changed unexpectedly on %s: %q", nodeURL, soakHZ.Commit)
		}
		if firstHZ.UptimeSec > 0 && soakHZ.UptimeSec > 0 && soakHZ.UptimeSec < firstHZ.UptimeSec {
			return fmt.Errorf("canary crash-loop detected on %s (uptime %ds -> %ds)", nodeURL, firstHZ.UptimeSec, soakHZ.UptimeSec)
		}
	}

	// Confirm Main Coordinator sees Canary healthy via /api/overview (non-fatal retry up to 8s for 4s heartbeat).
	ovDeadline := time.Now().Add(8 * time.Second)
	targetClean := strings.ToLower(strings.TrimRight(strings.TrimSpace(nodeURL), "/"))
	for {
		var ov struct {
			RemoteWorkers []struct {
				URL     string `json:"url"`
				Healthy bool   `json:"healthy"`
				Ready   bool   `json:"ready"`
			} `json:"remote_workers"`
		}
		code, _, err := client.doJSON(ctx, http.MethodGet, "/api/overview", nil, &ov)
		if err == nil && code == http.StatusOK {
			for _, rw := range ov.RemoteWorkers {
				if strings.ToLower(strings.TrimRight(strings.TrimSpace(rw.URL), "/")) == targetClean && rw.Healthy {
					fmt.Printf("[cd-canary] Verified %s healthy in Main Coordinator Cluster Overview\n", nodeURL)
					return nil
				}
			}
		}
		if time.Now().After(ovDeadline) {
			return fmt.Errorf("canary %s did not report healthy in Main /api/overview", nodeURL)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func runUpgradeFleetCLI(ctx context.Context, opts fleetUpgradeCLIOptions) error {
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Minute
	}
	if opts.CanaryCount <= 0 {
		opts.CanaryCount = 1
	}
	stage := strings.ToLower(strings.TrimSpace(opts.Stage))
	if stage == "" {
		stage = "all"
	}

	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	client, err := openLocalAdminSession(ctx, opts.EnvPath, opts.BaseURL)
	if err != nil {
		return err
	}

	if stage == "canary" {
		var listResp struct {
			Nodes []fleetNodeListItem `json:"nodes"`
		}
		code, raw, err := client.doJSON(ctx, http.MethodGet, "/api/vps-fleet", nil, &listResp)
		if err != nil {
			return fmt.Errorf("list vps fleet: %w", err)
		}
		if code != http.StatusOK {
			return fmt.Errorf("list vps fleet HTTP %d: %s", code, string(raw))
		}
		candidates := selectCanaryNodes(listResp.Nodes, opts.CanaryCount)
		if len(candidates) == 0 {
			msg := "no ready SSH-linked worker nodes available for Stage 1 Canary"
			if opts.FleetStrict {
				return errors.New(msg)
			}
			fmt.Printf("[cd-canary] %s; skipping Canary stage safely.\n", msg)
			return nil
		}

		for _, node := range candidates {
			host := extractNodeHostParam(node.NodeURL)
			if opts.ExpectedCommit != "" && node.LiveHealthy && commitMatchesCLI(node.LiveCommit, opts.ExpectedCommit) {
				fmt.Printf("[cd-canary] Canary %s already running target commit %s; verifying health...\n", node.NodeURL, opts.ExpectedCommit)
			} else {
				fmt.Printf("[cd-canary] Upgrading Canary node %s (role=%s) -> %s...\n", node.NodeURL, node.Role, opts.ExpectedCommit)
				reqPayload := map[string]any{
					"expected_commit":     opts.ExpectedCommit,
					"soak_sec":            int(opts.Soak.Seconds()),
					"verify_tls":          true,
					"skip_if_same_commit": true,
				}
				uCode, uRaw, uErr := client.doJSON(ctx, http.MethodPost, "/api/vps-fleet/nodes/"+url.PathEscape(host)+"/upgrade", reqPayload, nil)
				if uErr != nil {
					return fmt.Errorf("canary upgrade %s failed: %w", node.NodeURL, uErr)
				}
				if uCode < 200 || uCode >= 300 {
					return fmt.Errorf("canary upgrade %s failed (HTTP %d): %s", node.NodeURL, uCode, string(uRaw))
				}
			}
			if err := verifyCanaryNodeHealth(ctx, client, node.NodeURL, opts.ExpectedCommit, opts.Soak); err != nil {
				return err
			}
		}
		fmt.Printf("[cd-canary] Stage 1 Canary PASSED (%d node(s) verified).\n", len(candidates))
		return nil
	}

	reqBody := map[string]any{
		"stage":               stage,
		"canary_count":        opts.CanaryCount,
		"expected_commit":     opts.ExpectedCommit,
		"soak_sec":            int(opts.Soak.Seconds()),
		"verify_tls":          true,
		"skip_if_same_commit": opts.ExpectedCommit != "",
		"skip_errored":        !opts.FleetStrict,
		"circuit_breaker":     true,
	}
	var startResp struct {
		Job struct {
			JobID  string `json:"job_id"`
			Status string `json:"status"`
		} `json:"job"`
		SkippedErrored []string `json:"skipped_errored_nodes"`
	}
	code, raw, err := client.doJSON(ctx, http.MethodPost, "/api/vps-fleet/upgrade-all", reqBody, &startResp)
	if err != nil {
		return fmt.Errorf("trigger fleet upgrade: %w", err)
	}
	if code == http.StatusBadRequest {
		if opts.FleetStrict {
			return fmt.Errorf("fleet upgrade rejected (HTTP 400): %s", string(raw))
		}
		fmt.Printf("[cd-fleet] Skipping fleet rollout (%s).\n", strings.TrimSpace(string(raw)))
		return nil
	}
	if code < 200 || code >= 300 || startResp.Job.JobID == "" {
		return fmt.Errorf("trigger fleet upgrade HTTP %d: %s", code, string(raw))
	}
	if len(startResp.SkippedErrored) > 0 {
		fmt.Printf("[cd-fleet] Note: skipped pre-errored node(s): %s\n", strings.Join(startResp.SkippedErrored, ", "))
	}

	seenSteps := make(map[string]string)
	for {
		var jobResp struct {
			Job struct {
				Status    string `json:"status"`
				LastError string `json:"last_error"`
				Steps     []struct {
					Key     string `json:"key"`
					Label   string `json:"label"`
					Status  string `json:"status"`
					Message string `json:"message"`
				} `json:"steps"`
			} `json:"job"`
		}
		jCode, jRaw, jErr := client.doJSON(ctx, http.MethodGet, "/api/onboarding/jobs/"+url.PathEscape(startResp.Job.JobID), nil, &jobResp)
		if jErr != nil {
			return fmt.Errorf("poll fleet job %s: %w", startResp.Job.JobID, jErr)
		}
		if jCode != http.StatusOK {
			return fmt.Errorf("poll fleet job %s HTTP %d: %s", startResp.Job.JobID, jCode, string(jRaw))
		}
		for _, st := range jobResp.Job.Steps {
			summary := st.Status + "|" + st.Message
			if seenSteps[st.Key] != summary {
				seenSteps[st.Key] = summary
				fmt.Printf("[cd-fleet] %s -> [%s] %s\n", st.Label, st.Status, st.Message)
			}
		}
		switch jobResp.Job.Status {
		case "completed":
			fmt.Println("[cd-fleet] Rolling fleet upgrade completed cleanly.")
			return nil
		case "failed":
			return fmt.Errorf("rolling fleet upgrade failed: %s", jobResp.Job.LastError)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for fleet upgrade job %s: %w", startResp.Job.JobID, ctx.Err())
		case <-time.After(3 * time.Second):
		}
	}
}

func runCDNotifyCLI(ctx context.Context, envPath, baseOverride, title, body string) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	client, err := openLocalAdminSession(ctx, envPath, baseOverride)
	if err != nil {
		return err
	}
	code, raw, err := client.doJSON(ctx, http.MethodPost, "/api/cd/notify", map[string]string{
		"title": title,
		"body":  body,
	}, nil)
	if err != nil {
		return err
	}
	if code == http.StatusNotFound {
		fmt.Println("[cd-notify] Main server does not yet expose /api/cd/notify; skipping Telegram DM.")
		return nil
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("cd notify HTTP %d: %s", code, string(raw))
	}
	fmt.Println("[cd-notify] Sent Telegram owner notification.")
	return nil
}
