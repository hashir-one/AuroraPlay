package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"

	"tg-dirl/internal/bot"
	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/music"
	"tg-dirl/internal/notify"
	"tg-dirl/internal/state"
	"tg-dirl/internal/stream"
	tginternal "tg-dirl/internal/tg"
	"tg-dirl/internal/version"
	"tg-dirl/internal/web"
)

// MetaLookup resolves FileMeta by LOG_CHANNEL message ID.
type MetaLookup interface {
	Get(ctx context.Context, msgID int) (*tginternal.FileMeta, error)
}

// ChannelMetaLookup optionally extends MetaLookup for non-primary archive channel IDs.
type ChannelMetaLookup interface {
	GetInChannel(ctx context.Context, channelID int64, msgID int) (*tginternal.FileMeta, error)
}

// RangeStreamer streams [start, end] bytes of a Telegram file to an io.Writer.
type RangeStreamer interface {
	StreamRange(ctx context.Context, w http.ResponseWriter, meta *tginternal.FileMeta, start, end int64) (int64, error)
}

// BoundaryWarmer optionally pre-populates chunk 0 and tail container chunks into RAM asynchronously.
type BoundaryWarmer interface {
	WarmBoundaryChunks(ctx context.Context, meta *tginternal.FileMeta)
}

// TelemetryProvider optionally exposes rolling MTProto transfer metrics.
type TelemetryProvider interface {
	TransferTelemetry() stream.TransferTelemetry
}

type streamerAdapter struct {
	s *stream.Streamer
}

func (a streamerAdapter) StreamRange(ctx context.Context, w http.ResponseWriter, meta *tginternal.FileMeta, start, end int64) (int64, error) {
	return a.s.StreamRange(ctx, w, meta, start, end)
}

func (a streamerAdapter) WarmBoundaryChunks(ctx context.Context, meta *tginternal.FileMeta) {
	if a.s != nil {
		a.s.WarmBoundaryChunks(ctx, meta)
	}
}

func (a streamerAdapter) TransferTelemetry() stream.TransferTelemetry {
	if a.s != nil {
		return a.s.TransferTelemetry()
	}
	return stream.TransferTelemetry{}
}

func (a streamerAdapter) CacheByteStats() (int64, int64, int64, int64) {
	if a.s != nil {
		return a.s.CacheByteStats()
	}
	return 0, 0, 0, 0
}

func (a streamerAdapter) CacheStats() (int, int, int64, int64) {
	if a.s != nil {
		return a.s.CacheStats()
	}
	return 0, 0, 0, 0
}

// Server serves health endpoints and high-speed RFC 9110 Range download/stream endpoints.
type Server struct {
	cfg        *config.Config
	log        *zap.Logger
	signer     *tgcrypto.Signer
	metaLookup MetaLookup
	streamer   RangeStreamer
	readyFn    func() bool

	state     *state.Store
	adminPool AdminPool
	cacheCtrl CacheController
	nodes     *state.NodePool
	keepAlive *state.KeepAlivePinger
	catalog   CatalogProvider
	appDB     AppUserDatabase
	loginLim  *loginLimiter
	publicLim *ipWindowLimiter
	botUserFn  func() string
	apkPubFn   AppAPKPublisher
	hbNotifyFn func()
	adminMux   *http.ServeMux
	ssoMu      sync.Mutex
	ssoUsed    map[string]time.Time

	cdMu            sync.Mutex
	cdCache         cdUpstreamCacheEntry
	cdGitHubBaseURL string
	cdHTTPClient    *http.Client
	cdSysInspectFn  func(ctx context.Context, cfg *config.Config) (cdTimerStatus, string, bool)
	cdTimerSyncFn   func(ctx context.Context, enabled bool)
	monitor         *healthMonitorState
	sessions        *state.SessionTracker
	history         *state.MetricHistory
	mailer          *notify.Mailer
	tlsMu           sync.Mutex
	tlsDaysLeft     int
	tlsCheckedAt    time.Time

	httpServer *http.Server
	startedAt  time.Time

	activeStreams      atomic.Int64
	activeInline       atomic.Int64
	activeAppStreams   atomic.Int64
	activeWatchStreams atomic.Int64
	activeDownloads    atomic.Int64
	botCtrl            *state.BotPoolController
	onboardStore       OnboardingStore
	promoter           PromoterClient
	provisioner        VPSProvisionerClient
	iptv         IPTVProvider
	music        *music.Service
	musicMux     *http.ServeMux
	musicSPA     http.Handler
	catalogCache *etagCacheBucket
	liveCache    *etagCacheBucket
	party        *partyHub
	handoff          *handoffHub
	personalStore    PersonalChannelStore
	personalBridge   *tginternal.BridgeClient
	personalSyncHook PersonalBridgeHook
	personalEnsureSF singleflight.Group
	bytesServed      atomic.Int64
	totalRequests atomic.Int64

	ipMu      sync.Mutex
	ipStreams map[string]int
}

// NewServer constructs an HTTP server ready for ListenAndServe.
func NewServer(
	cfg *config.Config,
	log *zap.Logger,
	signer *tgcrypto.Signer,
	metaLookup MetaLookup,
	streamer *stream.Streamer,
	readyFn func() bool,
) *Server {
	return NewServerWithStreamer(cfg, log, signer, metaLookup, streamerAdapter{s: streamer}, readyFn)
}

// NewServerWithStreamer constructs a Server using a custom RangeStreamer (useful for tests).
func NewServerWithStreamer(
	cfg *config.Config,
	log *zap.Logger,
	signer *tgcrypto.Signer,
	metaLookup MetaLookup,
	streamer RangeStreamer,
	readyFn func() bool,
) *Server {
	s := &Server{
		cfg:        cfg,
		log:        log.Named("http"),
		signer:     signer,
		metaLookup: metaLookup,
		streamer:   streamer,
		readyFn:    readyFn,
		loginLim:     newLoginLimiter(),
		publicLim:    newIPWindowLimiter(60, time.Minute),
		catalogCache: newETagCacheBucket(256),
		liveCache:    newETagCacheBucket(256),
		party:        newPartyHub(),
		handoff:      newHandoffHub(),
		monitor:      newHealthMonitorState(),
		sessions:     state.NewSessionTracker(),
		history:      state.NewMetricHistory(),
		startedAt:    time.Now(),
		ipStreams:    make(map[string]int),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleRoot)
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /dl/{token}", s.handleDownload("attachment"))
	mux.HandleFunc("GET /dl/{token}/{filename}", s.handleDownload("attachment"))
	mux.HandleFunc("GET /stream/{token}", s.handleDownload("inline"))
	mux.HandleFunc("GET /stream/{token}/{filename}", s.handleDownload("inline"))
	mux.HandleFunc("GET /watch/{token}", s.handleWatch)
	mux.HandleFunc("GET /watch/{token}/{filename}", s.handleWatch)
	mux.HandleFunc("GET /m3u/{token}", s.handleM3UPlaylist)
	mux.HandleFunc("GET /m3u/{token}/{filename}", s.handleM3UPlaylist)
	mux.HandleFunc("GET /title/{id}", s.handleTitlePage)
	mux.HandleFunc("GET /meta/{token}", s.handleMetalink)
	mux.HandleFunc("GET /meta/{token}/{filename}", s.handleMetalink)
	mux.HandleFunc("GET /sso/{token}", s.handleDynamicAdminSSO)
	mux.HandleFunc("GET /downloads", s.handleDownloadsPage)
	mux.HandleFunc("GET /apps", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/downloads", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /__decoy", s.handleDecoyRoute)
	mux.HandleFunc("GET /download/auroraplay.apk", s.handleAppAPKDownload)
	mux.HandleFunc("GET /download/auroraflix.apk", s.handleAppAPKDownload)
	mux.HandleFunc("GET /download/app", s.handleAppAPKDownload)
	mux.HandleFunc("GET /app/AuroraPlay.apk", s.handleAppAPKDownload)
	mux.HandleFunc("GET /app/AuroraFlix.apk", s.handleAppAPKDownload)
	mux.HandleFunc("GET /download/auroraplay-setup.exe", s.handleDesktopSetupDownload)
	mux.HandleFunc("GET /download/auroraplay-setup.msi", s.handleDesktopMSIDownload)
	mux.HandleFunc("GET /download/auroraplay-win.zip", s.handleDesktopZIPDownload)
	mux.HandleFunc("GET /download/desktop", s.handleDesktopPreferredDownload)
	mux.HandleFunc("GET /download/desktop-zip", s.handleDesktopZIPDownload)
	mux.HandleFunc("GET /app/AuroraPlay-Setup.exe", s.handleDesktopSetupDownload)
	mux.HandleFunc("GET /app/AuroraPlay-Setup.msi", s.handleDesktopMSIDownload)
	mux.HandleFunc("GET /app/AuroraPlay-Win64.zip", s.handleDesktopZIPDownload)
	mux.HandleFunc("GET /api/public/updates", s.handlePublicUpdates)
	mux.HandleFunc("GET /api/public/status", s.handlePublicStatus)
	mux.HandleFunc("GET /api/public/status-badge", s.handlePublicStatusBadge)
	mux.HandleFunc("GET /api/public/search", s.handlePublicSearch)
	mux.HandleFunc("GET /api/public/title/{id}", s.handlePublicTitleDetail)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET /assets/icons/{name}", s.handleBrandIcon)
	mux.HandleFunc("GET /robots.txt", s.handleRobotsTxt)
	mux.HandleFunc("POST /internal/cluster/heartbeat", s.handleClusterHeartbeat)

	// Relocated & dynamically prefix-dispatched Admin Panel (legacy /admin returns 404).
	adminMux := http.NewServeMux()
	adminMux.HandleFunc("GET /", s.handleAdminPage)
	adminMux.HandleFunc("GET /overview", s.handleAdminPage)
	adminMux.HandleFunc("GET /cluster", s.handleAdminPage)
	adminMux.HandleFunc("GET /onboarding", s.handleAdminPage)
	adminMux.HandleFunc("GET /bots", s.handleAdminPage)
	adminMux.HandleFunc("GET /catalog", s.handleAdminPage)
	adminMux.HandleFunc("GET /releases", s.handleAdminPage)
	adminMux.HandleFunc("GET /files", s.handleAdminPage)
	adminMux.HandleFunc("GET /logs", s.handleAdminPage)
	adminMux.HandleFunc("GET /updates", s.handleAdminPage)
	adminMux.HandleFunc("GET /cd", s.handleAdminPage)
	adminMux.HandleFunc("GET /users", s.handleAdminPage)
	adminMux.HandleFunc("GET /mail", s.handleAdminPage)
	adminMux.HandleFunc("GET /settings", s.handleAdminPage)
	adminMux.HandleFunc("GET /sso", s.handleAdminSSO)
	adminMux.HandleFunc("POST /api/login", s.handleAdminLogin)
	adminMux.HandleFunc("POST /api/logout", s.handleAdminLogout)
	adminMux.HandleFunc("GET /api/overview", s.requireAdmin(s.handleAdminOverview))
	adminMux.HandleFunc("GET /api/live-users", s.requireAdmin(s.handleAdminLiveUsers))
	adminMux.HandleFunc("GET /api/mail/log", s.requireAdmin(s.handleAdminMailLog))
	adminMux.HandleFunc("POST /api/mail/test", s.requireAdmin(s.handleAdminMailTest))
	adminMux.HandleFunc("GET /api/cd/status", s.requireAdmin(s.handleAdminCDStatus))
	adminMux.HandleFunc("POST /api/cd/poll-now", s.requireAdmin(s.handleAdminCDPollNow))
	adminMux.HandleFunc("POST /api/cd/rollback", s.requireAdmin(s.handleAdminCDRollback))
	adminMux.HandleFunc("GET /api/settings", s.requireAdmin(s.handleAdminGetSettings))
	adminMux.HandleFunc("PUT /api/settings", s.requireAdmin(s.handleAdminUpdateSettings))
	adminMux.HandleFunc("POST /api/settings/reset", s.requireAdmin(s.handleAdminResetSettings))
	adminMux.HandleFunc("POST /api/app-release", s.requireAdmin(s.handleAdminUploadAppRelease))
	adminMux.HandleFunc("POST /api/desktop-release", s.requireAdmin(s.handleAdminUploadDesktopRelease))
	adminMux.HandleFunc("POST /api/workers/ping", s.requireAdmin(s.handleAdminPingWorkers))
	adminMux.HandleFunc("POST /api/workers/{id}/clear-cooldown", s.requireAdmin(s.handleAdminClearCooldown))
	adminMux.HandleFunc("POST /api/remote-workers/probe", s.requireAdmin(s.handleAdminProbeRemoteWorkers))
	adminMux.HandleFunc("POST /api/keepalive/ping", s.requireAdmin(s.handleAdminPingKeepAlive))
	adminMux.HandleFunc("GET /api/remote-workers/sso", s.requireAdmin(s.handleAdminRemoteWorkerSSO))
	adminMux.HandleFunc("GET /api/files", s.requireAdmin(s.handleAdminListFiles))
	adminMux.HandleFunc("DELETE /api/files/{msgID}", s.requireAdmin(s.handleAdminDeleteFile))
	adminMux.HandleFunc("GET /api/logs", s.requireAdmin(s.handleAdminLogs))
	adminMux.HandleFunc("POST /api/catalog/sync", s.requireAdmin(s.handleAdminCatalogSync))
	adminMux.HandleFunc("GET /api/catalog/sources", s.requireAdmin(s.handleAdminListCatalogSources))
	adminMux.HandleFunc("POST /api/catalog/sources", s.requireAdmin(s.handleAdminAddCatalogSource))
	adminMux.HandleFunc("POST /api/catalog/sources/{id}/sync", s.requireAdmin(s.handleAdminSyncCatalogSource))
	adminMux.HandleFunc("POST /api/catalog/sources/{id}/pause", s.requireAdmin(s.handleAdminPauseCatalogSource))
	adminMux.HandleFunc("DELETE /api/catalog/sources/{id}", s.requireAdmin(s.handleAdminDeleteCatalogSource))
	adminMux.HandleFunc("GET /api/app-users", s.requireAdmin(s.handleAdminListAppUsers))
	adminMux.HandleFunc("POST /api/app-users/{username}/toggle", s.requireAdmin(s.handleAdminToggleAppUser))
	adminMux.HandleFunc("GET /api/personal/channels", s.requireAdmin(s.handleAdminListPersonalChannels))
	adminMux.HandleFunc("POST /api/personal/channels/{userKey}/sync", s.requireAdmin(s.handleAdminTogglePersonalChannelSync))
	adminMux.HandleFunc("GET /api/live/status", s.requireAdmin(s.handleAdminLiveStatus))
	adminMux.HandleFunc("POST /api/live/sync", s.requireAdmin(s.handleAdminLiveSync))
	adminMux.HandleFunc("POST /api/live/epg-sync", s.requireAdmin(s.handleAdminLiveEPGSync))
	adminMux.HandleFunc("POST /api/live/probe", s.requireAdmin(s.handleAdminLiveProbe))
	s.registerBotPoolRoutes(mux, adminMux)
	s.registerOnboardingRoutes(adminMux)
	s.adminMux = adminMux

	// AuroraPlay native Android catalog & sync endpoints
	mux.HandleFunc("GET /api/app/info", s.handleAppInfo)
	mux.HandleFunc("POST /api/app/register", s.handleAppRegister)
	mux.HandleFunc("POST /api/app/login", s.handleAppLogin)
	mux.HandleFunc("GET /api/app/home", s.requireApp(s.handleAppHome))
	mux.HandleFunc("GET /api/app/catalog", s.requireApp(s.handleAppCatalog))
	mux.HandleFunc("GET /api/app/title/{id}", s.requireApp(s.handleAppTitleDetail))
	mux.HandleFunc("GET /api/app/thumb/{msgID}", s.requireApp(s.handleAppThumb))
	mux.HandleFunc("POST /api/app/progress", s.requireApp(s.handleAppProgress))
	mux.HandleFunc("DELETE /api/app/progress/{titleId}", s.requireApp(s.handleAppDeleteProgress))
	mux.HandleFunc("POST /api/app/watchlist/{titleId}", s.requireApp(s.handleAppSetWatchlist))
	mux.HandleFunc("DELETE /api/app/watchlist/{titleId}", s.requireApp(s.handleAppSetWatchlist))
	mux.HandleFunc("GET /api/app/profiles", s.requireApp(s.handleAppListProfiles))
	mux.HandleFunc("POST /api/app/profiles", s.requireApp(s.handleAppCreateProfile))
	mux.HandleFunc("PUT /api/app/profiles/{id}", s.requireApp(s.handleAppUpdateProfile))
	mux.HandleFunc("DELETE /api/app/profiles/{id}", s.requireApp(s.handleAppDeleteProfile))
	mux.HandleFunc("POST /api/app/profiles/{id}/verify-pin", s.requireApp(s.handleAppVerifyProfilePIN))
	mux.HandleFunc("POST /api/app/password", s.requireApp(s.handleAppChangePassword))
	mux.HandleFunc("POST /api/app/sync", s.requireApp(s.handleAppSync))
	mux.HandleFunc("GET /api/app/live/filters", s.requireApp(s.handleAppLiveFilters))
	mux.HandleFunc("GET /api/app/live/channels", s.requireApp(s.handleAppLiveChannels))
	mux.HandleFunc("GET /api/app/live/epg/{channelId}", s.requireApp(s.handleAppLiveEPG))
	mux.HandleFunc("POST /api/app/live/favorites/{channelId}", s.requireApp(s.handleAppLiveFavorite))
	mux.HandleFunc("DELETE /api/app/live/favorites/{channelId}", s.requireApp(s.handleAppLiveFavorite))

	// Watch Party synchronized rooms & Cross-Device Handoff hub
	mux.HandleFunc("POST /api/app/party/rooms", s.handleCreatePartyRoom)
	mux.HandleFunc("GET /api/app/party/{code}", s.handleGetPartyRoom)
	mux.HandleFunc("POST /api/app/party/{code}/control", s.handlePartyControl)
	mux.HandleFunc("GET /api/app/party/{code}/events", s.handlePartySSE)
	mux.HandleFunc("GET /api/app/party/{code}/ws", s.handlePartyWS)
	mux.HandleFunc("POST /api/app/handoff", s.requireApp(s.handlePostHandoff))
	mux.HandleFunc("GET /api/app/handoff", s.requireApp(s.handleGetHandoff))
	mux.HandleFunc("DELETE /api/app/handoff", s.requireApp(s.handleDeleteHandoff))
	mux.HandleFunc("GET /api/app/handoff/events", s.requireApp(s.handleHandoffSSE))
	mux.HandleFunc("GET /api/app/handoff/ws", s.requireApp(s.handleHandoffWS))

	// Personal Channel Bridge (zero bot tokens touch the server)
	mux.HandleFunc("GET /api/personal/status", s.requireApp(s.handlePersonalStatus))
	mux.HandleFunc("POST /api/personal/link/start", s.requireApp(s.handlePersonalLinkStart))
	mux.HandleFunc("POST /api/personal/link/verify", s.requireApp(s.handlePersonalLinkVerify))
	mux.HandleFunc("POST /api/personal/ensure-media", s.requireApp(s.handlePersonalEnsureMedia))
	mux.HandleFunc("POST /api/personal/pinned-index", s.requireApp(s.handlePersonalPinnedIndex))
	mux.HandleFunc("DELETE /api/personal/link", s.requireApp(s.handlePersonalUnlink))

	// Aurora Music web studio (SPA served cleanly at /music/; /api/music/* dispatched below)
	mux.HandleFunc("GET /music", s.handleMusicRedirect)
	mux.HandleFunc("GET /music/", s.handleMusicSPA)

	topHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		adminBase := s.cfg.GetAdminPath()
		if adminBase != "" && (r.URL.Path == adminBase || strings.HasPrefix(r.URL.Path, adminBase+"/")) {
			trimmed := strings.TrimPrefix(r.URL.Path, adminBase)
			if trimmed == "" {
				trimmed = "/"
			}
			r2 := r.Clone(r.Context())
			u2 := *r.URL
			u2.Path = trimmed
			if r.URL.RawPath != "" {
				rawTrimmed := strings.TrimPrefix(r.URL.RawPath, adminBase)
				if rawTrimmed == "" {
					rawTrimmed = "/"
				}
				u2.RawPath = rawTrimmed
			}
			r2.URL = &u2
			adminMux.ServeHTTP(w, r2)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/music/") {
			s.handleMusicAPI(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})

	s.httpServer = &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           gzipMiddleware(topHandler),
		ReadHeaderTimeout: 15 * time.Second,
		WriteTimeout:      0, // Disabled so multi-hour 4 GB IDM/FDM downloads are never terminated.
		IdleTimeout:       120 * time.Second,
	}
	return s
}

// Handler returns the underlying HTTP handler (useful for httptest.Server).
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}

// ListenAndServe starts the HTTP server.
func (s *Server) ListenAndServe() error {
	s.log.Info("HTTP streaming server listening",
		zap.String("addr", s.httpServer.Addr),
		zap.String("base_url", s.cfg.GetBaseURL()),
	)
	return s.httpServer.ListenAndServe()
}

// Shutdown gracefully drains active HTTP requests.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

// Stats returns live HTTP server telemetry.
func (s *Server) Stats() bot.ServerStats {
	return bot.ServerStats{
		ActiveStreams: s.activeStreams.Load(),
		BytesServed:   s.bytesServed.Load(),
		TotalRequests: s.totalRequests.Load(),
		StartedAt:     s.startedAt,
	}
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		if wantsHTML(r) {
			kind := web.HumorNotFound
			if s.isAdminProbePath(r.URL.Path) {
				kind = web.HumorAdminTrap
			} else if s.cfg.IsWorkerMode() {
				kind = web.HumorNodeBlocked
			}
			s.writeHumorPage(w, r, http.StatusNotFound, kind, "")
			return
		}
		http.NotFound(w, r)
		return
	}
	ready, statusTxt, origin, botUser, tgURL := s.buildPublicBrandingAndBot(r)
	if wantsHTML(r) {
		if s.cfg.IsWorkerMode() {
			s.writeHumorPage(w, r, http.StatusOK, web.HumorWorkerRoot, version.Current().Label)
			return
		}

		dl := s.resolvePublicClientDownloads()

		stats, pubItems, clusterStatus := s.gatherPublicSnapshot(r.Context(), r)

		pageHTML := web.RenderHomeHTML(web.HomeViewData{
			BrandName:           s.cfg.GetBrandName(),
			StatusText:          statusTxt,
			IsOnline:            ready,
			MaintenanceMode:     s.cfg.IsMaintenanceMode(),
			ServerOrigin:        origin,
			BotUsername:         botUser,
			TelegramBotURL:      tgURL,
			AppVersion:          dl.apkRel.Version,
			APKDownloadURL:      dl.apkDLURL,
			APKSizeText:         dl.apkSizeTxt,
			APKSHA256:           dl.apkRel.SHA256,
			ReleaseNotes:        dl.apkRel.ReleaseNotes,
			DesktopVersion:      dl.desktopRel.Version,
			DesktopDownloadURL:  dl.desktopDLURL,
			DesktopSizeText:     dl.desktopSizeTxt,
			DesktopSHA256:       dl.desktopRel.SHA256,
			DesktopReleaseNotes: dl.desktopRel.ReleaseNotes,
			MoviesCount:         formatIntWithCommas(stats.Movies),
			SeriesCount:         formatIntWithCommas(stats.Series),
			IndexedFiles:        formatIntWithCommas(stats.IndexedFiles),
			RawMovies:           stats.Movies,
			RawSeries:           stats.Series,
			RawFiles:            stats.IndexedFiles,
			HealthyBots:         clusterStatus.Summary.HealthyBots,
			ClusterNodes:        clusterStatus.Summary.Online,
			ClusterStatus:       &clusterStatus,
			Year:                time.Now().UTC().Format("2006"),
			Updates:             pubItems,
		})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(pageHTML))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": "tg-dirl",
		"ready":   ready,
	})
}

func (s *Server) handleRobotsTxt(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
}

func (s *Server) gatherPublicSnapshot(ctx context.Context, r *http.Request) (db.CatalogPublicStats, []web.PublicIndexItem, web.PublicClusterStatus) {
	var stats db.CatalogPublicStats
	if sp, ok := s.catalog.(interface {
		PublicStats(context.Context) (db.CatalogPublicStats, error)
	}); ok {
		if st, err := sp.PublicStats(ctx); err == nil {
			stats = st
		}
	}

	mediaBase := s.requestBaseURL(r)
	var items []web.PublicIndexItem
	if up, ok := s.catalog.(interface {
		PublicUpdates(context.Context, int) ([]db.CatalogPublicUpdate, error)
	}); ok {
		if list, err := up.PublicUpdates(ctx, 12); err == nil && len(list) > 0 {
			now := time.Now().UTC()
			items = make([]web.PublicIndexItem, 0, len(list))
			for _, u := range list {
				watchURL, dlURL, streamURL, m3uURL := s.signPublicFileLinks(mediaBase, u.BestChannelID, u.BestMsgID, u.BestFileName)
				var sizeTxt string
				if u.BestSize > 0 {
					sizeTxt = formatHumanBytes(u.BestSize)
				}
				titleURL := ""
				if u.ID > 0 {
					titleURL = fmt.Sprintf("/title/%d", u.ID)
				}
				items = append(items, web.PublicIndexItem{
					ID:              u.ID,
					Title:           u.Title,
					MediaType:       u.MediaType,
					Year:            u.Year,
					Rating:          u.Rating,
					Genres:          u.Genres,
					QualityLabel:    u.QualityLabel,
					PosterURL:       u.PosterURL,
					BackdropURL:     u.BackdropURL,
					TimeAgo:         web.FormatRelativeTime(u.UpdatedAt, now),
					FileCount:       u.FileCount,
					EpisodeCount:    u.EpisodeCount,
					BestFileName:    u.BestFileName,
					BestSizeText:    sizeTxt,
					BestWatchURL:    watchURL,
					BestDownloadURL: dlURL,
					BestStreamURL:   streamURL,
					BestM3UURL:      m3uURL,
					TitleURL:        titleURL,
				})
			}
		}
	}

	return stats, items, s.buildPublicClusterStatus(time.Now().UTC())
}

func (s *Server) buildPublicClusterStatus(now time.Time) web.PublicClusterStatus {
	ready, statusTxt, _, _, _ := s.buildPublicBrandingAndBot(nil)
	maint := s.cfg.IsMaintenanceMode()
	uptime := now.Sub(s.startedAt)
	if uptime < 0 {
		uptime = 0
	}
	uptimeSec := int64(uptime.Seconds())
	uptimeHuman := formatUptimeHuman(uptime)

	mainTotal, mainReady, _ := s.collectBotHealthSummary()
	mainActive := s.activeStreams.Load()
	mainCapPct := computeCapacityPct(mainActive, s.cfg.GetMaxConcurrentStreams(), 0)

	mainStatus, mainStatusLabel := "online", "Online"
	if maint {
		mainStatus, mainStatusLabel = "maintenance", "Maintenance"
	} else if !ready {
		mainStatus, mainStatusLabel = "starting", "Starting"
	}

	nodesOut := make([]web.PublicNodeSummary, 0, 8)
	nodesOut = append(nodesOut, web.PublicNodeSummary{
		ID:            "coordinator",
		Name:          "Main Coordinator",
		Tier:          "coordinator",
		TierLabel:     "Main Server",
		Status:        mainStatus,
		StatusLabel:   mainStatusLabel,
		Healthy:       ready && !maint,
		BotsReady:     mainReady,
		BotsTotal:     mainTotal,
		ActiveStreams: mainActive,
		CapacityPct:   mainCapPct,
		LoadState:     classifyPublicLoadState(mainStatus, mainCapPct),
	})

	onlineNodes := 0
	if ready {
		onlineNodes++
	}
	standbyNodes := 0
	offlineNodes := 0
	remoteOnline := 0
	remoteTotal := 0
	healthyBots := mainReady
	totalBots := mainTotal

	if s.nodes != nil {
		tierCounts := map[string]int{}
		for _, rn := range s.nodes.Statuses() {
			remoteTotal++
			tierKey, idPrefix, namePrefix, tierLabel := classifyPublicNodeTier(rn.Tier)
			tierCounts[tierKey]++
			idx := tierCounts[tierKey]

			bReady, bTotal := rn.BotReady, rn.BotTotal
			if bTotal == 0 {
				bTotal = rn.BotWorkers
				bReady = rn.BotWorkers
			}
			totalBots += bTotal

			var status, stLabel string
			var capPct int
			if rn.Healthy {
				status = "online"
				stLabel = "Online"
				onlineNodes++
				remoteOnline++
				healthyBots += bReady
				capPct = computeCapacityPct(rn.ActiveStreams, rn.MaxConcurrentStreams, rn.LoadScore)
			} else if rn.Standby || rn.ElasticState == "standby" || rn.ElasticState == "standby_idle" || rn.ElasticState == "standby_prearmed" || (tierKey == state.NodeTierStandby && rn.Error == "") {
				status = "standby"
				stLabel = "Warm Standby"
				standbyNodes++
			} else {
				status = "offline"
				stLabel = "Offline"
				offlineNodes++
			}

			nodesOut = append(nodesOut, web.PublicNodeSummary{
				ID:            fmt.Sprintf("%s-%d", idPrefix, idx),
				Name:          fmt.Sprintf("%s #%d", namePrefix, idx),
				Tier:          tierKey,
				TierLabel:     tierLabel,
				Status:        status,
				StatusLabel:   stLabel,
				Healthy:       rn.Healthy,
				BotsReady:     bReady,
				BotsTotal:     bTotal,
				ActiveStreams: rn.ActiveStreams,
				CapacityPct:   capPct,
				LoadState:     classifyPublicLoadState(status, capPct),
				ElasticState:  rn.ElasticState,
			})
		}
	}

	return web.PublicClusterStatus{
		GeneratedAt: now.UTC().Format(time.RFC3339),
		MainServer: web.PublicMainServerStatus{
			Status:          mainStatus,
			Label:           statusTxt,
			Ready:           ready,
			MaintenanceMode: maint,
			UptimeSec:       uptimeSec,
			UptimeHuman:     uptimeHuman,
			RoutingMode:     s.cfg.GetWorkerRoutingMode(),
			ActiveStreams:   mainActive,
			BotsReady:       mainReady,
			BotsTotal:       mainTotal,
		},
		Summary: web.PublicClusterCounts{
			Online:       onlineNodes,
			Running:      onlineNodes,
			Total:        1 + remoteTotal,
			RemoteOnline: remoteOnline,
			RemoteTotal:  remoteTotal,
			Standby:      standbyNodes,
			Offline:      offlineNodes,
			HealthyBots:  healthyBots,
			TotalBots:    totalBots,
		},
		Nodes: nodesOut,
	}
}

func classifyPublicNodeTier(rawTier string) (tierKey, idPrefix, namePrefix, tierLabel string) {
	switch rawTier {
	case state.NodeTierStreamApp:
		return state.NodeTierStreamApp, "tier1", "Tier-1 Stream", "Tier-1 App"
	case state.NodeTierStandby:
		return state.NodeTierStandby, "tier3", "Tier-3 Standby", "Tier-3 Standby"
	default:
		return state.NodeTierHybrid, "tier2", "Tier-2 Hybrid", "Tier-2 Hybrid"
	}
}

func computeCapacityPct(active int64, maxConc int, loadScore float64) int {
	pct := 0
	if maxConc > 0 {
		pct = int((active * 100) / int64(maxConc))
	} else if loadScore > 0 {
		pct = int(loadScore + 0.5)
	}
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func classifyPublicLoadState(status string, capPct int) string {
	switch status {
	case "standby", "offline", "maintenance", "starting":
		return status
	default:
		if capPct >= 80 {
			return "busy"
		}
		if capPct >= 50 {
			return "moderate"
		}
		return "optimal"
	}
}

func formatUptimeHuman(d time.Duration) string {
	mins := int64(d.Minutes())
	if mins < 1 {
		return "just started"
	}
	hours := mins / 60
	if hours < 1 {
		return fmt.Sprintf("%dm", mins)
	}
	days := hours / 24
	if days < 1 {
		remM := mins % 60
		if remM == 0 {
			return fmt.Sprintf("%dh", hours)
		}
		return fmt.Sprintf("%dh %dm", hours, remM)
	}
	remH := hours % 24
	if remH == 0 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dd %dh", days, remH)
}

func (s *Server) handlePublicStatus(w http.ResponseWriter, _ *http.Request) {
	status := s.buildPublicClusterStatus(time.Now().UTC())
	w.Header().Set("Cache-Control", "public, max-age=15")
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handlePublicStatusBadge(w http.ResponseWriter, r *http.Request) {
	metric := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("metric")))
	status := s.buildPublicClusterStatus(time.Now().UTC())
	w.Header().Set("Cache-Control", "public, max-age=30")
	writeJSON(w, http.StatusOK, buildShieldsBadgePayload(status, metric))
}

func buildShieldsBadgePayload(st web.PublicClusterStatus, metric string) map[string]any {
	label := "Running Nodes"
	msg := ""
	color := "brightgreen"

	switch metric {
	case "server", "main":
		label = "Main Server"
		switch st.MainServer.Status {
		case "maintenance":
			msg = "Maintenance Mode"
			color = "orange"
		case "starting":
			msg = "Starting"
			color = "yellow"
		default:
			if up := strings.TrimSpace(st.MainServer.UptimeHuman); up != "" && up != "just started" {
				msg = "Online • Up " + up
			} else {
				msg = "Online"
			}
			color = "brightgreen"
		}
	case "workers", "bots":
		label = "Cluster Workers"
		switch {
		case st.Summary.HealthyBots == 0:
			msg = "0 Bots Ready"
			color = "red"
		case st.Summary.TotalBots > st.Summary.HealthyBots:
			msg = fmt.Sprintf("%d/%d Bots Ready", st.Summary.HealthyBots, st.Summary.TotalBots)
			color = "yellow"
		default:
			msg = fmt.Sprintf("%d Bots Online", st.Summary.HealthyBots)
			color = "blue"
		}
	case "tier1":
		label, msg, color = summarizeTierBadge(st.Nodes, state.NodeTierStreamApp, "Tier-1 App Nodes", false)
	case "tier2":
		label, msg, color = summarizeTierBadge(st.Nodes, state.NodeTierHybrid, "Tier-2 Hybrid Nodes", false)
	case "tier3":
		label, msg, color = summarizeTierBadge(st.Nodes, state.NodeTierStandby, "Tier-3 Cold Standby", true)
	default:
		label = "Running Nodes"
		total := max(1, st.Summary.Total)
		msg = fmt.Sprintf("%d/%d Online", st.Summary.Online, total)
		if st.Summary.Standby > 0 {
			msg += fmt.Sprintf(" • %d Standby", st.Summary.Standby)
		}
		if st.Summary.Offline > 0 {
			msg += fmt.Sprintf(" • %d Offline", st.Summary.Offline)
		}
		switch {
		case st.Summary.Online == 0:
			color = "red"
		case st.Summary.Offline > 0:
			color = "yellow"
		case st.MainServer.MaintenanceMode:
			color = "orange"
		default:
			color = "brightgreen"
		}
	}

	return map[string]any{
		"schemaVersion": 1,
		"label":         label,
		"message":       msg,
		"color":         color,
		"cacheSeconds":  60,
	}
}

func summarizeTierBadge(nodes []web.PublicNodeSummary, tier, label string, standbyMode bool) (string, string, string) {
	total, online, standby, offline, botsReady := 0, 0, 0, 0, 0
	for _, n := range nodes {
		if n.Tier != tier {
			continue
		}
		total++
		botsReady += n.BotsReady
		switch n.Status {
		case "online":
			online++
		case "standby":
			standby++
		default:
			offline++
		}
	}
	if total == 0 {
		return label, "Not Configured", "lightgrey"
	}
	if standbyMode {
		switch {
		case online > 0:
			return label, fmt.Sprintf("%d Active • %d Standby (%d Bots)", online, standby, botsReady), "orange"
		case standby > 0:
			return label, fmt.Sprintf("%d/%d Warm Standby", standby, total), "blue"
		default:
			return label, fmt.Sprintf("%d/%d Offline", offline, total), "red"
		}
	}
	msg := fmt.Sprintf("%d/%d Online (%d Bots)", online, total, botsReady)
	color := "brightgreen"
	if online == 0 {
		color = "red"
	} else if offline > 0 {
		color = "yellow"
	}
	return label, msg, color
}

func (s *Server) handlePublicUpdates(w http.ResponseWriter, r *http.Request) {
	stats, items, clusterStatus := s.gatherPublicSnapshot(r.Context(), r)
	if items == nil {
		items = []web.PublicIndexItem{}
	}
	w.Header().Set("Cache-Control", "public, max-age=15")
	writeJSON(w, http.StatusOK, map[string]any{
		"movies":         stats.Movies,
		"series":         stats.Series,
		"total_titles":   stats.TotalTitles,
		"indexed_files":  stats.IndexedFiles,
		"healthy_bots":   clusterStatus.Summary.HealthyBots,
		"cluster_nodes":  clusterStatus.Summary.Online,
		"cluster_status": clusterStatus,
		"updates":        items,
	})
}

func formatIntWithCommas(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var out []byte
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, byte(c))
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// AttachHeartbeatNotifier registers a callback notified when active stream counts shift.
func (s *Server) AttachHeartbeatNotifier(fn func()) {
	s.hbNotifyFn = fn
}

func (s *Server) notifyHeartbeat() {
	if s.hbNotifyFn != nil {
		s.hbNotifyFn()
	}
}

func (s *Server) collectTransferTelemetry() stream.TransferTelemetry {
	if tp, ok := s.streamer.(TelemetryProvider); ok {
		return tp.TransferTelemetry()
	}
	if tp, ok := s.cacheCtrl.(TelemetryProvider); ok {
		return tp.TransferTelemetry()
	}
	return stream.TransferTelemetry{}
}

func (s *Server) collectBotHealthSummary() (total, ready, cooldown int) {
	if s.adminPool == nil {
		return 0, 0, 0
	}
	if summary, ok := s.adminPool.(interface{ BotHealthSummary() (int, int, int) }); ok {
		return summary.BotHealthSummary()
	}
	snaps := s.adminPool.Snapshots()
	total = len(snaps)
	for _, snap := range snaps {
		if snap.Healthy {
			ready++
		} else {
			cooldown++
		}
	}
	return total, ready, cooldown
}

// BuildHeartbeatPayload builds the rich node telemetry snapshot used by both /healthz and push heartbeats.
func (s *Server) BuildHeartbeatPayload() state.HeartbeatPayload {
	buildInfo := version.Current()
	mode := "full"
	if s.cfg.IsWorkerMode() {
		mode = "worker"
	}
	nodeRole := mode
	if s.cfg.IsStreamAppOnly() {
		nodeRole = state.NodeTierStreamApp
	}
	botTotal, botReady, botCooldown := s.collectBotHealthSummary()
	rssMB, memLimitMB := state.ReadProcessMemoryMB()
	tt := s.collectTransferTelemetry()
	maxInflight := int64(botReady * 4)
	if maxInflight <= 0 && botTotal > 0 {
		maxInflight = int64(botTotal * 4)
	}
	var leasedIDs []string
	if dynPool := s.dynamicBotPool(); dynPool != nil {
		leasedIDs = dynPool.ManagedBotIDs()
	}

	ready := s.isReady()
	standby := s.isStandbyWorker(ready)
	sys := state.CollectSystemMetrics()
	diskPath := s.cfg.DataDir
	if diskPath == "" {
		diskPath = "/"
	}
	diskTot, diskFree, diskUsedPct, _ := diskSpaceStats(diskPath)
	_, cacheCapMB, _, _, cacheBytes, _, _, cacheHitPct, subCacheHitPct := s.collectCacheMetrics()
	lu := s.sessions.Snapshot(60)
	tlsDays := s.cachedTLSDaysLeft()

	return state.HeartbeatPayload{
		URL:                  strings.TrimRight(s.cfg.GetBaseURL(), "/"),
		NodeID:               s.cfg.NodeKey(),
		Ready:                ready,
		Standby:              standby,
		Mode:                 mode,
		NodeRole:             nodeRole,
		Version:              buildInfo.Version,
		Commit:               buildInfo.Commit,
		VersionLabel:         buildInfo.Label,
		BuildTime:            buildInfo.BuildTime,
		BotWorkers:           botReady,
		BotTotal:             botTotal,
		BotReady:             botReady,
		BotCooldown:          botCooldown,
		AnchorBots:           s.cfg.GetEffectiveMinAnchorBots(),
		LeasedBotIDs:         leasedIDs,
		ActiveStreams:        s.activeStreams.Load(),
		ActiveInline:         s.activeInline.Load(),
		ActiveAppStreams:     s.activeAppStreams.Load(),
		ActiveWatchStreams:   s.activeWatchStreams.Load(),
		ActiveDownloads:      s.activeDownloads.Load(),
		MaxConcurrentStreams: s.cfg.GetMaxConcurrentStreams(),
		InflightChunks:       tt.InflightChunks,
		MaxInflight:          maxInflight,
		EWMAChunkBPS:         tt.EWMAChunkBPS,
		EWMATTFBMS:           tt.EWMATTFBMS,
		FloodWaits1m:         tt.FloodWaits1m,
		ErrorRate1m:          tt.ErrorRate1m,
		RSSMB:                rssMB,
		MemLimitMB:           memLimitMB,
		ProcUptimeSec:        int64(time.Since(s.startedAt).Seconds()),
		DiskTotalBytes:       diskTot,
		DiskFreeBytes:        diskFree,
		DiskUsedPct:          diskUsedPct,
		CacheHitPct:          cacheHitPct,
		SubcacheHitPct:       subCacheHitPct,
		CacheBytes:           cacheBytes,
		CacheCapMB:           cacheCapMB,
		BytesServed:          s.bytesServed.Load(),
		TotalRequests:        s.totalRequests.Load(),
		PartyActiveRooms:     s.party.activeCount(),
		TLSDaysLeft:          tlsDays,
		Sys:                  &sys,
		LiveUsers:            &lu,
	}
}

func (s *Server) handleClusterHeartbeat(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsWorkerMode() {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid heartbeat body"})
		return
	}
	tsStr := strings.TrimSpace(r.Header.Get("X-Aurora-TS"))
	ts, tsErr := strconv.ParseInt(tsStr, 10, 64)
	sig := strings.TrimSpace(r.Header.Get("X-Aurora-Sig"))
	if tsErr != nil || !s.signer.VerifyClusterPayload(ts, body, sig, 60*time.Second) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "invalid cluster signature"})
		return
	}
	var hb state.HeartbeatPayload
	if err := json.Unmarshal(body, &hb); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "malformed heartbeat json"})
		return
	}
	accepted := s.nodes != nil && s.nodes.ApplyHeartbeat(hb)
	if accepted && s.botCtrl != nil {
		s.botCtrl.NotifyHeartbeat(hb)
	}
	writeJSON(w, http.StatusOK, map[string]any{"accepted": accepted})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	hb := s.BuildHeartbeatPayload()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Aurora-Version", hb.VersionLabel)
	statusText := "ok"
	if !hb.Ready {
		if hb.Standby || s.isStandbyWorker(hb.Ready) {
			statusText = "standby"
			w.WriteHeader(http.StatusOK)
		} else {
			statusText = "starting"
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	} else {
		w.WriteHeader(http.StatusOK)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":                 statusText,
		"standby":                hb.Standby || statusText == "standby",
		"ready":                  hb.Ready,
		"mode":                   hb.Mode,
		"node_id":                hb.NodeID,
		"node_role":              hb.NodeRole,
		"version":                hb.Version,
		"commit":                 hb.Commit,
		"version_label":          hb.VersionLabel,
		"build_time":             hb.BuildTime,
		"bot_workers":            hb.BotWorkers,
		"bot_total":              hb.BotTotal,
		"bot_ready":              hb.BotReady,
		"bot_cooldown":           hb.BotCooldown,
		"anchor_bots":            hb.AnchorBots,
		"leased_bot_ids":         hb.LeasedBotIDs,
		"active_streams":         hb.ActiveStreams,
		"active_inline":          hb.ActiveInline,
		"active_app_streams":     hb.ActiveAppStreams,
		"active_watch_streams":   hb.ActiveWatchStreams,
		"active_downloads":       hb.ActiveDownloads,
		"max_concurrent_streams": hb.MaxConcurrentStreams,
		"inflight_chunks":        hb.InflightChunks,
		"max_inflight":           hb.MaxInflight,
		"ewma_chunk_bps":         hb.EWMAChunkBPS,
		"ewma_ttfb_ms":           hb.EWMATTFBMS,
		"flood_waits_1m":         hb.FloodWaits1m,
		"error_rate_1m":          hb.ErrorRate1m,
		"rss_mb":                 hb.RSSMB,
		"mem_limit_mb":           hb.MemLimitMB,
		"uptime_sec":             int64(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) isReady() bool {
	if s.readyFn == nil {
		return true
	}
	return s.readyFn()
}

func (s *Server) resolveTokenMeta(ctx context.Context, token, expiredMsg, invalidMsg string) (*tginternal.FileMeta, int, string) {
	channelID, msgID, err := s.signer.VerifyWithChannel(token)
	if err != nil {
		if errors.Is(err, tgcrypto.ErrExpiredToken) {
			return nil, http.StatusGone, expiredMsg
		}
		return nil, http.StatusForbidden, invalidMsg
	}

	var meta *tginternal.FileMeta
	if chLookup, ok := s.metaLookup.(ChannelMetaLookup); ok && channelID > 0 {
		meta, err = chLookup.GetInChannel(ctx, channelID, msgID)
	} else {
		meta, err = s.metaLookup.Get(ctx, msgID)
	}
	if err != nil {
		if errors.Is(err, tginternal.ErrMessageNotFound) || errors.Is(err, tginternal.ErrUnsupportedMedia) {
			return nil, http.StatusNotFound, "File not found or deleted."
		}
		if errors.Is(err, context.Canceled) {
			return nil, 0, ""
		}
		s.log.Warn("Metadata lookup failed", zap.Int64("channel_id", channelID), zap.Int("msg_id", msgID), zap.Error(err))
		return nil, http.StatusBadGateway, "Failed to retrieve file metadata."
	}
	return meta, 0, ""
}

func (s *Server) handleDownload(disposition string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isPreviewCrawler(r.UserAgent()) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if s.cfg.IsStreamAppOnly() {
			if disposition == "attachment" {
				s.writeClientOrHumorError(w, r, "Direct downloads are disabled on this AuroraPlay stream node.", http.StatusForbidden, web.HumorNodeBlocked)
				return
			}
			if !isAuroraPlayRequest(r) {
				s.writeClientOrHumorError(w, r, "AuroraPlay app User-Agent is required on this stream node.", http.StatusForbidden, web.HumorNodeBlocked)
				return
			}
		}
		s.totalRequests.Add(1)

		token := r.PathValue("token")
		_, msgID, vErr := s.signer.VerifyWithChannel(token)
		if vErr != nil {
			if errors.Is(vErr, tgcrypto.ErrExpiredToken) {
				s.writeClientOrHumorError(w, r, "Download link has expired.", http.StatusGone, web.HumorNodeBlocked)
				return
			}
			s.writeClientOrHumorError(w, r, "Invalid download link.", http.StatusForbidden, web.HumorNodeBlocked)
			return
		}

		isAppStream := disposition == "inline" && isAuroraPlayRequest(r)
		if s.nodes != nil {
			if isAppStream {
				t1, t2 := s.nodes.AppStreamMirrorTiers(s.cfg.GetStreamOverflowPct())
				if len(t1) > 0 {
					w.Header().Set("X-Aurora-Tier1-Mirrors", strings.Join(t1, ","))
				}
				if len(t2) > 0 {
					w.Header().Set("X-Aurora-Overflow-Mirrors", strings.Join(t2, ","))
				}
				combined := make([]string, 0, len(t1)+len(t2))
				combined = append(combined, t1...)
				combined = append(combined, t2...)
				if len(combined) > 0 {
					w.Header().Set("X-Aurora-Mirrors", strings.Join(combined, ","))
				}
			} else if disposition == "inline" {
				if mirrors := s.nodes.HealthyWatchMirrors(); len(mirrors) > 0 {
					w.Header().Set("X-Aurora-Mirrors", strings.Join(mirrors, ","))
				}
			} else if mirrors := s.nodes.HealthyDownloadMirrors(); len(mirrors) > 0 {
				w.Header().Set("X-Aurora-Mirrors", strings.Join(mirrors, ","))
			}
		}

		// Fast pre-redirect check: avoid burning primary bot Telegram RPC quota before 307 offload,
		// while keeping small inline container/seek probes (<= 512 KiB) local for ~0.3s startup.
		if s.shouldPreRedirect(r, disposition) {
			if s.maybeRedirectWorkerWithClass(w, r, msgID, true, disposition == "attachment", disposition, isAppStream) {
				return
			}
		}

		meta, status, errMsg := s.resolveTokenMeta(r.Context(), token, "Download link has expired.", "Invalid download link.")
		if status != 0 {
			s.writeClientOrHumorError(w, r, errMsg, status, web.HumorNodeBlocked)
			return
		}
		if meta == nil {
			return
		}

		if !s.isFastInlineProbe(disposition, r.Header.Get("Range")) && s.maybeRedirectWorkerWithClass(w, r, meta.MsgID, true, true, disposition, isAppStream) {
			return
		}

		etag := meta.ETag
		if etag == "" {
			etag = fmt.Sprintf(`"tg-%d-%d"`, meta.MsgID, meta.Size)
		}

		h := w.Header()
		h.Set("Accept-Ranges", "bytes")
		h.Set("Content-Type", meta.MimeType)
		h.Set("Content-Disposition", tgcrypto.ContentDisposition(disposition, meta.FileName))
		h.Set("ETag", etag)
		h.Set("Last-Modified", meta.ModTime.UTC().Format(http.TimeFormat))
		h.Set("Cache-Control", "private, no-transform, max-age=3600")
		h.Set("X-Content-Type-Options", "nosniff")

		if MatchesIfNoneMatch(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}

		rangeHdr := r.Header.Get("Range")
		if rangeHdr != "" && !CheckIfRange(r.Header.Get("If-Range"), etag, meta.ModTime) {
			rangeHdr = ""
		}

		br, hasRange, err := ParseRange(rangeHdr, meta.Size)
		if err != nil {
			h.Set("Content-Range", fmt.Sprintf("bytes */%d", meta.Size))
			http.Error(w, "Requested range not satisfiable.", http.StatusRequestedRangeNotSatisfiable)
			return
		}

		length := br.Length()
		h.Set("Content-Length", strconv.FormatInt(length, 10))
		if hasRange {
			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", br.Start, br.End, meta.Size))
		}

		if r.Method == http.MethodHead {
			if hasRange {
				w.WriteHeader(http.StatusPartialContent)
			} else {
				w.WriteHeader(http.StatusOK)
			}
			return
		}

		if meta.Size == 0 {
			w.WriteHeader(http.StatusOK)
			return
		}

		clientIP := extractClientIP(r)
		trafficClass := state.TrafficClassWatch
		if disposition == "attachment" {
			trafficClass = state.TrafficClassDownload
		} else if isAppStream {
			trafficClass = state.TrafficClassApp
		}
		releaseSlot, ok := s.acquireStreamSlot(clientIP, trafficClass)
		if !ok {
			h.Set("Retry-After", "5")
			http.Error(w, "Too many concurrent streams. Reduce connection threads or retry shortly.", http.StatusTooManyRequests)
			return
		}
		defer releaseSlot()
		viewerName := ""
		if u := strings.TrimSpace(r.URL.Query().Get("u")); u != "" {
			viewerName = u
		} else if tok := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "); tok != "" && s.signer != nil {
			if sub, err := s.signer.VerifyAppSession(tok); err == nil {
				viewerName = strings.TrimPrefix(strings.TrimPrefix(sub, "user:"), "app:")
			}
		}
		releaseSess := s.sessions.Acquire(viewerName, clientIP, trafficClass, meta.FileName, s.cfg.NodeKey(), summarizeClientUA(r.UserAgent()))
		var writtenBytes int64
		defer func() { releaseSess(writtenBytes) }()

		if hasRange {
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.WriteHeader(http.StatusOK)
		}

		if s.state != nil && br.Start == 0 {
			s.state.IncrementDownload(meta.MsgID)
		}

		written, streamErr := s.streamer.StreamRange(r.Context(), w, meta, br.Start, br.End)
		writtenBytes = written
		s.bytesServed.Add(written)
		if s.state != nil && written > 0 {
			s.state.RecordBytesStreamed(meta.MsgID, written)
		}
		if streamErr != nil && !errors.Is(streamErr, context.Canceled) {
			s.log.Warn("Stream ended with error",
				zap.Int64("channel_id", meta.ChannelID),
				zap.Int("msg_id", meta.MsgID),
				zap.Int64("start", br.Start),
				zap.Int64("end", br.End),
				zap.Int64("written", written),
				zap.Error(streamErr),
			)
		}
	}
}

func (s *Server) acquireStreamSlot(clientIP, trafficClass string) (func(), bool) {
	maxConcurrent := s.cfg.GetMaxConcurrentStreams()
	maxPerIP := s.cfg.GetMaxStreamsPerIP()

	s.ipMu.Lock()
	if int(s.activeStreams.Load()) >= maxConcurrent {
		s.ipMu.Unlock()
		return nil, false
	}
	if s.ipStreams[clientIP] >= maxPerIP {
		s.ipMu.Unlock()
		return nil, false
	}

	s.activeStreams.Add(1)
	switch trafficClass {
	case state.TrafficClassDownload:
		s.activeDownloads.Add(1)
	case state.TrafficClassApp:
		s.activeInline.Add(1)
		s.activeAppStreams.Add(1)
	default:
		s.activeInline.Add(1)
		s.activeWatchStreams.Add(1)
	}
	s.ipStreams[clientIP]++
	s.ipMu.Unlock()
	s.notifyHeartbeat()

	return func() {
		s.activeStreams.Add(-1)
		switch trafficClass {
		case state.TrafficClassDownload:
			s.activeDownloads.Add(-1)
		case state.TrafficClassApp:
			s.activeInline.Add(-1)
			s.activeAppStreams.Add(-1)
		default:
			s.activeInline.Add(-1)
			s.activeWatchStreams.Add(-1)
		}
		s.ipMu.Lock()
		if cur := s.ipStreams[clientIP]; cur <= 1 {
			delete(s.ipStreams, clientIP)
		} else {
			s.ipStreams[clientIP] = cur - 1
		}
		s.ipMu.Unlock()
		s.notifyHeartbeat()
	}, true
}

func extractClientIP(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if idx := strings.IndexByte(xff, ','); idx > 0 {
			return strings.TrimSpace(xff[:idx])
		}
		return xff
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func (s *Server) isFastInlineProbe(disposition, rangeHdr string) bool {
	if disposition != "inline" || s.cfg.IsMaintenanceMode() || s.activeStreams.Load() >= 10 {
		return false
	}
	trimmed := strings.TrimSpace(rangeHdr)
	if !strings.HasPrefix(trimmed, "bytes=") {
		return false
	}
	spec := strings.TrimPrefix(trimmed, "bytes=")
	dash := strings.IndexByte(spec, '-')
	if dash <= 0 || dash >= len(spec)-1 {
		return false
	}
	start, err1 := strconv.ParseInt(strings.TrimSpace(spec[:dash]), 10, 64)
	end, err2 := strconv.ParseInt(strings.TrimSpace(spec[dash+1:]), 10, 64)
	if err1 != nil || err2 != nil || start < 0 || end < start {
		return false
	}
	return (end - start + 1) <= 524288 // Serve <= 512 KiB probes (EBML/moov/Cues/subtitles) locally (~0.3s)
}

func (s *Server) shouldPreRedirect(r *http.Request, disposition string) bool {
	if s.cfg.IsWorkerMode() || s.nodes == nil || r.Method != http.MethodGet {
		return false
	}
	if r.URL.Query().Get("local") == "1" || isPreviewCrawler(r.UserAgent()) {
		return false
	}
	if s.isFastInlineProbe(disposition, r.Header.Get("Range")) {
		return false
	}
	if s.cfg.GetWorkerIncludeSelf() && strings.TrimSpace(r.Header.Get("Range")) == "" {
		return false
	}
	return true
}

func isOpenEndedRange(rangeHdr string) bool {
	trimmed := strings.TrimSpace(rangeHdr)
	if trimmed == "" {
		return true
	}
	if !strings.HasPrefix(trimmed, "bytes=") {
		return false
	}
	spec := strings.TrimPrefix(trimmed, "bytes=")
	dash := strings.IndexByte(spec, '-')
	if dash < 0 {
		return false
	}
	return strings.TrimSpace(spec[dash+1:]) == ""
}

func (s *Server) maybeRedirectWorkerDirect(w http.ResponseWriter, r *http.Request, allowSplit, strictNoWorkers503, isAppStream bool) bool {
	return s.maybeRedirectWorkerWithClass(w, r, 0, allowSplit, strictNoWorkers503, "attachment", isAppStream)
}

func (s *Server) maybeRedirectWorkerWithClass(w http.ResponseWriter, r *http.Request, msgID int, allowSplit, strictNoWorkers503 bool, disposition string, isAppStream bool) bool {
	if s.cfg.IsWorkerMode() || s.nodes == nil {
		return false
	}
	if r.URL.Query().Get("local") == "1" || isPreviewCrawler(r.UserAgent()) {
		return false
	}
	mode := s.cfg.GetWorkerRoutingMode()
	includeSelf := s.cfg.GetWorkerIncludeSelf()
	if mode == "split" && (!allowSplit || r.Method != http.MethodGet || (includeSelf && strings.TrimSpace(r.Header.Get("Range")) == "")) {
		return false
	}
	var target string
	var ok bool
	if isAppStream {
		target, ok = s.nodes.PickAppStreamTarget(mode, includeSelf, s.activeStreams.Load(), s.cfg.GetStreamOverflowPct())
	} else if disposition == "inline" {
		if msgID > 0 && isOpenEndedRange(r.Header.Get("Range")) {
			affinityKey := extractClientIP(r) + "|" + strconv.Itoa(msgID)
			target, ok = s.nodes.PickAffinityTarget(mode, state.TrafficClassWatch, affinityKey, includeSelf, s.activeStreams.Load())
		} else {
			target, ok = s.nodes.PickTier2TargetForClass(mode, state.TrafficClassWatch, includeSelf, s.activeStreams.Load())
		}
	} else {
		target, ok = s.nodes.PickTier2TargetForClass(mode, state.TrafficClassDownload, includeSelf, s.activeStreams.Load())
	}
	if !ok {
		hasRemote := len(s.cfg.GetWorkerNodes()) > 0 || (isAppStream && len(s.cfg.GetStreamWorkerNodes()) > 0)
		if (mode == "redirect" || mode == "split") && strictNoWorkers503 && !includeSelf && allowSplit && r.Method == http.MethodGet && hasRemote {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Retry-After", "5")
			http.Error(w, "Remote download workers are temporarily unavailable. Please retry shortly.", http.StatusServiceUnavailable)
			return true
		}
		return false
	}
	trafficClass := state.TrafficClassDownload
	if isAppStream {
		trafficClass = state.TrafficClassApp
	} else if disposition == "inline" {
		trafficClass = state.TrafficClassWatch
	}
	s.nodes.NoteTrafficDispatch(target, trafficClass)
	dest := strings.TrimRight(target, "/") + r.URL.EscapedPath()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-TgDirl-Routed", target)
	http.Redirect(w, r, dest, http.StatusTemporaryRedirect)
	return true
}

func (s *Server) maybeRedirectWorker(w http.ResponseWriter, r *http.Request, meta *tginternal.FileMeta, allowSplit, isAppStream bool) bool {
	if s.cfg.IsWorkerMode() || s.nodes == nil || meta == nil {
		return false
	}
	if r.URL.Query().Get("local") == "1" || isPreviewCrawler(r.UserAgent()) {
		return false
	}
	return s.maybeRedirectWorkerWithClass(w, r, meta.MsgID, allowSplit, true, "attachment", isAppStream)
}

func isAuroraPlayRequest(r *http.Request) bool {
	return r != nil && strings.Contains(r.UserAgent(), "AuroraPlay/")
}

func writeNoStoreError(w http.ResponseWriter, msg string, status int) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, msg, status)
}

func wantsHTML(r *http.Request) bool {
	return r != nil && strings.Contains(r.Header.Get("Accept"), "text/html") && !isPreviewCrawler(r.UserAgent())
}

func (s *Server) buildPublicBrandingAndBot(r *http.Request) (ready bool, statusTxt, origin, botUser, tgURL string) {
	ready = s.isReady()
	statusTxt = "Cluster Online"
	if !ready {
		statusTxt = "Starting Cluster..."
	}
	if s.cfg.IsMaintenanceMode() {
		statusTxt = "Maintenance Mode"
	}
	origin = s.cfg.GetBaseURL()
	if origin == "" && r != nil && r.Host != "" {
		scheme := "https"
		if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "http"
		}
		origin = scheme + "://" + r.Host
	}
	if s.botUserFn != nil {
		botUser = strings.TrimPrefix(strings.TrimSpace(s.botUserFn()), "@")
		if botUser != "" {
			tgURL = "https://t.me/" + url.PathEscape(botUser) + "?start=app"
		}
	}
	return ready, statusTxt, origin, botUser, tgURL
}

func (s *Server) isAdminProbePath(rawPath string) bool {
	trimmed := strings.ToLower(strings.Trim(strings.TrimSpace(rawPath), "/"))
	if trimmed == "" {
		return false
	}
	adminBase := strings.ToLower(strings.Trim(s.cfg.GetAdminPath(), "/"))
	for _, p := range []string{adminBase, "admin", "ops", "wp-admin", "wp-login.php", "wp-login", "phpmyadmin", "cpanel", "panel", "dashboard", "console", "manage", "login", ".env", ".git"} {
		if p != "" && (trimmed == p || strings.HasPrefix(trimmed, p+"/")) {
			return true
		}
	}
	return false
}

func (s *Server) writeHumorPage(w http.ResponseWriter, _ *http.Request, status int, kind web.HumorKind, buildLabel string) {
	showLinks := !s.cfg.IsWorkerMode()
	pageHTML := web.RenderHumorHTML(web.HumorViewData{
		BrandName:  s.cfg.GetBrandName(),
		StatusCode: status,
		Kind:       kind,
		ShowLinks:  showLinks,
		BuildLabel: buildLabel,
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(pageHTML))
}

func (s *Server) writeClientOrHumorError(w http.ResponseWriter, r *http.Request, plainMsg string, status int, kind web.HumorKind) {
	if wantsHTML(r) {
		s.writeHumorPage(w, r, status, kind, "")
		return
	}
	writeNoStoreError(w, plainMsg, status)
}

func (s *Server) handleDecoyRoute(w http.ResponseWriter, r *http.Request) {
	if isPreviewCrawler(r.UserAgent()) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if wantsHTML(r) {
		kind := web.HumorAdminTrap
		if s.cfg.IsWorkerMode() {
			kind = web.HumorNodeBlocked
		}
		s.writeHumorPage(w, r, http.StatusNotFound, kind, "")
		return
	}
	writeNoStoreError(w, "Not found", http.StatusNotFound)
}

func isPreviewCrawler(ua string) bool {
	if ua == "" {
		return false
	}
	lower := strings.ToLower(ua)
	for _, bot := range []string{
		"telegrambot",
		"twitterbot",
		"facebookexternalhit",
		"discordbot",
		"slackbot",
		"whatsapp",
	} {
		if strings.Contains(lower, bot) {
			return true
		}
	}
	return false
}

func (s *Server) serveBrandAsset(w http.ResponseWriter, r *http.Request, name string) {
	data, ctype, ok := web.BrandIconAsset(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	s.serveBrandAsset(w, r, "auroraplay.ico")
}

func (s *Server) handleBrandIcon(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	s.serveBrandAsset(w, r, name)
}
