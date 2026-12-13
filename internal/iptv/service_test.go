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
