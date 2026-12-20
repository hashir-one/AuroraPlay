package music

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"golang.org/x/sync/singleflight"
)

const (
	musicBlockSize       int64 = 256 * 1024      // 256 KiB aligned audio block
	musicChunkCacheBytes int64 = 6 * 1024 * 1024 // 6 MiB byte-bounded track-chunk LRU
	musicMaxCachedBlock  int64 = 512 * 1024
)

var allowedAudioHostSuffixes = []string{
	".saavncdn.com",
	"saavncdn.com",
	".jiosaavn.com",
	"jiosaavn.com",
	".akamaized.net",
	".cloudfront.net",
}

type audioBlockKey struct {
	SongID  string
	Quality string
	Offset  int64
}

type cachedAudioBlock struct {
	data        []byte
	contentType string
	etag        string
	totalSize   int64
	quality     string
}

type audioBlockCache struct {
	mu       sync.RWMutex
	lru      *lru.Cache[audioBlockKey, cachedAudioBlock]
	maxBytes int64
	curBytes atomic.Int64
	hits     atomic.Int64
	misses   atomic.Int64
}

func newAudioBlockCache(maxBytes int64) *audioBlockCache {
	c := &audioBlockCache{maxBytes: maxBytes}
	if maxBytes > 0 {
		if cache, err := lru.NewWithEvict[audioBlockKey, cachedAudioBlock](64, func(_ audioBlockKey, val cachedAudioBlock) {
			c.curBytes.Add(-int64(len(val.data)))
		}); err == nil {
			c.lru = cache
		}
	}
	return c
}

func (c *audioBlockCache) Get(key audioBlockKey) (cachedAudioBlock, bool) {
	if c == nil || c.lru == nil {
		return cachedAudioBlock{}, false
	}
	c.mu.RLock()
	v, ok := c.lru.Get(key)
	c.mu.RUnlock()
	if ok {
		c.hits.Add(1)
	} else {
		c.misses.Add(1)
	}
	return v, ok
}

func (c *audioBlockCache) Add(key audioBlockKey, blk cachedAudioBlock) {
	if c == nil || c.lru == nil || len(blk.data) == 0 || int64(len(blk.data)) > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lru.Contains(key) {
		c.lru.Remove(key)
	}
	for c.curBytes.Load()+int64(len(blk.data)) > c.maxBytes && c.lru.Len() > 0 {
		c.lru.RemoveOldest()
	}
	c.curBytes.Add(int64(len(blk.data)))
	c.lru.Add(key, blk)
}

func (c *audioBlockCache) Stats() (entries int, bytesUsed int64, hits, misses int64) {
	if c == nil {
		return 0, 0, 0, 0
	}
	c.mu.RLock()
	if c.lru != nil {
		entries = c.lru.Len()
	}
	c.mu.RUnlock()
	return entries, c.curBytes.Load(), c.hits.Load(), c.misses.Load()
}

// StreamProxy forwards HTTP Range audio requests from upstream CDN to clients with
// a 6 MiB byte-bounded chunk LRU cache, singleflight coalescing, bitrate fallback cascade
// (320 -> 160 -> 96), and stale-URL refresh for same-origin CORS-safe EQ/Visualizers.
type StreamProxy struct {
	store          Store
	provider       CatalogProvider
	client         *http.Client
	blockCache     *audioBlockCache
	sf             singleflight.Group
	allowLoopbacks bool // test-only hook for httptest upstream servers
}

// NewStreamProxy creates a Range-forwarding audio proxy with a 6 MiB hot block cache.
func NewStreamProxy(store Store, provider CatalogProvider, client *http.Client) *StreamProxy {
	if client == nil {
		dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
		tr := &http.Transport{
			DialContext:           dialer.DialContext,
			MaxIdleConns:          32,
			IdleConnTimeout:       60 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
		}
		client = &http.Client{Transport: tr}
	}
	return &StreamProxy{
		store:      store,
		provider:   provider,
		client:     client,
		blockCache: newAudioBlockCache(musicChunkCacheBytes),
	}
}

// SetAllowLoopbacksForTest permits loopback HTTP URLs strictly in Go unit tests.
func (p *StreamProxy) SetAllowLoopbacksForTest(allow bool) {
	p.allowLoopbacks = allow
}

// BlockCacheStats returns telemetry for the 6 MiB music track-chunk LRU cache.
func (p *StreamProxy) BlockCacheStats() (entries int, bytesUsed int64, hits, misses int64) {
	if p == nil {
		return 0, 0, 0, 0
	}
	return p.blockCache.Stats()
}

// ResolveAudioURL picks the best matching CDN stream URL for song at requested bitrate (e.g. "320", "160", "96").
func ResolveAudioURL(song Song, requestedQuality string) string {
	candidates := ResolveAudioCandidates(song, requestedQuality)
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0].URL
}

// ResolveAudioCandidates returns deduplicated bitrate candidates ordered with requestedQuality first,
// followed by graceful downgrade tiers (320kbps -> 160kbps -> 96kbps -> 48kbps -> 12kbps).
func ResolveAudioCandidates(song Song, requestedQuality string) []QualityURL {
	if len(song.DownloadURL) == 0 {
		return nil
	}
	priority := []string{"320kbps", "160kbps", "96kbps", "48kbps", "12kbps"}
	qNorm := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(requestedQuality)), "kbps")
	order := make([]string, 0, len(priority)+1)
	if qNorm != "" {
		order = append(order, qNorm+"kbps")
	}
	order = append(order, priority...)

	out := make([]QualityURL, 0, len(song.DownloadURL))
	seenURL := make(map[string]bool, len(song.DownloadURL))
	for _, bitrate := range order {
		for _, dl := range song.DownloadURL {
			if dl.URL == "" || seenURL[dl.URL] {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(dl.Quality), bitrate) {
				qLabel := strings.TrimSpace(dl.Quality)
				if qLabel == "" {
					qLabel = bitrate
				}
				seenURL[dl.URL] = true
				out = append(out, QualityURL{Quality: qLabel, URL: dl.URL})
			}
		}
	}
	for i := len(song.DownloadURL) - 1; i >= 0; i-- {
		dl := song.DownloadURL[i]
		if dl.URL == "" || seenURL[dl.URL] {
			continue
		}
		seenURL[dl.URL] = true
		qLabel := strings.TrimSpace(dl.Quality)
		if qLabel == "" {
			qLabel = "unknown"
		}
		out = append(out, QualityURL{Quality: qLabel, URL: dl.URL})
	}
	return out
}

func normalizeRequestedQualityKey(requestedQuality string) string {
	qNorm := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(requestedQuality)), "kbps")
	if qNorm == "" {
		return "default"
	}
	return qNorm + "kbps"
}

func (p *StreamProxy) isAllowedUpstream(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if p.allowLoopbacks && (host == "127.0.0.1" || host == "::1" || host == "localhost") {
		return u.Scheme == "http" || u.Scheme == "https"
	}
	if u.Scheme != "https" {
		return false
	}
	for _, suf := range allowedAudioHostSuffixes {
		if host == suf || strings.HasSuffix(host, suf) {
			return true
		}
	}
	return false
}

// ServeStream handles GET/HEAD /api/music/stream/{id}?quality=320.
func (p *StreamProxy) ServeStream(w http.ResponseWriter, r *http.Request) {
	songID := strings.TrimSpace(r.PathValue("id"))
	if songID == "" {
		writeJSONError(w, http.StatusBadRequest, "missing song id")
		return
	}
	quality := r.URL.Query().Get("quality")
	reqKeyQ := normalizeRequestedQualityKey(quality)

	rngHeader := r.Header.Get("Range")
	ifRngHeader := r.Header.Get("If-Range")
	if r.Method == http.MethodGet && ifRngHeader == "" && p.blockCache != nil {
		if rStart, rEnd, blkOffset, singleBlk := parseSingleBlockByteRange(rngHeader); singleBlk {
			blk, err, handledDirect := p.tryServeCachedAudioBlock(r.Context(), songID, reqKeyQ, quality, blkOffset, rStart, rEnd)
			if err == nil && !handledDirect {
				p.writeAudioBlockSlice(w, blk, blkOffset, rStart, rEnd)
				return
			}
		}
	}

	song, err := p.loadSong(r.Context(), songID, false)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "song not found")
		return
	}

	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}

	resp, usedQuality, usedURL, sawDisallowed, lastErr := p.openWithCascadeAndRefresh(r.Context(), songID, song, quality, method, rngHeader, ifRngHeader)
	if resp == nil {
		if sawDisallowed && lastErr == nil {
			writeJSONError(w, http.StatusBadGateway, "upstream audio stream unavailable")
			return
		}
		if lastErr != nil {
			writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("upstream audio error: %v", lastErr))
			return
		}
		writeJSONError(w, http.StatusBadGateway, "upstream audio stream unavailable")
		return
	}
	defer resp.Body.Close()

	ct := resolveAudioContentType(resp.Header.Get("Content-Type"), usedURL)
	w.Header().Set("Content-Type", ct)
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	ar := resp.Header.Get("Accept-Ranges")
	if ar == "" {
		ar = "bytes"
	}
	w.Header().Set("Accept-Ranges", ar)
	if etag := resp.Header.Get("ETag"); etag != "" {
		w.Header().Set("ETag", etag)
	}
	if usedQuality != "" {
		w.Header().Set("X-Aurora-Audio-Bitrate", usedQuality)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges, X-Aurora-Audio-Bitrate")

	status := resp.StatusCode
	if status <= 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, resp.Body)
}

func resolveAudioContentType(ct, targetURL string) string {
	if ct != "" && ct != "application/octet-stream" {
		return ct
	}
	if strings.Contains(strings.ToLower(targetURL), ".mp3") {
		return "audio/mpeg"
	}
	return "audio/mp4"
}

func parseSingleBlockByteRange(rng string) (start, end, blockOffset int64, ok bool) {
	rng = strings.TrimSpace(rng)
	if !strings.HasPrefix(rng, "bytes=") || strings.Contains(rng, ",") {
		return 0, 0, 0, false
	}
	spec := strings.TrimPrefix(rng, "bytes=")
	dash := strings.IndexByte(spec, '-')
	if dash <= 0 || dash == len(spec)-1 {
		return 0, 0, 0, false
	}
	s, err1 := strconv.ParseInt(strings.TrimSpace(spec[:dash]), 10, 64)
	e, err2 := strconv.ParseInt(strings.TrimSpace(spec[dash+1:]), 10, 64)
	if err1 != nil || err2 != nil || s < 0 || e < s || (e-s+1) > musicBlockSize {
		return 0, 0, 0, false
	}
	bStart := (s / musicBlockSize) * musicBlockSize
	bEnd := (e / musicBlockSize) * musicBlockSize
	if bStart != bEnd {
		return 0, 0, 0, false
	}
	return s, e, bStart, true
}

func parseTotalFromContentRange(cr string, bodyLen int64, isFullOK bool) (int64, bool) {
	if isFullOK {
		return bodyLen, true
	}
	slash := strings.LastIndexByte(cr, '/')
	if slash < 0 || slash == len(cr)-1 {
		return 0, false
	}
	totalStr := strings.TrimSpace(cr[slash+1:])
	if totalStr == "*" {
		return 0, false
	}
	total, err := strconv.ParseInt(totalStr, 10, 64)
	if err != nil || total <= 0 {
		return 0, false
	}
	return total, true
}

func (p *StreamProxy) tryServeCachedAudioBlock(
	ctx context.Context,
	songID, reqKeyQ, rawQuality string,
	blkOffset, rStart, rEnd int64,
) (cachedAudioBlock, error, bool) {
	key := audioBlockKey{SongID: songID, Quality: reqKeyQ, Offset: blkOffset}
	if blk, ok := p.blockCache.Get(key); ok {
		return blk, nil, false
	}

	sfKey := fmt.Sprintf("blk:%s:%s:%d", songID, reqKeyQ, blkOffset)
	ch := p.sf.DoChan(sfKey, func() (any, error) {
		if blk, ok := p.blockCache.Get(key); ok {
			return blk, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()

		song, err := p.loadSong(fetchCtx, songID, false)
		if err != nil {
			return nil, err
		}
		blkEnd := blkOffset + musicBlockSize - 1
		blkRange := fmt.Sprintf("bytes=%d-%d", blkOffset, blkEnd)
		resp, usedQ, usedURL, _, upErr := p.openWithCascadeAndRefresh(fetchCtx, songID, song, rawQuality, http.MethodGet, blkRange, "")
		if upErr != nil || resp == nil {
			if upErr != nil {
				return nil, upErr
			}
			return nil, fmt.Errorf("upstream unavailable")
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			return nil, fmt.Errorf("range not satisfiable")
		}
		if resp.StatusCode == http.StatusOK && (blkOffset > 0 || resp.ContentLength > musicMaxCachedBlock || resp.ContentLength < 0) {
			return nil, fmt.Errorf("non-range full stream")
		}
		body, rErr := io.ReadAll(io.LimitReader(resp.Body, musicMaxCachedBlock+1))
		if rErr != nil || int64(len(body)) > musicMaxCachedBlock {
			return nil, fmt.Errorf("block read invalid or oversized")
		}
		totalSize, ok := parseTotalFromContentRange(resp.Header.Get("Content-Range"), int64(len(body)), resp.StatusCode == http.StatusOK)
		if !ok {
			return nil, fmt.Errorf("missing total content size")
		}
		blk := cachedAudioBlock{
			data:        body,
			contentType: resolveAudioContentType(resp.Header.Get("Content-Type"), usedURL),
			etag:        resp.Header.Get("ETag"),
			totalSize:   totalSize,
			quality:     usedQ,
		}
		p.blockCache.Add(key, blk)
		return blk, nil
	})

	select {
	case res := <-ch:
		if res.Err != nil {
			return cachedAudioBlock{}, res.Err, true
		}
		blk, ok := res.Val.(cachedAudioBlock)
		if !ok {
			return cachedAudioBlock{}, fmt.Errorf("invalid cached block"), true
		}
		_ = rStart
		_ = rEnd
		return blk, nil, false
	case <-ctx.Done():
		return cachedAudioBlock{}, ctx.Err(), true
	}
}

func (p *StreamProxy) writeAudioBlockSlice(w http.ResponseWriter, blk cachedAudioBlock, blkOffset, rStart, rEnd int64) {
	if rStart >= blk.totalSize {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", blk.totalSize))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	actualEnd := rEnd
	if actualEnd >= blk.totalSize {
		actualEnd = blk.totalSize - 1
	}
	sliceStart := rStart - blkOffset
	sliceEnd := (actualEnd - blkOffset) + 1
	if sliceStart < 0 || sliceEnd > int64(len(blk.data)) || sliceEnd < sliceStart {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", blk.totalSize))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	payload := blk.data[sliceStart:sliceEnd]
	w.Header().Set("Content-Type", blk.contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rStart, actualEnd, blk.totalSize))
	w.Header().Set("Accept-Ranges", "bytes")
	if blk.etag != "" {
		w.Header().Set("ETag", blk.etag)
	}
	if blk.quality != "" {
		w.Header().Set("X-Aurora-Audio-Bitrate", blk.quality)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges, X-Aurora-Audio-Bitrate")
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(payload)
}

func (p *StreamProxy) openWithCascadeAndRefresh(
	ctx context.Context,
	songID string,
	song Song,
	requestedQuality, method, rngHeader, ifRngHeader string,
) (resp *http.Response, usedQuality, usedURL string, sawDisallowed bool, lastErr error) {
	tryList := func(s Song) (*http.Response, string, string, bool, error) {
		candidates := ResolveAudioCandidates(s, requestedQuality)
		var localErr error
		localDisallowed := false
		for _, cand := range candidates {
			if !p.isAllowedUpstream(cand.URL) {
				localDisallowed = true
				continue
			}
			upReq, reqErr := http.NewRequestWithContext(ctx, method, cand.URL, nil)
			if reqErr != nil {
				localErr = reqErr
				continue
			}
			upReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/134.0.0.0 Safari/537.36")
			if rngHeader != "" {
				upReq.Header.Set("Range", rngHeader)
			}
			if ifRngHeader != "" {
				upReq.Header.Set("If-Range", ifRngHeader)
			}
			r, doErr := p.client.Do(upReq)
			if doErr != nil {
				localErr = doErr
				continue
			}
			if r.StatusCode >= 400 && r.StatusCode != http.StatusRequestedRangeNotSatisfiable {
				_ = r.Body.Close()
				localErr = fmt.Errorf("upstream status %d on %s", r.StatusCode, cand.Quality)
				continue
			}
			return r, cand.Quality, cand.URL, localDisallowed, nil
		}
		return nil, "", "", localDisallowed, localErr
	}

	resp, usedQuality, usedURL, sawDisallowed, lastErr = tryList(song)
	if resp != nil || p.provider == nil || ctx.Err() != nil {
		return resp, usedQuality, usedURL, sawDisallowed, lastErr
	}
	if sawDisallowed && lastErr == nil {
		return nil, "", "", true, nil
	}

	refreshed, rErr := p.loadSong(ctx, songID, true)
	if rErr != nil {
		return nil, "", "", sawDisallowed, lastErr
	}
	resp, usedQuality, usedURL, dis2, err2 := tryList(refreshed)
	if err2 != nil {
		lastErr = err2
	}
	return resp, usedQuality, usedURL, sawDisallowed || dis2, lastErr
}

func (p *StreamProxy) loadSong(ctx context.Context, songID string, forceRefresh bool) (Song, error) {
	if !forceRefresh && p.store != nil {
		if s, ok, err := p.store.GetSong(ctx, songID); err == nil && ok && len(s.DownloadURL) > 0 {
			return s, nil
		}
	}
	if p.provider == nil {
		return Song{}, ErrSongNotFound
	}
	sfKey := "song:" + songID
	if forceRefresh {
		sfKey = "refresh:" + songID
	}
	v, err, _ := p.sf.Do(sfKey, func() (any, error) {
		songs, err := p.provider.GetSongsByID(ctx, []string{songID})
		if err != nil || len(songs) == 0 {
			return Song{}, ErrSongNotFound
		}
		if p.store != nil {
			_ = p.store.UpsertSongs(ctx, songs)
		}
		return songs[0], nil
	})
	if err != nil {
		return Song{}, ErrSongNotFound
	}
	song, ok := v.(Song)
	if !ok {
		return Song{}, ErrSongNotFound
	}
	return song, nil
}
