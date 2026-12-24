package music

import (
	"bytes"
	"context"
	"crypto/des"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func encryptTestJioSaavnURL(plain string) string {
	block, _ := des.NewCipher([]byte(jioSaavnDESKey))
	padLen := des.BlockSize - (len(plain) % des.BlockSize)
	padded := append([]byte(plain), bytes.Repeat([]byte{byte(padLen)}, padLen)...)
	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += des.BlockSize {
		block.Encrypt(out[i:i+des.BlockSize], padded[i:i+des.BlockSize])
	}
	return base64.StdEncoding.EncodeToString(out)
}

func TestDecryptMediaURLsAndHelpers(t *testing.T) {
	rawURL := "http://aac.saavncdn.com/123/abc_96.mp4"
	enc := encryptTestJioSaavnURL(rawURL)

	links, err := DecryptMediaURLs(enc)
	if err != nil {
		t.Fatalf("DecryptMediaURLs failed: %v", err)
	}
	if len(links) != 5 {
		t.Fatalf("expected 5 quality links, got %d", len(links))
	}
	if links[0].Quality != "12kbps" || links[0].URL != "https://aac.saavncdn.com/123/abc_12.mp4" {
		t.Fatalf("unexpected 12kbps link: %+v", links[0])
	}
	if links[4].Quality != "320kbps" || links[4].URL != "https://aac.saavncdn.com/123/abc_320.mp4" {
		t.Fatalf("unexpected 320kbps link: %+v", links[4])
	}

	imgs := TransformImageURLs("http://c.saavncdn.com/123/art-150x150.jpg")
	if len(imgs) != 3 || imgs[2].Quality != "500x500" || imgs[2].URL != "https://c.saavncdn.com/123/art-500x500.jpg" {
		t.Fatalf("unexpected transformed images: %+v", imgs)
	}
	if bad := TransformImageURLs("<!doctype html><title>500 Internal Server Error</title>"); len(bad) != 0 {
		t.Fatalf("expected invalid HTML image string to be ignored, got %+v", bad)
	}

	if got := DecodeHTML("Kesariya &amp; Co &#039;22&quot;"); got != `Kesariya & Co '22"` {
		t.Fatalf("DecodeHTML got %q", got)
	}
	if got := NormalizeSearchQuery("  \u2018Hello   World\u2019 "); got != "'Hello World'" {
		t.Fatalf("NormalizeSearchQuery got %q", got)
	}
}

func TestJioSaavnProviderPolymorphicParsing(t *testing.T) {
	enc := encryptTestJioSaavnURL("https://aac.saavncdn.com/001/song_96.mp4")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := r.URL.Query().Get("__call")
		w.Header().Set("Content-Type", "application/json")
		switch call {
		case "song.getDetails":
			// Simulate object map variant sometimes returned by JioSaavn
			_, _ = io.WriteString(w, `{
				"s1": {
					"id": "s1",
					"song": "Kesariya &amp; More",
					"language": "Hindi",
					"play_count": "12345",
					"image": "http://c.saavncdn.com/1/a-150x150.jpg",
					"more_info": {
						"duration": "268",
						"album_id": "al1",
						"album": "Brahmastra",
						"has_lyrics": "true",
						"encrypted_media_url": "`+enc+`",
						"artistMap": {
							"primary_artists": [{"id": "ar1", "name": "Arijit Singh", "image": "http://c.saavncdn.com/a-50x50.jpg"}]
						}
					}
				}
			}`)
		case "artist.getArtistPageDetails":
			_, _ = io.WriteString(w, `{
				"artistId": "ar1",
				"name": "Arijit Singh",
				"follower_count": "999999",
				"isVerified": true,
				"bio": "[{\"title\":\"About\",\"text\":\"Singer\",\"sequence\":1}]",
				"topSongs": {
					"songs": [{
						"id": "s1",
						"title": "Kesariya",
						"language": "hindi",
						"more_info": {"duration": "268", "encrypted_media_url": "`+enc+`"}
					}]
				},
				"topAlbums": {"albums": [{"id": "al1", "title": "Brahmastra", "more_info": {"song_count": "5"}}]},
				"similarArtists": [{"id": "ar2", "name": "Pritam", "image_url": "http://c.saavncdn.com/p-50x50.jpg"}]
			}`)
		case "webradio.createEntityStation":
			_, _ = io.WriteString(w, `{"stationid": "st-1"}`)
		case "webradio.getSong":
			_, _ = io.WriteString(w, `{
				"stationid": "st-1",
				"0": {"song": {"id": "s2", "title": "Tum Hi Ho", "language": "hindi", "more_info": {"duration": "260", "encrypted_media_url": "`+enc+`"}}},
				"1": {"song": {"id": "s3", "title": "Channa Mereya", "language": "hindi", "more_info": {"duration": "290", "encrypted_media_url": "`+enc+`"}}}
			}`)
		case "lyrics.getLyrics":
			_, _ = io.WriteString(w, `{"lyrics": "Line one<br/>Line two", "copyright": "Sony Music"}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()

	prov := NewJioSaavnProvider(srv.URL, srv.Client())
	ctx := context.Background()

	songs, err := prov.GetSongsByID(ctx, []string{"s1"})
	if err != nil || len(songs) != 1 || songs[0].Name != "Kesariya & More" || songs[0].Duration != 268 {
		t.Fatalf("unexpected GetSongsByID result: %+v err=%v", songs, err)
	}
	if len(songs[0].DownloadURL) != 5 {
		t.Fatalf("expected 5 decrypted urls, got %+v", songs[0].DownloadURL)
	}

	ar, err := prov.GetArtist(ctx, "ar1", 0, 20, 20, "", "")
	if err != nil || ar.Name != "Arijit Singh" || len(ar.TopSongs) != 1 || len(ar.TopAlbums) != 1 || len(ar.Bio) != 1 {
		t.Fatalf("unexpected GetArtist result: %+v err=%v", ar, err)
	}

	sugs, err := prov.GetSongSuggestions(ctx, "s1", 5)
	if err != nil || len(sugs) != 2 {
		t.Fatalf("unexpected suggestions: %+v err=%v", sugs, err)
	}

	txt, _, cp, err := prov.GetUpstreamLyrics(ctx, "s1", "")
	if err != nil || txt != "Line one\nLine two" || cp != "Sony Music" {
		t.Fatalf("unexpected upstream lyrics: %q cp=%q err=%v", txt, cp, err)
	}
}

func TestLyricsCascade5TierAndCache(t *testing.T) {
	if got := CleanLyricsQuery("Tum Hi Ho (From \"Aashiqui 2\") [Remix] - Slowed"); got != "Tum Hi Ho" {
		t.Fatalf("CleanLyricsQuery got %q", got)
	}

	lines := ParseLRC("[00:12.50]First line\n[00:18.000]Second line", 30)
	if len(lines) != 2 || lines[0].TimeMs != 12500 || lines[0].EndMs != 18000 || lines[1].EndMs != 30000 {
		t.Fatalf("ParseLRC unexpected: %+v", lines)
	}

	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "lrclib_tolerance":
			if strings.HasPrefix(r.URL.Path, "/api/get") {
				w.WriteHeader(404)
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/search") {
				_, _ = io.WriteString(w, `[
					{"duration": 180, "syncedLyrics": "[00:01.00]Wrong track duration"},
					{"duration": 241, "syncedLyrics": "[00:05.00]Matched duration line"}
				]`)
				return
			}
		case "simpmusic_tier2":
			if strings.HasPrefix(r.URL.Path, "/v1/search") {
				_, _ = io.WriteString(w, `{"data":[{"durationSeconds": 240, "syncedLyrics": "[00:04.20]SimpMusic line"}]}`)
				return
			}
			w.WriteHeader(404)
		case "netease_tier4":
			if r.URL.Path == "/api/search/get" {
				_, _ = io.WriteString(w, `{"result":{"songs":[{"id": 42, "duration": 241000}]}}`)
				return
			}
			if r.URL.Path == "/api/song/lyric" {
				_, _ = io.WriteString(w, `{"lrc":{"lyric":"[00:10.00]NetEase synced"}}`)
				return
			}
			w.WriteHeader(404)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	store := NewMemoryStore()
	prov := NewJioSaavnProvider("", nil)
	// Mock upstream JioSaavn server for Tier 5
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"lyrics": "JioSaavn native text", "copyright": "T-Series"}`)
	}))
	defer upSrv.Close()
	prov = NewJioSaavnProvider(upSrv.URL, upSrv.Client())

	res := NewLyricsResolver(store, prov, srv.Client())
	res.SetEndpoints(srv.URL, srv.URL, srv.URL, srv.URL)
	ctx := context.Background()

	// 1. LRCLIB skips mismatched duration (180s) and picks ±3s match (241s)
	mode = "lrclib_tolerance"
	lrc, err := res.Resolve(ctx, Song{ID: "songA", Name: "Song A (From Film)", Duration: 240, Artists: SongArtists{Primary: []ArtistRef{{Name: "Artist"}}}})
	if err != nil || lrc.Provider != "lrclib" || !lrc.Synced || lrc.Lines[0].Text != "Matched duration line" {
		t.Fatalf("Tier 1 failed: %+v err=%v", lrc, err)
	}

	// Second call hits store cache even after upstream breaks
	mode = "all_404"
	cached, err := res.Resolve(ctx, Song{ID: "songA", Name: "Song A", Duration: 240})
	if err != nil || !cached.Cached || cached.Provider != "lrclib" {
		t.Fatalf("Cache hit failed: %+v err=%v", cached, err)
	}

	// 2. SimpMusic Tier 2 fallback
	mode = "simpmusic_tier2"
	lrc2, err := res.Resolve(ctx, Song{ID: "songB", Name: "Song B", Duration: 240})
	if err != nil || lrc2.Provider != "simpmusic" || lrc2.Lines[0].Text != "SimpMusic line" {
		t.Fatalf("Tier 2 failed: %+v err=%v", lrc2, err)
	}

	// 3. NetEase Tier 4 fallback
	mode = "netease_tier4"
	lrc4, err := res.Resolve(ctx, Song{ID: "songC", Name: "Song C", Duration: 240})
	if err != nil || lrc4.Provider != "netease" || lrc4.Lines[0].Text != "NetEase synced" {
		t.Fatalf("Tier 4 failed: %+v err=%v", lrc4, err)
	}

	// 4. JioSaavn Tier 5 plain lyrics fallback
	mode = "all_404"
	lrc5, err := res.Resolve(ctx, Song{ID: "songD", Name: "Song D", Duration: 240})
	if err != nil || lrc5.Provider != "jiosaavn" || lrc5.Synced || lrc5.PlainLyrics != "JioSaavn native text" {
		t.Fatalf("Tier 5 failed: %+v err=%v", lrc5, err)
	}
}

func TestStreamProxyRangeAndSSRF(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789ABCDEF"), 256) // 4096 bytes
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "track.mp4", time.Unix(1700000000, 0), bytes.NewReader(payload))
	}))
	defer cdnSrv.Close()

	store := NewMemoryStore()
	_ = store.UpsertSongs(context.Background(), []Song{{
		ID:          "trk1",
		Name:        "Range Track",
		DownloadURL: []QualityURL{{Quality: "320kbps", URL: cdnSrv.URL + "/track.mp4"}},
	}})

	proxy := NewStreamProxy(store, nil, cdnSrv.Client())
	// Verify SSRF guard rejects loopback when allowLoopbacks is false
	muxBlocked := http.NewServeMux()
	muxBlocked.HandleFunc("GET /api/music/stream/{id}", proxy.ServeStream)
	reqBlocked := httptest.NewRequest(http.MethodGet, "/api/music/stream/trk1", nil)
	recBlocked := httptest.NewRecorder()
	muxBlocked.ServeHTTP(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusBadGateway {
		t.Fatalf("expected SSRF block 502, got %d", recBlocked.Code)
	}

	// Enable loopback explicitly for test and verify Range 206 partial response
	proxy.SetAllowLoopbacksForTest(true)
	reqRange := httptest.NewRequest(http.MethodGet, "/api/music/stream/trk1?quality=320", nil)
	reqRange.Header.Set("Range", "bytes=100-199")
	recRange := httptest.NewRecorder()
	muxBlocked.ServeHTTP(recRange, reqRange)

	if recRange.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d body=%s", recRange.Code, recRange.Body.String())
	}
	if recRange.Header().Get("Content-Range") != "bytes 100-199/4096" {
		t.Fatalf("unexpected Content-Range: %q", recRange.Header().Get("Content-Range"))
	}
	if !bytes.Equal(recRange.Body.Bytes(), payload[100:200]) {
		t.Fatal("proxied byte range mismatch")
	}
}

func TestSchedulerCoPlayTasteDecayAndTrending(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	_ = store.UpsertSongs(ctx, []Song{
		{ID: "s1", Name: "One", Language: "hindi", Duration: 200, Album: AlbumRef{ID: "a1"}, Artists: SongArtists{Primary: []ArtistRef{{ID: "ar1", Name: "Artist A"}}}},
		{ID: "s2", Name: "Two", Language: "hindi", Duration: 220, Album: AlbumRef{ID: "a2"}, Artists: SongArtists{Primary: []ArtistRef{{ID: "ar2", Name: "Artist B"}}}},
		{ID: "s3", Name: "Three", Language: "english", Duration: 180, Album: AlbumRef{ID: "a3"}, Artists: SongArtists{Primary: []ArtistRef{{ID: "ar3", Name: "Artist C"}}}},
	})

	// s1 & s2 played 5 mins apart (co-play), s3 played 15 mins later (outside 10m window)
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:alice", SessionID: "sess1", SongID: "s1", EventType: "play_start", CreatedAt: now.Add(-20 * time.Minute)})
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:alice", SessionID: "sess1", SongID: "s2", EventType: "play_start", CreatedAt: now.Add(-15 * time.Minute)})
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:alice", SessionID: "sess1", SongID: "s3", EventType: "play_start", CreatedAt: now})

	// Like events: 1 fresh like (weight 2.0 * ~1.0) vs 1 30-day-old like on Artist C (weight 2.0 * 0.5 = 1.0)
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:alice", SessionID: "sess1", SongID: "s1", EventType: "like", CreatedAt: now})
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:alice", SessionID: "sess0", SongID: "s3", EventType: "like", CreatedAt: now.AddDate(0, 0, -30)})
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:alice", SessionID: "sess1", SongID: "s1", EventType: "play_complete", CreatedAt: now})

	sched := NewScheduler(store, nil)
	sched.now = func() time.Time { return now }
	if err := sched.RunAll(ctx); err != nil {
		t.Fatalf("Scheduler RunAll failed: %v", err)
	}

	co, _ := store.GetCoOccurrences(ctx, "s1", 10)
	if len(co) != 1 || co[0].SongIDB != "s2" {
		t.Fatalf("expected only s1<->s2 co-occurrence inside 10m window, got %+v", co)
	}

	tastes, _ := store.GetUserTaste(ctx, "user:alice")
	var ar1Score, ar3Score float64
	for _, tr := range tastes {
		if tr.EntityType == "artist" && tr.EntityValue == "Artist A" {
			ar1Score = tr.AffinityScore
		}
		if tr.EntityType == "artist" && tr.EntityValue == "Artist C" {
			ar3Score = tr.AffinityScore
		}
	}
	// Artist A: like(2.0) + play_complete(1.0) = 3.0; Artist C (30 days old half-life): like(2.0)*0.5 = 1.0
	if math.Abs(ar1Score-3.0) > 0.05 || math.Abs(ar3Score-1.0) > 0.05 {
		t.Fatalf("unexpected decayed scores Artist A=%v Artist C=%v", ar1Score, ar3Score)
	}

	tr, _ := store.GetTrending(ctx, "hindi", 10)
	if len(tr) != 2 {
		t.Fatalf("expected 2 hindi trending songs, got %d", len(tr))
	}
}

func TestRecommendationsBlocklistAndDiversity(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	candidates := make([]Song, 0, 8)
	// Seed song + 4 songs by Artist X + 1 blocked song + 1 blocked artist + 2 others
	for i := 1; i <= 4; i++ {
		candidates = append(candidates, Song{ID: "x" + strconv.Itoa(i), Name: "Track X", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ax", Name: "Artist X"}}}})
	}
	candidates = append(candidates,
		Song{ID: "blkS", Name: "Disliked", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ay", Name: "Artist Y"}}}},
		Song{ID: "blkA", Name: "From Blocked Artist", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ablocked", Name: "Blocked Singer"}}}},
		Song{ID: "z1", Name: "Diverse Track 1", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "az1", Name: "Artist Z1"}}}},
		Song{ID: "z2", Name: "Diverse Track 2", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "az2", Name: "Artist Z2"}}}},
	)
	_ = store.UpsertSongs(ctx, append(candidates, Song{ID: "seed", Name: "Seed", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ax", Name: "Artist X"}}}}))
	_ = store.SetBlocked(ctx, "user:u1", "song", "blkS", "Disliked", true)
	_ = store.SetBlocked(ctx, "user:u1", "artist", "ablocked", "Blocked Singer", true)

	// Trending contains candidates
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:u1", SessionID: "s", SongID: "seed", EventType: "play_start"})
	for _, c := range candidates {
		_ = store.RecordEvent(ctx, MusicEvent{UserKey: "other", SessionID: "s", SongID: c.ID, EventType: "play_complete"})
	}
	sched := NewScheduler(store, nil)
	_ = sched.RecomputeTrending(ctx)

	recs := NewRecommendations(store, nil)
	list, err := recs.NextRadio(ctx, "user:u1", "seed", 6)
	if err != nil {
		t.Fatalf("NextRadio failed: %v", err)
	}
	for i, s := range list {
		if s.ID == "blkS" || s.ID == "blkA" {
			t.Fatalf("blocked track leaked into radio: %+v", s)
		}
		if i >= 2 && primaryArtistName(list[i-1]) == primaryArtistName(s) && primaryArtistName(list[i-2]) == primaryArtistName(s) {
			t.Fatalf("consecutive artist limit (>2) violated at index %d: %+v", i, list)
		}
	}
}

func TestHandlersAuthAndProfileIsolation(t *testing.T) {
	store := NewMemoryStore()
	sv := NewService(store, NewJioSaavnProvider("", nil))

	_ = store.UpsertSongs(context.Background(), []Song{
		{ID: "m1", Name: "Aurora Dawn", Duration: 210, Language: "english", Image: []ImageURL{{Quality: "500x500", URL: "https://c.saavncdn.com/1-500x500.jpg"}}},
		{ID: "m2", Name: "Obsidian Sky", Duration: 195, Language: "hindi", Image: []ImageURL{{Quality: "500x500", URL: "https://c.saavncdn.com/2-500x500.jpg"}}},
	})

	mux := http.NewServeMux()
	sv.RegisterRoutes(mux, func(next func(http.ResponseWriter, *http.Request, AuthContext)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			pid := r.Header.Get("X-Profile-Id")
			uk := "user:hashir"
			if pid == "2" {
				uk = "user:hashir#p2"
			}
			next(w, r, AuthContext{OwnerKey: "user:hashir", UserKey: uk, DisplayName: "Hashir", Token: "tok123"})
		}
	})

	doReq := func(method, path, body, pid string) *httptest.ResponseRecorder {
		var rBody io.Reader
		if body != "" {
			rBody = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rBody)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if pid != "" {
			req.Header.Set("X-Profile-Id", pid)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Profile 1 creates playlist, adds m2 then m1, reorders to m1,m2
	rec := doReq(http.MethodPost, "/api/music/library/playlists", `{"name":"Late Night Drive"}`, "1")
	if rec.Code != 200 {
		t.Fatalf("create playlist failed: %d %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		OK   bool         `json:"ok"`
		Data UserPlaylist `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createResp)
	plID := createResp.Data.ID

	if r := doReq(http.MethodPost, "/api/music/library/playlists/"+strconv.FormatInt(plID, 10)+"/songs", `{"song_id":"m2"}`, "1"); r.Code != 200 {
		t.Fatalf("add m2 failed: %s", r.Body.String())
	}
	if r := doReq(http.MethodPost, "/api/music/library/playlists/"+strconv.FormatInt(plID, 10)+"/songs", `{"song_id":"m1"}`, "1"); r.Code != 200 {
		t.Fatalf("add m1 failed: %s", r.Body.String())
	}
	if r := doReq(http.MethodPut, "/api/music/library/playlists/"+strconv.FormatInt(plID, 10)+"/reorder", `{"song_ids":["m1","m2"]}`, "1"); r.Code != 200 {
		t.Fatalf("reorder failed: %s", r.Body.String())
	}

	// Profile 2 must NOT see or access Profile 1's playlist!
	if r := doReq(http.MethodGet, "/api/music/library/playlists/"+strconv.FormatInt(plID, 10), "", "2"); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 cross-profile playlist isolation, got %d", r.Code)
	}
	p2List := doReq(http.MethodGet, "/api/music/library/playlists", "", "2")
	var p2Resp struct {
		Data []UserPlaylist `json:"data"`
	}
	_ = json.Unmarshal(p2List.Body.Bytes(), &p2Resp)
	if len(p2Resp.Data) != 0 {
		t.Fatalf("expected empty playlist list for profile 2, got %+v", p2Resp.Data)
	}

	// Profile 1 verifies reordered order + cover collage + ProxyURL hydration
	p1Get := doReq(http.MethodGet, "/api/music/library/playlists/"+strconv.FormatInt(plID, 10), "", "1")
	var p1Resp struct {
		Data UserPlaylist `json:"data"`
	}
	_ = json.Unmarshal(p1Get.Body.Bytes(), &p1Resp)
	if len(p1Resp.Data.Songs) != 2 || p1Resp.Data.Songs[0].ID != "m1" || !strings.HasPrefix(p1Resp.Data.Songs[0].ProxyURL, "/api/music/stream/m1") {
		t.Fatalf("unexpected playlist get: %+v", p1Resp.Data)
	}
	if len(p1Resp.Data.CoverImages) != 2 {
		t.Fatalf("expected 2 cover collage URLs, got %+v", p1Resp.Data.CoverImages)
	}
}

type stubCatalogProvider struct {
	CatalogProvider
	suggestions      []Song
	artistsByID      map[string]*Artist
	searchArtist     *SearchArtistsResult
	searchSongsFn    func(q string) *SearchSongsResult
	searchSongsCalls atomic.Int32
	browseModules    *BrowseModules
	songsByID        []Song
	songsByIDCalls   atomic.Int32
}

func (s *stubCatalogProvider) GetSongsByID(_ context.Context, _ []string) ([]Song, error) {
	s.songsByIDCalls.Add(1)
	if len(s.songsByID) > 0 {
		return s.songsByID, nil
	}
	return nil, ErrSongNotFound
}
func (s *stubCatalogProvider) GetBrowseModules(_ context.Context) (*BrowseModules, error) {
	if s.browseModules != nil {
		return s.browseModules, nil
	}
	return &BrowseModules{}, nil
}
func (s *stubCatalogProvider) GetSongSuggestions(_ context.Context, _ string, _ int) ([]Song, error) {
	return s.suggestions, nil
}
func (s *stubCatalogProvider) GetArtist(_ context.Context, id string, _, _, _ int, _, _ string) (*Artist, error) {
	if ar, ok := s.artistsByID[id]; ok {
		return ar, nil
	}
	return nil, ErrSongNotFound
}
func (s *stubCatalogProvider) SearchArtists(_ context.Context, q string, _, _ int) (*SearchArtistsResult, error) {
	if s.searchArtist != nil {
		return s.searchArtist, nil
	}
	return &SearchArtistsResult{
		Results: []ArtistRef{{ID: "ar_" + strings.ToLower(strings.ReplaceAll(q, " ", "_")), Name: q}},
	}, nil
}
func (s *stubCatalogProvider) SearchSongs(_ context.Context, q string, _, _ int) (*SearchSongsResult, error) {
	s.searchSongsCalls.Add(1)
	if s.searchSongsFn != nil {
		return s.searchSongsFn(q), nil
	}
	return &SearchSongsResult{
		Results: []Song{{ID: "sr_1", Name: q + " Hit", Language: "malayalam", Artists: SongArtists{Primary: []ArtistRef{{ID: "a_sr", Name: q}}}}},
	}, nil
}

func TestSpotifyTasteOnboardingAndSchedulerPriors(t *testing.T) {
	store := NewMemoryStore()
	prov := &stubCatalogProvider{
		artistsByID: map[string]*Artist{
			"ar_sushin": {
				ID:   "ar_sushin",
				Name: "Sushin Shyam",
				TopSongs: []Song{
					{ID: "t_sushin_1", Name: "Illuminati", Language: "malayalam", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_sushin", Name: "Sushin Shyam"}}}},
				},
				SimilarArtists: []ArtistRef{
					{ID: "ar_dabzee", Name: "Dabzee"},
				},
			},
			"ar_dabzee": {
				ID:   "ar_dabzee",
				Name: "Dabzee",
				TopSongs: []Song{
					{ID: "t_dabzee_1", Name: "Manavaalan Thug", Language: "malayalam", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_dabzee", Name: "Dabzee"}}}},
				},
			},
		},
	}
	sv := NewService(store, prov)

	mux := http.NewServeMux()
	sv.RegisterRoutes(mux, func(next func(http.ResponseWriter, *http.Request, AuthContext)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			next(w, r, AuthContext{OwnerKey: "user:onb", UserKey: "user:onb", DisplayName: "Listener", Token: "tok"})
		}
	})

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		var rBody io.Reader
		if body != "" {
			rBody = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rBody)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Fresh profile triggers cold-start onboarding
	home1 := doReq(http.MethodGet, "/api/music/home", "")
	var homeResp1 struct {
		OK   bool     `json:"ok"`
		Data HomeFeed `json:"data"`
	}
	_ = json.Unmarshal(home1.Body.Bytes(), &homeResp1)
	if !homeResp1.Data.NeedsOnboarding {
		t.Fatalf("expected needs_onboarding=true for fresh profile")
	}

	// 2. Onboarding catalog expands SimilarArtists dynamically from seed_artist_ids
	catRec := doReq(http.MethodGet, "/api/music/onboarding/catalog?langs=malayalam&seed_artist_ids=ar_sushin", "")
	var catResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Artists []OnboardingArtistOption `json:"artists"`
		} `json:"data"`
	}
	_ = json.Unmarshal(catRec.Body.Bytes(), &catResp)
	foundSimilar := false
	for _, ar := range catResp.Data.Artists {
		if ar.ID == "ar_dabzee" && strings.Contains(ar.Reason, "Sushin Shyam") {
			foundSimilar = true
		}
	}
	if !foundSimilar {
		t.Fatalf("expected SimilarArtists expansion for ar_dabzee, got %+v", catResp.Data.Artists)
	}

	// 3. Save onboarding choices -> follows artists, seeds tastes, clears needs_onboarding, builds mixes
	saveRec := doReq(http.MethodPost, "/api/music/onboarding", `{
		"languages": ["Malayalam"],
		"artists": [{"id":"ar_sushin","name":"Sushin Shyam","language":"malayalam"}]
	}`)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save onboarding failed: %d %s", saveRec.Code, saveRec.Body.String())
	}

	home2 := doReq(http.MethodGet, "/api/music/home", "")
	var homeResp2 struct {
		Data HomeFeed `json:"data"`
	}
	_ = json.Unmarshal(home2.Body.Bytes(), &homeResp2)
	if homeResp2.Data.NeedsOnboarding {
		t.Fatalf("expected needs_onboarding=false after onboarding save")
	}
	if len(homeResp2.Data.Following) != 1 || homeResp2.Data.Following[0].ArtistID != "ar_sushin" {
		t.Fatalf("expected followed artist ar_sushin, got %+v", homeResp2.Data.Following)
	}
	if len(homeResp2.Data.DailyMixes) == 0 {
		t.Fatalf("expected immediate DailyMixes from onboarding priors")
	}

	// 4. Verify Scheduler.RecomputeUserTaste preserves onboarding language & artist priors
	sched := NewScheduler(store, nil)
	if err := sched.RecomputeUserTaste(context.Background()); err != nil {
		t.Fatalf("RecomputeUserTaste failed: %v", err)
	}
	tastes, _ := store.GetUserTaste(context.Background(), "user:onb")
	hasLangPrior, hasArtPrior := false, false
	for _, tr := range tastes {
		if tr.EntityType == "language" && tr.EntityValue == "Malayalam" && tr.AffinityScore >= 3.0 {
			hasLangPrior = true
		}
		if tr.EntityType == "artist" && tr.EntityValue == "Sushin Shyam" && tr.AffinityScore >= 3.5 {
			hasArtPrior = true
		}
	}
	if !hasLangPrior || !hasArtPrior {
		t.Fatalf("expected onboarding priors preserved across RecomputeUserTaste, got %+v", tastes)
	}
}

func TestLiveSessionTasteSignalsSearchHygieneAndExclude(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	seed := Song{
		ID:       "s_seed",
		Name:     "Kesariya",
		Language: "hindi",
		Year:     "2022",
		Artists:  SongArtists{Primary: []ArtistRef{{ID: "ar_arijit", Name: "Arijit Singh"}}},
	}
	_ = store.UpsertSongs(ctx, []Song{seed})

	prov := &stubCatalogProvider{
		suggestions: []Song{
			{ID: "s_dup_wrapper", Name: "Kesariya (From \"Brahmastra\")", Language: "hindi", Year: "2022", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_arijit", Name: "Arijit Singh"}}}},
			{ID: "s_lofi", Name: "Apna Bana Le (Lofi Slowed + Reverb)", Language: "hindi", Year: "2022", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_lofi", Name: "DJ Lofi"}}}},
			{ID: "s_clean", Name: "Apna Bana Le", Language: "hindi", Year: "2022", Album: AlbumRef{ID: "alb1", Name: "Bhediya"}, Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_arijit", Name: "Arijit Singh"}}}},
			{ID: "s_excluded", Name: "Shayad", Language: "hindi", Year: "2020", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_arijit", Name: "Arijit Singh"}}}},
			{ID: "s_skip_artist", Name: "Skipped Artist Song", Language: "hindi", Year: "2022", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_bad", Name: "Skip Singer"}}}},
		},
	}

	recs := NewRecommendations(store, prov)
	// Immediate live signals (no scheduler run): follow Arijit / play_engaged vs skip ar_bad
	recs.ApplyLiveSignal("user:live", "play_engaged", Song{ID: "s_other", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_arijit", Name: "Arijit Singh"}}}})
	recs.ApplyLiveSignal("user:live", "skip", Song{ID: "s_bad_prev", Language: "english", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_bad", Name: "Skip Singer"}}}})

	out, err := recs.NextRadioWithOptions(ctx, "user:live", "s_seed", RadioOptions{
		Limit:      10,
		Mode:       "search",
		ExcludeIDs: []string{"s_excluded"},
	})
	if err != nil {
		t.Fatalf("NextRadioWithOptions failed: %v", err)
	}
	for _, s := range out {
		if s.ID == "s_dup_wrapper" || s.ID == "s_excluded" {
			t.Fatalf("did not expect duplicate search wrapper or excluded song in output: %+v", s)
		}
		if strings.TrimSpace(s.Reason) == "" {
			t.Fatalf("expected non-empty Reason badge on %+v", s)
		}
	}
	if len(out) == 0 || out[0].ID != "s_clean" {
		t.Fatalf("expected canonical engaged track s_clean ranked first above lofi/skipped artist, got %+v", out)
	}

	// ScoreSearchSongs pushes ringtone/lofi down below original track while preserving relevance
	searchHits := []Song{
		{ID: "sr_lofi", Name: "Kesariya (Slowed Lofi Reverb)", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_other", Name: "DJ Chill"}}}},
		{ID: "sr_orig", Name: "Kesariya", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_arijit", Name: "Arijit Singh"}}}},
	}
	rankedSearch := recs.ScoreSearchSongs(ctx, "user:live", "Kesariya", searchHits)
	if len(rankedSearch) != 2 || rankedSearch[0].ID != "sr_orig" {
		t.Fatalf("expected original Kesariya promoted above lofi variant in search ranking, got %+v", rankedSearch)
	}

	// Multi-credit primary artist follow recognition (e.g. Primary[0]=Lyricist, Primary[1]=Followed Composer)
	_ = store.SetFollowing(ctx, "user:live", "ar_sushin", "Sushin Shyam", "", true)
	prov.suggestions = append(prov.suggestions, Song{
		ID:       "s_multi",
		Name:     "Kumbalangi Track",
		Language: "hindi",
		Artists: SongArtists{Primary: []ArtistRef{
			{ID: "ar_lyricist", Name: "Lyricist"},
			{ID: "ar_sushin", Name: "Sushin Shyam"},
		}},
	})
	multiOut, err := recs.NextRadioWithOptions(ctx, "user:live", "s_seed", RadioOptions{Limit: 10, Mode: "search"})
	if err != nil {
		t.Fatalf("multi-artist NextRadioWithOptions failed: %v", err)
	}
	foundMulti := false
	for _, s := range multiOut {
		if s.ID == "s_multi" && s.Reason == "Followed artist" {
			foundMulti = true
		}
	}
	if !foundMulti {
		t.Fatalf("expected multi-credit Followed artist recognition on s_multi, got %+v", multiOut)
	}
}

func TestStreamProxyCacheBitrateCascadeAndRefresh(t *testing.T) {
	payload := bytes.Repeat([]byte("AURORAMUSIC12345"), 256) // 4096 bytes
	var cdnHits atomic.Int32
	var fail320 atomic.Bool
	var staleMode atomic.Bool
	fail320.Store(true)

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnHits.Add(1)
		if staleMode.Load() && strings.Contains(r.URL.Path, "stale") {
			http.Error(w, "expired token", http.StatusForbidden)
			return
		}
		if fail320.Load() && strings.Contains(r.URL.Path, "320.mp4") {
			http.Error(w, "edge 503", http.StatusServiceUnavailable)
			return
		}
		http.ServeContent(w, r, "track.mp4", time.Unix(1700000000, 0), bytes.NewReader(payload))
	}))
	defer cdnSrv.Close()

	store := NewMemoryStore()
	ctx := context.Background()
	_ = store.UpsertSongs(ctx, []Song{{
		ID:   "trk_cascade",
		Name: "Cascade Track",
		DownloadURL: []QualityURL{
			{Quality: "320kbps", URL: cdnSrv.URL + "/320.mp4"},
			{Quality: "160kbps", URL: cdnSrv.URL + "/160.mp4"},
			{Quality: "96kbps", URL: cdnSrv.URL + "/96.mp4"},
		},
	}})

	prov := &stubCatalogProvider{
		songsByID: []Song{{
			ID:          "trk_stale",
			Name:        "Refreshed Track",
			DownloadURL: []QualityURL{{Quality: "320kbps", URL: cdnSrv.URL + "/fresh_320.mp4"}},
		}},
	}

	proxy := NewStreamProxy(store, prov, cdnSrv.Client())
	proxy.SetAllowLoopbacksForTest(true)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/music/stream/{id}", proxy.ServeStream)

	// 1. 320kbps 503s -> cascades automatically to 160kbps and caches block in 6 MiB LRU.
	req1 := httptest.NewRequest(http.MethodGet, "/api/music/stream/trk_cascade?quality=320", nil)
	req1.Header.Set("Range", "bytes=0-511")
	rec1 := httptest.NewRecorder()
	mux.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusPartialContent || !bytes.Equal(rec1.Body.Bytes(), payload[:512]) {
		t.Fatalf("expected 206 cascade fallback payload, got code=%d bodyLen=%d", rec1.Code, rec1.Body.Len())
	}
	if rec1.Header().Get("X-Aurora-Audio-Bitrate") != "160kbps" {
		t.Fatalf("expected X-Aurora-Audio-Bitrate=160kbps, got %q", rec1.Header().Get("X-Aurora-Audio-Bitrate"))
	}

	// 2. Subsequent Range request inside the same 256 KiB block hits RAM cleanly with zero upstream HTTP calls.
	hitsAfterFirst := cdnHits.Load()
	req2 := httptest.NewRequest(http.MethodGet, "/api/music/stream/trk_cascade?quality=320", nil)
	req2.Header.Set("Range", "bytes=600-999")
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusPartialContent || !bytes.Equal(rec2.Body.Bytes(), payload[600:1000]) {
		t.Fatalf("cached block follow-up mismatch: code=%d", rec2.Code)
	}
	if cdnHits.Load() != hitsAfterFirst {
		t.Fatalf("expected cached block hit without upstream HTTP call: hitsBefore=%d hitsAfter=%d", hitsAfterFirst, cdnHits.Load())
	}

	// 3. Stale stored CDN URL 403 triggers single provider refresh and recovers cleanly.
	staleMode.Store(true)
	fail320.Store(false)
	_ = store.UpsertSongs(ctx, []Song{{
		ID:          "trk_stale",
		Name:        "Stale Track",
		DownloadURL: []QualityURL{{Quality: "320kbps", URL: cdnSrv.URL + "/stale_320.mp4"}},
	}})
	req3 := httptest.NewRequest(http.MethodGet, "/api/music/stream/trk_stale?quality=320", nil)
	req3.Header.Set("Range", "bytes=0-255")
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusPartialContent || !bytes.Equal(rec3.Body.Bytes(), payload[:256]) {
		t.Fatalf("expected stale URL refresh recovery, got code=%d", rec3.Code)
	}
	if prov.songsByIDCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 provider refresh on stale URLs, got %d", prov.songsByIDCalls.Load())
	}

	// 4. Verify 6 MiB byte-bounded LRU ceiling is never exceeded.
	bigBlk := make([]byte, 1024*1024)
	for i := 0; i < 9; i++ {
		proxy.blockCache.Add(audioBlockKey{SongID: "ev", Quality: "320kbps", Offset: int64(i) * musicBlockSize}, cachedAudioBlock{
			data:        bigBlk,
			contentType: "audio/mp4",
			totalSize:   10 * 1024 * 1024,
			quality:     "320kbps",
		})
	}
	_, bytesUsed, _, _ := proxy.BlockCacheStats()
	if bytesUsed > musicChunkCacheBytes {
		t.Fatalf("expected block cache bounded <= %d bytes, got %d", musicChunkCacheBytes, bytesUsed)
	}
}

func TestMontagemRadioNoDriftAndSmartVariantHygiene(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()

	// Seed listener with strong Malayalam onboarding + followed Malayalam artist + liked Malayalam songs + trending
	onb := OnboardingState{
		Completed: true,
		Languages: []string{"Malayalam"},
		Artists:   []OnboardingArtistOption{{ID: "ar_sushin", Name: "Sushin Shyam", Language: "malayalam"}},
	}
	rawOnb, _ := json.Marshal(onb)
	_ = store.SetState(ctx, "onboarding:user:drift", string(rawOnb))
	_ = store.SetFollowing(ctx, "user:drift", "ar_sushin", "Sushin Shyam", "", true)
	mlSong := Song{ID: "ml_1", Name: "Illuminati", Language: "malayalam", Year: "2024", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_sushin", Name: "Sushin Shyam"}}}}
	mlLike := Song{ID: "ml_2", Name: "Jaada", Language: "malayalam", Year: "2023", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_sushin", Name: "Sushin Shyam"}}}}
	montSeed := Song{ID: "m_seed", Name: "MONTAGEM VAI VAI", Language: "portuguese", Year: "2025", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_rushex", Name: "Rushex"}}}}
	_ = store.UpsertSongs(ctx, []Song{mlSong, mlLike, montSeed})
	wantLike := true
	_, _ = store.SetLike(ctx, "user:drift", "ml_2", &wantLike)
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "other", SessionID: "s", SongID: "ml_1", EventType: "play_complete"})
	sched := NewScheduler(store, nil)
	_ = sched.RecomputeTrending(ctx)

	prov := &stubCatalogProvider{
		suggestions: []Song{
			{ID: "p_1", Name: "MONTAGEM ONDA (Slowed + Reverb)", Language: "portuguese", Year: "2024", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_vtze", Name: "vtze archive"}}}},
			{ID: "p_2", Name: "Drift Phonk (Sped Up)", Language: "portuguese", Year: "2025", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_kord", Name: "Kordhell"}}}},
			{ID: "p_ring", Name: "Montagem Ringtone", Language: "portuguese", Year: "2025", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_spam", Name: "Spam"}}}},
			{ID: "p_4", Name: "Funk Brasileiro Edit", Language: "portuguese", Year: "2025", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_br", Name: "DJ Flux"}}}},
		},
		searchSongsFn: func(q string) *SearchSongsResult {
			return &SearchSongsResult{Results: []Song{{ID: "p_fb", Name: q + " Drift", Language: "portuguese"}}}
		},
		artistsByID: map[string]*Artist{
			"ar_sushin": {
				ID: "ar_sushin", Name: "Sushin Shyam",
				TopSongs: []Song{mlSong, mlLike, {ID: "ml_3", Name: "Kuthanthram", Language: "malayalam"}},
			},
			"ar_rushex": {
				ID: "ar_rushex", Name: "Rushex",
				TopSongs: []Song{{ID: "p_3", Name: "Automotivo Ultra", Language: "portuguese", Year: "2025", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_rushex", Name: "Rushex"}}}}},
			},
		},
	}

	recs := NewRecommendations(store, prov)
	for _, mode := range []string{"search", "radio"} {
		out, err := recs.NextRadioWithOptions(ctx, "user:drift", "m_seed", RadioOptions{Limit: 10, Mode: mode})
		if err != nil {
			t.Fatalf("NextRadioWithOptions(%s) failed: %v", mode, err)
		}
		if len(out) == 0 {
			t.Fatalf("expected non-empty %s queue", mode)
		}
		for _, s := range out {
			if strings.EqualFold(s.Language, "malayalam") || s.ID == "ml_1" || s.ID == "ml_2" || s.ID == "ml_3" {
				t.Fatalf("Malayalam default-taste track leaked into %s Montagem radio: %+v", mode, out)
			}
		}
		// Slowed+Reverb and Sped-Up phonk must rank above spam Ringtone
		if out[len(out)-1].ID != "p_ring" && len(out) >= 3 {
			// Verify slowed/sped-up appeared ahead of ringtone
			ringIdx, slowIdx := -1, -1
			for i, s := range out {
				if s.ID == "p_ring" {
					ringIdx = i
				}
				if s.ID == "p_1" {
					slowIdx = i
				}
			}
			if ringIdx >= 0 && slowIdx > ringIdx {
				t.Fatalf("expected slowed phonk p_1 ranked ahead of ringtone p_ring in %s mode: %+v", mode, out)
			}
		}
	}
}

func TestIntraLanguageMoodShiftAndSkipAnchorReset(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()

	// User has strong Hindi ballad baseline
	b1 := Song{ID: "h_bal_1", Name: "Sad Acoustic Ballad", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_bal", Name: "Ballad Singer"}}}}
	b2 := Song{ID: "h_bal_2", Name: "Romantic Melody Lofi", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_bal", Name: "Ballad Singer"}}}}
	hParty := Song{ID: "h_party_seed", Name: "Club Party Bass Banger", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_dj", Name: "DJ Storm"}}}}
	_ = store.UpsertSongs(ctx, []Song{b1, b2, hParty})
	wantTrue := true
	_, _ = store.SetLike(ctx, "user:mood", "h_bal_1", &wantTrue)
	_, _ = store.SetLike(ctx, "user:mood", "h_bal_2", &wantTrue)
	_ = store.SetFollowing(ctx, "user:mood", "ar_bal", "Ballad Singer", "", true)

	prov := &stubCatalogProvider{
		suggestions: []Song{
			{ID: "h_p1", Name: "Dance Party Club Mix", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_dj2", Name: "DJ Beat"}}}},
			{ID: "h_p2", Name: "Gym Bass Anthem", Language: "hindi", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_dj3", Name: "MC Bass"}}}},
		},
		artistsByID: map[string]*Artist{
			"ar_bal": {ID: "ar_bal", Name: "Ballad Singer", TopSongs: []Song{b1, b2}},
		},
	}

	recs := NewRecommendations(store, prov)
	out, err := recs.NextRadioWithOptions(ctx, "user:mood", "h_party_seed", RadioOptions{Limit: 8, Mode: "radio"})
	if err != nil {
		t.Fatalf("NextRadioWithOptions mood shift failed: %v", err)
	}
	for _, s := range out {
		if s.ID == "h_bal_1" || s.ID == "h_bal_2" {
			t.Fatalf("expected Hindi ballad likes suppressed during party mood shift, got %+v", out)
		}
	}

	// Verify 2 consecutive early skips clear stale session anchor
	recs.ApplyLiveSignal("user:mood", "play_engaged", hParty)
	if recs.snapshotAnchor("user:mood") == nil {
		t.Fatal("expected session anchor populated after play_engaged")
	}
	recs.ApplyLiveSignal("user:mood", "skip", Song{ID: "skip1"})
	recs.ApplyLiveSignal("user:mood", "skip", Song{ID: "skip2"})
	if recs.snapshotAnchor("user:mood") != nil {
		t.Fatal("expected session anchor cleared after 2 consecutive skips")
	}
}

func TestDailyMixRotationMoodClusterAndRefresh(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()

	onb := OnboardingState{
		Completed: true,
		Languages: []string{"English", "Hindi"},
		Artists: []OnboardingArtistOption{
			{ID: "ar_1", Name: "Artist One", Language: "english"},
			{ID: "ar_2", Name: "Artist Two", Language: "hindi"},
		},
		UpdatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
	}
	raw, _ := json.Marshal(onb)
	_ = store.SetState(ctx, "onboarding:user:mix", string(raw))

	// Phonk history triggers dynamic "Phonk & High-Energy" vibe mix
	phonk := Song{ID: "ph_seed", Name: "MONTAGEM X", Language: "portuguese", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_p", Name: "Phonk DJ"}}}}
	_ = store.UpsertSongs(ctx, []Song{phonk})
	_ = store.RecordEvent(ctx, MusicEvent{UserKey: "user:mix", SessionID: "s", SongID: "ph_seed", EventType: "play_start"})

	makeBatch := func(prefix, lang string) []Song {
		res := make([]Song, 0, 10)
		for i := 1; i <= 10; i++ {
			res = append(res, Song{
				ID:       fmt.Sprintf("%s_%d", prefix, i),
				Name:     fmt.Sprintf("%s Song %d", prefix, i),
				Language: lang,
				Artists:  SongArtists{Primary: []ArtistRef{{ID: fmt.Sprintf("a_%s_%d", prefix, i), Name: fmt.Sprintf("%s Singer %d", prefix, i)}}},
			})
		}
		return res
	}
	prov := &stubCatalogProvider{
		suggestions: makeBatch("ph", "portuguese"),
		searchSongsFn: func(q string) *SearchSongsResult {
			ql := strings.ToLower(q)
			if strings.Contains(ql, "artist one") {
				return &SearchSongsResult{Results: makeBatch("a1", "english")}
			}
			if strings.Contains(ql, "artist two") {
				return &SearchSongsResult{Results: makeBatch("a2", "hindi")}
			}
			if strings.Contains(ql, "phonk dj") {
				return &SearchSongsResult{Results: makeBatch("pdj", "portuguese")}
			}
			if strings.Contains(ql, "hindi") {
				return &SearchSongsResult{Results: makeBatch("hi", "hindi")}
			}
			return &SearchSongsResult{Results: makeBatch("en", "english")}
		},
		artistsByID: map[string]*Artist{
			"ar_1": {ID: "ar_1", Name: "Artist One", TopSongs: makeBatch("t1", "english"), SimilarArtists: []ArtistRef{{ID: "ar_s1", Name: "Sim One"}}},
			"ar_2": {ID: "ar_2", Name: "Artist Two", TopSongs: makeBatch("t2", "hindi"), SimilarArtists: []ArtistRef{{ID: "ar_s2", Name: "Sim Two"}}},
			"ar_s1": {ID: "ar_s1", Name: "Sim One", TopSongs: makeBatch("sim1", "english")},
			"ar_s2": {ID: "ar_s2", Name: "Sim Two", TopSongs: makeBatch("sim2", "hindi")},
		},
	}

	recs := NewRecommendations(store, prov)
	recs.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	f1, err := recs.BuildHomeFeedWithOptions(ctx, "user:mix", "Hashir", false)
	if err != nil {
		t.Fatalf("BuildHomeFeed day 1 failed: %v", err)
	}
	foundVibe := false
	seenAcross := make(map[string]string)
	for _, m := range f1.DailyMixes {
		if m.Title == "Phonk & High-Energy" {
			foundVibe = true
		}
		for _, s := range m.Songs {
			if prev, dup := seenAcross[s.ID]; dup && prev != m.ID {
				t.Fatalf("expected cross-mix deduplication, song %s appeared in both %s and %s", s.ID, prev, m.ID)
			}
			seenAcross[s.ID] = m.ID
		}
	}
	if !foundVibe {
		t.Fatalf("expected dynamic Phonk & High-Energy vibe mix, got %+v", f1.DailyMixes)
	}

	// Next day rotates Daily Mix 1 subtitle/order
	recs.now = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) }
	f2, err := recs.BuildHomeFeedWithOptions(ctx, "user:mix", "Hashir", false)
	if err != nil {
		t.Fatalf("BuildHomeFeed day 2 failed: %v", err)
	}
	if len(f1.DailyMixes) > 0 && len(f2.DailyMixes) > 0 &&
		f1.DailyMixes[0].Subtitle == f2.DailyMixes[0].Subtitle &&
		f1.DailyMixes[0].Songs[0].ID == f2.DailyMixes[0].Songs[0].ID {
		t.Fatalf("expected Daily Mix 1 to rotate between days, got identical %+v vs %+v", f1.DailyMixes[0].Subtitle, f2.DailyMixes[0].Subtitle)
	}

	// forceRefresh=true busts cache and rotates salt immediately within the same day
	f3, err := recs.BuildHomeFeedWithOptions(ctx, "user:mix", "Hashir", true)
	if err != nil {
		t.Fatalf("BuildHomeFeed refresh failed: %v", err)
	}
	if len(f2.DailyMixes) > 0 && len(f3.DailyMixes) > 0 &&
		f2.DailyMixes[0].Subtitle == f3.DailyMixes[0].Subtitle &&
		f2.DailyMixes[0].Songs[0].ID == f3.DailyMixes[0].Songs[0].ID {
		t.Fatalf("expected forceRefresh to rotate Daily Mix 1 immediately")
	}
}

func TestTuneTasteUpdatesHomeAndDailyMixesImmediately(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()

	prov := &stubCatalogProvider{
		browseModules: &BrowseModules{
			Trending: []Song{
				{ID: "tr_ml", Name: "Malayalam Global Hit", Language: "malayalam"},
				{ID: "tr_en", Name: "English Global Hit", Language: "english"},
			},
			Playlists: []PlaylistItem{
				{ID: "pl_ml", Name: "Malayalam Hits", Language: "malayalam"},
				{ID: "pl_en", Name: "English Pop Top 50", Language: "english"},
			},
			Albums: []Album{
				{ID: "al_ml", Name: "Malayalam OST", Language: "malayalam"},
				{ID: "al_en", Name: "After Hours", Language: "english"},
			},
		},
		searchSongsFn: func(q string) *SearchSongsResult {
			if strings.Contains(strings.ToLower(q), "weeknd") {
				return &SearchSongsResult{Results: []Song{
					{ID: "wk_1", Name: "Blinding Lights", Language: "english", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_wk", Name: "The Weeknd"}}}},
					{ID: "wk_2", Name: "Starboy", Language: "english", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_wk", Name: "The Weeknd"}}}},
				}}
			}
			return &SearchSongsResult{Results: []Song{
				{ID: "en_1", Name: "English Trending Hit", Language: "english", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_en", Name: "Pop Star"}}}},
			}}
		},
		artistsByID: map[string]*Artist{
			"ar_wk": {ID: "ar_wk", Name: "The Weeknd", TopSongs: []Song{
				{ID: "wk_1", Name: "Blinding Lights", Language: "english", Artists: SongArtists{Primary: []ArtistRef{{ID: "ar_wk", Name: "The Weeknd"}}}},
			}},
		},
	}

	sv := NewService(store, prov)
	mux := http.NewServeMux()
	sv.RegisterRoutes(mux, func(next func(http.ResponseWriter, *http.Request, AuthContext)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			next(w, r, AuthContext{OwnerKey: "u:tune", UserKey: "u:tune", DisplayName: "Tune", Token: "t"})
		}
	})
	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Initial onboarding: Malayalam + Sushin Shyam
	if r := doReq(http.MethodPost, "/api/music/onboarding", `{"languages":["Malayalam"],"artists":[{"id":"ar_sushin","name":"Sushin Shyam","language":"malayalam"}]}`); r.Code != 200 {
		t.Fatalf("initial onboarding failed: %d %s", r.Code, r.Body.String())
	}
	// Populate home cache with Malayalam
	_ = doReq(http.MethodGet, "/api/music/home", "")

	// 2. Re-tune taste to English + The Weeknd
	if r := doReq(http.MethodPost, "/api/music/onboarding", `{"languages":["English"],"artists":[{"id":"ar_wk","name":"The Weeknd","language":"english"}]}`); r.Code != 200 {
		t.Fatalf("re-tune onboarding failed: %d %s", r.Code, r.Body.String())
	}
	// Old onboarding artist must be unfollowed
	if stillFollow, _ := store.IsFollowing(ctx, "u:tune", "ar_sushin"); stillFollow {
		t.Fatal("expected deselected onboarding artist ar_sushin unfollowed on re-tune")
	}

	// 3. Home feed must immediately reflect English & The Weeknd across mixes, trending, playlists, albums
	homeRec := doReq(http.MethodGet, "/api/music/home", "")
	var homeResp struct {
		OK   bool     `json:"ok"`
		Data HomeFeed `json:"data"`
	}
	if err := json.Unmarshal(homeRec.Body.Bytes(), &homeResp); err != nil {
		t.Fatal(err)
	}
	if len(homeResp.Data.Trending) == 0 || homeResp.Data.Trending[0].Language != "english" {
		t.Fatalf("expected English trending first after Tune Taste, got %+v", homeResp.Data.Trending)
	}
	if len(homeResp.Data.Playlists) == 0 || homeResp.Data.Playlists[0].ID != "pl_en" {
		t.Fatalf("expected English playlist ranked first after Tune Taste, got %+v", homeResp.Data.Playlists)
	}
	if len(homeResp.Data.Albums) == 0 || homeResp.Data.Albums[0].ID != "al_en" {
		t.Fatalf("expected English album ranked first after Tune Taste, got %+v", homeResp.Data.Albums)
	}
	if len(homeResp.Data.DailyMixes) == 0 || !strings.Contains(homeResp.Data.DailyMixes[0].Subtitle, "The Weeknd") {
		t.Fatalf("expected Daily Mix 1 spotlighting The Weeknd immediately after Tune Taste, got %+v", homeResp.Data.DailyMixes)
	}

	// 4. Closing modal with skipped:true must NOT wipe completed preferences
	if r := doReq(http.MethodPost, "/api/music/onboarding", `{"skipped":true,"languages":[],"artists":[]}`); r.Code != 200 {
		t.Fatalf("skip guard call failed: %d", r.Code)
	}
	saved := sv.Recs.loadOnboardingState(ctx, "u:tune")
	if saved == nil || len(saved.Languages) != 1 || saved.Languages[0] != "English" || len(saved.Artists) != 1 || saved.Artists[0].ID != "ar_wk" {
		t.Fatalf("expected skipped:true not to wipe existing completed prefs, got %+v", saved)
	}
}
