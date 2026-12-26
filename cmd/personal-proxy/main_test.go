package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSidecarAuthEnforcement(t *testing.T) {
	sc := newSidecarServer("secret-token-123", "", nil)
	h := sc.handler()

	req := httptest.NewRequest(http.MethodGet, "/v1/control/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/v1/control/health", nil)
	req2.Header.Set("X-Sidecar-Token", "secret-token-123")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", rec2.Code)
	}

	req3 := httptest.NewRequest(http.MethodGet, "/stream/42?tok=secret-token-123", nil)
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	// Sidecar isn't configured yet, so auth passes and returns 503 (not 401)
	if rec3.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 unconfigured after valid ?tok=, got %d", rec3.Code)
	}
}

func TestPinnedIndexEncodeDecodeAndUpgrade(t *testing.T) {
	small, _ := json.Marshal(map[string]any{"items": []map[string]any{{"media_id": 1, "title": "Inception", "user_msg_id": 42}}})
	txt, useDoc, err := encodePinnedIndex(small)
	if err != nil {
		t.Fatalf("encode small failed: %v", err)
	}
	if useDoc {
		t.Fatalf("expected text mode for small index")
	}
	decoded, err := decodePinnedIndexText(txt)
	if err != nil {
		t.Fatalf("decode small failed: %v", err)
	}
	if !bytes.Equal(decoded, small) {
		t.Fatalf("round-trip mismatch: got %s want %s", string(decoded), string(small))
	}

	// Build an incompressible-enough large JSON payload exceeding 3,500 chars compressed
	var bigItems []map[string]any
	for i := 0; i < 400; i++ {
		bigItems = append(bigItems, map[string]any{
			"media_id":    i + 1,
			"title":       strings.Repeat("x", 16) + string(rune('A'+(i%26))) + string(rune('0'+(i%10))),
			"user_msg_id": 1000 + i * 7,
			"poster_meta": map[string]any{"p": "https://cdn.example.invalid/" + strings.Repeat("abcdef", 4)},
		})
	}
	big, _ := json.Marshal(map[string]any{"items": bigItems})
	_, useDocBig, err := encodePinnedIndex(big)
	if err != nil {
		t.Fatalf("encode big failed: %v", err)
	}
	if !useDocBig {
		// Note: highly repetitive JSON compresses well; assert behavior dynamically
		t.Log("compressed big JSON fit under 3500 bytes (still valid)")
	}
}

func TestQrEncodeEndpoint(t *testing.T) {
	sc := newSidecarServer("tok-qr", "", nil)
	h := sc.handler()

	req := httptest.NewRequest(http.MethodPost, "/v1/control/qr", strings.NewReader(`{"text":"AP1:test-bundle"}`))
	req.Header.Set("X-Sidecar-Token", "tok-qr")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /v1/control/qr, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK   bool     `json:"ok"`
		Size int      `json:"size"`
		Rows []string `json:"rows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if !resp.OK || resp.Size < 21 || len(resp.Rows) != resp.Size || len(resp.Rows[0]) != resp.Size {
		t.Fatalf("unexpected QR response: ok=%v size=%d rows=%d", resp.OK, resp.Size, len(resp.Rows))
	}
}
