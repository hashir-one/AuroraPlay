package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDaemonRuntimeAndNormalizeHelpers(t *testing.T) {
	if got := normalizeDriveLetter("z:\\"); got != "Z" {
		t.Fatalf("normalizeDriveLetter(z:\\) = %q", got)
	}
	if got := normalizeDriveLetter("C:"); got != "Z" {
		t.Fatalf("system drive C should fall back to Z, got %q", got)
	}
	if got := clampDriveDebounceSec(2); got != 5 {
		t.Fatalf("clampDriveDebounceSec(2) = %d, want 5", got)
	}
	if got := clampDriveDebounceSec(25); got != 10 {
		t.Fatalf("clampDriveDebounceSec(25) = %d, want 10", got)
	}

	dir := t.TempDir()
	want := daemonRuntimeInfo{Port: 54321, PID: 9999, Token: "tok-abc-123", Version: sidecarVersion}
	if err := writeDaemonRuntime(dir, want); err != nil {
		t.Fatalf("writeDaemonRuntime: %v", err)
	}
	got, err := readDaemonRuntime(dir)
	if err != nil {
		t.Fatalf("readDaemonRuntime: %v", err)
	}
	if got.Port != want.Port || got.PID != want.PID || got.Token != want.Token {
		t.Fatalf("runtime lock mismatch: %+v vs %+v", got, want)
	}
	removeDaemonRuntime(dir)
	if _, err := readDaemonRuntime(dir); err == nil {
		t.Fatal("expected error reading removed daemon.json")
	}
}

func TestDriveVaultDPAPIRoundTripAndEndpoints(t *testing.T) {
	dir := t.TempDir()
	sec := driveVaultSecrets{
		APIID:                      1867716,
		APIHash:                    "0123456789abcdef0123456789abcdef",
		DriveChannelID:             777000111,
		DriveChannelTitle:          "My Private Drive",
		ForbiddenPersonalChannelID: 555000222,
		BotTokens:                  []string{"111222:SECRET_DRIVE_BOT_TOKEN_XYZ"},
		CacheCapGB:                 8,
		E2EEnabled:                 true,
		AutoUnlockPassphrase:       "my-secret-pass",
		DriveLetter:                "Y",
		DebounceSec:                8,
	}
	if err := saveDriveVault(dir, sec); err != nil {
		t.Fatalf("saveDriveVault: %v", err)
	}
	raw, err := os.ReadFile(driveVaultPath(dir))
	if err != nil {
		t.Fatalf("read encrypted vault: %v", err)
	}
	if bytes.Contains(raw, []byte("SECRET_DRIVE_BOT_TOKEN_XYZ")) || bytes.Contains(raw, []byte("my-secret-pass")) {
		t.Fatal("vault file on disk leaked plaintext secret!")
	}
	loaded, exists, err := loadDriveVault(dir)
	if err != nil || !exists || loaded == nil {
		t.Fatalf("loadDriveVault failed: exists=%v err=%v", exists, err)
	}
	if loaded.DriveChannelID != 777000111 || loaded.DriveLetter != "Y" || loaded.CacheCapGB != 8 || loaded.AutoUnlockPassphrase != "my-secret-pass" {
		t.Fatalf("unexpected loaded vault: %+v", loaded)
	}

	sc := newSidecarServer("daemon-tok", t.TempDir(), nil)
	sc.drive.setDataDir(dir, 5)
	var shutCalled atomic.Bool
	sc.shutdownFn = func() { shutCalled.Store(true) }
	h := sc.handler()

	// Reject vault if Drive channel == Personal Mode channel
	badVault := `{"vault":{"api_id":1,"api_hash":"a","drive_channel_id":555,"forbidden_personal_channel_id":555,"bot_tokens":["1:t"]}}`
	reqBad := httptest.NewRequest(http.MethodPost, "/v1/drive/vault", strings.NewReader(badVault))
	reqBad.Header.Set("X-Sidecar-Token", "daemon-tok")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on isolated vault violation, got %d", recBad.Code)
	}

	// Daemon status endpoint reflects vault_exists
	reqSt := httptest.NewRequest(http.MethodGet, "/v1/drive/daemon", nil)
	reqSt.Header.Set("X-Sidecar-Token", "daemon-tok")
	recSt := httptest.NewRecorder()
	h.ServeHTTP(recSt, reqSt)
	var ds struct {
		OK          bool `json:"ok"`
		VaultExists bool `json:"vault_exists"`
	}
	_ = json.Unmarshal(recSt.Body.Bytes(), &ds)
	if !ds.OK || !ds.VaultExists {
		t.Fatalf("expected vault_exists=true, got: %s", recSt.Body.String())
	}

	// Sync pause toggle
	reqP := httptest.NewRequest(http.MethodPost, "/v1/drive/sync-pause", strings.NewReader(`{"paused":true}`))
	reqP.Header.Set("X-Sidecar-Token", "daemon-tok")
	recP := httptest.NewRecorder()
	h.ServeHTTP(recP, reqP)
	if recP.Code != http.StatusOK || !sc.drive.syncPaused.Load() {
		t.Fatalf("sync-pause failed: code=%d paused=%v", recP.Code, sc.drive.syncPaused.Load())
	}

	// Clear vault endpoint
	reqClr := httptest.NewRequest(http.MethodPost, "/v1/drive/vault", strings.NewReader(`{"clear":true}`))
	reqClr.Header.Set("X-Sidecar-Token", "daemon-tok")
	recClr := httptest.NewRecorder()
	h.ServeHTTP(recClr, reqClr)
	if recClr.Code != http.StatusOK {
		t.Fatalf("vault clear failed: %d", recClr.Code)
	}
	if _, ex, _ := loadDriveVault(dir); ex {
		t.Fatal("expected vault deleted after clear")
	}

	// Shutdown endpoint returns 200 immediately (callback fires asynchronously)
	reqShut := httptest.NewRequest(http.MethodPost, "/v1/control/shutdown", nil)
	reqShut.Header.Set("X-Sidecar-Token", "daemon-tok")
	recShut := httptest.NewRecorder()
	h.ServeHTTP(recShut, reqShut)
	if recShut.Code != http.StatusOK {
		t.Fatalf("expected 200 on shutdown, got %d", recShut.Code)
	}
}
