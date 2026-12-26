package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/log/logzap"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"
	"rsc.io/qr"

	"tg-dirl/internal/config"
	"tg-dirl/internal/server"
	"tg-dirl/internal/stream"
	tginternal "tg-dirl/internal/tg"
)

type sidecarServer struct {
	token      string
	sessionDir string
	log        *zap.Logger
	autoSetup  *autoSetupManager
	drive      *driveService
	daemonMode bool
	shutdownFn func()

	mu         sync.RWMutex
	apiID      int
	apiHash    string
	channelID  int64
	botTokens  []string
	pool       *tginternal.Pool
	resolver   *tginternal.MediaResolver
	streamer   *stream.Streamer
	poolCancel context.CancelFunc
	lastErr    string
}

func newSidecarServer(token, sessionDir string, log *zap.Logger) *sidecarServer {
	if log == nil {
		log = zap.NewNop()
	}
	return &sidecarServer{
		token:      token,
		sessionDir: sessionDir,
		log:        log.Named("sidecar"),
		autoSetup:  newAutoSetupManager(log),
		drive:      newDriveService(sessionDir, log),
	}
}

func (s *sidecarServer) close() {
	if s.autoSetup != nil {
		s.autoSetup.cancelActive()
	}
	if s.drive != nil {
		s.drive.close()
	}
	s.mu.Lock()
	cancel := s.poolCancel
	s.poolCancel = nil
	s.pool = nil
	s.resolver = nil
	s.streamer = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *sidecarServer) authorized(r *http.Request) bool {
	hdr := strings.TrimSpace(r.Header.Get("X-Sidecar-Token"))
	if hdr == "" {
		hdr = strings.TrimSpace(r.URL.Query().Get("tok"))
	}
	if len(hdr) != len(s.token) || len(s.token) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hdr), []byte(s.token)) == 1
}

func writeJSONResp(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *sidecarServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/control/health", s.wrapAuth(s.handleHealth))
	mux.HandleFunc("POST /v1/control/shutdown", s.wrapAuth(s.handleShutdown))
	mux.HandleFunc("POST /v1/control/configure", s.wrapAuth(s.handleConfigure))
	mux.HandleFunc("POST /v1/control/verify-channel", s.wrapAuth(s.handleVerifyChannel))
	mux.HandleFunc("GET /v1/control/index", s.wrapAuth(s.handleGetIndex))
	mux.HandleFunc("POST /v1/control/index", s.wrapAuth(s.handleSaveIndex))
	mux.HandleFunc("POST /v1/control/qr", s.wrapAuth(s.handleQrEncode))
	mux.HandleFunc("POST /v1/control/auth/start", s.wrapAuth(s.handleAuthStart))
	mux.HandleFunc("GET /v1/control/auth/status", s.wrapAuth(s.handleAuthStatus))
	mux.HandleFunc("POST /v1/control/auth/confirm", s.wrapAuth(s.handleAuthConfirm))
	mux.HandleFunc("POST /v1/control/auth/code", s.wrapAuth(s.handleAuthCode))
	mux.HandleFunc("POST /v1/control/auth/password", s.wrapAuth(s.handleAuthPassword))
	mux.HandleFunc("POST /v1/control/auth/claim", s.wrapAuth(s.handleAuthClaim))
	mux.HandleFunc("POST /v1/control/auth/cancel", s.wrapAuth(s.handleAuthCancel))
	mux.HandleFunc("POST /v1/control/auth/logout", s.wrapAuth(s.handleAuthLogout))
	mux.HandleFunc("GET /stream/{msgID}", s.wrapAuth(s.handleStream))
	mux.HandleFunc("HEAD /stream/{msgID}", s.wrapAuth(s.handleStream))
	s.mountDriveRoutes(mux)
	return mux
}

func (s *sidecarServer) wrapAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeJSONResp(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized sidecar token"})
			return
		}
		next(w, r)
	}
}

func (s *sidecarServer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	pool := s.pool
	chID := s.channelID
	lastErr := s.lastErr
	s.mu.RUnlock()

	var bots []map[string]any
	ready := false
	if pool != nil {
		ready = pool.Ready()
		for _, ws := range pool.Snapshots() {
			bots = append(bots, map[string]any{
				"id":             ws.ID,
				"kind":           ws.Kind,
				"healthy":        ws.Healthy,
				"active_streams": ws.ActiveStreams,
				"cooldown_sec":   ws.CooldownSec,
			})
		}
	}
	if bots == nil {
		bots = []map[string]any{}
	}
	writeJSONResp(w, http.StatusOK, map[string]any{
		"ok":          true,
		"ready":       ready,
		"channel_id":  chID,
		"bots":        bots,
		"last_error":  lastErr,
		"version":     sidecarVersion,
		"daemon_mode": s.daemonMode,
	})
}

func (s *sidecarServer) handleShutdown(w http.ResponseWriter, _ *http.Request) {
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "shutting_down": true})
	if s.shutdownFn != nil {
		go func() {
			time.Sleep(100 * time.Millisecond)
			s.shutdownFn()
		}()
	}
}

func (s *sidecarServer) handleConfigure(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIID     int      `json:"api_id"`
		APIHash   string   `json:"api_hash"`
		ChannelID int64    `json:"channel_id"`
		BotTokens []string `json:"bot_tokens"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	tokens := cleanTokens(req.BotTokens)
	if req.APIID <= 0 || strings.TrimSpace(req.APIHash) == "" || req.ChannelID <= 0 || len(tokens) == 0 {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "api_id, api_hash, channel_id, and at least one bot token are required"})
		return
	}

	s.close()

	sessDir := s.sessionDir
	if sessDir != "" {
		_ = os.MkdirAll(sessDir, 0o700)
	}
	cfg := &config.Config{
		BotMode:                    "worker", // Strictly NoUpdates: true — paired devices never open duplicate update loops
		APIID:                      req.APIID,
		APIHash:                    strings.TrimSpace(req.APIHash),
		BotToken:                   tokens[0],
		MultiTokens:                tokens[1:],
		LogChannel:                 strconv.FormatInt(req.ChannelID, 10),
		SessionDir:                 sessDir,
		TGFilePoolSize:             4,
		StreamPrefetchChunks:       3,
		StreamStripeBots:           0,
		MaxInflightChunksPerWorker: 12,
		ChunkCacheMB:               24,
	}

	disp := tg.NewUpdateDispatcher()
	pool := tginternal.NewPool(cfg, s.log, disp)
	resolver := tginternal.NewMediaResolver(pool)
	fetcher := stream.NewTelegramFetcher(pool, resolver)
	streamer := stream.NewStreamer(cfg, s.log, fetcher)

	poolCtx, cancel := context.WithCancel(context.Background())
	startErrCh := make(chan error, 1)
	go func() {
		startErrCh <- pool.Start(poolCtx)
	}()
	var err error
	select {
	case err = <-startErrCh:
	case <-time.After(25 * time.Second):
		cancel()
		err = errors.New("telegram worker pool startup timed out")
	}
	if err != nil {
		cancel()
		s.mu.Lock()
		s.lastErr = err.Error()
		s.mu.Unlock()
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	s.mu.Lock()
	s.apiID = req.APIID
	s.apiHash = strings.TrimSpace(req.APIHash)
	s.channelID = req.ChannelID
	s.botTokens = tokens
	s.pool = pool
	s.resolver = resolver
	s.streamer = streamer
	s.poolCancel = cancel
	s.lastErr = ""
	s.mu.Unlock()

	s.handleHealth(w, r)
}

func (s *sidecarServer) handleVerifyChannel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIID     int      `json:"api_id"`
		APIHash   string   `json:"api_hash"`
		ChannelID int64    `json:"channel_id"`
		BotTokens []string `json:"bot_tokens"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	tokens := cleanTokens(req.BotTokens)
	if req.APIID <= 0 || strings.TrimSpace(req.APIHash) == "" || len(tokens) == 0 {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "api_id, api_hash, and at least one bot token are required"})
		return
	}

	type botCheck struct {
		Index    int    `json:"index"`
		Username string `json:"username"`
		OK       bool   `json:"ok"`
		CanPost  bool   `json:"can_post"`
		Error    string `json:"error,omitempty"`
	}
	results := make([]botCheck, len(tokens))
	allOK := true

	for i, tok := range tokens {
		res := botCheck{Index: i}
		vCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		var store telegram.SessionStorage
		if s.sessionDir != "" {
			_ = os.MkdirAll(s.sessionDir, 0o700)
			store = &session.FileStorage{Path: filepath.Join(s.sessionDir, fmt.Sprintf("verify_%d.session", i))}
		}
		client := telegram.NewClient(req.APIID, strings.TrimSpace(req.APIHash), telegram.Options{
			Logger:         logzap.New(s.log.Named("verify")),
			SessionStorage: store,
		})
		runErr := client.Run(vCtx, func(runCtx context.Context) error {
			status, err := client.Auth().Status(runCtx)
			if err != nil {
				return err
			}
			if !status.Authorized {
				if _, err := client.Auth().Bot(runCtx, tok); err != nil {
					return err
				}
			}
			self, err := client.Self(runCtx)
			if err != nil {
				return err
			}
			res.Username = self.Username
			if req.ChannelID > 0 {
				ch := &tg.InputChannel{ChannelID: req.ChannelID}
				chats, cErr := client.API().ChannelsGetChannels(runCtx, []tg.InputChannelClass{ch})
				if cErr != nil {
					return fmt.Errorf("bot cannot access channel %d — add @%s as Admin", req.ChannelID, self.Username)
				}
				for _, c := range chats.GetChats() {
					if full, ok := c.(*tg.Channel); ok && full.ID == req.ChannelID {
						if full.Creator {
							res.CanPost = true
						} else if rights, hasR := full.GetAdminRights(); hasR {
							res.CanPost = rights.PostMessages
						}
					}
				}
			}
			res.OK = true
			return nil
		})
		cancel()
		if runErr != nil {
			res.OK = false
			res.Error = runErr.Error()
			allOK = false
		}
		results[i] = res
	}

	writeJSONResp(w, http.StatusOK, map[string]any{"ok": allOK, "results": results})
}

func (s *sidecarServer) handleStream(w http.ResponseWriter, r *http.Request) {
	msgID, err := strconv.Atoi(strings.TrimSpace(r.PathValue("msgID")))
	if err != nil || msgID <= 0 {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid msg_id"})
		return
	}

	s.mu.RLock()
	resolver := s.resolver
	streamer := s.streamer
	chID := s.channelID
	s.mu.RUnlock()

	if resolver == nil || streamer == nil || chID <= 0 {
		writeJSONResp(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "sidecar not configured"})
		return
	}

	meta, err := resolver.GetInChannel(r.Context(), 0, msgID)
	if err != nil || meta == nil {
		if errors.Is(err, tginternal.ErrMessageNotFound) {
			writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": "message not found in personal channel"})
			return
		}
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": fmt.Sprintf("meta lookup failed: %v", err)})
		return
	}

	contentType := meta.MimeType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", contentType)
	if meta.ETag != "" {
		w.Header().Set("ETag", meta.ETag)
	}
	if !meta.ModTime.IsZero() {
		w.Header().Set("Last-Modified", meta.ModTime.UTC().Format(http.TimeFormat))
	}

	br, hasRange, rErr := server.ParseRange(r.Header.Get("Range"), meta.Size)
	if rErr != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", meta.Size))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if hasRange && !server.CheckIfRange(r.Header.Get("If-Range"), meta.ETag, meta.ModTime) {
		hasRange = false
		br = server.ByteRange{Start: 0, End: meta.Size - 1}
	}

	w.Header().Set("Content-Length", strconv.FormatInt(br.Length(), 10))
	if hasRange {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", br.Start, br.End, meta.Size))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}

	if r.Method == http.MethodHead || br.Length() == 0 {
		return
	}

	if _, sErr := streamer.StreamRange(r.Context(), w, meta, br.Start, br.End); sErr != nil {
		s.log.Debug("personal stream ended early", zap.Int("msg_id", msgID), zap.Error(sErr))
	}
}

func (s *sidecarServer) handleQrEncode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "text required"})
		return
	}
	code, err := qr.Encode(req.Text, qr.M)
	if err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	rows := make([]string, code.Size)
	for y := 0; y < code.Size; y++ {
		var sb strings.Builder
		sb.Grow(code.Size)
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				sb.WriteByte('1')
			} else {
				sb.WriteByte('0')
			}
		}
		rows[y] = sb.String()
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "size": code.Size, "rows": rows})
}

func cleanTokens(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		t := strings.TrimSpace(raw)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
