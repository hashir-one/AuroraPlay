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
}
