package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/music"
	"tg-dirl/internal/state"
	tginternal "tg-dirl/internal/tg"
)

func TestMainServerMusicIntegrationAndWorkerGuard(t *testing.T) {
	cfg := &config.Config{
		Port:            "0",
		BotMode:         "full",
		BrandName:       "AuroraPlay",
		EnableAppSignup: true,
		SecretKey:       []byte("server-music-integration-secret-key"),
	}
	signer := tgcrypto.NewSigner(cfg.SecretKey)
	srv := NewServerWithStreamer(cfg, zap.NewNop(), signer, fakeMetaLookup{meta: &tginternal.FileMeta{MsgID: 1}}, &fakeRangeStreamer{}, func() bool { return true })
	srv.AttachAdmin(state.NewStore("", nil), nil, nil, nil)
	appDB := &memAppUserDB{}
	srv.AttachAppDB(appDB)

	// 1. Before AttachMusic (or on worker nodes without DB), /api/music/* cleanly returns 503.
	recNoMusic := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recNoMusic, httptest.NewRequest(http.MethodGet, "/api/music/library/playlists", nil))
	if recNoMusic.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 before AttachMusic, got %d", recNoMusic.Code)
	}

	// Mock upstream audio CDN for proxy Range pass-through verification.
	audioBytes := bytes.Repeat([]byte("AURORA-AUDIO-FRAME-"), 512)
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "track.mp4", time.Unix(1700000000, 0), bytes.NewReader(audioBytes))
	}))
	defer cdnSrv.Close()

	store := music.NewMemoryStore()
	_ = store.UpsertSongs(context.Background(), []music.Song{{
		ID:          "trk_main_1",
		Name:        "Main Server Song",
		Duration:    210,
		DownloadURL: []music.QualityURL{{Quality: "320kbps", URL: cdnSrv.URL + "/track.mp4"}},
	}})

	mSvc := music.NewService(store, music.NewJioSaavnProvider("", nil))
	mSvc.Proxy = music.NewStreamProxy(store, nil, cdnSrv.Client())
	mSvc.Proxy.SetAllowLoopbacksForTest(true)
	srv.AttachMusic(mSvc)

	// 2. /api/app/info advertises music_enabled: true.
	recInfo := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recInfo, httptest.NewRequest(http.MethodGet, "/api/app/info", nil))
	if recInfo.Code != http.StatusOK || !strings.Contains(recInfo.Body.String(), `"music_enabled":true`) {
		t.Fatalf("expected music_enabled=true in /api/app/info, got %d %s", recInfo.Code, recInfo.Body.String())
	}

	// 3. Homepage & Downloads link to /music/.
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/", `href="/music/"`},
		{"/downloads", `Open Web Music Studio`},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Accept", "text/html")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("expected %q in %s, got status=%d", tc.want, tc.path, rec.Code)
		}
	}

	// 4. GET /music redirects cleanly to /music/, and GET /music/ serves gzip-compressed SPA HTML.
	recRedir := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recRedir, httptest.NewRequest(http.MethodGet, "/music", nil))
	if recRedir.Code != http.StatusFound || recRedir.Header().Get("Location") != "/music/" {
		t.Fatalf("expected 302 -> /music/, got %d loc=%q", recRedir.Code, recRedir.Header().Get("Location"))
	}

	reqSPA := httptest.NewRequest(http.MethodGet, "/music/", nil)
	reqSPA.Header.Set("Accept-Encoding", "gzip")
	recSPA := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recSPA, reqSPA)
	if recSPA.Code != http.StatusOK || recSPA.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected 200 gzipped /music/, got status=%d enc=%q", recSPA.Code, recSPA.Header().Get("Content-Encoding"))
	}
	gz, err := gzip.NewReader(bytes.NewReader(recSPA.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip reader failed: %v", err)
	}
	htmlBytes, _ := io.ReadAll(gz)
	_ = gz.Close()
	if !strings.Contains(string(htmlBytes), "Aurora Music") {
		t.Fatalf("unexpected SPA HTML: %s", string(htmlBytes))
	}

	// 5. Authenticate via /api/app/register and create second profile; verify isolation across profiles.
	regRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/api/app/register", strings.NewReader(`{"username":"hashir","display_name":"Hashir","password":"secret123"}`)))
	if regRec.Code != http.StatusOK {
		t.Fatalf("register failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var regResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &regResp)

	p2Rec := httptest.NewRecorder()
	p2Req := httptest.NewRequest(http.MethodPost, "/api/app/profiles", strings.NewReader(`{"name":"Gym","avatar_id":"cyan_orb"}`))
	p2Req.Header.Set("Authorization", "Bearer "+regResp.Token)
	srv.Handler().ServeHTTP(p2Rec, p2Req)
	if p2Rec.Code != http.StatusOK {
		t.Fatalf("create profile failed: %d %s", p2Rec.Code, p2Rec.Body.String())
	}
	var profResp struct {
		Profile db.UserProfile `json:"profile"`
	}
	_ = json.Unmarshal(p2Rec.Body.Bytes(), &profResp)

	// Unauthenticated /api/music/ returns 401.
	rec401 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec401, httptest.NewRequest(http.MethodGet, "/api/music/library/playlists", nil))
	if rec401.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rec401.Code)
	}

	// Profile 1 creates a playlist; Profile 2 sees none.
	cReq := httptest.NewRequest(http.MethodPost, "/api/music/library/playlists", strings.NewReader(`{"name":"Night Drive"}`))
	cReq.Header.Set("Authorization", "Bearer "+regResp.Token)
	cRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusOK {
		t.Fatalf("create playlist failed: %d %s", cRec.Code, cRec.Body.String())
	}

	lReq := httptest.NewRequest(http.MethodGet, "/api/music/library/playlists", nil)
	lReq.Header.Set("Authorization", "Bearer "+regResp.Token)
	lReq.Header.Set("X-Profile-Id", strconv.FormatInt(profResp.Profile.ID, 10))
	lRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lRec, lReq)
	if lRec.Code != http.StatusOK || strings.Contains(lRec.Body.String(), "Night Drive") {
		t.Fatalf("expected isolated empty playlists for profile %d, got %d %s", profResp.Profile.ID, lRec.Code, lRec.Body.String())
	}

	// 6. Audio stream proxy bypasses gzipMiddleware even when client sends Accept-Encoding: gzip!
	sReq := httptest.NewRequest(http.MethodGet, "/api/music/stream/trk_main_1?quality=320", nil)
	sReq.Header.Set("Authorization", "Bearer "+regResp.Token)
	sReq.Header.Set("Range", "bytes=0-63")
	sReq.Header.Set("Accept-Encoding", "gzip")
	sRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sRec, sReq)
	if sRec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d body=%s", sRec.Code, sRec.Body.String())
	}
	if sRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("expected stream proxy to bypass gzip, got Content-Encoding=%q", sRec.Header().Get("Content-Encoding"))
	}
	if !bytes.Equal(sRec.Body.Bytes(), audioBytes[:64]) {
		t.Fatal("streamed audio bytes mismatch")
	}

	// 7. Public brand icon routes serve embedded Obsidian Prism ICO/PNG and 404 unknown icons.
	for _, tc := range []struct {
		path string
		mime string
	}{
		{"/favicon.ico", "image/x-icon"},
		{"/assets/icons/auroraplay_128.png", "image/png"},
	} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != tc.mime {
			t.Fatalf("%s failed: status=%d ct=%q", tc.path, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
	recMissing := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recMissing, httptest.NewRequest(http.MethodGet, "/assets/icons/nonexistent.png", nil))
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown brand icon, got %d", recMissing.Code)
	}

	// 8. Save now-playing in Session 1, then log in fresh via /api/app/login and confirm state restores cleanly.
	saveNPReq := httptest.NewRequest(http.MethodPost, "/api/music/library/now-playing", strings.NewReader(`{"song_id":"trk_main_1","position_sec":74,"queue":[{"id":"trk_main_1","name":"Main Server Song","duration":210}]}`))
	saveNPReq.Header.Set("Authorization", "Bearer "+regResp.Token)
	saveNPRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(saveNPRec, saveNPReq)
	if saveNPRec.Code != http.StatusOK {
		t.Fatalf("save now-playing failed: %d %s", saveNPRec.Code, saveNPRec.Body.String())
	}

	loginRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/api/app/login", strings.NewReader(`{"username":"hashir","password":"secret123"}`)))
	if loginRec.Code != http.StatusOK {
		t.Fatalf("re-login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)

	getNPReq := httptest.NewRequest(http.MethodGet, "/api/music/library/now-playing", nil)
	getNPReq.Header.Set("Authorization", "Bearer "+loginResp.Token)
	getNPRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getNPRec, getNPReq)
	if getNPRec.Code != http.StatusOK || !strings.Contains(getNPRec.Body.String(), `"position_sec":74`) || !strings.Contains(getNPRec.Body.String(), `"song_id":"trk_main_1"`) {
		t.Fatalf("cross-login now-playing restore failed: status=%d body=%s", getNPRec.Code, getNPRec.Body.String())
	}
}
