package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
)

type fakeIPTVProvider struct {
	mu       sync.Mutex
	channels []db.IPTVChannelView
	favs     map[string]map[string]bool
	lastOpts db.IPTVQueryOptions
	synced   int
}

func (f *fakeIPTVProvider) Status(_ context.Context) (db.IPTVSyncStatus, error) {
	now := time.Now().UTC()
	return db.IPTVSyncStatus{
		LastSyncAt:   &now,
		LastStatus:   "ok",
		ChannelCount: len(f.channels),
		StreamCount:  3,
	}, nil
}

func (f *fakeIPTVProvider) Filters(_ context.Context, kidsOnly bool) (db.IPTVFiltersData, error) {
	cats := []db.IPTVCategoryFacet{{ID: "news", Name: "News", Count: 1}, {ID: "kids", Name: "Kids", Count: 1}}
	if kidsOnly {
		cats = []db.IPTVCategoryFacet{{ID: "kids", Name: "Kids", Count: 1}}
	}
	return db.IPTVFiltersData{
		Categories: cats,
		Countries:  []db.IPTVCountryFacet{{Code: "IN", Name: "India", Flag: "🇮🇳", Count: 2}},
		Sync:       db.IPTVSyncStatus{LastStatus: "ok", ChannelCount: len(f.channels), StreamCount: 3},
	}, nil
}

func (f *fakeIPTVProvider) QueryChannels(_ context.Context, userKey string, opts db.IPTVQueryOptions) ([]db.IPTVChannelView, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastOpts = opts
	out := make([]db.IPTVChannelView, 0, len(f.channels))
	for _, ch := range f.channels {
		if opts.KidsOnly && !ch.IsKidsSafe {
			continue
		}
		if opts.HideGeoBlocked && ch.IsGeoBlocked {
			continue
		}
		if opts.FavoritesOnly && !f.favs[userKey][ch.ChannelID] {
			continue
		}
		chCopy := ch
		chCopy.IsFavorite = f.favs[userKey][ch.ChannelID]
		out = append(out, chCopy)
	}
	return out, len(out), nil
}

func (f *fakeIPTVProvider) SetFavorite(_ context.Context, userKey, channelID string, add bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if channelID == "missing.ch" {
		return http.ErrMissingFile
	}
	if f.favs[userKey] == nil {
		f.favs[userKey] = make(map[string]bool)
	}
	if add {
		f.favs[userKey][channelID] = true
	} else {
		delete(f.favs[userKey], channelID)
	}
	return nil
}

func (f *fakeIPTVProvider) SyncNow(_ context.Context) (db.IPTVSyncStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.synced++
	now := time.Now().UTC()
	return db.IPTVSyncStatus{LastSyncAt: &now, LastStatus: "ok", ChannelCount: len(f.channels), StreamCount: 3}, nil
}

func (f *fakeIPTVProvider) IsSyncing() bool { return false }
func (f *fakeIPTVProvider) WakeScheduler()  {}
func (f *fakeIPTVProvider) GetChannelEPG(_ context.Context, channelID string, _, _ time.Time) ([]db.IPTVProgramDTO, error) {
	now := time.Now().UTC()
	return []db.IPTVProgramDTO{
		{ChannelID: channelID, Title: "Now Show", StartAt: now.Add(-15 * time.Minute), EndAt: now.Add(45 * time.Minute)},
		{ChannelID: channelID, Title: "Next Show", StartAt: now.Add(45 * time.Minute), EndAt: now.Add(90 * time.Minute)},
	}, nil
}
func (f *fakeIPTVProvider) SyncEPGNow(_ context.Context) (int, error) { return 2, nil }
func (f *fakeIPTVProvider) ProbeStaleStreams(_ context.Context, _ int) (int, int, int, error) {
	return 2, 1, 1, nil
}

func TestAppAndAdminLiveTVEndpoints(t *testing.T) {
	cfg := &config.Config{
		Port:         "8080",
		SecretKey:    []byte("0123456789abcdef0123456789abcdef"),
		AdminUser:    "admin",
		AdminPath:    "/ops",
		BrandName:    "AuroraPlay",
		EnableLiveTV: true,
	}
	signer := tgcrypto.NewSigner(cfg.SecretKey)
	srv := NewServer(cfg, zap.NewNop(), signer, nil, nil, func() bool { return true })
	fakeCat := &fakeCatalogProvider{home: &db.CatalogHomeData{}}
	fakeApp := &memAppUserDB{
		nextPID: 2,
		profiles: map[string][]db.UserProfile{
			"app:admin": {
				{ID: 1, OwnerUserKey: "app:admin", Name: "Adult", IsKids: false, IsDefault: true},
				{ID: 2, OwnerUserKey: "app:admin", Name: "Kids", IsKids: true},
			},
		},
	}
	fakeLive := &fakeIPTVProvider{
		favs: make(map[string]map[string]bool),
		channels: []db.IPTVChannelView{
			{ChannelID: "News.in", Name: "News TV", CountryCode: "IN", Categories: []string{"news"}, IsKidsSafe: false, IsGeoBlocked: true},
			{ChannelID: "Cartoon.in", Name: "Cartoon TV", CountryCode: "IN", Categories: []string{"kids"}, IsKidsSafe: true, IsGeoBlocked: false},
		},
	}
	srv.AttachCatalog(fakeCat)
	srv.AttachAppDB(fakeApp)
	srv.AttachIPTV(fakeLive)

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	appTok, err := signer.SignAppSession("app:admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Adult profile gets both categories & both channels; Kids profile gets KidsOnly enforced.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/app/live/filters", nil)
	req.Header.Set("Authorization", "Bearer "+appTok)
	req.Header.Set("X-Profile-Id", "2")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("filters request failed: %v %+v", err, resp)
	}
	var filt struct {
		Enabled    bool                   `json:"enabled"`
		Categories []db.IPTVCategoryFacet `json:"categories"`
	}
	if dErr := json.NewDecoder(resp.Body).Decode(&filt); dErr != nil {
		t.Fatal(dErr)
	}
	_ = resp.Body.Close()
	if !filt.Enabled || len(filt.Categories) != 1 || filt.Categories[0].ID != "kids" {
		t.Fatalf("expected Kids profile to only receive kids facet, got %+v", filt)
	}

	// Verify /api/app/info advertises live_tv_enabled = true.
	infoResp, iErr := http.Get(ts.URL + "/api/app/info")
	if iErr != nil || infoResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/app/info failed: %v", iErr)
	}
	var infoBody struct {
		LiveTVEnabled bool `json:"live_tv_enabled"`
	}
	_ = json.NewDecoder(infoResp.Body).Decode(&infoBody)
	_ = infoResp.Body.Close()
	if !infoBody.LiveTVEnabled {
		t.Fatalf("expected /api/app/info live_tv_enabled=true")
	}

	// 2. Toggle favorite on Cartoon.in for profile 1 and query favorites=1.
	favReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/app/live/favorites/Cartoon.in", nil)
	favReq.Header.Set("Authorization", "Bearer "+appTok)
	favReq.Header.Set("X-Profile-Id", "1")
	favResp, err := http.DefaultClient.Do(favReq)
	if err != nil || favResp.StatusCode != http.StatusOK {
		t.Fatalf("favorite POST failed: %v", err)
	}
	_ = favResp.Body.Close()

	chReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/app/live/channels?favorites=1", nil)
	chReq.Header.Set("Authorization", "Bearer "+appTok)
	chReq.Header.Set("X-Profile-Id", "1")
	chResp, err := http.DefaultClient.Do(chReq)
	if err != nil || chResp.StatusCode != http.StatusOK {
		t.Fatalf("channels query failed: %v", err)
	}
	var chData struct {
		Items []db.IPTVChannelView `json:"items"`
		Total int                  `json:"total"`
	}
	if dErr := json.NewDecoder(chResp.Body).Decode(&chData); dErr != nil {
		t.Fatal(dErr)
	}
	_ = chResp.Body.Close()
	if chData.Total != 1 || len(chData.Items) != 1 || chData.Items[0].ChannelID != "Cartoon.in" || !chData.Items[0].IsFavorite {
		t.Fatalf("expected Cartoon.in in profile favorites, got %+v", chData)
	}

	// 3. Disabling Live TV hides facets & channels cleanly without crashing.
	disabled := false
	_, _ = cfg.ApplyRuntimePatch(config.RuntimePatch{EnableLiveTV: &disabled})
	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/app/live/channels", nil)
	req2.Header.Set("Authorization", "Bearer "+appTok)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("disabled live channels failed: %v", err)
	}
	var disRes struct {
		Enabled bool                 `json:"enabled"`
		Items   []db.IPTVChannelView `json:"items"`
	}
	if dErr := json.NewDecoder(resp2.Body).Decode(&disRes); dErr != nil {
		t.Fatal(dErr)
	}
	_ = resp2.Body.Close()
	if disRes.Enabled || len(disRes.Items) != 0 {
		t.Fatalf("expected empty disabled response, got %+v", disRes)
	}

	// 4. Admin status & sync wait=1 trigger.
	admTok, err := signer.SignAdminSession("owner:test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	syncReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/ops/api/live/sync?wait=1", nil)
	syncReq.AddCookie(&http.Cookie{Name: adminCookieName, Value: admTok})
	syncResp, err := http.DefaultClient.Do(syncReq)
	if err != nil || syncResp.StatusCode != http.StatusOK {
		t.Fatalf("admin live sync failed: %v", err)
	}
	_ = syncResp.Body.Close()
	if fakeLive.synced != 1 {
		t.Fatalf("expected SyncNow invoked once, got %d", fakeLive.synced)
	}

	// 5. Re-enable Live TV and verify EPG schedule endpoint returns now_showing + up_next cleanly.
	enabled := true
	_, _ = cfg.ApplyRuntimePatch(config.RuntimePatch{EnableLiveTV: &enabled})
	epgReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/app/live/epg/Cartoon.in", nil)
	epgReq.Header.Set("Authorization", "Bearer "+appTok)
	epgResp, err := http.DefaultClient.Do(epgReq)
	if err != nil || epgResp.StatusCode != http.StatusOK {
		t.Fatalf("EPG GET failed: %v", err)
	}
	var epgBody struct {
		NowShowing *db.IPTVProgramDTO  `json:"now_showing"`
		UpNext     *db.IPTVProgramDTO  `json:"up_next"`
		Programs   []db.IPTVProgramDTO `json:"programs"`
	}
	if dErr := json.NewDecoder(epgResp.Body).Decode(&epgBody); dErr != nil {
		t.Fatal(dErr)
	}
	_ = epgResp.Body.Close()
	if epgBody.NowShowing == nil || epgBody.NowShowing.Title != "Now Show" || epgBody.UpNext == nil || epgBody.UpNext.Title != "Next Show" || len(epgBody.Programs) != 2 {
		t.Fatalf("unexpected EPG payload: %+v", epgBody)
	}
}
