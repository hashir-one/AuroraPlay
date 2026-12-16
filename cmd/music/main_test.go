package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestSandboxSingleLoginAndProfileScope(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := buildSandboxHandler(ctx, nil, zap.NewNop())

	// Unauthenticated music request returns 401
	recUnauth := httptest.NewRecorder()
	h.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/music/library/playlists", nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
	}

	// Demo single login succeeds
	loginReq := httptest.NewRequest(http.MethodPost, "/api/app/login", strings.NewReader(`{"username":"demo","password":"aurora123"}`))
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != 200 {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var loginPayload struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginPayload)
	if loginPayload.Token == "" {
		t.Fatal("missing session token")
	}

	// Profile 1 creates a playlist, Profile 2 sees zero playlists
	plReq := httptest.NewRequest(http.MethodPost, "/api/music/library/playlists", strings.NewReader(`{"name":"Sandbox Mix"}`))
	plReq.Header.Set("Authorization", "Bearer "+loginPayload.Token)
	plReq.Header.Set("X-Profile-Id", "1")
	plRec := httptest.NewRecorder()
	h.ServeHTTP(plRec, plReq)
	if plRec.Code != 200 {
		t.Fatalf("create playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}

	p2Req := httptest.NewRequest(http.MethodGet, "/api/music/library/playlists", nil)
	p2Req.Header.Set("Authorization", "Bearer "+loginPayload.Token)
	p2Req.Header.Set("X-Profile-Id", "2")
	p2Rec := httptest.NewRecorder()
	h.ServeHTTP(p2Rec, p2Req)
	if p2Rec.Code != 200 || strings.Contains(p2Rec.Body.String(), "Sandbox Mix") {
		t.Fatalf("expected isolated empty playlists for profile 2, got %s", p2Rec.Body.String())
	}

	// Embedded SPA responds cleanly on root and /music/
	spaReq := httptest.NewRequest(http.MethodGet, "/music/", nil)
	spaRec := httptest.NewRecorder()
	h.ServeHTTP(spaRec, spaReq)
	if spaRec.Code != 200 || !strings.Contains(spaRec.Body.String(), "Aurora") {
		t.Fatalf("expected embedded SPA index on /music/, got %d", spaRec.Code)
	}
}
