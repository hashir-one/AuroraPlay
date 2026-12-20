package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"golang.org/x/sync/singleflight"
)

type etagCacheEntry struct {
	payload   []byte
	etag      string
	expiresAt time.Time
}

type etagCacheBucket struct {
	mu    sync.RWMutex
	lru   *lru.Cache[string, etagCacheEntry]
	epoch atomic.Uint64
	sf    singleflight.Group
}

func newETagCacheBucket(maxEntries int) *etagCacheBucket {
	if maxEntries <= 0 {
		maxEntries = 256
	}
	cache, _ := lru.New[string, etagCacheEntry](maxEntries)
	return &etagCacheBucket{lru: cache}
}

func (b *etagCacheBucket) Invalidate() {
	if b != nil {
		b.epoch.Add(1)
	}
}

func (b *etagCacheBucket) serveJSON(
	w http.ResponseWriter,
	r *http.Request,
	key string,
	ttl time.Duration,
	maxAgeSec int,
	isPublic bool,
	buildFn func() (any, int, error),
) {
	if b == nil || b.lru == nil {
		val, code, err := buildFn()
		if err != nil {
			writeJSON(w, code, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, code, val)
		return
	}

	versionedKey := "e" + strconv.FormatUint(b.epoch.Load(), 10) + ":" + key
	now := time.Now()

	b.mu.RLock()
	entry, ok := b.lru.Get(versionedKey)
	b.mu.RUnlock()

	if !ok || !now.Before(entry.expiresAt) {
		v, err, _ := b.sf.Do(versionedKey, func() (any, error) {
			b.mu.RLock()
			if cur, hit := b.lru.Get(versionedKey); hit && time.Now().Before(cur.expiresAt) {
				b.mu.RUnlock()
				return cur, nil
			}
			b.mu.RUnlock()

			payloadObj, code, bErr := buildFn()
			if bErr != nil || code != http.StatusOK {
				return nil, &etagBuildError{code: code, err: bErr, body: payloadObj}
			}
			raw, mErr := json.Marshal(payloadObj)
			if mErr != nil {
				return nil, &etagBuildError{code: http.StatusInternalServerError, err: mErr}
			}
			sum := sha256.Sum256(raw)
			etag := `"` + hex.EncodeToString(sum[:12]) + `"`
			created := etagCacheEntry{
				payload:   raw,
				etag:      etag,
				expiresAt: time.Now().Add(ttl),
			}
			b.mu.Lock()
			b.lru.Add(versionedKey, created)
			b.mu.Unlock()
			return created, nil
		})
		if err != nil {
			if be, isBuild := err.(*etagBuildError); isBuild {
				if be.body != nil {
					writeJSON(w, be.code, be.body)
					return
				}
				code := be.code
				if code <= 0 {
					code = http.StatusInternalServerError
				}
				writeJSON(w, code, map[string]any{"error": be.err.Error()})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		entry = v.(etagCacheEntry)
	}

	vis := "private"
	if isPublic {
		vis = "public"
	}
	w.Header().Set("ETag", entry.etag)
	w.Header().Set("Cache-Control", fmt.Sprintf("%s, max-age=%d, must-revalidate", vis, maxAgeSec))
	w.Header().Set("Vary", "Authorization, X-Aurora-Profile")

	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), entry.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.payload)
}

type etagBuildError struct {
	code int
	err  error
	body any
}

func (e *etagBuildError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("status %d", e.code)
}

func ifNoneMatchMatches(headerVal, etag string) bool {
	headerVal = strings.TrimSpace(headerVal)
	if headerVal == "" || etag == "" {
		return false
	}
	if headerVal == "*" {
		return true
	}
	cleanTarget := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(headerVal, ",") {
		cand := strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if cand == cleanTarget {
			return true
		}
	}
	return false
}

func tokenCacheFingerprint(tok string) string {
	if tok == "" {
		return "none"
	}
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:6])
}
