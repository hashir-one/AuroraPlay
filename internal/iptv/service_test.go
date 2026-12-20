package iptv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	"tg-dirl/internal/db"
)

type memIPTVStore struct {
	mu        sync.Mutex
	meta      db.IPTVSyncStatus
	cats      []db.IPTVCategoryFacet
	countries []db.IPTVCountryFacet
	channels  []db.IPTVChannelRecord
	streams   []db.IPTVStreamRecord
	programs  []db.IPTVProgramDTO
	targets   []db.IPTVStreamProbeTarget
	probedRes []db.IPTVStreamProbeResult
}

func (m *memIPTVStore) ReplaceIPTVSnapshot(_ context.Context, ts time.Time, cats []db.IPTVCategoryFacet, countries []db.IPTVCountryFacet, channels []db.IPTVChannelRecord, streams []db.IPTVStreamRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cats = cats
	m.countries = countries
	m.channels = channels
	m.streams = streams
	m.meta = db.IPTVSyncStatus{
		LastSyncAt:   &ts,
		LastStatus:   "ok",
		ChannelCount: len(channels),
		StreamCount:  len(streams),
	}
	return nil
}

func (m *memIPTVStore) RecordIPTVSyncError(_ context.Context, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.meta.LastStatus = "error"
	m.meta.LastError = errMsg
	return nil
}

func (m *memIPTVStore) GetIPTVSyncStatus(_ context.Context) (db.IPTVSyncStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.meta, nil
}

func (m *memIPTVStore) GetIPTVFilters(_ context.Context, _ bool) (db.IPTVFiltersData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return db.IPTVFiltersData{Categories: m.cats, Countries: m.countries, Sync: m.meta}, nil
}

func (m *memIPTVStore) QueryIPTVChannels(_ context.Context, _ string, _ db.IPTVQueryOptions) ([]db.IPTVChannelView, int, error) {
	return nil, 0, nil
}

func (m *memIPTVStore) SetIPTVFavorite(_ context.Context, _, _ string, _ bool) error {
	return nil
}

func (m *memIPTVStore) ReplaceIPTVEPGPrograms(_ context.Context, _ time.Time, programs []db.IPTVProgramDTO) error {
	m.mu.Lock()
	m.programs = append([]db.IPTVProgramDTO(nil), programs...)
	m.mu.Unlock()
	return nil
}

func (m *memIPTVStore) GetIPTVChannelEPG(_ context.Context, channelID string, from, to time.Time) ([]db.IPTVProgramDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []db.IPTVProgramDTO
	for _, p := range m.programs {
		if p.ChannelID == channelID && p.EndAt.After(from) && p.StartAt.Before(to) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memIPTVStore) ListStaleIPTVStreamsForProbe(_ context.Context, _ int, _ time.Duration) ([]db.IPTVStreamProbeTarget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]db.IPTVStreamProbeTarget(nil), m.targets...), nil
}

func (m *memIPTVStore) RecordIPTVStreamProbes(_ context.Context, results []db.IPTVStreamProbeResult) error {
	m.mu.Lock()
	m.probedRes = append([]db.IPTVStreamProbeResult(nil), results...)
	m.mu.Unlock()
	return nil
}

func TestIPTVSyncFilteringRankingAndCustomM3U(t *testing.T) {
	var ts *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/categories.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"id":"news","name":"News"},
			{"id":"kids","name":"Kids"},
			{"id":"xxx","name":"XXX"}
		]`))
	})
	mux.HandleFunc("/countries.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"code":"IN","name":"India","flag":"🇮🇳","languages":["hin","eng"]},
			{"code":"US","name":"United States","flag":"🇺🇸","languages":["eng"]}
		]`))
	})
	mux.HandleFunc("/streams.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"channel":null,"title":"Unlisted Feed","url":"https://cdn.example.com/unlisted.m3u8","quality":"720p"},
			{"channel":"NewsOne.in","feed":"HD","title":"News One Geo","url":"http://cdn.example.com/geo.m3u8","quality":"1080p","labels":["Geo-blocked"]},
			{"channel":"NewsOne.in","feed":"SD","title":"News One Clean","url":"https://cdn.example.com/clean.m3u8","quality":"720p","labels":[],"user_agent":"CustomAgent/2.0","referrer":"https://newsone.in/"},
			{"channel":"KidsFun.us","feed":"SD","title":"Kids Fun","url":"https://cdn.example.com/kids.m3u8","quality":"1080p"},
			{"channel":"AdultCh.us","feed":"SD","title":"Adult Ch","url":"https://cdn.example.com/xxx.m3u8","quality":"720p"},
			{"channel":"ClosedCh.us","feed":"SD","title":"Closed Ch","url":"https://cdn.example.com/closed.m3u8","quality":"720p"}
		]`))
	})
	mux.HandleFunc("/channels.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"id":"NewsOne.in","name":"News One","alt_names":["News1"],"network":"NewsNet","country":"IN","categories":["news"],"is_nsfw":false},
			{"id":"KidsFun.us","name":"Kids Fun","country":"US","categories":["kids"],"is_nsfw":false},
			{"id":"AdultCh.us","name":"Adult Ch","country":"US","categories":["xxx"],"is_nsfw":true},
			{"id":"ClosedCh.us","name":"Closed Ch","country":"US","categories":["news"],"closed":"2025-01-01","is_nsfw":false},
			{"id":"NoStream.us","name":"Dead Ch","country":"US","categories":["news"],"is_nsfw":false}
		]`))
	})
	mux.HandleFunc("/feeds.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"channel":"NewsOne.in","id":"HD","is_main":true,"languages":["hin"]},
			{"channel":"KidsFun.us","id":"SD","is_main":true,"languages":["eng"]}
		]`))
	})
	mux.HandleFunc("/logos.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"channel":"NewsOne.in","in_use":true,"width":300,"format":"SVG","url":"https://cdn.example.com/logo.svg"},
			{"channel":"NewsOne.in","in_use":true,"width":256,"format":"PNG","url":"https://cdn.example.com/logo.png"},
			{"channel":"KidsFun.us","in_use":false,"width":512,"format":"JPEG","url":"https://cdn.example.com/kids.jpg"}
		]`))
	})
	mux.HandleFunc("/custom.m3u", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Join([]string{
			"#EXTM3U",
			`#EXTINF:-1 tvg-id="NewsOne.in@Backup" tvg-logo="https://cdn.example.com/custom.png" group-title="News",News One Backup (1080p)`,
			`#EXTVLCOPT:http-user-agent=VLC/3.0`,
			`#EXTVLCOPT:http-referrer=https://custom.example/`,
			`https://cdn.example.com/newsone-custom.m3u8`,
		}, "\n")))
	})

	ts = httptest.NewServer(mux)
	defer ts.Close()

	cfg := &config.Config{
		EnableLiveTV:          true,
		IPTVSourceMode:        "merged",
		IPTVCustomM3UURL:      ts.URL + "/custom.m3u",
		IPTVSyncIntervalHours: 12,
		IPTVIncludeUnlisted:   false,
	}
	store := &memIPTVStore{}
	svc := NewService(cfg, zap.NewNop(), store)
	svc.SetAPIBaseURL(ts.URL)

	st, err := svc.SyncNow(context.Background())
	if err != nil {
		t.Fatalf("SyncNow failed: %v", err)
	}
	if st.ChannelCount != 2 || st.StreamCount != 4 {
		t.Fatalf("expected 2 channels & 4 streams (excluded Adult, Closed, Dead, Unlisted), got %+v", st)
	}

	var newsCh, kidsCh *db.IPTVChannelRecord
	for i := range store.channels {
		switch store.channels[i].ChannelID {
		case "NewsOne.in":
			newsCh = &store.channels[i]
		case "KidsFun.us":
			kidsCh = &store.channels[i]
		}
	}
	if newsCh == nil || kidsCh == nil {
		t.Fatalf("missing expected channels: %+v", store.channels)
	}
	if newsCh.LogoURL != "https://cdn.example.com/logo.png" {
		t.Fatalf("expected SVG skipped and PNG chosen, got %q", newsCh.LogoURL)
	}
	if newsCh.IsGeoBlocked || newsCh.StreamCount != 3 {
		t.Fatalf("expected NewsOne mixed geo + 3 streams (including custom M3U), got %+v", newsCh)
	}
	if !kidsCh.IsKidsSafe || kidsCh.CountryFlag != "🇺🇸" {
		t.Fatalf("expected KidsFun is_kids_safe=true and US flag, got %+v", kidsCh)
	}

	// Verify NewsOne stream ordering: clean HTTPS streams beat Geo-blocked HTTP.
	var newsStreams []db.IPTVStreamRecord
	for _, s := range store.streams {
		if s.ChannelID == "NewsOne.in" {
			newsStreams = append(newsStreams, s)
		}
	}
	if len(newsStreams) != 3 {
		t.Fatalf("expected 3 NewsOne streams, got %d", len(newsStreams))
	}
	if newsStreams[0].URL != "https://cdn.example.com/newsone-custom.m3u8" || newsStreams[0].UserAgent != "VLC/3.0" || newsStreams[0].Referrer != "https://custom.example/" {
		t.Fatalf("expected 1080p clean HTTPS custom stream sorted #0 with VLC headers, got %+v", newsStreams[0])
	}
	if newsStreams[1].URL != "https://cdn.example.com/clean.m3u8" || newsStreams[1].UserAgent != "CustomAgent/2.0" {
		t.Fatalf("expected clean 720p stream #1 with custom UA, got %+v", newsStreams[1])
	}
	if newsStreams[2].URL != "http://cdn.example.com/geo.m3u8" {
		t.Fatalf("expected geo-blocked stream ranked last, got %+v", newsStreams[2])
	}
}

func TestIPTVXMLTVEPGAndDeadStreamSweeper(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	startPast := now.Add(-15 * time.Minute).Format("20060102150405 -0000")
	stopPast := now.Add(45 * time.Minute).Format("20060102150405 -0000")
	startNext := now.Add(45 * time.Minute).Format("20060102150405 -0000")
	stopNext := now.Add(105 * time.Minute).Format("20060102150405 -0000")

	var mux http.ServeMux
	mux.HandleFunc("/epg.xml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <programme start="` + startPast + `" stop="` + stopPast + `" channel="NewsOne.in@HD">
    <title>Evening News</title>
    <desc>Live coverage</desc>
    <category>News</category>
  </programme>
  <programme start="` + startNext + `" stop="` + stopNext + `" channel="NewsOne.in">
    <title>Late Documentary</title>
    <desc>Science special</desc>
  </programme>
  <programme start="20200101000000 +0000" stop="20200101010000 +0000" channel="NewsOne.in">
    <title>Expired Old Show</title>
  </programme>
</tv>`))
	})
	mux.HandleFunc("/live.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n"))
	})
	mux.HandleFunc("/dead.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	ts := httptest.NewServer(&mux)
	defer ts.Close()

	cfg := &config.Config{
		EnableLiveTV: true,
		IPTVEPGURL:   ts.URL + "/epg.xml",
	}
	store := &memIPTVStore{
		targets: []db.IPTVStreamProbeTarget{
			{ID: 1, ChannelID: "NewsOne.in", URL: ts.URL + "/live.m3u8"},
			{ID: 2, ChannelID: "NewsOne.in", URL: ts.URL + "/dead.m3u8"},
		},
	}
	svc := NewService(cfg, zap.NewNop(), store)
	svc.SetAllowLoopbackProbesForTest(true)

	count, err := svc.SyncEPGNow(context.Background())
	if err != nil || count != 2 {
		t.Fatalf("expected 2 active EPG programs imported (skipping expired), got count=%d err=%v", count, err)
	}
	epgList, err := svc.GetChannelEPG(context.Background(), "NewsOne.in", now.Add(-time.Hour), now.Add(3*time.Hour))
	if err != nil || len(epgList) != 2 || epgList[0].Title != "Evening News" || epgList[1].Title != "Late Documentary" {
		t.Fatalf("unexpected EPG results: %+v err=%v", epgList, err)
	}

	probed, alive, dead, pErr := svc.ProbeStaleStreams(context.Background(), 10)
	if pErr != nil || probed != 2 || alive != 1 || dead != 1 {
		t.Fatalf("expected probed=2 alive=1 dead=1, got probed=%d alive=%d dead=%d err=%v", probed, alive, dead, pErr)
	}
}
