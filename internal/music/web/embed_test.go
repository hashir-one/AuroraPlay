package musicweb

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedSPAMountPrefixAndHeaders(t *testing.T) {
	hRoot := Handler("")
	hSub := Handler("/music")

	for _, tc := range []struct {
		name    string
		handler http.Handler
		path    string
	}{
		{"root index", hRoot, "/"},
		{"subpath index", hSub, "/music/"},
		{"subpath deep link", hSub, "/music/album/abc"},
	} {
		rec := httptest.NewRecorder()
		tc.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Aurora") {
			t.Fatalf("%s failed: status=%d", tc.name, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("%s unexpected Cache-Control: %q", tc.name, cc)
		}
	}

	// Missing asset must 404 instead of returning index.html
	recAsset404 := httptest.NewRecorder()
	hSub.ServeHTTP(recAsset404, httptest.NewRequest(http.MethodGet, "/music/assets/nonexistent.js", nil))
	if recAsset404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", recAsset404.Code)
	}

	// Obsidian Prism PWA icons & manifest must be bundled and served without legacy inline SVG data icons.
	for _, tc := range []struct {
		path      string
		wantMime  string
		wantMagic []byte
	}{
		{"/music/favicon.ico", "image/x-icon", []byte{0x00, 0x00, 0x01, 0x00}},
		{"/music/icons/icon-128.png", "image/png", []byte{0x89, 'P', 'N', 'G'}},
		{"/music/icons/icon-192.png", "image/png", []byte{0x89, 'P', 'N', 'G'}},
	} {
		rec := httptest.NewRecorder()
		hSub.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d", tc.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tc.wantMime) {
			t.Fatalf("%s expected content type %q, got %q", tc.path, tc.wantMime, ct)
		}
		if !strings.HasPrefix(rec.Body.String(), string(tc.wantMagic)) {
			t.Fatalf("%s invalid binary magic header", tc.path)
		}
	}

	recManifest := httptest.NewRecorder()
	hSub.ServeHTTP(recManifest, httptest.NewRequest(http.MethodGet, "/music/manifest.webmanifest", nil))
	if recManifest.Code != http.StatusOK || !strings.Contains(recManifest.Body.String(), "./icons/icon-192.png") {
		t.Fatalf("unexpected music manifest: status=%d body=%s", recManifest.Code, recManifest.Body.String())
	}
}
