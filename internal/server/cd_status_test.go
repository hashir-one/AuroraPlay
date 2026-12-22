package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/state"
	"tg-dirl/internal/version"
)

func TestAdminCDStatusAndWorkerModeScoping(t *testing.T) {
	wantSumRaw := sha256.Sum256([]byte("new-release-binary"))
	wantSHA := hex.EncodeToString(wantSumRaw[:])
	localSumRaw := sha256.Sum256([]byte("old-local-binary"))
	localSHA := hex.EncodeToString(localSumRaw[:])

	var mockGH *httptest.Server
	mockGH = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/hashir-one/AuroraPlay/releases/tags/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "latest",
				"name":         "AuroraPlay Latest (9988776)",
				"published_at": "2026-12-20T00:00:00Z",
				"html_url":     "https://github.com/hashir-one/AuroraPlay/releases/tag/latest",
				"assets": []map[string]any{
					{
						"name":                 "SHA256SUMS.txt",
						"browser_download_url": mockGH.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/download/SHA256SUMS.txt":
			_, _ = w.Write([]byte(wantSHA + "  tg-dirl-linux-amd64\n"))
		case "/repos/hashir-one/AuroraPlay/actions/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"workflow_runs": []map[string]any{
					{
						"id":            7001,
						"name":          "Release Worker & Staged CD",
						"display_title": "feat: 50/50 waves",
						"event":         "push",
						"status":        "completed",
						"conclusion":    "success",
						"head_sha":      "9988776655443322",
						"created_at":    "2026-12-19T23:55:00Z",
						"updated_at":    "2026-12-20T00:02:00Z",
						"html_url":      "https://github.com/hashir-one/AuroraPlay/actions/runs/7001",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGH.Close()

	srv, ts, store, _, _, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()
	srv.cdGitHubBaseURL = mockGH.URL
	srv.cdSysInspectFn = func(_ context.Context, _ *config.Config) (cdTimerStatus, string, bool) {
		return cdTimerStatus{
			SystemdAvailable: true,
			ActiveState:      "active",
			UnitFileState:    "enabled",
			LastTrigger:      "Sun 2026-12-20 00:00:00 UTC",
			NextElapse:       "Sun 2026-12-20 00:05:00 UTC",
			PollScriptOK:     true,
			JournalTail:      "[poll] Checked latest SHA256SUMS cleanly",
		}, localSHA, true
	}

	_ = store.UpsertClusterVPSNode(context.Background(), db.ClusterVPSNode{
		NodeURL:          "https://node2.hxdev.in",
		SSHHost:          "10.0.0.2",
		Role:             "hybrid",
		Status:           "ready",
		InstalledVersion: "2.3.0",
		InstalledCommit:  "6eec79f",
		ServiceName:      "tg-dirl.service",
	})
	_ = store.CreateOnboardingJob(context.Background(), db.OnboardingJob{
		JobID:   "job-wave-test",
		JobType: "upgrade_all",
		Status:  "completed",
		Steps:   []db.OnboardingStep{{Key: "https://node2.hxdev.in", Label: "Upgrade", Status: "done"}},
	})

	t.Setenv("AUTO_UPDATE_ENABLED", "true")
	t.Setenv("AUTO_UPDATE_FLEET", "true")

	// 1. Coordinator /api/cd/status?refresh=1 populates upstream release, runs, timer, fleet matrix & jobs.
	code, res := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/cd/status?refresh=1", nil)
	if code != http.StatusOK {
		t.Fatalf("/api/cd/status expected 200, got %d %+v", code, res)
	}
	coord := res["coordinator"].(map[string]any)
	if coord["node_mode"] != "full" || coord["version"] != version.Current().Version || coord["rollback_available"] != true {
		t.Fatalf("unexpected coordinator payload: %+v", coord)
	}
	if coord["auto_update_enabled"] != true || coord["auto_update_fleet"] != true {
		t.Fatalf("expected auto_update defaults true, got %+v", coord)
	}
	up := res["upstream"].(map[string]any)
	if up["update_available"] != true || up["commit"] != "9988776" {
		t.Fatalf("unexpected upstream CD status: %+v", up)
	}
	runs := up["workflow_runs"].([]any)
	if len(runs) != 1 || runs[0].(map[string]any)["head_sha"] != "9988776" {
		t.Fatalf("expected GitHub Actions run 9988776, got %+v", runs)
	}
	matrix := res["fleet_matrix"].([]any)
	if len(matrix) != 2 {
		t.Fatalf("expected 2 fleet matrix rows (Coordinator + node2), got %d", len(matrix))
	}
	jobs := res["jobs"].([]any)
	if len(jobs) == 0 {
		t.Fatalf("expected deploy jobs list non-empty")
	}

	// 2. Worker Mode scoping: Main-only HTML pages redirect to /ops/overview; /ops/updates serves worker-scoped HTML.
	wCfg := &config.Config{
		Port:          "8080",
		BaseURL:       "https://node2.hxdev.in",
		BotMode:       "worker",
		SecretKey:     append([]byte(nil), srv.cfg.SecretKey...),
		AdminUser:     "admin",
		AdminPassword: "test-password",
		AdminPath:     "/ops",
		BrandName:     "AuroraPlay",
		GitHubRepo:    "hashir-one/AuroraPlay",
	}
	wSrv := NewServer(wCfg, zap.NewNop(), tgcrypto.NewSigner(wCfg.SecretKey), nil, nil, func() bool { return true })
	wSrv.cdGitHubBaseURL = mockGH.URL
	wSrv.cdSysInspectFn = func(_ context.Context, _ *config.Config) (cdTimerStatus, string, bool) {
		return cdTimerStatus{ActiveState: "inactive"}, localSHA, false
	}
	wSrv.AttachAdmin(state.NewStore("", nil), nil, nil, nil)
	wTS := httptest.NewServer(wSrv.Handler())
	defer wTS.Close()

	wTok, err := tgcrypto.NewSigner(wCfg.SecretKey).SignAdminSession("owner:1", 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	noFollowClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, blocked := range []string{"/ops/onboarding", "/ops/cluster", "/ops/bots", "/ops/catalog", "/ops/releases", "/ops/files"} {
		req, _ := http.NewRequest(http.MethodGet, wTS.URL+blocked, nil)
		req.AddCookie(&http.Cookie{Name: adminCookieName, Value: wTok, Path: "/ops"})
		resp, err := noFollowClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", blocked, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/ops/overview" {
			t.Fatalf("expected worker mode %s to redirect to /ops/overview, got status=%d loc=%q", blocked, resp.StatusCode, resp.Header.Get("Location"))
		}
	}

	reqUpd, _ := http.NewRequest(http.MethodGet, wTS.URL+"/ops/cd", nil)
	reqUpd.AddCookie(&http.Cookie{Name: adminCookieName, Value: wTok, Path: "/ops"})
	respUpd, err := noFollowClient.Do(reqUpd)
	if err != nil {
		t.Fatal(err)
	}
	defer respUpd.Body.Close()
	if respUpd.StatusCode != http.StatusOK {
		t.Fatalf("expected /ops/cd on worker to return 200, got %d", respUpd.StatusCode)
	}
	var bodyBuf strings.Builder
	buf := make([]byte, 32*1024)
	for {
		n, rErr := respUpd.Body.Read(buf)
		if n > 0 {
			bodyBuf.Write(buf[:n])
		}
		if rErr != nil {
			break
		}
	}
	if !strings.Contains(bodyBuf.String(), `const ADMIN_NODE_MODE = "worker";`) || !strings.Contains(bodyBuf.String(), `<section id="page-updates" class="admin-page">`) {
		t.Fatalf("expected worker /ops/cd HTML to render updates page in worker mode")
	}

	wCode, wRes := doAdminJSON(t, wTS, wTok, http.MethodGet, "/api/cd/status?refresh=1", nil)
	if wCode != http.StatusOK {
		t.Fatalf("worker /api/cd/status failed: %d", wCode)
	}
	if wRes["coordinator"].(map[string]any)["node_mode"] != "worker" {
		t.Fatalf("expected node_mode=worker, got %+v", wRes["coordinator"])
	}
	if len(wRes["fleet_matrix"].([]any)) != 0 || len(wRes["jobs"].([]any)) != 0 {
		t.Fatalf("expected worker /api/cd/status to omit fleet_matrix and jobs")
	}
}

func TestNotifyCDRolloutEmailRespectsRule(t *testing.T) {
	cfg := &config.Config{
		Port:          "8080",
		BotMode:       "full",
		BaseURL:       "https://oracle.hxdev.in",
		AdminPath:     "/ops",
		BrandName:     "AuroraPlay",
		SMTPEnabled:   false,
		SMTPHost:      "127.0.0.1",
		SMTPPort:      2525,
		SMTPRecipients: "ops@example.com",
		SMTPAlertRules: config.DefaultSMTPAlertRules(),
	}
	srv := &Server{cfg: cfg}
	if srv.notifyCDRolloutEmail("CONVERGED", "ok", "v2.4.0", "ok", nil) {
		t.Fatalf("expected false when SMTP disabled")
	}
	cfg.SMTPEnabled = true
	if !srv.notifyCDRolloutEmail("CONVERGED", "ok", "v2.4.0", "ok", [][2]string{{"Tag", "v2.4.0"}}) {
		t.Fatalf("expected CD email to enqueue when SMTP and cd_rollout rule are enabled")
	}
}
