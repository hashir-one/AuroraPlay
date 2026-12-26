package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gotd/td/tg"
)

func TestExtractBotFatherTokenAndUsername(t *testing.T) {
	msg := "Done! Congratulations on your new bot. You will find it at t.me/ap_deadbeef_1_bot. Use this token to access the HTTP API:\n7421983012:AAH9zK_testTokenValue1234567890abcdef\nKeep your token secure!"
	tok, uname := extractBotFatherTokenAndUsername(msg)
	if tok != "7421983012:AAH9zK_testTokenValue1234567890abcdef" {
		t.Fatalf("unexpected token: %q", tok)
	}
	if uname != "ap_deadbeef_1_bot" {
		t.Fatalf("unexpected username: %q", uname)
	}
}

func TestExtractCreatedChannelAndLatestReply(t *testing.T) {
	upd := &tg.Updates{
		Chats: []tg.ChatClass{
			&tg.Channel{ID: 123456789, AccessHash: 987654321, Title: "My Vault"},
		},
	}
	id, hash, title, err := extractCreatedChannel(upd)
	if err != nil {
		t.Fatalf("extractCreatedChannel error: %v", err)
	}
	if id != 123456789 || hash != 987654321 || title != "My Vault" {
		t.Fatalf("unexpected channel: %d %d %q", id, hash, title)
	}

	hist := &tg.MessagesMessages{
		Messages: []tg.MessageClass{
			&tg.Message{ID: 10, Out: true, Message: "/newbot"},
			&tg.Message{ID: 11, Out: false, Message: "Alright, a new bot. How are we going to call it?"},
		},
	}
	if got := maxMessageID(hist); got != 11 {
		t.Fatalf("maxMessageID = %d, want 11", got)
	}
	if got := latestIncomingText(hist, 10); !strings.HasPrefix(got, "Alright, a new bot") {
		t.Fatalf("latestIncomingText = %q", got)
	}
	if got := latestIncomingText(hist, 11); got != "" {
		t.Fatalf("expected empty reply when minID=11, got %q", got)
	}
}

func TestAutoSetupClaimWipesTokensAndRequiresAuth(t *testing.T) {
	sc := newSidecarServer("phase2-secret", "", nil)
	h := sc.handler()

	// Unauthenticated call rejected
	req := httptest.NewRequest(http.MethodGet, "/v1/control/auth/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Simulate completed auto-setup bundle
	sc.autoSetup.mu.Lock()
	sc.autoSetup.state = autoSetupSnapshot{
		Stage:        "completed",
		LoggedOut:    true,
		ChannelID:    777,
		ChannelTitle: "Test Vault",
		BotUsernames: []string{"ap_1_bot"},
		BotCount:     1,
	}
	sc.autoSetup.pendingToks = []string{"999999:SECRET_TOKEN_12345678901234567890"}
	sc.autoSetup.pendingClaim = true
	sc.autoSetup.mu.Unlock()

	// GET /status MUST NOT leak bot tokens
	reqSt := httptest.NewRequest(http.MethodGet, "/v1/control/auth/status", nil)
	reqSt.Header.Set("X-Sidecar-Token", "phase2-secret")
	recSt := httptest.NewRecorder()
	h.ServeHTTP(recSt, reqSt)
	if strings.Contains(recSt.Body.String(), "SECRET_TOKEN") {
		t.Fatalf("status endpoint leaked raw bot token!")
	}

	// First claim succeeds and returns tokens
	reqCl := httptest.NewRequest(http.MethodPost, "/v1/control/auth/claim", nil)
	reqCl.Header.Set("X-Sidecar-Token", "phase2-secret")
	recCl := httptest.NewRecorder()
	h.ServeHTTP(recCl, reqCl)
	if recCl.Code != http.StatusOK {
		t.Fatalf("expected 200 on first claim, got %d: %s", recCl.Code, recCl.Body.String())
	}
	var claimed struct {
		OK        bool     `json:"ok"`
		BotTokens []string `json:"bot_tokens"`
		LoggedOut bool     `json:"logged_out"`
	}
	_ = json.Unmarshal(recCl.Body.Bytes(), &claimed)
	if !claimed.OK || len(claimed.BotTokens) != 1 || !claimed.LoggedOut {
		t.Fatalf("unexpected claim payload: %+v", claimed)
	}

	// Second claim MUST fail (tokens wiped from RAM!)
	reqCl2 := httptest.NewRequest(http.MethodPost, "/v1/control/auth/claim", nil)
	reqCl2.Header.Set("X-Sidecar-Token", "phase2-secret")
	recCl2 := httptest.NewRecorder()
	h.ServeHTTP(recCl2, reqCl2)
	if recCl2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on second claim after wipe, got %d", recCl2.Code)
	}
}
