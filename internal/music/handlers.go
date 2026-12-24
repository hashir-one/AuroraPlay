package music

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tg-dirl/internal/db"
)

// AuthContext carries AuroraPlay single-login and profile-scoped identity into Music handlers.
type AuthContext struct {
	OwnerKey    string
	UserKey     string
	DisplayName string
	Token       string
	ProfileID   int64
	KidsOnly    bool
}

// AuthMiddleware wraps protected music routes using AuroraPlay session verification.
type AuthMiddleware func(next func(w http.ResponseWriter, r *http.Request, auth AuthContext)) http.HandlerFunc

// Service bundles all Aurora Music subsystems behind a unified Go HTTP API.
type Service struct {
	Store    Store
	Provider CatalogProvider
	Lyrics   *LyricsResolver
	Proxy    *StreamProxy
	Recs     *Recommendations
	Enricher *Enricher
}

// AttachEnricher connects the cached external recommendation enricher to both Service and Recommendations.
func (sv *Service) AttachEnricher(e *Enricher) {
	if sv == nil {
		return
	}
	sv.Enricher = e
	if sv.Recs != nil {
		sv.Recs.AttachEnricher(e)
	}
}

// NewService constructs a wired Aurora Music Service.
func NewService(store Store, provider CatalogProvider) *Service {
	if store == nil {
		store = NewMemoryStore()
	}
	if provider == nil {
		provider = NewJioSaavnProvider("", nil)
	}
	return &Service{
		Store:    store,
		Provider: provider,
		Lyrics:   NewLyricsResolver(store, provider, nil),
		Proxy:    NewStreamProxy(store, provider, nil),
		Recs:     NewRecommendations(store, provider),
	}
}

// RegisterRoutes mounts all /api/music/* HTTP routes onto mux protected by requireAuth.
func (sv *Service) RegisterRoutes(mux *http.ServeMux, requireAuth AuthMiddleware) {
	if requireAuth == nil {
		requireAuth = func(next func(http.ResponseWriter, *http.Request, AuthContext)) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				next(w, r, AuthContext{OwnerKey: "guest", UserKey: "guest", DisplayName: "Listener"})
			}
		}
	}

	mux.HandleFunc("GET /api/music/home", requireAuth(sv.handleHome))
	mux.HandleFunc("GET /api/music/search", requireAuth(sv.handleSearchAll))
	mux.HandleFunc("GET /api/music/search/songs", requireAuth(sv.handleSearchSongs))
	mux.HandleFunc("GET /api/music/search/albums", requireAuth(sv.handleSearchAlbums))
	mux.HandleFunc("GET /api/music/search/artists", requireAuth(sv.handleSearchArtists))
	mux.HandleFunc("GET /api/music/search/playlists", requireAuth(sv.handleSearchPlaylists))

	mux.HandleFunc("GET /api/music/songs/{id}", requireAuth(sv.handleGetSong))
	mux.HandleFunc("GET /api/music/songs/{id}/lyrics", requireAuth(sv.handleGetLyrics))
	mux.HandleFunc("GET /api/music/songs/{id}/features", requireAuth(sv.handleGetSongFeatures))
	mux.HandleFunc("GET /api/music/songs/{id}/suggestions", requireAuth(sv.handleRadioNext))
	mux.HandleFunc("GET /api/music/radio/next", requireAuth(sv.handleRadioNext))

	mux.HandleFunc("GET /api/music/albums/{id}", requireAuth(sv.handleGetAlbum))
	mux.HandleFunc("GET /api/music/artists/{id}", requireAuth(sv.handleGetArtist))
	mux.HandleFunc("GET /api/music/playlists/{id}", requireAuth(sv.handleGetCatalogPlaylist))

	mux.HandleFunc("GET /api/music/stream/{id}", requireAuth(sv.handleStream))
	mux.HandleFunc("HEAD /api/music/stream/{id}", requireAuth(sv.handleStream))

	mux.HandleFunc("POST /api/music/events", requireAuth(sv.handleRecordEvent))
	mux.HandleFunc("GET /api/music/analytics", requireAuth(sv.handleAnalytics))

	mux.HandleFunc("GET /api/music/library/likes", requireAuth(sv.handleListLikes))
	mux.HandleFunc("POST /api/music/library/likes", requireAuth(sv.handleToggleLike))
	mux.HandleFunc("GET /api/music/library/history", requireAuth(sv.handleHistory))
	mux.HandleFunc("GET /api/music/library/now-playing", requireAuth(sv.handleGetNowPlaying))
	mux.HandleFunc("POST /api/music/library/now-playing", requireAuth(sv.handleSaveNowPlaying))
	mux.HandleFunc("GET /api/music/library/search-history", requireAuth(sv.handleGetSearchHistory))
	mux.HandleFunc("DELETE /api/music/library/search-history", requireAuth(sv.handleDeleteSearchHistory))

	mux.HandleFunc("GET /api/music/library/blocked", requireAuth(sv.handleListBlocked))
	mux.HandleFunc("POST /api/music/library/blocked", requireAuth(sv.handleSetBlocked))
	mux.HandleFunc("DELETE /api/music/library/blocked", requireAuth(sv.handleDeleteBlocked))

	mux.HandleFunc("GET /api/music/library/following", requireAuth(sv.handleListFollowing))
	mux.HandleFunc("POST /api/music/library/following", requireAuth(sv.handleFollowArtist))
	mux.HandleFunc("DELETE /api/music/library/following/{artistId}", requireAuth(sv.handleUnfollowArtist))

	mux.HandleFunc("GET /api/music/library/playlists", requireAuth(sv.handleListPlaylists))
	mux.HandleFunc("POST /api/music/library/playlists", requireAuth(sv.handleCreatePlaylist))
	mux.HandleFunc("GET /api/music/library/playlists/{id}", requireAuth(sv.handleGetPlaylist))
	mux.HandleFunc("PUT /api/music/library/playlists/{id}", requireAuth(sv.handleUpdatePlaylist))
	mux.HandleFunc("DELETE /api/music/library/playlists/{id}", requireAuth(sv.handleDeletePlaylist))
	mux.HandleFunc("POST /api/music/library/playlists/{id}/songs", requireAuth(sv.handleAddPlaylistSong))
	mux.HandleFunc("DELETE /api/music/library/playlists/{id}/songs/{songId}", requireAuth(sv.handleRemovePlaylistSong))
	mux.HandleFunc("PUT /api/music/library/playlists/{id}/reorder", requireAuth(sv.handleReorderPlaylist))

	mux.HandleFunc("GET /api/music/onboarding/catalog", requireAuth(sv.handleOnboardingCatalog))
	mux.HandleFunc("GET /api/music/onboarding", requireAuth(sv.handleGetOnboarding))
	mux.HandleFunc("POST /api/music/onboarding", requireAuth(sv.handleSaveOnboarding))
}

func (sv *Service) attachProxyURLs(auth AuthContext, songs []Song) {
	tokQ := ""
	if auth.Token != "" {
		tokQ = "?token=" + url.QueryEscape(auth.Token)
		if auth.ProfileID > 0 {
			tokQ += "&profile_id=" + strconv.FormatInt(auth.ProfileID, 10)
		}
	}
	for i := range songs {
		if songs[i].ID != "" {
			songs[i].ProxyURL = "/api/music/stream/" + url.PathEscape(songs[i].ID) + tokQ
		}
	}
}

func (sv *Service) hydrateFeedProxy(auth AuthContext, feed *HomeFeed) {
	if feed == nil {
		return
	}
	if feed.ContinueListening != nil && feed.ContinueListening.Song != nil {
		tmp := []Song{*feed.ContinueListening.Song}
		sv.attachProxyURLs(auth, tmp)
		feed.ContinueListening.Song = &tmp[0]
		sv.attachProxyURLs(auth, feed.ContinueListening.Queue)
	}
	sv.attachProxyURLs(auth, feed.JumpBackIn)
	sv.attachProxyURLs(auth, feed.Trending)
	for i := range feed.DailyMixes {
		sv.attachProxyURLs(auth, feed.DailyMixes[i].Songs)
	}
}

func (sv *Service) handleHome(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	rawRefresh := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("refresh")))
	forceRefresh := rawRefresh == "1" || rawRefresh == "true"
	feed, err := sv.Recs.BuildHomeFeedWithOptions(r.Context(), auth.UserKey, auth.DisplayName, forceRefresh)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sv.hydrateFeedProxy(auth, feed)
	writeJSONOK(w, feed)
}

func (sv *Service) handleSearchAll(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSONError(w, http.StatusBadRequest, "query q is required")
		return
	}
	if r.URL.Query().Get("save") == "1" {
		_ = sv.Store.SaveSearchQuery(r.Context(), auth.UserKey, q)
	}
	res, err := sv.Provider.SearchAll(r.Context(), q)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSONOK(w, res)
}

func (sv *Service) handleSearchSongs(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSONError(w, http.StatusBadRequest, "query q is required")
		return
	}
	if r.URL.Query().Get("save") == "1" {
		_ = sv.Store.SaveSearchQuery(r.Context(), auth.UserKey, q)
	}
	page, limit := parsePageLimit(r, 1, 20)
	res, err := sv.Provider.SearchSongs(r.Context(), q, page, limit)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	if len(res.Results) > 0 {
		_ = sv.Store.UpsertSongs(r.Context(), res.Results)
		res.Results = sv.Recs.ScoreSearchSongs(r.Context(), auth.UserKey, q, res.Results)
		res.Results = sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, res.Results)
		sv.attachProxyURLs(auth, res.Results)
	}
	writeJSONOK(w, res)
}

func (sv *Service) handleSearchAlbums(w http.ResponseWriter, r *http.Request, _ AuthContext) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSONError(w, http.StatusBadRequest, "query q is required")
		return
	}
	page, limit := parsePageLimit(r, 1, 20)
	res, err := sv.Provider.SearchAlbums(r.Context(), q, page, limit)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSONOK(w, res)
}

func (sv *Service) handleSearchArtists(w http.ResponseWriter, r *http.Request, _ AuthContext) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSONError(w, http.StatusBadRequest, "query q is required")
		return
	}
	page, limit := parsePageLimit(r, 1, 20)
	res, err := sv.Provider.SearchArtists(r.Context(), q, page, limit)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSONOK(w, res)
}

func (sv *Service) handleSearchPlaylists(w http.ResponseWriter, r *http.Request, _ AuthContext) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSONError(w, http.StatusBadRequest, "query q is required")
		return
	}
	page, limit := parsePageLimit(r, 1, 20)
	res, err := sv.Provider.SearchPlaylists(r.Context(), q, page, limit)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSONOK(w, res)
}

func (sv *Service) handleGetSong(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "missing song id")
		return
	}
	song, ok := sv.resolveAndCacheSong(r.Context(), id)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "song not found")
		return
	}
	arr := sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, []Song{song})
	blockedSongs, blockedArtists := sv.Recs.loadBlockSets(r.Context(), auth.UserKey)
	if blockedSongs[arr[0].ID] || (len(arr[0].Artists.Primary) > 0 && blockedArtists[arr[0].Artists.Primary[0].ID]) {
		arr[0].IsBlocked = true
	}
	sv.attachProxyURLs(auth, arr)
	writeJSONOK(w, arr[0])
}

func (sv *Service) handleGetLyrics(w http.ResponseWriter, r *http.Request, _ AuthContext) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "missing song id")
		return
	}
	song, ok := sv.resolveAndCacheSong(r.Context(), id)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "song not found")
		return
	}
	res, err := sv.Lyrics.Resolve(r.Context(), song)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "lyrics not found")
		return
	}
	writeJSONOK(w, res)
}

func (sv *Service) handleGetSongFeatures(w http.ResponseWriter, r *http.Request, _ AuthContext) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "missing song id")
		return
	}
	if sv.Enricher == nil {
		writeJSONOK(w, TrackMeta{SongID: id, LookupStatus: "disabled"})
		return
	}
	cached := sv.Enricher.GetTrackMetaCached(r.Context(), []string{id})
	if m, ok := cached[id]; ok {
		writeJSONOK(w, m)
		return
	}
	if song, ok := sv.resolveAndCacheSong(r.Context(), id); ok {
		sv.Enricher.EnqueueSong(song)
	}
	writeJSONOK(w, TrackMeta{SongID: id, LookupStatus: "pending"})
}

func (sv *Service) handleRadioNext(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	seed := strings.TrimSpace(r.PathValue("id"))
	if seed == "" {
		seed = strings.TrimSpace(r.URL.Query().Get("song_id"))
	}
	if seed == "" {
		writeJSONError(w, http.StatusBadRequest, "song_id is required")
		return
	}
	_, limit := parsePageLimit(r, 1, 15)
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	anchorID := strings.TrimSpace(r.URL.Query().Get("anchor_id"))
	var excludeIDs []string
	if rawEx := strings.TrimSpace(r.URL.Query().Get("exclude_ids")); rawEx != "" {
		for _, part := range strings.Split(rawEx, ",") {
			if p := strings.TrimSpace(part); p != "" {
				excludeIDs = append(excludeIDs, p)
				if len(excludeIDs) >= 80 {
					break
				}
			}
		}
	}
	songs, err := sv.Recs.NextRadioWithOptions(r.Context(), auth.UserKey, seed, RadioOptions{
		Limit:      limit,
		Mode:       mode,
		AnchorID:   anchorID,
		ExcludeIDs: excludeIDs,
	})
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	sv.attachProxyURLs(auth, songs)
	writeJSONOK(w, songs)
}

func (sv *Service) handleGetAlbum(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "missing album id")
		return
	}
	al, err := sv.Provider.GetAlbum(r.Context(), id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	if len(al.Songs) > 0 {
		_ = sv.Store.UpsertSongs(r.Context(), al.Songs)
		al.Songs = sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, al.Songs)
		sv.attachProxyURLs(auth, al.Songs)
	}
	writeJSONOK(w, al)
}

func (sv *Service) handleGetArtist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "missing artist id")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	sortBy := r.URL.Query().Get("sortBy")
	sortOrder := r.URL.Query().Get("sortOrder")
	ar, err := sv.Provider.GetArtist(r.Context(), id, page, 20, 20, sortBy, sortOrder)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	if len(ar.TopSongs) > 0 {
		_ = sv.Store.UpsertSongs(r.Context(), ar.TopSongs)
		ar.TopSongs = sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, ar.TopSongs)
		sv.attachProxyURLs(auth, ar.TopSongs)
	}
	if len(ar.Singles) > 0 {
		_ = sv.Store.UpsertSongs(r.Context(), ar.Singles)
		ar.Singles = sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, ar.Singles)
		sv.attachProxyURLs(auth, ar.Singles)
	}
	if following, fErr := sv.Store.IsFollowing(r.Context(), auth.UserKey, ar.ID); fErr == nil {
		ar.IsFollowing = following
	}
	_, blockedArtists := sv.Recs.loadBlockSets(r.Context(), auth.UserKey)
	ar.IsBlocked = blockedArtists[ar.ID] || blockedArtists[strings.ToLower(ar.Name)]
	if sv.Enricher != nil && ar.Name != "" {
		sv.Enricher.EnqueueArtist(ar.ID, ar.Name)
	}
	writeJSONOK(w, ar)
}

func (sv *Service) handleGetCatalogPlaylist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "missing playlist id")
		return
	}
	page, limit := parsePageLimit(r, 1, 50)
	pl, err := sv.Provider.GetPlaylist(r.Context(), id, page, limit)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	if len(pl.Songs) > 0 {
		_ = sv.Store.UpsertSongs(r.Context(), pl.Songs)
		pl.Songs = sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, pl.Songs)
		sv.attachProxyURLs(auth, pl.Songs)
	}
	writeJSONOK(w, pl)
}

func (sv *Service) handleStream(w http.ResponseWriter, r *http.Request, _ AuthContext) {
	sv.Proxy.ServeStream(w, r)
}

func (sv *Service) handleRecordEvent(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	var req struct {
		SessionID   string `json:"session_id"`
		SongID      string `json:"song_id"`
		EventType   string `json:"event_type"`
		PositionSec int    `json:"position_sec"`
		Song        *Song  `json:"song,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	switch req.EventType {
	case "play_start", "play_progress", "play_engaged", "play_complete", "skip", "like", "unlike", "repeat", "search":
	default:
		writeJSONError(w, http.StatusBadRequest, "invalid event_type")
		return
	}
	if req.SongID == "" {
		writeJSONError(w, http.StatusBadRequest, "song_id is required")
		return
	}
	var signalSong Song
	if req.Song != nil && req.Song.ID == req.SongID {
		signalSong = *req.Song
		_ = sv.Store.UpsertSongs(r.Context(), []Song{signalSong})
	} else {
		if s, ok := sv.resolveAndCacheSong(r.Context(), req.SongID); ok {
			signalSong = s
		} else {
			signalSong = Song{ID: req.SongID}
		}
	}
	if err := sv.Store.RecordEvent(r.Context(), MusicEvent{
		UserKey:     auth.UserKey,
		SessionID:   strings.TrimSpace(req.SessionID),
		SongID:      req.SongID,
		EventType:   req.EventType,
		PositionSec: req.PositionSec,
	}); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sv.Recs != nil {
		sv.Recs.ApplyLiveSignal(auth.UserKey, req.EventType, signalSong)
	}
	if sv.Enricher != nil && (req.EventType == "play_start" || req.EventType == "play_engaged") && signalSong.Name != "" {
		sv.Enricher.EnqueueSong(signalSong)
	}
	writeJSONOK(w, map[string]bool{"recorded": true})
}

func (sv *Service) handleAnalytics(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 30
	}
	stats, err := sv.Store.GetAnalytics(r.Context(), auth.UserKey, days)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONOK(w, stats)
}

func (sv *Service) handleListLikes(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	_, limit := parsePageLimit(r, 1, 100)
	songs, err := sv.Store.ListLikes(r.Context(), auth.UserKey, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sv.attachProxyURLs(auth, songs)
	writeJSONOK(w, songs)
}

func (sv *Service) handleToggleLike(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	var req struct {
		SongID string `json:"song_id"`
		Liked  *bool  `json:"liked,omitempty"`
		Song   *Song  `json:"song,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if req.SongID == "" {
		writeJSONError(w, http.StatusBadRequest, "song_id is required")
		return
	}
	var signalSong Song
	if req.Song != nil && req.Song.ID == req.SongID {
		signalSong = *req.Song
		_ = sv.Store.UpsertSongs(r.Context(), []Song{signalSong})
	} else {
		var ok bool
		signalSong, ok = sv.resolveAndCacheSong(r.Context(), req.SongID)
		if !ok {
			writeJSONError(w, http.StatusNotFound, "song not found")
			return
		}
	}
	liked, err := sv.Store.SetLike(r.Context(), auth.UserKey, req.SongID, req.Liked)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sv.Recs != nil {
		evType := "unlike"
		if liked {
			evType = "like"
		}
		sv.Recs.ApplyLiveSignal(auth.UserKey, evType, signalSong)
	}
	writeJSONOK(w, map[string]any{"liked": liked, "song_id": req.SongID})
}

func (sv *Service) handleHistory(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	_, limit := parsePageLimit(r, 1, 50)
	songs, err := sv.Store.GetHistory(r.Context(), auth.UserKey, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	songs = sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, songs)
	sv.attachProxyURLs(auth, songs)
	writeJSONOK(w, songs)
}

func (sv *Service) handleGetNowPlaying(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	np, err := sv.Store.GetNowPlaying(r.Context(), auth.UserKey)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if np != nil && np.Song != nil {
		tmp := sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, []Song{*np.Song})
		sv.attachProxyURLs(auth, tmp)
		np.Song = &tmp[0]
		sv.attachProxyURLs(auth, np.Queue)
	}
	writeJSONOK(w, np)
}

func (sv *Service) handleSaveNowPlaying(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	var req struct {
		SongID      string `json:"song_id"`
		PositionSec int    `json:"position_sec"`
		Queue       []Song `json:"queue,omitempty"`
		Song        *Song  `json:"song,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 131072)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if req.SongID == "" {
		writeJSONError(w, http.StatusBadRequest, "song_id is required")
		return
	}
	if req.Song != nil && req.Song.ID == req.SongID {
		_ = sv.Store.UpsertSongs(r.Context(), []Song{*req.Song})
	} else {
		_, _ = sv.resolveAndCacheSong(r.Context(), req.SongID)
	}
	if len(req.Queue) > 0 {
		_ = sv.Store.UpsertSongs(r.Context(), req.Queue)
	}
	if err := sv.Store.SaveNowPlaying(r.Context(), auth.UserKey, req.SongID, req.PositionSec, req.Queue); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONOK(w, map[string]bool{"saved": true})
}

func (sv *Service) handleGetSearchHistory(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	items, err := sv.Store.ListSearchHistory(r.Context(), auth.UserKey, 15)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONOK(w, items)
}

func (sv *Service) handleDeleteSearchHistory(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var err error
	if q == "" {
		err = sv.Store.ClearSearchHistory(r.Context(), auth.UserKey)
	} else {
		err = sv.Store.DeleteSearchQuery(r.Context(), auth.UserKey, q)
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONOK(w, map[string]bool{"cleared": true})
}

func (sv *Service) handleListBlocked(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	items, err := sv.Store.ListBlocked(r.Context(), auth.UserKey)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONOK(w, items)
}

func (sv *Service) handleSetBlocked(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	var req struct {
		EntityType string `json:"entity_type"`
		EntityID   string `json:"entity_id"`
		Label      string `json:"label"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if (req.EntityType != "song" && req.EntityType != "artist") || strings.TrimSpace(req.EntityID) == "" {
		writeJSONError(w, http.StatusBadRequest, "entity_type ('song'|'artist') and entity_id are required")
		return
	}
	if err := sv.Store.SetBlocked(r.Context(), auth.UserKey, req.EntityType, strings.TrimSpace(req.EntityID), strings.TrimSpace(req.Label), true); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sv.Recs != nil {
		sv.Recs.InvalidateUserHome(auth.UserKey)
	}
	writeJSONOK(w, map[string]bool{"blocked": true})
}

func (sv *Service) handleDeleteBlocked(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	eType := strings.TrimSpace(r.URL.Query().Get("entity_type"))
	eID := strings.TrimSpace(r.URL.Query().Get("entity_id"))
	if eType == "" || eID == "" {
		writeJSONError(w, http.StatusBadRequest, "entity_type and entity_id are required")
		return
	}
	if err := sv.Store.SetBlocked(r.Context(), auth.UserKey, eType, eID, "", false); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sv.Recs != nil {
		sv.Recs.InvalidateUserHome(auth.UserKey)
	}
	writeJSONOK(w, map[string]bool{"blocked": false})
}

func (sv *Service) handleListFollowing(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	items, err := sv.Store.ListFollowing(r.Context(), auth.UserKey)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONOK(w, items)
}

func (sv *Service) handleFollowArtist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	var req struct {
		ArtistID   string `json:"artist_id"`
		ArtistName string `json:"artist_name"`
		ImageURL   string `json:"image_url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if strings.TrimSpace(req.ArtistID) == "" {
		writeJSONError(w, http.StatusBadRequest, "artist_id is required")
		return
	}
	if err := sv.Store.SetFollowing(r.Context(), auth.UserKey, strings.TrimSpace(req.ArtistID), strings.TrimSpace(req.ArtistName), strings.TrimSpace(req.ImageURL), true); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sv.Recs != nil {
		sv.Recs.InvalidateUserHome(auth.UserKey)
	}
	writeJSONOK(w, map[string]bool{"following": true})
}

func (sv *Service) handleUnfollowArtist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	aid := strings.TrimSpace(r.PathValue("artistId"))
	if aid == "" {
		writeJSONError(w, http.StatusBadRequest, "missing artistId")
		return
	}
	if err := sv.Store.SetFollowing(r.Context(), auth.UserKey, aid, "", "", false); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sv.Recs != nil {
		sv.Recs.InvalidateUserHome(auth.UserKey)
	}
	writeJSONOK(w, map[string]bool{"following": false})
}

func (sv *Service) handleListPlaylists(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	list, err := sv.Store.ListPlaylists(r.Context(), auth.UserKey)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONOK(w, list)
}

func (sv *Service) handleCreatePlaylist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	pl, err := sv.Store.CreatePlaylist(r.Context(), auth.UserKey, req.Name, req.Description)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSONOK(w, pl)
}

func (sv *Service) handleGetPlaylist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid playlist id")
		return
	}
	pl, err := sv.Store.GetPlaylist(r.Context(), auth.UserKey, id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrPlaylistNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	pl.Songs = sv.Recs.hydrateLikedStatus(r.Context(), auth.UserKey, pl.Songs)
	sv.attachProxyURLs(auth, pl.Songs)
	writeJSONOK(w, pl)
}

func (sv *Service) handleUpdatePlaylist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid playlist id")
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	pl, err := sv.Store.UpdatePlaylist(r.Context(), auth.UserKey, id, req.Name, req.Description)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrPlaylistNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSONOK(w, pl)
}

func (sv *Service) handleDeletePlaylist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid playlist id")
		return
	}
	if err := sv.Store.DeletePlaylist(r.Context(), auth.UserKey, id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrPlaylistNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSONOK(w, map[string]bool{"deleted": true})
}

func (sv *Service) handleAddPlaylistSong(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid playlist id")
		return
	}
	var req struct {
		SongID string `json:"song_id"`
		Song   *Song  `json:"song,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if req.SongID == "" {
		writeJSONError(w, http.StatusBadRequest, "song_id is required")
		return
	}
	if req.Song != nil && req.Song.ID == req.SongID {
		_ = sv.Store.UpsertSongs(r.Context(), []Song{*req.Song})
	} else if _, ok := sv.resolveAndCacheSong(r.Context(), req.SongID); !ok {
		writeJSONError(w, http.StatusNotFound, "song not found")
		return
	}
	if err := sv.Store.AddSongToPlaylist(r.Context(), auth.UserKey, id, req.SongID); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrPlaylistNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSONOK(w, map[string]bool{"added": true})
}

func (sv *Service) handleRemovePlaylistSong(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid playlist id")
		return
	}
	songID := strings.TrimSpace(r.PathValue("songId"))
	if songID == "" {
		writeJSONError(w, http.StatusBadRequest, "missing songId")
		return
	}
	if err := sv.Store.RemoveSongFromPlaylist(r.Context(), auth.UserKey, id, songID); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrPlaylistNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSONOK(w, map[string]bool{"removed": true})
}

func (sv *Service) handleReorderPlaylist(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid playlist id")
		return
	}
	var req struct {
		SongIDs []string `json:"song_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := sv.Store.ReorderPlaylist(r.Context(), auth.UserKey, id, req.SongIDs); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrPlaylistNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSONOK(w, map[string]bool{"reordered": true})
}

func (sv *Service) handleOnboardingCatalog(w http.ResponseWriter, r *http.Request, _ AuthContext) {
	var langs []string
	if raw := strings.TrimSpace(r.URL.Query().Get("langs")); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if l := strings.TrimSpace(p); l != "" {
				langs = append(langs, l)
			}
		}
	}
	var seedIDs []string
	if raw := strings.TrimSpace(r.URL.Query().Get("seed_artist_ids")); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if id := strings.TrimSpace(p); id != "" {
				seedIDs = append(seedIDs, id)
			}
		}
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	artists := sv.Recs.BuildOnboardingCatalog(r.Context(), langs, q, seedIDs)
	writeJSONOK(w, map[string]any{
		"artists":   artists,
		"languages": []string{"Hindi", "Malayalam", "Tamil", "English", "Telugu", "Punjabi", "Kannada", "Korean"},
	})
}

func (sv *Service) handleGetOnboarding(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	st := sv.Recs.loadOnboardingState(r.Context(), auth.UserKey)
	if st == nil {
		st = &OnboardingState{Completed: false}
	}
	writeJSONOK(w, st)
}

func (sv *Service) handleSaveOnboarding(w http.ResponseWriter, r *http.Request, auth AuthContext) {
	var req struct {
		Skipped   bool                     `json:"skipped"`
		Languages []string                 `json:"languages"`
		Artists   []OnboardingArtistOption `json:"artists"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	langs := make([]string, 0, len(req.Languages))
	seenLang := make(map[string]bool)
	for _, l := range req.Languages {
		clean := strings.TrimSpace(l)
		if clean != "" && !seenLang[strings.ToLower(clean)] {
			seenLang[strings.ToLower(clean)] = true
			langs = append(langs, clean)
		}
	}

	artists := make([]OnboardingArtistOption, 0, len(req.Artists))
	seenArt := make(map[string]bool)
	for _, ar := range req.Artists {
		id := strings.TrimSpace(ar.ID)
		name := strings.TrimSpace(ar.Name)
		if id == "" || name == "" || seenArt[id] {
			continue
		}
		seenArt[id] = true
		artists = append(artists, OnboardingArtistOption{
			ID:       id,
			Name:     name,
			ImageURL: strings.TrimSpace(ar.ImageURL),
			Language: strings.TrimSpace(ar.Language),
		})
	}

	prev := sv.Recs.loadOnboardingState(r.Context(), auth.UserKey)
	// Guard against accidental wipe when a user closes ("X") Tune Taste after already completing onboarding.
	if req.Skipped && prev != nil && prev.Completed && !prev.Skipped {
		writeJSONOK(w, map[string]any{
			"saved": true,
			"state": prev,
		})
		return
	}

	state := OnboardingState{
		Completed: true,
		Skipped:   req.Skipped,
		Languages: langs,
		Artists:   artists,
		UpdatedAt: time.Now().UTC(),
	}
	raw, _ := json.Marshal(state)
	if err := sv.Store.SetState(r.Context(), "onboarding:"+auth.UserKey, string(raw)); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Remove deselected onboarding languages & artists so re-tuning immediately shifts Home & Radio.
	newLangSet := make(map[string]bool, len(langs))
	for _, l := range langs {
		newLangSet[strings.ToLower(l)] = true
	}
	newArtIDSet := make(map[string]bool, len(artists))
	newArtNameSet := make(map[string]bool, len(artists))
	for _, ar := range artists {
		newArtIDSet[ar.ID] = true
		newArtNameSet[strings.ToLower(ar.Name)] = true
	}
	if prev != nil && !prev.Skipped {
		for _, oldLang := range prev.Languages {
			if !newLangSet[strings.ToLower(strings.TrimSpace(oldLang))] {
				_ = sv.Store.DeleteUserTasteEntity(r.Context(), auth.UserKey, "language", oldLang)
			}
		}
		for _, oldArt := range prev.Artists {
			if oldArt.ID != "" && !newArtIDSet[oldArt.ID] {
				_ = sv.Store.SetFollowing(r.Context(), auth.UserKey, oldArt.ID, "", "", false)
			}
			if oldArt.Name != "" && !newArtNameSet[strings.ToLower(strings.TrimSpace(oldArt.Name))] {
				_ = sv.Store.DeleteUserTasteEntity(r.Context(), auth.UserKey, "artist", oldArt.Name)
			}
		}
	}

	// Follow selected artists & seed persistent taste affinity rows immediately
	tasteRows := make([]db.MusicTasteRecord, 0, len(langs)+len(artists))
	now := time.Now().UTC()
	for _, l := range langs {
		tasteRows = append(tasteRows, db.MusicTasteRecord{
			UserKey:       auth.UserKey,
			EntityType:    "language",
			EntityValue:   l,
			AffinityScore: 3.5,
			UpdatedAt:     now,
		})
	}
	for _, ar := range artists {
		_ = sv.Store.SetFollowing(r.Context(), auth.UserKey, ar.ID, ar.Name, ar.ImageURL, true)
		tasteRows = append(tasteRows, db.MusicTasteRecord{
			UserKey:       auth.UserKey,
			EntityType:    "artist",
			EntityValue:   ar.Name,
			AffinityScore: 4.5,
			UpdatedAt:     now,
		})
	}
	if len(tasteRows) > 0 {
		_ = sv.Store.UpsertUserTastes(r.Context(), tasteRows)
	}
	if sv.Recs != nil {
		sv.Recs.ResetUserLiveTasteForOnboarding(auth.UserKey)
	}

	writeJSONOK(w, map[string]any{
		"saved": true,
		"state": state,
	})
}

func (sv *Service) resolveAndCacheSong(ctx context.Context, songID string) (Song, bool) {
	if s, ok, err := sv.Store.GetSong(ctx, songID); err == nil && ok {
		return s, true
	}
	songs, err := sv.Provider.GetSongsByID(ctx, []string{songID})
	if err != nil || len(songs) == 0 {
		return Song{}, false
	}
	_ = sv.Store.UpsertSongs(ctx, songs)
	return songs[0], true
}

func parsePageLimit(r *http.Request, defaultPage, defaultLimit int) (int, int) {
	p, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if p <= 0 {
		p = defaultPage
	}
	l, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if l <= 0 || l > 100 {
		l = defaultLimit
	}
	return p, l
}

func writeJSONOK(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":   true,
		"data": data,
	})
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    false,
		"error": msg,
	})
}
