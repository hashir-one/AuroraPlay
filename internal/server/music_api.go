package server

import (
	"net/http"
	"strings"

	"tg-dirl/internal/music"
	musicweb "tg-dirl/internal/music/web"
	"tg-dirl/internal/web"
)

// AttachMusic attaches the Aurora Music engine onto the main HTTP server and prepares
// both /api/music/* REST endpoints (authenticated via AuroraPlay requireApp) and /music/ SPA assets.
func (s *Server) AttachMusic(m *music.Service) {
	if s == nil || m == nil {
		return
	}
	sub := http.NewServeMux()
	m.RegisterRoutes(sub, s.musicAuthMiddleware())
	s.music = m
	s.musicMux = sub
	s.musicSPA = musicweb.Handler("/music")
}

func (s *Server) musicAuthMiddleware() music.AuthMiddleware {
	return func(next func(w http.ResponseWriter, r *http.Request, auth music.AuthContext)) http.HandlerFunc {
		return s.requireApp(func(w http.ResponseWriter, r *http.Request, appAuth appAuthContext) {
			display := strings.TrimPrefix(strings.TrimPrefix(appAuth.OwnerKey, "user:"), "app:")
			if strings.HasPrefix(r.URL.Path, "/api/music/stream/") && s.sessions != nil {
				rel := s.sessions.Acquire(display, extractClientIP(r), "music", "Aurora Music Stream", s.cfg.NodeKey(), summarizeClientUA(r.UserAgent()))
				defer rel(0)
			}
			next(w, r, music.AuthContext{
				OwnerKey:    appAuth.OwnerKey,
				UserKey:     appAuth.UserKey,
				DisplayName: display,
				Token:       appAuth.RawToken,
				ProfileID:   appAuth.ProfileID,
				KidsOnly:    appAuth.KidsOnly,
			})
		})
	}
}

func (s *Server) handleMusicRedirect(w http.ResponseWriter, r *http.Request) {
	if s.musicSPA == nil {
		s.writeMusicUnavailablePage(w, r)
		return
	}
	http.Redirect(w, r, "/music/", http.StatusFound)
}

func (s *Server) handleMusicSPA(w http.ResponseWriter, r *http.Request) {
	if s.musicSPA == nil {
		s.writeMusicUnavailablePage(w, r)
		return
	}
	s.musicSPA.ServeHTTP(w, r)
}

func (s *Server) handleMusicAPI(w http.ResponseWriter, r *http.Request) {
	if s.musicMux == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"ok":    false,
			"error": "Aurora Music requires full mode with PostgreSQL enabled",
		})
		return
	}
	s.musicMux.ServeHTTP(w, r)
}

func (s *Server) writeMusicUnavailablePage(w http.ResponseWriter, r *http.Request) {
	if wantsHTML(r) {
		kind := web.HumorNotFound
		if s.cfg.IsWorkerMode() {
			kind = web.HumorNodeBlocked
		}
		s.writeHumorPage(w, r, http.StatusServiceUnavailable, kind, "")
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{
		"ok":    false,
		"error": "Aurora Music requires full mode with PostgreSQL enabled",
	})
}
