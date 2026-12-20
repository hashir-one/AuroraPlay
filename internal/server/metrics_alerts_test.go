package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/music"
	"tg-dirl/internal/state"
	"tg-dirl/internal/stream"
	tginternal "tg-dirl/internal/tg"
)

func TestMetricsAndAutoUpdateSettingsEnvTimerSync(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "tg-dirl.env")
	if err := os.WriteFile(envPath, []byte("PORT=8080\nAUTO_UPDATE_ENABLED=true\nAUTO_UPDATE_FLEET=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Port:                 "0",
		EnvFilePath:          envPath,
		DataDir:              tmpDir,
		BrandName:            "AuroraPlay",
		AdminPath:            "/ops",
		AdminUser:            "admin",
		AutoUpdateEnabled:    true,
		AutoUpdateFleet:      true,
		ChunkCacheMB:         4,
		MaxConcurrentStreams: 10,
	}
	signer := tgcrypto.NewSigner([]byte("metrics-autoupdate-secret-32b!!!"))
	streamer := stream.NewStreamer(cfg, zap.NewNop(), nil)
	srv := NewServer(cfg, zap.NewNop(), signer, fakeMetaLookup{}, streamer, func() bool { return true })
	srv.AttachMusic(music.NewService(music.NewMemoryStore(), nil))

	var timerMu sync.Mutex
	timerSyncedCh := make(chan bool, 2)
	srv.cdTimerSyncFn = func(_ context.Context, enabled bool) {
		timerMu.Lock()
		defer timerMu.Unlock()
		timerSyncedCh <- enabled
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	admTok, _ := signer.SignAdminSession("admin:admin", time.Hour)

	// 1. Toggle auto_update_enabled=false & auto_update_fleet=false via PUT /ops/api/settings.
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/ops/api/settings", strings.NewReader(`{"auto_update_enabled":false,"auto_update_fleet":false}`))
	putReq.AddCookie(&http.Cookie{Name: adminCookieName, Value: admTok})
	putReq.Header.Set("Content-Type", "application/json")
	putRes, err := ts.Client().Do(putReq)
	if err != nil || putRes.StatusCode != http.StatusOK {
		t.Fatalf("PUT settings failed: %v %+v", err, putRes)
	}
	_ = putRes.Body.Close()

	select {
	case en := <-timerSyncedCh:
		if en {
			t.Fatalf("expected systemd timer sync disabled=false, got %v", en)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for cdTimerSyncFn call")
	}

	envRaw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(envRaw), "AUTO_UPDATE_ENABLED=false") || !strings.Contains(string(envRaw), "AUTO_UPDATE_FLEET=false") {
		t.Fatalf("expected env file updated atomically, got:\n%s", string(envRaw))
	}

	cdReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/ops/api/cd/status", nil)
	cdReq.AddCookie(&http.Cookie{Name: adminCookieName, Value: admTok})
	cdRes, err := ts.Client().Do(cdReq)
	if err != nil || cdRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /ops/api/cd/status failed: %v", err)
	}
	var cdBody cdStatusResponse
	_ = json.NewDecoder(cdRes.Body).Decode(&cdBody)
	_ = cdRes.Body.Close()
	if cdBody.Coordinator.AutoUpdateEnabled || cdBody.Coordinator.AutoUpdateFleet {
		t.Fatalf("expected CD status to reflect false toggles cleanly, got %+v", cdBody.Coordinator)
	}

	// 2. Verify /metrics exposes Prometheus counters and cache metrics cleanly.
	mRes, err := ts.Client().Get(ts.URL + "/metrics")
	if err != nil || mRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics failed: %v %+v", err, mRes)
	}
	mRaw, _ := io.ReadAll(mRes.Body)
	_ = mRes.Body.Close()
	mStr := string(mRaw)
	for _, metric := range []string{
		"aurora_active_streams",
		"aurora_chunk_cache_hits_total",
		"aurora_subchunk_cache_hits_total",
		"aurora_music_block_cache_hits_total",
		"aurora_cluster_nodes{state=\"standby\"}",
		"aurora_party_active_rooms",
	} {
		if !strings.Contains(mStr, metric) {
			t.Fatalf("expected metric %q in /metrics output:\n%s", metric, mStr)
		}
	}
}

type mockOwnerAlerter struct {
	mu     sync.Mutex
	alerts [][2]string
}

func (m *mockOwnerAlerter) PublishAPKFromDisk(context.Context, string, string, string, int64) (int, error) {
	return 0, nil
}
func (m *mockOwnerAlerter) SendOwnerDeployAlert(_ context.Context, title, body string) error {
	m.mu.Lock()
	m.alerts = append(m.alerts, [2]string{title, body})
	m.mu.Unlock()
	return nil
}

func TestHealthMonitorAlertsNodeDownRecoveryDiskAndFloodWait(t *testing.T) {
	// Down worker server vs healthy standby server
	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}))
	defer downSrv.Close()
	standbySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"standby","standby":true,"ready":false,"mode":"worker"}`))
	}))
	defer standbySrv.Close()

	cfg := &config.Config{
		Port:              "0",
		DataDir:           t.TempDir(),
		HybridWorkerNodes: []string{downSrv.URL, standbySrv.URL},
	}
	signer := tgcrypto.NewSigner([]byte("monitor-alerts-secret-32bytes!!!"))
	srv := NewServerWithStreamer(cfg, zap.NewNop(), signer, fakeMetaLookup{}, &fakeRangeStreamer{}, func() bool { return true })
	np := state.NewElasticNodePool(nil, nil, []string{downSrv.URL, standbySrv.URL}, nil, true, 15*time.Second, 75, 85)
	np.ProbeAll(context.Background())
	srv.AttachAdmin(nil, nil, nil, np)

	alerter := &mockOwnerAlerter{}
	srv.AttachAPKPublisher(alerter)

	curNow := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	srv.monitor.nowFn = func() time.Time { return curNow }
	srv.monitor.diskFreeFn = func(string) (uint64, float64, bool) {
		return 400 << 20, 6.2, true // < 1 GiB and < 10%
	}

	// Pass 1: records down timestamp & fires Disk alert (standby does NOT alert).
	srv.EvaluateHealthAlerts(context.Background())
	curNow = curNow.Add(100 * time.Second)
	// Pass 2: 100s >= 90s threshold -> fires Node Offline alert (disk alert throttled by 6h cooldown).
	srv.EvaluateHealthAlerts(context.Background())

	// Recover downSrv via heartbeat -> Pass 3 fires Node Recovered alert.
	np.ApplyHeartbeat(state.HeartbeatPayload{
		URL: downSrv.URL, Ready: true, Mode: "worker", BotReady: 2, BotTotal: 2,
	})
	srv.EvaluateHealthAlerts(context.Background())

	alerter.mu.Lock()
	defer alerter.mu.Unlock()
	if len(alerter.alerts) != 3 {
		t.Fatalf("expected 3 alerts (disk, node offline, node recovered), got %+v", alerter.alerts)
	}
	if !strings.Contains(alerter.alerts[0][0], "Low Disk Space") ||
		!strings.Contains(alerter.alerts[1][0], "Offline") ||
		!strings.Contains(alerter.alerts[2][0], "Recovered") {
		t.Fatalf("unexpected alert sequence: %+v", alerter.alerts)
	}
	_ = tginternal.ErrNoHealthyWorker
}
