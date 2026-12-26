package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestAutoSetupStatusNeverLeaksSavedSessionAndClaimWipesIt(t *testing.T) {
	sc := newSidecarServer("sess-secret", "", nil)
	h := sc.handler()

	sc.autoSetup.mu.Lock()
	sc.autoSetup.state = autoSetupSnapshot{
		Action:          "add_bot",
		Stage:           "completed",
		HasSavedSession: true,
		ChannelID:       555,
	}
	sc.autoSetup.pendingToks = []string{"888:NEW_TOK_12345678901234567890123456"}
	sc.autoSetup.pendingSession = "U0VDUkVUX1NFU1NJT05fQllURVM="
	sc.autoSetup.pendingClaim = true
	sc.autoSetup.mu.Unlock()

	reqSt := httptest.NewRequest(http.MethodGet, "/v1/control/auth/status", nil)
	reqSt.Header.Set("X-Sidecar-Token", "sess-secret")
	recSt := httptest.NewRecorder()
	h.ServeHTTP(recSt, reqSt)
	if strings.Contains(recSt.Body.String(), "U0VDUkVUX1NFU1NJT05fQllURVM=") {
		t.Fatalf("status endpoint leaked saved_session!")
	}

	reqCl := httptest.NewRequest(http.MethodPost, "/v1/control/auth/claim", nil)
	reqCl.Header.Set("X-Sidecar-Token", "sess-secret")
	recCl := httptest.NewRecorder()
	h.ServeHTTP(recCl, reqCl)
	if !strings.Contains(recCl.Body.String(), "U0VDUkVUX1NFU1NJT05fQllURVM=") {
		t.Fatalf("expected saved_session on first claim, got: %s", recCl.Body.String())
	}
	if sc.autoSetup.pendingSession != "" {
		t.Fatalf("expected pendingSession wiped after claim")
	}
}

func TestParseBotFatherFloodDelay(t *testing.T) {
	cases := []struct {
		name      string
		reply     string
		wantFlood bool
		wantHard  bool
		wantDur   time.Duration
	}{
		{
			name:      "300 seconds flood",
			reply:     "Sorry, too many attempts. Please try again in 300 seconds.",
			wantFlood: true,
			wantDur:   300 * time.Second,
		},
		{
			name:      "5 minutes flood",
			reply:     "Sorry, too many attempts. Please try again in 5 minutes.",
			wantFlood: true,
			wantDur:   5 * time.Minute,
		},
		{
			name:      "hours minutes seconds combo",
			reply:     "Sorry, too many attempts. Please try again in 1 hour, 2 minutes and 15 seconds.",
			wantFlood: true,
			wantDur:   time.Hour + 2*time.Minute + 15*time.Second,
		},
		{
			name:      "no explicit duration falls back to 5m",
			reply:     "Sorry, too many attempts. Please try again later.",
			wantFlood: true,
			wantDur:   5 * time.Minute,
		},
		{
			name:     "20 bot hard limit",
			reply:    "Sorry, you can't create more than 20 bots.",
			wantHard: true,
		},
		{
			name:      "normal prompt",
			reply:     "Alright, a new bot. How are we going to call it?",
			wantFlood: false,
			wantHard:  false,
		},
	}
	for _, tc := range cases {
		d, isFlood, isHard := parseBotFatherFloodDelay(tc.reply)
		if isFlood != tc.wantFlood || isHard != tc.wantHard || d != tc.wantDur {
			t.Fatalf("%s: got (dur=%v, flood=%v, hard=%v), want (dur=%v, flood=%v, hard=%v)",
				tc.name, d, isFlood, isHard, tc.wantDur, tc.wantFlood, tc.wantHard)
		}
	}
}

func TestExtractInlineButtonsAndMyBotsUsernames(t *testing.T) {
	msg := &tg.Message{
		ID: 42,
		ReplyMarkup: &tg.ReplyInlineMarkup{
			Rows: []tg.KeyboardInlineButtonRow{
				{
					Buttons: []tg.KeyboardInlineButton{
						{Text: "@ap_one_bot", Type: &tg.InlineButtonTypeCallback{Data: []byte("b1")}},
						{Text: "@my_other_bot", Type: &tg.InlineButtonTypeCallback{Data: []byte("b2")}},
					},
				},
				{
					Buttons: []tg.KeyboardInlineButton{
						{Text: "Next »", Type: &tg.InlineButtonTypeCallback{Data: []byte("next")}},
					},
				},
			},
		},
	}
	bots := extractBotUsernamesFromMyBotsMsg(msg)
	if len(bots) != 2 || bots[0] != "ap_one_bot" || bots[1] != "my_other_bot" {
		t.Fatalf("unexpected bots: %v", bots)
	}
	if next := findNextPageButton(msg); string(next) != "next" {
		t.Fatalf("expected next button data 'next', got %q", string(next))
	}
	if !isLikelyAuroraBot("ap_one_bot", nil) || isLikelyAuroraBot("my_other_bot", nil) {
		t.Fatalf("unexpected isLikelyAuroraBot heuristic")
	}
}

func TestConfirmAndDeferredFloodClaim(t *testing.T) {
	sc := newSidecarServer("confirm-secret", "", nil)
	h := sc.handler()

	// Confirm rejected when not awaiting_choice
	reqBad := httptest.NewRequest(http.MethodPost, "/v1/control/auth/confirm", strings.NewReader(`{"channel_id":123}`))
	reqBad.Header.Set("X-Sidecar-Token", "confirm-secret")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when not awaiting_choice, got %d", recBad.Code)
	}

	// Confirm succeeds and delivers choice when awaiting_choice
	sc.autoSetup.mu.Lock()
	sc.autoSetup.confirmCh = make(chan autoSetupConfirmReq, 1)
	sc.autoSetup.state = autoSetupSnapshot{
		Stage: "awaiting_choice",
		DiscoveredChannels: []discoveredChannel{
			{ID: 12345, Title: "AuroraPlay Vault", IsLinkedMatch: true},
		},
		DiscoveredBots: []discoveredBot{
			{Username: "ap_old_1_bot", IsAuroraBot: true, AdminInChannel: true},
		},
	}
	sc.autoSetup.mu.Unlock()

	reqOk := httptest.NewRequest(http.MethodPost, "/v1/control/auth/confirm", strings.NewReader(`{"channel_id":12345,"reuse_bot_usernames":["ap_old_1_bot"],"target_bot_count":4}`))
	reqOk.Header.Set("X-Sidecar-Token", "confirm-secret")
	recOk := httptest.NewRecorder()
	h.ServeHTTP(recOk, reqOk)
	if recOk.Code != http.StatusOK {
		t.Fatalf("expected 200 on confirm, got %d: %s", recOk.Code, recOk.Body.String())
	}
	select {
	case got := <-sc.autoSetup.confirmCh:
		if got.ChannelID != 12345 || got.TargetBotCount != 4 || len(got.ReuseBotUsernames) != 1 {
			t.Fatalf("unexpected confirmed payload: %+v", got)
		}
	default:
		t.Fatal("confirm choice was not delivered to confirmCh")
	}

	// Deferred flood claim reports remaining bots & cooldown cleanly
	sc.autoSetup.mu.Lock()
	sc.autoSetup.state = autoSetupSnapshot{
		Action:                "full",
		Stage:                 "completed",
		ChannelID:             12345,
		ChannelTitle:          "AuroraPlay Vault",
		ReusedChannel:         true,
		NeedsServerVerify:     false,
		BotUsernames:          []string{"ap_old_1_bot", "ap_new_2_bot"},
		ReusedBotUsernames:    []string{"ap_old_1_bot"},
		TargetBotCount:        4,
		DeferredBotsRemaining: 2,
		FloodWaitSec:          300,
		FloodReason:           "Sorry, too many attempts. Please try again in 300 seconds.",
	}
	sc.autoSetup.pendingToks = []string{"1:TOK_ONE_12345678901234567890123456", "2:TOK_TWO_12345678901234567890123456"}
	sc.autoSetup.pendingClaim = true
	sc.autoSetup.mu.Unlock()

	reqCl := httptest.NewRequest(http.MethodPost, "/v1/control/auth/claim", nil)
	reqCl.Header.Set("X-Sidecar-Token", "confirm-secret")
	recCl := httptest.NewRecorder()
	h.ServeHTTP(recCl, reqCl)
	if recCl.Code != http.StatusOK {
		t.Fatalf("expected 200 on claim, got %d", recCl.Code)
	}
	var res struct {
		OK                    bool     `json:"ok"`
		ReusedChannel         bool     `json:"reused_channel"`
		NeedsServerVerify     bool     `json:"needs_server_verify"`
		DeferredBotsRemaining int      `json:"deferred_bots_remaining"`
		FloodWaitSec          int      `json:"flood_wait_sec"`
		BotTokens             []string `json:"bot_tokens"`
	}
	if err := json.Unmarshal(recCl.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode claim: %v", err)
	}
	if !res.OK || !res.ReusedChannel || res.NeedsServerVerify || res.DeferredBotsRemaining != 2 || res.FloodWaitSec != 300 || len(res.BotTokens) != 2 {
		t.Fatalf("unexpected deferred claim payload: %+v", res)
	}
}

func TestDriveSetupReuseFirstHelpers(t *testing.T) {
	// Zero new bots allowed on drive_setup when reusable Personal Streaming bots exist
	if got := resolveDriveStartBotCount("drive_setup", 0, true); got != 0 {
		t.Fatalf("expected 0 new bots when reusing personal bots, got %d", got)
	}
	if got := resolveDriveStartBotCount("drive_setup", 2, true); got != 2 {
		t.Fatalf("expected 2 extra bots when explicitly requested, got %d", got)
	}
	if got := resolveDriveStartBotCount("drive_setup", 0, false); got != 1 {
		t.Fatalf("expected default 1 bot when no reusable bots exist, got %d", got)
	}
	if got := resolveDriveStartBotCount("full", 0, true); got != 1 {
		t.Fatalf("full setup should still default to 1, got %d", got)
	}

	// Filter excludes movie channel AND any channel where the server Bridge Bot is admin
	cands := []discoveredChannel{
		{ID: 100, Title: "Movie Vault", AdminBots: []string{"ap_1_bot"}},
		{ID: 200, Title: "Other Bridged", AdminBots: []string{"AuroraMainBot"}},
		{ID: 300, Title: "Flagged Bridged", BridgeIsAdmin: true},
		{ID: 400, Title: "Clean Drive Vault", AdminBots: []string{"ap_1_bot"}},
	}
	eligible := filterEligibleDriveChannels(cands, 100, "auroramainbot")
	if len(eligible) != 1 || eligible[0].ID != 400 {
		t.Fatalf("expected only clean channel 400, got %+v", eligible)
	}
}
