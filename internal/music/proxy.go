package music

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var allowedAudioHostSuffixes = []string{
	".saavncdn.com",
	"saavncdn.com",
	".jiosaavn.com",
	"jiosaavn.com",
	".akamaized.net",
	".cloudfront.net",
}

// StreamProxy forwards HTTP Range audio requests directly from upstream CDN to clients
// without buffering full tracks in RAM, enabling instant scrubbing, ISP bypass fallback,
// and same-origin CORS-safe Web Audio API EQ/Visualizers.
type StreamProxy struct {
	store          Store
	provider       CatalogProvider
	client         *http.Client
	allowLoopbacks bool // test-only hook for httptest upstream servers
}

// NewStreamProxy creates a zero-buffer Range-forwarding audio proxy.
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
		store:    store,
		provider: provider,
		client:   client,
	}
}

// SetAllowLoopbacksForTest permits loopback HTTP URLs strictly in Go unit tests.
func (p *StreamProxy) SetAllowLoopbacksForTest(allow bool) {
	p.allowLoopbacks = allow
}

// ResolveAudioURL picks the best matching CDN stream URL for song at requested bitrate (e.g. "320", "160", "96").
func ResolveAudioURL(song Song, requestedQuality string) string {
	if len(song.DownloadURL) == 0 {
		return ""
	}
	qNorm := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(requestedQuality)), "kbps")
	priority := []string{"320kbps", "160kbps", "96kbps", "48kbps", "12kbps"}
	if qNorm != "" {
		wanted := qNorm + "kbps"
		for _, dl := range song.DownloadURL {
			if strings.EqualFold(dl.Quality, wanted) && dl.URL != "" {
				return dl.URL
			}
		}
	}
	for _, bitrate := range priority {
		for _, dl := range song.DownloadURL {
			if strings.EqualFold(dl.Quality, bitrate) && dl.URL != "" {
				return dl.URL
			}
		}
	}
	return song.DownloadURL[len(song.DownloadURL)-1].URL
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

	song, err := p.loadSong(r.Context(), songID)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "song not found")
		return
	}
	targetURL := ResolveAudioURL(song, quality)
	if targetURL == "" || !p.isAllowedUpstream(targetURL) {
		writeJSONError(w, http.StatusBadGateway, "upstream audio stream unavailable")
		return
	}

	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}
	upReq, err := http.NewRequestWithContext(r.Context(), method, targetURL, nil)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "invalid upstream request")
		return
	}
	upReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/134.0.0.0 Safari/537.36")
	if rng := r.Header.Get("Range"); rng != "" {
		upReq.Header.Set("Range", rng)
	}
	if ifRng := r.Header.Get("If-Range"); ifRng != "" {
		upReq.Header.Set("If-Range", ifRng)
	}

	resp, err := p.client.Do(upReq)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("upstream audio error: %v", err))
		return
	}
	defer resp.Body.Close()

	ct := resp.Header.Get("Content-Type")
	if ct == "" || ct == "application/octet-stream" {
		ct = "audio/mp4"
		if strings.Contains(strings.ToLower(targetURL), ".mp3") {
			ct = "audio/mpeg"
		}
	}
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
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")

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

func (p *StreamProxy) loadSong(ctx context.Context, songID string) (Song, error) {
	if p.store != nil {
		if s, ok, err := p.store.GetSong(ctx, songID); err == nil && ok && len(s.DownloadURL) > 0 {
			return s, nil
		}
	}
	if p.provider == nil {
		return Song{}, ErrSongNotFound
	}
	songs, err := p.provider.GetSongsByID(ctx, []string{songID})
	if err != nil || len(songs) == 0 {
		return Song{}, ErrSongNotFound
	}
	if p.store != nil {
		_ = p.store.UpsertSongs(ctx, songs)
	}
	return songs[0], nil
}
