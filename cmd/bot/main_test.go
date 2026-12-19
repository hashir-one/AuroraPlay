package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	tgcrypto "tg-dirl/internal/crypto"
)

func TestRunAdminSSOCLI(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("DATA_DIR", tmpDir)
	t.Setenv("API_ID", "123456")
	t.Setenv("API_HASH", "test-api-hash")
	t.Setenv("BOT_TOKEN", "123:testbot")
	t.Setenv("LOG_CHANNEL", "-1006006405126")
	t.Setenv("BASE_URL", "https://oracle.hxdev.in")
	t.Setenv("SECRET_KEY", "cli-sso-test-secret-key-32-bytes!")
	t.Setenv("DATABASE_URL", "")

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w

	runErr := runAdminSSO("", 5*time.Minute, "")
	_ = w.Close()
	os.Stdout = oldStdout

	outBytes, _ := io.ReadAll(r)
	_ = r.Close()
	if runErr != nil {
		t.Fatalf("runAdminSSO failed: %v", runErr)
	}

	line := strings.TrimSpace(string(outBytes))
	if !strings.HasPrefix(line, "https://oracle.hxdev.in/sso/") {
		t.Fatalf("unexpected CLI SSO output: %q", line)
	}
	tok := strings.TrimPrefix(line, "https://oracle.hxdev.in/sso/")
	signer := tgcrypto.NewSigner([]byte("cli-sso-test-secret-key-32-bytes!"))
	sub, nonce, _, vErr := signer.VerifyAdminSSO(tok)
	if vErr != nil || sub != "cli:vps" || len(nonce) != 32 {
		t.Fatalf("expected valid cli:vps dynamic SSO token, got sub=%q nonce=%q err=%v", sub, nonce, vErr)
	}
}

func TestRunUpgradeFleetAndCDNotifyCLI(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("DATA_DIR", tmpDir)
	t.Setenv("API_ID", "123456")
	t.Setenv("API_HASH", "test-api-hash")
	t.Setenv("BOT_TOKEN", "123:testbot")
	t.Setenv("LOG_CHANNEL", "-1006006405126")
	t.Setenv("BASE_URL", "https://oracle.hxdev.in")
	t.Setenv("ADMIN_PATH", "/ops")
	t.Setenv("SECRET_KEY", "cli-cd-test-secret-key-32-bytes!!")
	t.Setenv("DATABASE_URL", "")

	// Verify selectCanaryNodes prefers ready Tier-2 nodes over Tier-1 and excludes errored nodes.
	selected := selectCanaryNodes([]fleetNodeListItem{
		{NodeURL: "https://node3.hxdev.in", SSHHost: "1.1.1.3", HasSSHPass: true, Role: "stream_app", Status: "error"},
		{NodeURL: "https://node7.hxdev.in", SSHHost: "1.1.1.7", HasSSHPass: true, Role: "stream_app", Status: "ready"},
		{NodeURL: "https://node5.hxdev.in", SSHHost: "1.1.1.5", HasSSHPass: true, Role: "hybrid", Status: "ready"},
		{NodeURL: "https://node4.hxdev.in", SSHHost: "1.1.1.4", HasSSHPass: true, Role: "hybrid", Status: "ready"},
	}, 1)
	if len(selected) != 1 || selected[0].NodeURL != "https://node4.hxdev.in" {
		t.Fatalf("unexpected canary selection: %+v", selected)
	}

	canaryUpgraded := false
	canaryHealthCalls := 0
	canarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			canaryHealthCalls++
			ready := true
			_ = json.NewEncoder(w).Encode(remoteHealthzResp{
				Status:    "ok",
				Ready:     &ready,
				Version:   "2.3.0",
				Commit:    "abc1234",
				BotReady:  3,
				UptimeSec: int64(5 + canaryHealthCalls*2),
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer canarySrv.Close()

	var notifyTitle string
	allowNotify := true
	jobPolls := 0
	mainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/sso/"):
			// Emulate real production Secure cookie set over HTTPS BaseURL.
			http.SetCookie(w, &http.Cookie{
				Name:     "tgdirl_admin_session",
				Value:    "signed-session-tok",
				Path:     "/ops",
				HttpOnly: true,
				Secure:   true,
			})
			w.Header().Set("Location", "/ops")
			w.WriteHeader(http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == "/ops/api/vps-fleet":
			c, err := r.Cookie("tgdirl_admin_session")
			if err != nil || c.Value != "signed-session-tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"nodes": []fleetNodeListItem{
					{NodeURL: canarySrv.URL, SSHHost: "127.0.0.1", HasSSHPass: true, SSHLinked: true, Role: "hybrid", Status: "ready", LiveHealthy: true, LiveCommit: "old000"},
				},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/ops/api/vps-fleet/nodes/") && strings.HasSuffix(r.URL.Path, "/upgrade"):
			canaryUpgraded = true
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.Method == http.MethodGet && r.URL.Path == "/ops/api/overview":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"remote_workers": []map[string]any{
					{"url": canarySrv.URL, "healthy": true, "ready": true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/ops/api/vps-fleet/upgrade-all":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"job": map[string]any{"job_id": "job-1", "status": "running"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/ops/api/onboarding/jobs/job-1":
			jobPolls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"job": map[string]any{
					"status": "completed",
					"steps": []map[string]any{
						{"key": canarySrv.URL, "label": "Upgrade Canary", "status": "done", "message": "Already up-to-date"},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/ops/api/cd/notify":
			if !allowNotify {
				http.NotFound(w, r)
				return
			}
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			notifyTitle = body["title"]
			_ = json.NewEncoder(w).Encode(map[string]any{"sent": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mainSrv.Close()

	// 1. Stage 1 Canary executes upgrade + public /healthz soak + Main /api/overview check.
	err := runUpgradeFleetCLI(context.Background(), fleetUpgradeCLIOptions{
		BaseURL:        mainSrv.URL,
		Stage:          "canary",
		CanaryCount:    1,
		ExpectedCommit: "abc1234",
		Soak:           15 * time.Millisecond,
		Timeout:        10 * time.Second,
	})
	if err != nil || !canaryUpgraded || canaryHealthCalls < 2 {
		t.Fatalf("Stage 1 Canary CLI failed: err=%v upgraded=%v healthCalls=%d", err, canaryUpgraded, canaryHealthCalls)
	}

	// 2. Stage 3 Rest polls upgrade-all job cleanly.
	err = runUpgradeFleetCLI(context.Background(), fleetUpgradeCLIOptions{
		BaseURL:        mainSrv.URL,
		Stage:          "rest",
		ExpectedCommit: "abc1234",
		Soak:           10 * time.Millisecond,
		Timeout:        10 * time.Second,
	})
	if err != nil || jobPolls == 0 {
		t.Fatalf("Stage 3 Rest CLI failed: err=%v jobPolls=%d", err, jobPolls)
	}

	// 3. --cd-notify works cleanly and treats 404 bootstrap cleanly.
	if err := runCDNotifyCLI(context.Background(), "", mainSrv.URL, "CD OK", "All good"); err != nil || notifyTitle != "CD OK" {
		t.Fatalf("runCDNotifyCLI failed: err=%v title=%q", err, notifyTitle)
	}
	allowNotify = false
	if err := runCDNotifyCLI(context.Background(), "", mainSrv.URL, "CD Bootstrap", "Ignored 404"); err != nil {
		t.Fatalf("expected 404 on bootstrap --cd-notify to succeed gracefully, got %v", err)
	}
}
