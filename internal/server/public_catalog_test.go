package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/catalog"
	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/state"
	tginternal "tg-dirl/internal/tg"
)

type stubPublicSearchCatalog struct {
	fakePublicCatalogProvider
	titles map[int64]*catalog.TitleExtras
}

func (s *stubPublicSearchCatalog) Search(_ context.Context, q, mediaType, _, _ string, limit, offset int) ([]db.CatalogTitle, int, error) {
	var all []db.CatalogTitle
	ql := strings.ToLower(strings.TrimSpace(q))
	for _, ex := range s.titles {
		if ex == nil || ex.Detail == nil {
			continue
		}
		t := ex.Detail.Title
		if mediaType != "" && !strings.EqualFold(t.MediaType, mediaType) {
			continue
		}
		if ql != "" && !strings.Contains(strings.ToLower(t.Title), ql) {
			continue
		}
		all = append(all, t)
	}
	total := len(all)
	if offset >= len(all) {
		return []db.CatalogTitle{}, total, nil
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], total, nil
}

func (s *stubPublicSearchCatalog) DetailWithExtras(_ context.Context, titleID int64, _ string) (*catalog.TitleExtras, error) {
	return s.titles[titleID], nil
}

func TestPublicSearchTitleAndM3UPlaylist(t *testing.T) {
	cfg := &config.Config{
		Port:              "0",
		BaseURL:           "https://oracle.hxdev.in",
		BrandName:         "AuroraPlay",
		EnableWatchPlayer: true,
		WorkerRoutingMode: "split",
		AppVersion:        "1.1.6",
	}
	signer := tgcrypto.NewSigner([]byte("public-search-test-secret-32b!"))
	meta := &tginternal.FileMeta{
		ChannelID: -100123456,
		MsgID:     77,
		FileName:  `Dune.Part.Two"evil\name.mkv`,
		Size:      4423815168,
		MimeType:  "video/x-matroska",
		ModTime:   time.Now().UTC(),
	}

	workerNode := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","ready":true,"mode":"stream_app","bot_workers":10,"active_streams":0}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer workerNode.Close()

	nodes := state.NewNodePool(cfg.GetBaseURL, []string{workerNode.URL})
	nodes.ProbeAll(context.Background())

	cat := &stubPublicSearchCatalog{
		titles: map[int64]*catalog.TitleExtras{
			101: {
				Detail: &db.CatalogTitleDetail{
					Title: db.CatalogTitle{
						ID:               101,
						MediaType:        "movie",
						Title:            "Dune: Part Two",
						Year:             2024,
						Rating:           8.3,
						Genres:           "Sci-Fi, Adventure",
						Overview:         "Paul Atreides unites with the Fremen.",
						PosterURL:        "https://image.tmdb.org/t/p/w342/dune2.jpg",
						FileCount:        2,
						BestChannelID:    -100123456,
						BestMsgID:        77,
						BestFileName:     "Dune.Part.Two.2024.1080p.mkv",
						BestQualityLabel: "1080p • WEB-DL",
						BestSize:         4423815168,
					},
					Files: []db.CatalogFile{
						{ChannelID: -100123456, MsgID: 77, FileName: "Dune.Part.Two.2024.1080p.mkv", Size: 4423815168, MimeType: "video/x-matroska", QualityLabel: "1080p • WEB-DL"},
						{ChannelID: -100123456, MsgID: 78, FileName: "Dune.Part.Two.2024.720p.mp4", Size: 1980000000, MimeType: "video/mp4", QualityLabel: "720p • MP4"},
					},
				},
			},
			204: {
				Detail: &db.CatalogTitleDetail{
					Title: db.CatalogTitle{
						ID:               204,
						MediaType:        "series",
						Title:            "The Last of Us",
						Year:             2023,
						Rating:           8.7,
						Genres:           "Drama, Sci-Fi",
						PosterURL:        "/api/app/thumb/99", // must be stripped on public endpoints!
						FileCount:        1,
						EpisodeCount:     1,
						BestChannelID:    -100123456,
						BestMsgID:        88,
						BestFileName:     "TLOU.S01E01.mkv",
						BestQualityLabel: "1080p",
						BestSize:         2500000000,
					},
					Files: []db.CatalogFile{
						{ChannelID: -100123456, MsgID: 88, FileName: "TLOU.S01E01.mkv", Size: 2500000000, MimeType: "video/x-matroska", QualityLabel: "1080p", Season: 1, Episode: 1},
					},
					Episodes: []db.CatalogEpisode{
						{TitleID: 204, Season: 1, Episode: 1, Name: "When You're Lost in the Darkness"},
					},
				},
			},
		},
	}

	srv := NewServerWithStreamer(cfg, zap.NewNop(), signer, fakeMetaLookup{meta: meta}, &fakeRangeStreamer{}, func() bool { return true })
	srv.AttachAdmin(nil, &fakeAdminPool{}, nil, nodes)
	srv.AttachCatalog(cat)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Public Search matches cleanly, omits internal IDs and /api/app/thumb URLs, points media at mediaBase/mirror.
	res, err := ts.Client().Get(ts.URL + "/api/public/search?q=Dune&type=movie")
	if err != nil {
		t.Fatal(err)
	}
	rawSearch, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /api/public/search, got %d: %s", res.StatusCode, string(rawSearch))
	}
	var searchBody struct {
		Items []struct {
			ID              int64  `json:"id"`
			Title           string `json:"title"`
			PosterURL       string `json:"poster_url"`
			BestWatchURL    string `json:"best_watch_url"`
			BestDownloadURL string `json:"best_download_url"`
			BestStreamURL   string `json:"best_stream_url"`
			BestM3UURL      string `json:"best_m3u_url"`
			TitleURL        string `json:"title_url"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(rawSearch, &searchBody); err != nil {
		t.Fatalf("invalid search JSON: %v", err)
	}
	if searchBody.Total != 1 || len(searchBody.Items) != 1 || searchBody.Items[0].Title != "Dune: Part Two" {
		t.Fatalf("unexpected search results: %+v", searchBody)
	}
	it := searchBody.Items[0]
	if !strings.HasPrefix(it.BestWatchURL, "/watch/") || !strings.HasPrefix(it.BestM3UURL, "/m3u/") || it.TitleURL != "/title/101" {
		t.Fatalf("expected relative watch/m3u/title routes for Cloudflare safety, got watch=%q m3u=%q title=%q", it.BestWatchURL, it.BestM3UURL, it.TitleURL)
	}
	if !strings.HasPrefix(it.BestDownloadURL, "https://oracle.hxdev.in/dl/") {
		t.Fatalf("expected direct oracle.hxdev.in download URL, got %q", it.BestDownloadURL)
	}
	if !strings.HasPrefix(it.BestStreamURL, workerNode.URL+"/stream/") {
		t.Fatalf("expected healthy worker mirror stream URL first, got %q", it.BestStreamURL)
	}
	if strings.Contains(string(rawSearch), "channel_id") || strings.Contains(string(rawSearch), "msg_id") {
		t.Fatalf("public search must not leak internal Telegram IDs")
	}

	// Non-TMDB thumb URLs must be stripped on public endpoints.
	resSeries, err := ts.Client().Get(ts.URL + "/api/public/search?q=Last")
	if err != nil {
		t.Fatal(err)
	}
	rawSeries, _ := io.ReadAll(resSeries.Body)
	_ = resSeries.Body.Close()
	if strings.Contains(string(rawSeries), "/api/app/thumb") {
		t.Fatalf("public search leaked private app thumb URL: %s", string(rawSeries))
	}

	// 2. Public Title JSON + SSR Title HTML (/title/204 & /title/101) work without exposing admin paths.
	detailRes, err := ts.Client().Get(ts.URL + "/api/public/title/204")
	if err != nil {
		t.Fatal(err)
	}
	detailRaw, _ := io.ReadAll(detailRes.Body)
	_ = detailRes.Body.Close()
	if detailRes.StatusCode != http.StatusOK || !strings.Contains(string(detailRaw), "When You're Lost in the Darkness") {
		t.Fatalf("unexpected /api/public/title/204 response: status=%d body=%s", detailRes.StatusCode, string(detailRaw))
	}

	pageRes, err := ts.Client().Get(ts.URL + "/title/101")
	if err != nil {
		t.Fatal(err)
	}
	pageRaw, _ := io.ReadAll(pageRes.Body)
	_ = pageRes.Body.Close()
	pageStr := string(pageRaw)
	if pageRes.StatusCode != http.StatusOK || !strings.Contains(pageStr, "Dune: Part Two") {
		t.Fatalf("unexpected /title/101 SSR response: status=%d", pageRes.StatusCode)
	}
	if strings.Contains(pageStr, "/admin") || strings.Contains(pageStr, "/ops") || strings.Contains(pageStr, "/sso/") {
		t.Fatalf("public /title/101 leaked admin/SSO routes")
	}

	// 3. M3U Playlist endpoint emits #EXTM3U with worker mirror first + sanitized filename.
	tok, _ := signer.SignForChannel(-100123456, 77, 0)
	m3uRes, err := ts.Client().Get(ts.URL + "/m3u/" + tok + "/Dune.m3u")
	if err != nil {
		t.Fatal(err)
	}
	m3uRaw, _ := io.ReadAll(m3uRes.Body)
	_ = m3uRes.Body.Close()
	m3uStr := string(m3uRaw)
	if m3uRes.StatusCode != http.StatusOK || !strings.HasPrefix(m3uStr, "#EXTM3U") {
		t.Fatalf("expected 200 #EXTM3U, got status=%d body=%s", m3uRes.StatusCode, m3uStr)
	}
	if !strings.Contains(m3uStr, workerNode.URL+"/stream/"+tok) || !strings.Contains(m3uStr, "https://oracle.hxdev.in/stream/"+tok) {
		t.Fatalf("expected mirror and origin streams in M3U playlist: %s", m3uStr)
	}
	if !strings.Contains(m3uRes.Header.Get("Content-Type"), "mpegurl") {
		t.Fatalf("unexpected M3U Content-Type: %s", m3uRes.Header.Get("Content-Type"))
	}
	if disp := m3uRes.Header.Get("Content-Disposition"); !strings.HasSuffix(disp, `.m3u"`) {
		t.Fatalf("unexpected M3U Content-Disposition: %q", disp)
	}

	// 4. Rate limiter blocks bursts cleanly with HTTP 429.
	srv.publicLim = newIPWindowLimiter(2, time.Minute)
	for i := 0; i < 2; i++ {
		rOK, _ := ts.Client().Get(ts.URL + "/api/public/search?q=Dune")
		_ = rOK.Body.Close()
		if rOK.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 within rate limit burst, got %d", rOK.StatusCode)
		}
	}
	r429, _ := ts.Client().Get(ts.URL + "/api/public/search?q=Dune")
	_ = r429.Body.Close()
	if r429.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on exceeded public search rate limit, got %d", r429.StatusCode)
	}
}
