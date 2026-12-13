package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tg-dirl/internal/db"
)

// IPTVProvider exposes AuroraPlay Live TV channel facets, search, favorites, and sync telemetry.
type IPTVProvider interface {
	Status(ctx context.Context) (db.IPTVSyncStatus, error)
	Filters(ctx context.Context, kidsOnly bool) (db.IPTVFiltersData, error)
	QueryChannels(ctx context.Context, userKey string, opts db.IPTVQueryOptions) ([]db.IPTVChannelView, int, error)
	SetFavorite(ctx context.Context, userKey, channelID string, add bool) error
	SyncNow(ctx context.Context) (db.IPTVSyncStatus, error)
	IsSyncing() bool
	WakeScheduler()
}

// AttachIPTV attaches the Live TV dataset service onto Server.
func (s *Server) AttachIPTV(p IPTVProvider) {
	s.iptv = p
}

func (s *Server) handleAppLiveFilters(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if !s.cfg.IsLiveTVEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":    false,
			"categories": []db.IPTVCategoryFacet{},
			"countries":  []db.IPTVCountryFacet{},
			"sync":       db.IPTVSyncStatus{LastStatus: "disabled"},
			"syncing":    false,
		})
		return
	}
	if s.iptv == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Live TV requires full mode with PostgreSQL enabled"})
		return
	}
	data, err := s.iptv.Filters(r.Context(), auth.KidsOnly)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":    true,
		"categories": data.Categories,
		"countries":  data.Countries,
		"sync":       data.Sync,
		"syncing":    s.iptv.IsSyncing(),
	})
}

func (s *Server) handleAppLiveChannels(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if !s.cfg.IsLiveTVEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":  false,
			"items":    []db.IPTVChannelView{},
			"total":    0,
			"has_more": false,
		})
		return
	}
	if s.iptv == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Live TV unavailable"})
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 60
	}
	if limit > 120 {
		limit = 120
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}

	opts := db.IPTVQueryOptions{
		Category:       strings.TrimSpace(q.Get("category")),
		Country:        strings.TrimSpace(q.Get("country")),
		Language:       strings.TrimSpace(q.Get("lang")),
		Query:          strings.TrimSpace(q.Get("q")),
		FavoritesOnly:  isTruthyParam(q.Get("favorites")),
		HideGeoBlocked: isTruthyParam(q.Get("hide_geo")),
		KidsOnly:       auth.KidsOnly,
		Limit:          limit,
		Offset:         offset,
	}

	items, total, err := s.iptv.QueryChannels(r.Context(), auth.UserKey, opts)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  true,
		"items":    items,
		"total":    total,
		"has_more": offset+len(items) < total,
	})
}

func (s *Server) handleAppLiveFavorite(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if s.iptv == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Live TV unavailable"})
		return
	}
	rawID := strings.TrimSpace(r.PathValue("channelId"))
	if unescaped, err := url.PathUnescape(rawID); err == nil {
		rawID = strings.TrimSpace(unescaped)
	}
	if rawID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "channelId is required"})
		return
	}
	add := r.Method == http.MethodPost
	if err := s.iptv.SetFavorite(r.Context(), auth.UserKey, rawID, add); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"channel_id":  rawID,
		"is_favorite": add,
	})
}

func (s *Server) handleAdminLiveStatus(w http.ResponseWriter, r *http.Request) {
	resp := map[string]any{
		"enabled":             s.cfg.IsLiveTVEnabled(),
		"source_mode":         s.cfg.GetIPTVSourceMode(),
		"custom_m3u_url":      s.cfg.GetIPTVCustomM3UURL(),
		"sync_interval_hours": s.cfg.GetIPTVSyncIntervalHours(),
		"include_unlisted":    s.cfg.GetIPTVIncludeUnlisted(),
		"syncing":             false,
		"sync":                db.IPTVSyncStatus{LastStatus: "unavailable"},
	}
	if s.iptv != nil {
		resp["syncing"] = s.iptv.IsSyncing()
		if st, err := s.iptv.Status(r.Context()); err == nil {
			resp["sync"] = st
		} else {
			resp["sync"] = db.IPTVSyncStatus{LastStatus: "error", LastError: err.Error()}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAdminLiveSync(w http.ResponseWriter, r *http.Request) {
	if s.iptv == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Live TV requires full mode with PostgreSQL enabled"})
		return
	}
	if isTruthyParam(r.URL.Query().Get("wait")) {
		st, err := s.iptv.SyncNow(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "sync": st})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "syncing": false, "sync": st})
		return
	}
	if !s.iptv.IsSyncing() {
		go func() {
			sCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			_, _ = s.iptv.SyncNow(sCtx)
		}()
	}
	st, _ := s.iptv.Status(r.Context())
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":      true,
		"syncing": true,
		"sync":    st,
	})
}

func isTruthyParam(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
