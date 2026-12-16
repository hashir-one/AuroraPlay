package music

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	lyricsDurationToleranceSec = 3.0
	perLyricsSourceTimeout     = 3500 * time.Millisecond
)

var (
	// Verified from SimpMusic LyricsSourceSearch.kt / SimpMusicLyricsClient.kt
	reBracketedNoise = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]|\x{ff08}[^\x{ff09}]*\x{ff09}`)
	reLRCTimestamp   = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)
	reTrailingFeat   = regexp.MustCompile(`(?i)\s+-\s+(?:from|feat\.?|ft\.?|single|remastered|deluxe|lofi|slowed).*$`)
)

// LyricsResolver implements SimpMusic's 5-Tier Synced Lyrics Cascade backed by PostgreSQL caching:
// Tier 1: LRCLIB (exact match + ±3s search match)
// Tier 2: SimpMusic Lyrics API
// Tier 3: LrcRed (synced/TTML fallback)
// Tier 4: NetEase / KuGou lightweight synced search
// Tier 5: JioSaavn native lyrics fallback
type LyricsResolver struct {
	store       Store
	provider    CatalogProvider
	httpClient  *http.Client
	lrclibBase  string
	simpBase    string
	lrcRedBase  string
	neteaseBase string
}

// NewLyricsResolver constructs a cascading synced-lyrics resolver. Pass empty endpoint overrides for defaults.
func NewLyricsResolver(store Store, provider CatalogProvider, client *http.Client) *LyricsResolver {
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	return &LyricsResolver{
		store:       store,
		provider:    provider,
		httpClient:  client,
		lrclibBase:  "https://lrclib.net",
		simpBase:    "https://api-lyrics.simpmusic.org",
		lrcRedBase:  "https://lrc.red",
		neteaseBase: "https://music.163.com",
	}
}

// SetEndpoints overrides upstream base URLs cleanly inside unit tests without live network traffic.
func (r *LyricsResolver) SetEndpoints(lrclib, simp, lrcRed, netease string) {
	if lrclib != "" {
		r.lrclibBase = strings.TrimRight(lrclib, "/")
	}
	if simp != "" {
		r.simpBase = strings.TrimRight(simp, "/")
	}
	if lrcRed != "" {
		r.lrcRedBase = strings.TrimRight(lrcRed, "/")
	}
	if netease != "" {
		r.neteaseBase = strings.TrimRight(netease, "/")
	}
}

// Resolve returns cached or cascading 5-tier synced/plain lyrics for song.
func (r *LyricsResolver) Resolve(ctx context.Context, song Song) (LyricsResult, error) {
	if song.ID == "" {
		return LyricsResult{}, ErrSongNotFound
	}
	if r.store != nil {
		if cached, ok, err := r.store.GetLyrics(ctx, song.ID); err == nil && ok {
			return cached, nil
		}
	}

	titleClean := CleanLyricsQuery(song.Name)
	artistClean := CleanLyricsQuery(primaryArtistName(song))
	albumClean := CleanLyricsQuery(song.Album.Name)

	var res LyricsResult
	var found bool

	// Tier 1: LRCLIB (exact & duration-tolerant search)
	if !found && titleClean != "" {
		if lrc, ok := r.fetchLRCLIB(ctx, song.ID, titleClean, artistClean, albumClean, song.Duration); ok {
			res, found = lrc, true
		}
	}

	// Tier 2: SimpMusic Lyrics API
	if !found && titleClean != "" {
		if lrc, ok := r.fetchSimpMusicLyrics(ctx, song.ID, titleClean, artistClean, song.Duration); ok {
			res, found = lrc, true
		}
	}

	// Tier 3: LrcRed mirror
	if !found && titleClean != "" {
		if lrc, ok := r.fetchLrcRed(ctx, song.ID, titleClean, artistClean, song.Duration); ok {
			res, found = lrc, true
		}
	}

	// Tier 4: NetEase lightweight search
	if !found && titleClean != "" {
		if lrc, ok := r.fetchNetEase(ctx, song.ID, titleClean, artistClean, song.Duration); ok {
			res, found = lrc, true
		}
	}

	// Tier 5: JioSaavn upstream lyrics fallback
	if !found && r.provider != nil {
		if text, snippet, cp, err := r.provider.GetUpstreamLyrics(ctx, song.ID, song.LyricsID); err == nil && strings.TrimSpace(text) != "" {
			res = buildPlainLyricsResult(song.ID, "jiosaavn", text, snippet, cp)
			found = true
		}
	}

	if !found {
		return LyricsResult{SongID: song.ID}, fmt.Errorf("no lyrics found for %q", song.Name)
	}

	if r.store != nil {
		_ = r.store.UpsertLyrics(ctx, res)
	}
	return res, nil
}

// CleanLyricsQuery strips parenthetical promo tags and remix/movie suffixes per SimpMusic rules.
func CleanLyricsQuery(raw string) string {
	s := DecodeHTML(raw)
	s = reBracketedNoise.ReplaceAllString(s, " ")
	s = reTrailingFeat.ReplaceAllString(s, "")
	return strings.TrimSpace(reMultiSpace.ReplaceAllString(s, " "))
}

func (r *LyricsResolver) fetchLRCLIB(ctx context.Context, songID, title, artist, album string, durationSec int) (LyricsResult, bool) {
	// 1a. Exact endpoint first when artist & duration are known
	if artist != "" {
		q := url.Values{}
		q.Set("track_name", title)
		q.Set("artist_name", artist)
		if album != "" {
			q.Set("album_name", album)
		}
		if durationSec > 0 {
			q.Set("duration", strconv.Itoa(durationSec))
		}
		var item struct {
			SyncedLyrics string  `json:"syncedLyrics"`
			PlainLyrics  string  `json:"plainLyrics"`
			Duration     float64 `json:"duration"`
		}
		if r.getJSON(ctx, r.lrclibBase+"/api/get?"+q.Encode(), &item) == nil {
			if lrc, ok := buildCandidateLyrics(songID, "lrclib", item.SyncedLyrics, item.PlainLyrics, durationSec); ok {
				return lrc, true
			}
		}
	}

	// 1b. Search fallback with ±3s duration tolerance
	sq := strings.TrimSpace(title + " " + artist)
	var items []struct {
		TrackName    string  `json:"trackName"`
		ArtistName   string  `json:"artistName"`
		SyncedLyrics string  `json:"syncedLyrics"`
		PlainLyrics  string  `json:"plainLyrics"`
		Duration     float64 `json:"duration"`
		Instrumental bool    `json:"instrumental"`
	}
	if r.getJSON(ctx, r.lrclibBase+"/api/search?q="+url.QueryEscape(sq), &items) != nil || len(items) == 0 {
		return LyricsResult{}, false
	}

	// Pass 1: prefer syncedLyrics matching duration tolerance
	for _, it := range items {
		if it.Instrumental || strings.TrimSpace(it.SyncedLyrics) == "" {
			continue
		}
		if durationSec > 0 && it.Duration > 0 && math.Abs(it.Duration-float64(durationSec)) > lyricsDurationToleranceSec {
			continue
		}
		if lrc, ok := buildCandidateLyrics(songID, "lrclib", it.SyncedLyrics, it.PlainLyrics, durationSec); ok {
			return lrc, true
		}
	}
	// Pass 2: fallback to first plain lyrics match within duration tolerance
	for _, it := range items {
		if it.Instrumental || (strings.TrimSpace(it.SyncedLyrics) == "" && strings.TrimSpace(it.PlainLyrics) == "") {
			continue
		}
		if durationSec > 0 && it.Duration > 0 && math.Abs(it.Duration-float64(durationSec)) > lyricsDurationToleranceSec {
			continue
		}
		if lrc, ok := buildCandidateLyrics(songID, "lrclib", it.SyncedLyrics, it.PlainLyrics, durationSec); ok {
			return lrc, true
		}
	}
	return LyricsResult{}, false
}

func (r *LyricsResolver) fetchSimpMusicLyrics(ctx context.Context, songID, title, artist string, durationSec int) (LyricsResult, bool) {
	q := url.Values{}
	q.Set("title", title)
	if artist != "" {
		q.Set("artist", artist)
	}
	if durationSec > 0 {
		q.Set("duration", strconv.Itoa(durationSec))
	}
	var resp struct {
		Data []struct {
			SyncedLyrics string  `json:"syncedLyrics"`
			RichSync     string  `json:"richSyncLyrics"`
			PlainLyrics  string  `json:"plainLyrics"`
			Duration     float64 `json:"durationSeconds"`
		} `json:"data"`
	}
	if r.getJSON(ctx, r.simpBase+"/v1/search?"+q.Encode(), &resp) != nil {
		return LyricsResult{}, false
	}
	for _, it := range resp.Data {
		if durationSec > 0 && it.Duration > 0 && math.Abs(it.Duration-float64(durationSec)) > lyricsDurationToleranceSec {
			continue
		}
		lrcText := nonEmpty(it.SyncedLyrics, it.RichSync)
		if res, ok := buildCandidateLyrics(songID, "simpmusic", lrcText, it.PlainLyrics, durationSec); ok {
			return res, true
		}
	}
	return LyricsResult{}, false
}

func (r *LyricsResolver) fetchLrcRed(ctx context.Context, songID, title, artist string, durationSec int) (LyricsResult, bool) {
	q := url.Values{}
	q.Set("title", title)
	if artist != "" {
		q.Set("artist", artist)
	}
	var resp struct {
		Lyrics string `json:"lyrics"`
		LRC    string `json:"lrc"`
		Synced string `json:"synced"`
	}
	if r.getJSON(ctx, r.lrcRedBase+"/api/search?"+q.Encode(), &resp) != nil {
		return LyricsResult{}, false
	}
	lrcText := nonEmpty(resp.LRC, resp.Synced)
	return buildCandidateLyrics(songID, "lrcred", lrcText, resp.Lyrics, durationSec)
}

func (r *LyricsResolver) fetchNetEase(ctx context.Context, songID, title, artist string, durationSec int) (LyricsResult, bool) {
	kw := strings.TrimSpace(title + " " + artist)
	u := fmt.Sprintf("%s/api/search/get?s=%s&type=1&limit=5", r.neteaseBase, url.QueryEscape(kw))
	var searchResp struct {
		Result struct {
			Songs []struct {
				ID       int64 `json:"id"`
				Duration int64 `json:"duration"` // ms
			} `json:"songs"`
		} `json:"result"`
	}
	if r.getJSON(ctx, u, &searchResp) != nil || len(searchResp.Result.Songs) == 0 {
		return LyricsResult{}, false
	}
	var pickedID int64
	for _, s := range searchResp.Result.Songs {
		sec := float64(s.Duration) / 1000.0
		if durationSec > 0 && sec > 0 && math.Abs(sec-float64(durationSec)) > lyricsDurationToleranceSec {
			continue
		}
		pickedID = s.ID
		break
	}
	if pickedID == 0 {
		return LyricsResult{}, false
	}
	var lyricResp struct {
		LRC struct {
			Lyric string `json:"lyric"`
		} `json:"lrc"`
	}
	lu := fmt.Sprintf("%s/api/song/lyric?id=%d&lv=1&kv=1&tv=-1", r.neteaseBase, pickedID)
	if r.getJSON(ctx, lu, &lyricResp) != nil || strings.TrimSpace(lyricResp.LRC.Lyric) == "" {
		return LyricsResult{}, false
	}
	return buildCandidateLyrics(songID, "netease", lyricResp.LRC.Lyric, "", durationSec)
}

func (r *LyricsResolver) getJSON(ctx context.Context, targetURL string, dst any) error {
	tCtx, cancel := context.WithTimeout(ctx, perLyricsSourceTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(tCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "AuroraPlay-Music/1.0 (https://play.hxdev.in)")
	req.Header.Set("Accept", "application/json")
	resp, err := r.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, dst)
}

func buildCandidateLyrics(songID, provider, syncedLRC, plain string, trackDurationSec int) (LyricsResult, bool) {
	syncedLRC = strings.TrimSpace(syncedLRC)
	plain = strings.TrimSpace(plain)
	if syncedLRC == "" && plain == "" {
		return LyricsResult{}, false
	}
	lines := ParseLRC(syncedLRC, trackDurationSec)
	if len(lines) > 0 {
		if plain == "" {
			var b strings.Builder
			for _, ln := range lines {
				if ln.Text != "" {
					b.WriteString(ln.Text)
					b.WriteByte('\n')
				}
			}
			plain = strings.TrimSpace(b.String())
		}
		return LyricsResult{
			SongID:      songID,
			Provider:    provider,
			Synced:      true,
			PlainLyrics: plain,
			LRCText:     syncedLRC,
			Lines:       lines,
		}, true
	}
	if plain == "" {
		plain = syncedLRC
	}
	return buildPlainLyricsResult(songID, provider, plain, "", ""), true
}

func buildPlainLyricsResult(songID, provider, plain, _ string, copyright string) LyricsResult {
	rawLines := strings.Split(strings.ReplaceAll(plain, "\r\n", "\n"), "\n")
	lines := make([]LyricLine, 0, len(rawLines))
	for _, ln := range rawLines {
		t := strings.TrimSpace(ln)
		if t != "" {
			lines = append(lines, LyricLine{Text: t})
		}
	}
	return LyricsResult{
		SongID:      songID,
		Provider:    provider,
		Synced:      false,
		PlainLyrics: strings.TrimSpace(plain),
		Lines:       lines,
		Copyright:   copyright,
	}
}

// ParseLRC decodes standard LRC timestamps (`[mm:ss.xx]` or `[mm:ss:ms]`) into time-sorted cues
// with calculated EndMs bounds so UI karaoke highlight transitions cleanly.
func ParseLRC(lrcText string, trackDurationSec int) []LyricLine {
	if strings.TrimSpace(lrcText) == "" {
		return nil
	}
	rawLines := strings.Split(strings.ReplaceAll(lrcText, "\r\n", "\n"), "\n")
	var out []LyricLine
	for _, raw := range rawLines {
		matches := reLRCTimestamp.FindAllStringSubmatchIndex(raw, -1)
		if len(matches) == 0 {
			continue
		}
		lastMatchEnd := matches[len(matches)-1][1]
		lyricText := strings.TrimSpace(raw[lastMatchEnd:])
		for _, loc := range matches {
			minStr := raw[loc[2]:loc[3]]
			secStr := raw[loc[4]:loc[5]]
			fracStr := ""
			if loc[6] >= 0 && loc[7] >= loc[6] {
				fracStr = raw[loc[6]:loc[7]]
			}
			minVal, _ := strconv.ParseInt(minStr, 10, 64)
			secVal, _ := strconv.ParseInt(secStr, 10, 64)
			var msVal int64
			switch len(fracStr) {
			case 1:
				msVal, _ = strconv.ParseInt(fracStr, 10, 64)
				msVal *= 100
			case 2:
				msVal, _ = strconv.ParseInt(fracStr, 10, 64)
				msVal *= 10
			case 3:
				msVal, _ = strconv.ParseInt(fracStr, 10, 64)
			}
			tsMs := (minVal*60+secVal)*1000 + msVal
			out = append(out, LyricLine{
				TimeMs: tsMs,
				Text:   lyricText,
			})
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TimeMs < out[j].TimeMs })
	for i := 0; i < len(out)-1; i++ {
		if out[i+1].TimeMs > out[i].TimeMs {
			out[i].EndMs = out[i+1].TimeMs
		} else {
			out[i].EndMs = out[i].TimeMs + 3000
		}
	}
	last := &out[len(out)-1]
	if trackDurationSec > 0 && int64(trackDurationSec)*1000 > last.TimeMs {
		last.EndMs = int64(trackDurationSec) * 1000
	} else {
		last.EndMs = last.TimeMs + 5000
	}
	return out
}
