package tg

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/session"

	"tg-dirl/internal/db"
)

type memPromoterStore struct {
	mu  sync.Mutex
	rec *db.PromoterStateRecord
}

func (m *memPromoterStore) LoadPromoterState(_ context.Context) (*db.PromoterStateRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rec == nil {
		return nil, nil
	}
	cp := *m.rec
	return &cp, nil
}

func (m *memPromoterStore) SavePromoterState(_ context.Context, rec db.PromoterStateRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := rec
	if cp.SessionCreatedAt.IsZero() {
		if m.rec != nil && !m.rec.SessionCreatedAt.IsZero() {
			cp.SessionCreatedAt = m.rec.SessionCreatedAt
		} else {
			cp.SessionCreatedAt = time.Now().UTC()
		}
	}
	cp.UpdatedAt = time.Now().UTC()
	m.rec = &cp
	return nil
}

func (m *memPromoterStore) ClearPromoterState(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rec = nil
	return nil
}

func TestParseBotTokensAndChannelReference(t *testing.T) {
	raw := "123456:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nbad-token, 123456:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\t999999:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	valid, invalid := ParseBotTokens(raw)
	if len(valid) != 2 {
		t.Fatalf("expected 2 valid unique tokens, got %d (%v)", len(valid), valid)
	}
	if len(invalid) != 1 || invalid[0] != "bad-token" {
		t.Fatalf("expected [bad-token], got %v", invalid)
	}

	cases := []struct {
		raw      string
		wantKind string
		wantVal  string
	}{
		{"-1006006405126", "channel_id", "6006405126"},
		{"-987654321", "chat_id", "987654321"},
		{"@auroraplay_chat", "username", "auroraplay_chat"},
		{"https://t.me/+AbCdEfGh", "invite", "AbCdEfGh"},
		{"t.me/publicchan/", "username", "publicchan"},
	}
	for _, tc := range cases {
		kind, val, err := ParseChannelReference(tc.raw)
		if err != nil {
			t.Fatalf("ParseChannelReference(%q) error: %v", tc.raw, err)
		}
		if kind != tc.wantKind || val != tc.wantVal {
			t.Fatalf("ParseChannelReference(%q) = (%q, %q), want (%q, %q)", tc.raw, kind, val, tc.wantKind, tc.wantVal)
		}
	}
}

func TestResolveBotTokensWithMockBotAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "11111:AAAAAAAAAAAAAAAAAAAAAAAAAAAAA") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"result": map[string]any{"id": 11111, "is_bot": true, "first_name": "Alpha", "username": "alpha_stream_bot"},
			})
			return
		}
		if strings.Contains(r.URL.Path, "22222:BBBBBBBBBBBBBBBBBBBBBBBBBBBBB") {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":          false,
				"description": "Unauthorized",
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	svc := NewPromoterService(12345, "hash", []byte("0123456789abcdef0123456789abcdef"), &memPromoterStore{}, nil)
	svc.SetBotAPIBaseForTest(srv.URL, srv.Client())

	res := svc.ResolveTokens(context.Background(), []string{
		"11111:AAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"22222:BBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
	})
	if len(res) != 2 {
		t.Fatalf("expected 2 results, got %d", len(res))
	}
	if !res[0].Valid || res[0].Username != "alpha_stream_bot" || res[0].BotID != "bot-11111" {
		t.Fatalf("unexpected valid bot result: %+v", res[0])
	}
	if res[1].Valid || !strings.Contains(res[1].Error, "Unauthorized") {
		t.Fatalf("expected unauthorized error for second token, got %+v", res[1])
	}
}

func TestDBEncryptedSessionStorageAndImportJSON(t *testing.T) {
	store := &memPromoterStore{}
	key := []byte("super-secret-32-byte-aes-gcm-key")
	storage := newDBEncryptedSessionStorage(store, key)
	ctx := context.Background()

	if _, err := storage.LoadSession(ctx); err != session.ErrNotFound {
		t.Fatalf("expected session.ErrNotFound, got %v", err)
	}

	sample := []byte(`{"Version":1,"Data":{"DC":5,"Addr":"149.154.171.5:443"}}`)
	oldTime := time.Now().UTC().Add(-26 * time.Hour)
	storage.setMeta(2139560486, "hashir", "+91******3210", &oldTime)
	if err := storage.StoreSession(ctx, sample); err != nil {
		t.Fatalf("StoreSession: %v", err)
	}
	if store.rec == nil || strings.Contains(store.rec.EncryptedSession, "149.154.171.5") {
		t.Fatalf("expected session bytes to be AES-GCM encrypted in store")
	}

	loaded, err := storage.LoadSession(ctx)
	if err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if string(loaded) != string(sample) {
		t.Fatalf("roundtrip mismatch: got %q, want %q", string(loaded), string(sample))
	}

	svc := NewPromoterService(12345, "hash", key, store, nil)
	if _, err := svc.ImportSessionJSON(ctx, []byte(`{"invalid":true}`), nil, true); err == nil {
		t.Fatalf("expected invalid session JSON rejection")
	}
	st, err := svc.ImportSessionJSON(ctx, sample, &oldTime, true)
	if err != nil {
		t.Fatalf("ImportSessionJSON valid: %v", err)
	}
	if !st.Linked || !st.Aged24hReady {
		t.Fatalf("expected aged linked promoter status, got %+v", st)
	}

	if err := svc.Disconnect(ctx); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	stAfter, err := svc.Status(ctx)
	if err != nil || stAfter.Linked {
		t.Fatalf("expected unlinked status after Disconnect, got %+v %v", stAfter, err)
	}
}

func TestRecomputeBotSummaries(t *testing.T) {
	bots := []ResolvedBot{
		{BotID: "bot-1", Username: "b1"},
		{BotID: "bot-2", Username: "b2"},
		{BotID: "bot-3", Username: "b3"},
	}
	res := &MultiChatPromoResult{
		ResolvedChats: []AdminChatTarget{
			{ChatID: -1001, Title: "Log Group"},
			{ChatID: -1002, Title: "Files Chan"},
		},
		Outcomes: []BotPromoOutcome{
			{BotID: "bot-1", ChatID: -1001, Status: "already_admin"},
			{BotID: "bot-1", ChatID: -1002, Status: "promoted"},
			{BotID: "bot-2", ChatID: -1001, Status: "promoted"},
			{BotID: "bot-2", ChatID: -1002, Status: "pending_promo"},
			{BotID: "bot-3", ChatID: -1001, Status: "failed"},
			{BotID: "bot-3", ChatID: -1002, Status: "pending_promo"},
		},
	}
	recomputeBotSummaries(res, bots)
	if len(res.PromotedBotIDs) != 1 || res.PromotedBotIDs[0] != "bot-1" {
		t.Fatalf("expected [bot-1] promoted across all chats, got %v", res.PromotedBotIDs)
	}
	if len(res.PendingPromoBotIDs) != 2 {
		t.Fatalf("expected bot-2 and bot-3 pending_promo, got %v", res.PendingPromoBotIDs)
	}
}
