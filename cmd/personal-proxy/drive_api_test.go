package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDrivePartPlanningAndVirtualRangeSlicing(t *testing.T) {
	// Single bot: 2.5 GiB file splits into 1900 MiB + remainder
	const twoHalfGiB = int64(2560) * 1024 * 1024
	p1 := planDriveParts(twoHalfGiB, 1)
	if len(p1) != 2 || p1[0].Size != driveMaxSinglePartBytes || p1[0].Size+p1[1].Size != twoHalfGiB {
		t.Fatalf("unexpected 1-bot plan: %+v", p1)
	}

	// Multi-bot: 150 MiB splits evenly into 3 x 50 MiB parts across 3 bots
	p2 := planDriveParts(150*1024*1024, 3)
	if len(p2) != 3 || p2[0].Size != 50*1024*1024 || p2[1].Size != 50*1024*1024 || p2[2].Size != 50*1024*1024 {
		t.Fatalf("unexpected 3-bot balanced plan: %+v", p2)
	}

	// 2-bot: 430 MiB splits evenly into 2 x 215 MiB (no unnecessary 64 MiB chunks!)
	p3 := planDriveParts(430*1024*1024, 2)
	if len(p3) != 2 || p3[0].Size != 215*1024*1024 || p3[1].Size != 215*1024*1024 {
		t.Fatalf("unexpected 2-bot balanced plan: %+v", p3)
	}

	spans, err := sliceVirtualParts([]int64{100, 100, 50}, 90, 210)
	if err != nil || len(spans) != 3 {
		t.Fatalf("unexpected spans: %+v err=%v", spans, err)
	}
	if spans[0] != (drivePartSpan{0, 90, 99}) || spans[1] != (drivePartSpan{1, 0, 99}) || spans[2] != (drivePartSpan{2, 0, 10}) {
		t.Fatalf("wrong span math: %+v", spans)
	}
}

func TestDeviceSlotAffinityRotation(t *testing.T) {
	tokens := []string{"t0", "t1", "t2", "t3"}
	r := rotateTokensForDevice(tokens, "dev_alpha")
	off := computeDeviceSlotOffset("dev_alpha", len(tokens))
	if r[0] != tokens[off] || len(r) != len(tokens) {
		t.Fatalf("rotation mismatch: off=%d rotated=%v", off, r)
	}
	// Idempotent for same device
	if !bytes.Equal([]byte(strings.Join(r, ",")), []byte(strings.Join(rotateTokensForDevice(tokens, "dev_alpha"), ","))) {
		t.Fatal("device rotation must be deterministic")
	}
}

func TestDriveLRUCacheEviction(t *testing.T) {
	c := newDriveLRUCache(t.TempDir(), 2)
	c.capBytes = 10 // Tiny cap for deterministic unit eviction test
	c.put("k1", []byte("123456"))
	c.put("k2", []byte("abcdef"))
	if _, ok := c.get("k1"); ok {
		t.Fatal("expected oldest key k1 evicted when cap exceeded")
	}
	if v, ok := c.get("k2"); !ok || string(v) != "abcdef" {
		t.Fatalf("expected k2 retained, got %q ok=%v", string(v), ok)
	}
	used, _, blocks := c.stats()
	if used != 6 || blocks != 1 {
		t.Fatalf("unexpected stats: used=%d blocks=%d", used, blocks)
	}
}

func TestDriveAPIIsolationAuthAndLockedGuards(t *testing.T) {
	sc := newSidecarServer("drv-secret", t.TempDir(), nil)
	h := sc.handler()

	// Unauthorized request rejected
	reqUnauth := httptest.NewRequest(http.MethodGet, "/v1/drive/status", nil)
	recUnauth := httptest.NewRecorder()
	h.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", recUnauth.Code)
	}

	// Hard isolation: Drive refuses Personal Mode movie channel ID
	badCfg := `{"api_id":123,"api_hash":"abc","drive_channel_id":555,"forbidden_personal_channel_id":555,"bot_tokens":["1:tok"]}`
	reqIso := httptest.NewRequest(http.MethodPost, "/v1/drive/configure", strings.NewReader(badCfg))
	reqIso.Header.Set("X-Sidecar-Token", "drv-secret")
	recIso := httptest.NewRecorder()
	h.ServeHTTP(recIso, reqIso)
	if recIso.Code != http.StatusBadRequest || !strings.Contains(recIso.Body.String(), "separate private channel") {
		t.Fatalf("expected isolation 400 error, got %d: %s", recIso.Code, recIso.Body.String())
	}

	// Mkdir + tree + E2E unlock/lock + locked download guard
	reqMk := httptest.NewRequest(http.MethodPost, "/v1/drive/mkdir", strings.NewReader(`{"path":"/Docs"}`))
	reqMk.Header.Set("X-Sidecar-Token", "drv-secret")
	recMk := httptest.NewRecorder()
	h.ServeHTTP(recMk, reqMk)
	if recMk.Code != http.StatusOK {
		t.Fatalf("mkdir failed: %d %s", recMk.Code, recMk.Body.String())
	}

	reqTree := httptest.NewRequest(http.MethodGet, "/v1/drive/tree?path=/", nil)
	reqTree.Header.Set("X-Sidecar-Token", "drv-secret")
	recTree := httptest.NewRecorder()
	h.ServeHTTP(recTree, reqTree)
	var treeResp struct {
		OK      bool     `json:"ok"`
		Folders []string `json:"folders"`
	}
	_ = json.Unmarshal(recTree.Body.Bytes(), &treeResp)
	if !treeResp.OK || len(treeResp.Folders) != 1 || treeResp.Folders[0] != "/Docs" {
		t.Fatalf("unexpected tree response: %s", recTree.Body.String())
	}

	// Enable E2E via /unlock, add encrypted commit, then /lock -> download returns 423 Locked
	reqUnlock := httptest.NewRequest(http.MethodPost, "/v1/drive/unlock", strings.NewReader(`{"passphrase":"strong-password"}`))
	reqUnlock.Header.Set("X-Sidecar-Token", "drv-secret")
	recUnlock := httptest.NewRecorder()
	h.ServeHTTP(recUnlock, reqUnlock)
	if recUnlock.Code != http.StatusOK {
		t.Fatalf("unlock failed: %d %s", recUnlock.Code, recUnlock.Body.String())
	}
	cid, _, _ := sc.drive.index.recordCommit("/Docs/secret.txt", "main", "", "dev", "sha256:enc1", driveBlob{
		Size: 100, PlainSize: 80, Parts: []int{99}, PartSizes: []int64{100}, Encrypted: true,
	})
	reqLock := httptest.NewRequest(http.MethodPost, "/v1/drive/lock", nil)
	reqLock.Header.Set("X-Sidecar-Token", "drv-secret")
	h.ServeHTTP(httptest.NewRecorder(), reqLock)

	reqDL := httptest.NewRequest(http.MethodGet, "/v1/drive/download/"+cid, nil)
	reqDL.Header.Set("X-Sidecar-Token", "drv-secret")
	recDL := httptest.NewRecorder()
	h.ServeHTTP(recDL, reqDL)
	if recDL.Code != http.StatusLocked {
		t.Fatalf("expected 423 Locked when vault locked, got %d: %s", recDL.Code, recDL.Body.String())
	}
}
