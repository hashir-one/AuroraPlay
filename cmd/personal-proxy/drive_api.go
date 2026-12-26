package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/tg"
	"go.uber.org/zap"

	"tg-dirl/internal/config"
	"tg-dirl/internal/server"
	"tg-dirl/internal/stream"
	tginternal "tg-dirl/internal/tg"
)

type driveService struct {
	log   *zap.Logger
	xfers *driveTransferManager

	mu               sync.RWMutex
	dataDir          string
	deviceID         string
	slotOffset       int
	channelID        int64
	channelTitle     string
	forbiddenMovieID int64
	pinnedMsgID      int
	e2eEnabled       bool
	masterKey        []byte // strictly RAM-only unless user opts into DPAPI auto-unlock in Phase 2
	cache            *driveLRUCache
	index            *driveIndexStore
	pool             *tginternal.Pool
	resolver         *tginternal.MediaResolver
	streamer         *stream.Streamer
	poolCancel       context.CancelFunc
	lastErr          string
	botCount         int
	avoidSlots       []int
	driveLetter      string
	exposeBranchesRO bool
	splitForSpeed    bool
	debounceSec      int
	daemonMode       bool
	syncPaused       atomic.Bool
	onNotify         func(title, msg string)
	debounce         *driveDebounceQueue
	fs               *webdavDriveFS
	listenPort       atomic.Int32
}

func newDriveService(baseSessionDir string, log *zap.Logger) *driveService {
	if log == nil {
		log = zap.NewNop()
	}
	dataDir := defaultDriveDataDir(baseSessionDir)
	devID := loadOrCreateDriveDeviceID(dataDir)
	d := &driveService{
		log:         log.Named("drive"),
		xfers:       newDriveTransferManager(log),
		dataDir:     dataDir,
		deviceID:    devID,
		cache:       newDriveLRUCache(filepath.Join(dataDir, "cache"), defaultDriveCacheCapGB),
		index:       newDriveIndexStore(filepath.Join(dataDir, "index.json")),
		driveLetter: "Z",
		debounceSec: 7,
	}
	d.debounce = newDriveDebounceQueue(filepath.Join(dataDir, "staging"), 7*time.Second, func(ctx context.Context, stgPath, remotePath, branch, note string) error {
		d.mu.RLock()
		enc := d.e2eEnabled
		d.mu.RUnlock()
		_, err := d.uploadLocalFile(ctx, stgPath, remotePath, branch, note, enc)
		return err
	})
	d.fs = newWebDAVDriveFS(d, d.debounce, func() int {
		return int(d.listenPort.Load())
	})
	return d
}

func defaultDriveDataDir(baseSessionDir string) string {
	if strings.TrimSpace(baseSessionDir) != "" {
		return filepath.Join(filepath.Dir(baseSessionDir), "drive")
	}
	if la := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); la != "" {
		return filepath.Join(la, "AuroraPlay", "drive")
	}
	return filepath.Join(os.TempDir(), "auroraplay-drive")
}

func loadOrCreateDriveDeviceID(dataDir string) string {
	if dataDir == "" {
		return "drv_" + randomHexShort(8)
	}
	p := filepath.Join(dataDir, "device_id.txt")
	if raw, err := os.ReadFile(p); err == nil {
		if id := strings.TrimSpace(string(raw)); id != "" {
			return id
		}
	}
	id := "drv_" + randomHexShort(8)
	_ = os.MkdirAll(dataDir, 0o700)
	_ = os.WriteFile(p, []byte(id), 0o600)
	return id
}

func (d *driveService) closePoolOnly() {
	d.mu.Lock()
	cancel := d.poolCancel
	d.poolCancel = nil
	d.pool = nil
	d.resolver = nil
	d.streamer = nil
	// Wipe RAM encryption key before swapping pool
	for i := range d.masterKey {
		d.masterKey[i] = 0
	}
	d.masterKey = nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (d *driveService) close() {
	if d.fs != nil {
		_ = d.fs.Unmount()
	}
	if d.debounce != nil {
		d.debounce.close()
	}
	d.closePoolOnly()
}

func (d *driveService) setDataDir(dir string, capGB int) {
	d.mu.Lock()
	d.dataDir = dir
	d.deviceID = loadOrCreateDriveDeviceID(dir)
	d.cache = newDriveLRUCache(filepath.Join(dir, "cache"), capGB)
	d.index = newDriveIndexStore(filepath.Join(dir, "index.json"))
	d.mu.Unlock()
	if d.debounce != nil {
		d.debounce.mu.Lock()
		d.debounce.stagingDir = filepath.Join(dir, "staging")
		d.debounce.mu.Unlock()
		_ = os.MkdirAll(filepath.Join(dir, "staging"), 0o700)
	}
}

func (d *driveService) validateIsolation(driveChID, forbiddenMovieChID int64) error {
	if driveChID <= 0 {
		return errors.New("drive_channel_id is required")
	}
	if forbiddenMovieChID > 0 && driveChID == forbiddenMovieChID {
		return errors.New("AuroraDrive must use a separate private channel — cannot reuse your Personal Mode movie channel")
	}
	return nil
}

func (d *driveService) statusMap() map[string]any {
	d.mu.RLock()
	pool := d.pool
	index := d.index
	cache := d.cache
	chID := d.channelID
	chTitle := d.channelTitle
	pinned := d.pinnedMsgID
	lastErr := d.lastErr
	e2e := d.e2eEnabled
	unlocked := len(d.masterKey) == driveKeyLen
	devID := d.deviceID
	slotOff := d.slotOffset
	botCnt := d.botCount
	d.mu.RUnlock()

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
	usedB, capB, blks := cache.stats()
	var rev uint64
	var drafts int
	var hasCrypto bool
	var dirty bool
	var fileCount int
	var folderCount int
	var totalBytes int64
	if index != nil {
		snap := index.snapshot()
		rev = snap.Rev
		hasCrypto = snap.Crypto != nil
		drafts = index.pendingDraftCount()
		dirty = index.isDirty()
		for _, fe := range snap.Files {
			if fe.Trashed {
				continue
			}
			fileCount++
			if cid, ok := fe.Branches[driveMainBranch]; ok {
				if c, okC := snap.Commits[cid]; okC {
					if b, okB := snap.Blobs[c.Blob]; okB {
						totalBytes += b.PlainSize
					}
				}
			}
		}
		for _, f := range snap.Folders {
			if normalizeDrivePath(f) != "/" {
				folderCount++
			}
		}
	}
	return map[string]any{
		"ok":                 true,
		"configured":         chID > 0,
		"ready":              ready,
		"channel_id":         chID,
		"channel_title":      chTitle,
		"pinned_msg_id":      pinned,
		"index_rev":          rev,
		"index_dirty":        dirty,
		"pending_drafts":     drafts,
		"file_count":         fileCount,
		"folder_count":       folderCount,
		"total_bytes":        totalBytes,
		"e2e_enabled":        e2e || hasCrypto,
		"unlocked":           (!e2e && !hasCrypto) || unlocked,
		"device_id":          devID,
		"slot_offset":        slotOff,
		"bot_count":          botCnt,
		"bots":               bots,
		"cache_used":         usedB,
		"cache_cap":          capB,
		"cache_blocks":       blks,
		"drive_letter":       d.getDriveLetter(),
		"sync_paused":        d.syncPaused.Load(),
		"daemon_mode":        d.isDaemonMode(),
		"pending_uploads":    d.debounce.pendingCount(),
		"uploading_count":    d.debounce.uploadingCount(),
		"mount":              d.fs.Status(),
		"expose_branches_ro": d.exposeBranchesRO,
		"split_for_speed":    d.splitForSpeed,
		"last_error":         lastErr,
	}
}

func (d *driveService) getDriveLetter() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return normalizeDriveLetter(d.driveLetter)
}

func (d *driveService) isDaemonMode() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.daemonMode
}

func (d *driveService) notify(title, msg string) {
	d.mu.RLock()
	cb := d.onNotify
	d.mu.RUnlock()
	if cb != nil {
		cb(title, msg)
	}
}

func (d *driveService) setNotifyCallback(cb func(title, msg string)) {
	d.mu.Lock()
	d.onNotify = cb
	d.mu.Unlock()
	if d.debounce != nil {
		d.debounce.mu.Lock()
		d.debounce.onNotify = cb
		d.debounce.mu.Unlock()
	}
}

func (d *driveService) configureFromVault(ctx context.Context, sec driveVaultSecrets) error {
	if err := d.validateIsolation(sec.DriveChannelID, sec.ForbiddenPersonalChannelID); err != nil {
		return err
	}
	tokens := cleanTokens(sec.BotTokens)
	if sec.APIID <= 0 || strings.TrimSpace(sec.APIHash) == "" || len(tokens) == 0 {
		return errors.New("incomplete drive vault secrets")
	}

	d.mu.Lock()
	devID := d.deviceID
	dataDir := d.dataDir
	d.driveLetter = normalizeDriveLetter(sec.DriveLetter)
	d.exposeBranchesRO = sec.ExposeBranchesRO
	d.splitForSpeed = sec.SplitForSpeed
	d.debounceSec = clampDriveDebounceSec(sec.DebounceSec)
	d.mu.Unlock()
	d.cache.setCapGB(sec.CacheCapGB)

	slotOff := computeDeviceSlotOffset(devID, len(tokens))
	rotated := rotateTokensForDevice(tokens, devID)
	sessDir := filepath.Join(dataDir, "sessions")
	_ = os.MkdirAll(sessDir, 0o700)

	cfg := &config.Config{
		BotMode:                    "worker",
		APIID:                      sec.APIID,
		APIHash:                    strings.TrimSpace(sec.APIHash),
		BotToken:                   rotated[0],
		MultiTokens:                rotated[1:],
		LogChannel:                 strconv.FormatInt(sec.DriveChannelID, 10),
		SessionDir:                 sessDir,
		TGFilePoolSize:             4,
		StreamPrefetchChunks:       3,
		StreamStripeBots:           0,
		MaxInflightChunksPerWorker: 12,
		ChunkCacheMB:               24,
	}

	disp := tg.NewUpdateDispatcher()
	pool := tginternal.NewPool(cfg, d.log.Named("drive-pool"), disp)
	resolver := tginternal.NewMediaResolver(pool)
	fetcher := stream.NewTelegramFetcher(pool, resolver)
	streamer := stream.NewStreamer(cfg, d.log.Named("drive-stream"), fetcher)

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
		err = errors.New("drive bot pool startup timed out")
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	}
	if err != nil {
		cancel()
		d.mu.Lock()
		d.lastErr = err.Error()
		d.mu.Unlock()
		return err
	}

	var masterKey []byte
	if sec.E2EEnabled && sec.AutoUnlockPassphrase != "" {
		snap := d.index.snapshot()
		if snap.Crypto != nil {
			if mk, uErr := unlockDriveMasterKey(sec.AutoUnlockPassphrase, *snap.Crypto); uErr == nil {
				masterKey = mk
			}
		}
	}

	d.closePoolOnly()
	d.mu.Lock()
	d.channelID = sec.DriveChannelID
	d.channelTitle = strings.TrimSpace(sec.DriveChannelTitle)
	d.forbiddenMovieID = sec.ForbiddenPersonalChannelID
	d.pinnedMsgID = sec.PinnedMsgID
	d.e2eEnabled = sec.E2EEnabled
	d.masterKey = masterKey
	d.slotOffset = slotOff
	d.botCount = len(rotated)
	d.pool = pool
	d.resolver = resolver
	d.streamer = streamer
	d.poolCancel = cancel
	d.lastErr = ""
	d.mu.Unlock()
	return nil
}

func (s *sidecarServer) mountDriveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/drive/configure", s.wrapAuth(s.handleDriveConfigure))
	mux.HandleFunc("POST /v1/drive/unlock", s.wrapAuth(s.handleDriveUnlock))
	mux.HandleFunc("POST /v1/drive/lock", s.wrapAuth(s.handleDriveLock))
	mux.HandleFunc("GET /v1/drive/status", s.wrapAuth(s.handleDriveStatus))
	mux.HandleFunc("GET /v1/drive/tree", s.wrapAuth(s.handleDriveTree))
	mux.HandleFunc("POST /v1/drive/mkdir", s.wrapAuth(s.handleDriveMkdir))
	mux.HandleFunc("POST /v1/drive/upload", s.wrapAuth(s.handleDriveUpload))
	mux.HandleFunc("GET /v1/drive/download/{commitID}", s.wrapAuth(s.handleDriveDownload))
	mux.HandleFunc("HEAD /v1/drive/download/{commitID}", s.wrapAuth(s.handleDriveDownload))
	mux.HandleFunc("POST /v1/drive/branch/checkout", s.wrapAuth(s.handleDriveBranchCheckout))
	mux.HandleFunc("POST /v1/drive/branch/merge", s.wrapAuth(s.handleDriveBranchMerge))
	mux.HandleFunc("POST /v1/drive/branch/drop", s.wrapAuth(s.handleDriveBranchDrop))
	mux.HandleFunc("GET /v1/drive/drafts", s.wrapAuth(s.handleDriveDrafts))
	mux.HandleFunc("POST /v1/drive/drafts/merge-all", s.wrapAuth(s.handleDriveDraftsMergeAll))
	mux.HandleFunc("DELETE /v1/drive/file", s.wrapAuth(s.handleDriveFileDelete))
	mux.HandleFunc("POST /v1/drive/file/restore", s.wrapAuth(s.handleDriveFileRestore))
	mux.HandleFunc("POST /v1/drive/gc", s.wrapAuth(s.handleDriveGC))
	mux.HandleFunc("POST /v1/drive/sync", s.wrapAuth(s.handleDriveSync))
	mux.HandleFunc("GET /v1/drive/transfers", s.wrapAuth(s.handleDriveTransfers))
	mux.HandleFunc("POST /v1/drive/transfers/clear", s.wrapAuth(s.handleDriveTransfersClear))
	mux.HandleFunc("POST /v1/drive/cache/clear", s.wrapAuth(s.handleDriveCacheClear))
	mux.HandleFunc("GET /v1/drive/daemon", s.wrapAuth(s.handleDriveDaemonStatus))
	mux.HandleFunc("POST /v1/drive/vault", s.wrapAuth(s.handleDriveVaultSave))
	mux.HandleFunc("POST /v1/drive/autostart", s.wrapAuth(s.handleDriveAutostart))
	mux.HandleFunc("POST /v1/drive/sync-pause", s.wrapAuth(s.handleDriveSyncPause))
	mux.HandleFunc("POST /v1/drive/split-mode", s.wrapAuth(s.handleDriveSplitMode))
	mux.HandleFunc("POST /v1/drive/mount", s.wrapAuth(s.handleDriveMount))
	mux.HandleFunc("POST /v1/drive/unmount", s.wrapAuth(s.handleDriveUnmount))
	mux.HandleFunc("GET /v1/drive/webclient-status", s.wrapAuth(s.handleDriveWebClientStatus))
	mux.HandleFunc("POST /v1/drive/raise-webclient-limit", s.wrapAuth(s.handleDriveRaiseWebClientLimit))
	if s.drive != nil && s.drive.fs != nil {
		// Windows WebClient probes OPTIONS / before mounting /dav/<slug> — returning 404 here causes System error 67!
		davProbe := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("DAV", "1, 2")
			w.Header().Set("MS-Author-Via", "DAV")
			w.Header().Set("Allow", "OPTIONS, GET, HEAD, POST, PUT, DELETE, PROPFIND, PROPPATCH, MKCOL, COPY, MOVE, LOCK, UNLOCK")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}
			http.NotFound(w, r)
		}
		mux.HandleFunc("/{$}", davProbe)
		mux.HandleFunc("/dav", davProbe)
		mux.HandleFunc("/dav/", davProbe)
		pfx := s.drive.fs.httpPrefix()
		mux.Handle(pfx, s.drive.fs)
		mux.Handle(pfx+"/", s.drive.fs)
	}
}

func (s *sidecarServer) handleDriveConfigure(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIID              int      `json:"api_id"`
		APIHash            string   `json:"api_hash"`
		DriveChannelID     int64    `json:"drive_channel_id"`
		DriveChannelTitle  string   `json:"drive_channel_title"`
		ForbiddenMovieChID int64    `json:"forbidden_personal_channel_id"`
		BotTokens          []string `json:"bot_tokens"`
		PinnedMsgID        int      `json:"pinned_msg_id"`
		CacheCapGB         int      `json:"cache_cap_gb"`
		E2EEnabled         bool     `json:"e2e_enabled"`
		Passphrase         string   `json:"passphrase"`
		DataDir            string   `json:"data_dir"`
		DeviceID           string   `json:"device_id"`
		AvoidSlots         []int    `json:"avoid_slots"`
		SplitForSpeed      *bool    `json:"split_for_speed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if err := s.drive.validateIsolation(req.DriveChannelID, req.ForbiddenMovieChID); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.mu.RLock()
	movieChID := s.channelID
	s.mu.RUnlock()
	if err := s.drive.validateIsolation(req.DriveChannelID, movieChID); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	tokens := cleanTokens(req.BotTokens)
	if req.APIID <= 0 || strings.TrimSpace(req.APIHash) == "" || len(tokens) == 0 {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "api_id, api_hash, and at least one bot token are required"})
		return
	}

	s.drive.closePoolOnly()
	if strings.TrimSpace(req.DataDir) != "" {
		s.drive.setDataDir(strings.TrimSpace(req.DataDir), req.CacheCapGB)
	} else {
		s.drive.cache.setCapGB(req.CacheCapGB)
	}

	s.drive.mu.Lock()
	if strings.TrimSpace(req.DeviceID) != "" {
		s.drive.deviceID = strings.TrimSpace(req.DeviceID)
	}
	devID := s.drive.deviceID
	s.drive.avoidSlots = append([]int(nil), req.AvoidSlots...)
	s.drive.mu.Unlock()

	// Rotate bot tokens deterministically per device_id so paired devices spread naturally across bots.
	slotOff := computeDeviceSlotOffset(devID, len(tokens))
	rotated := rotateTokensForDevice(tokens, devID)

	sessDir := filepath.Join(s.drive.dataDir, "sessions")
	_ = os.MkdirAll(sessDir, 0o700)

	cfg := &config.Config{
		BotMode:                    "worker", // Strictly NoUpdates: true — no redundant DC updates across devices!
		APIID:                      req.APIID,
		APIHash:                    strings.TrimSpace(req.APIHash),
		BotToken:                   rotated[0],
		MultiTokens:                rotated[1:],
		LogChannel:                 strconv.FormatInt(req.DriveChannelID, 10),
		SessionDir:                 sessDir,
		TGFilePoolSize:             4,
		StreamPrefetchChunks:       3,
		StreamStripeBots:           0,
		MaxInflightChunksPerWorker: 12,
		ChunkCacheMB:               24,
	}

	disp := tg.NewUpdateDispatcher()
	pool := tginternal.NewPool(cfg, s.log.Named("drive-pool"), disp)
	resolver := tginternal.NewMediaResolver(pool)
	fetcher := stream.NewTelegramFetcher(pool, resolver)
	streamer := stream.NewStreamer(cfg, s.log.Named("drive-stream"), fetcher)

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
		err = errors.New("drive bot pool startup timed out")
	}
	if err != nil {
		cancel()
		s.drive.mu.Lock()
		s.drive.lastErr = err.Error()
		s.drive.mu.Unlock()
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	var masterKey []byte
	if req.E2EEnabled && req.Passphrase != "" {
		snap := s.drive.index.snapshot()
		if snap.Crypto != nil {
			mk, uErr := unlockDriveMasterKey(req.Passphrase, *snap.Crypto)
			if uErr != nil {
				cancel()
				writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": uErr.Error()})
				return
			}
			masterKey = mk
		} else {
			params, mk, cErr := newDriveCryptoParams(req.Passphrase)
			if cErr != nil {
				cancel()
				writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": cErr.Error()})
				return
			}
			_ = s.drive.index.setCryptoParams(params)
			masterKey = mk
		}
	}

	s.drive.mu.Lock()
	s.drive.channelID = req.DriveChannelID
	s.drive.channelTitle = strings.TrimSpace(req.DriveChannelTitle)
	s.drive.forbiddenMovieID = req.ForbiddenMovieChID
	s.drive.pinnedMsgID = req.PinnedMsgID
	s.drive.e2eEnabled = req.E2EEnabled
	s.drive.masterKey = masterKey
	s.drive.slotOffset = slotOff
	s.drive.botCount = len(rotated)
	s.drive.pool = pool
	s.drive.resolver = resolver
	s.drive.streamer = streamer
	s.drive.poolCancel = cancel
	s.drive.lastErr = ""
	if req.SplitForSpeed != nil {
		s.drive.splitForSpeed = *req.SplitForSpeed
	}
	s.drive.mu.Unlock()

	writeJSONResp(w, http.StatusOK, s.drive.statusMap())
}

func (s *sidecarServer) handleDriveUnlock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	snap := s.drive.index.snapshot()
	if snap.Crypto == nil {
		params, mk, err := newDriveCryptoParams(req.Passphrase)
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := s.drive.index.setCryptoParams(params); err != nil {
			writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.drive.mu.Lock()
		s.drive.e2eEnabled = true
		s.drive.masterKey = mk
		s.drive.mu.Unlock()
		writeJSONResp(w, http.StatusOK, s.drive.statusMap())
		return
	}
	mk, err := unlockDriveMasterKey(req.Passphrase, *snap.Crypto)
	if err != nil {
		writeJSONResp(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.drive.mu.Lock()
	s.drive.masterKey = mk
	s.drive.mu.Unlock()
	writeJSONResp(w, http.StatusOK, s.drive.statusMap())
}

func (s *sidecarServer) handleDriveLock(w http.ResponseWriter, _ *http.Request) {
	s.drive.mu.Lock()
	for i := range s.drive.masterKey {
		s.drive.masterKey[i] = 0
	}
	s.drive.masterKey = nil
	s.drive.mu.Unlock()
	writeJSONResp(w, http.StatusOK, s.drive.statusMap())
}

func (s *sidecarServer) handleDriveStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSONResp(w, http.StatusOK, s.drive.statusMap())
}

func (s *sidecarServer) handleDriveTree(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("path")
	includeTrashed := r.URL.Query().Get("include_trashed") == "1" || strings.EqualFold(r.URL.Query().Get("include_trashed"), "true")
	folders, files := s.drive.index.treeSnapshot(dir, includeTrashed)
	snap := s.drive.index.snapshot()
	writeJSONResp(w, http.StatusOK, map[string]any{
		"ok":             true,
		"path":           normalizeDrivePath(dir),
		"rev":            snap.Rev,
		"pending_drafts": s.drive.index.pendingDraftCount(),
		"folders":        folders,
		"files":          files,
	})
}

func (s *sidecarServer) handleDriveMkdir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "path is required"})
		return
	}
	if err := s.drive.index.mkdir(req.Path); err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	go s.drive.pushPinnedIndexAsync()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "path": normalizeDrivePath(req.Path)})
}

func (s *sidecarServer) handleDriveUpload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LocalPath  string `json:"local_path"`
		RemotePath string `json:"remote_path"`
		Branch     string `json:"branch"`
		Note       string `json:"note"`
		Encrypt    *bool  `json:"encrypt"`
		Async      bool   `json:"async"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil || strings.TrimSpace(req.LocalPath) == "" {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "local_path is required"})
		return
	}
	s.drive.mu.RLock()
	enc := s.drive.e2eEnabled
	s.drive.mu.RUnlock()
	if req.Encrypt != nil {
		enc = *req.Encrypt
	}
	if req.Async {
		xferID, err := s.drive.startUploadAsync(req.LocalPath, req.RemotePath, req.Branch, req.Note, enc)
		if err != nil {
			code := http.StatusBadGateway
			if errors.Is(err, errDriveLocked) {
				code = http.StatusLocked
			}
			writeJSONResp(w, code, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSONResp(w, http.StatusAccepted, map[string]any{"ok": true, "queued": true, "transfer_id": xferID})
		return
	}
	res, err := s.drive.uploadLocalFile(r.Context(), req.LocalPath, req.RemotePath, req.Branch, req.Note, enc)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, errDriveLocked) {
			code = http.StatusLocked
		}
		writeJSONResp(w, code, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, res)
}

func (s *sidecarServer) handleDriveDownload(w http.ResponseWriter, r *http.Request) {
	cid := strings.TrimSpace(r.PathValue("commitID"))
	if cid == "" {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "commitID required"})
		return
	}
	_, blob, fp, _, ok := s.drive.index.lookupCommit(cid)
	if !ok {
		writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": "commit not found"})
		return
	}
	if blob.Encrypted {
		s.drive.mu.RLock()
		unlocked := len(s.drive.masterKey) == driveKeyLen
		s.drive.mu.RUnlock()
		if !unlocked {
			writeJSONResp(w, http.StatusLocked, map[string]any{"ok": false, "error": errDriveLocked.Error()})
			return
		}
	}

	br, hasRange, rErr := server.ParseRange(r.Header.Get("Range"), blob.PlainSize)
	if rErr != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", blob.PlainSize))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "application/octet-stream")
	if fp != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", path.Base(fp)))
	}
	w.Header().Set("Content-Length", strconv.FormatInt(br.Length(), 10))
	if hasRange {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", br.Start, br.End, blob.PlainSize))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	if r.Method == http.MethodHead || br.Length() == 0 {
		return
	}
	cObj, _, _, _, _ := s.drive.index.lookupCommit(cid)
	if err := s.drive.streamCommitRange(r.Context(), w, cObj.Blob, blob, br.Start, br.End); err != nil {
		s.drive.log.Debug("drive download ended early", zap.String("commit", cid), zap.Error(err))
	}
}

func (s *sidecarServer) handleDriveBranchCheckout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CommitID string `json:"commit_id"`
		Branch   string `json:"branch"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.CommitID) == "" {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "commit_id required"})
		return
	}
	cObj, blob, fp, brName, ok := s.drive.index.lookupCommit(req.CommitID)
	if !ok {
		writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": "commit not found"})
		return
	}
	if strings.TrimSpace(req.Branch) != "" {
		brName = strings.TrimSpace(req.Branch)
	}
	if brName == "" {
		brName = "checkout"
	}
	home, _ := os.UserHomeDir()
	baseName := path.Base(fp)
	if baseName == "" || baseName == "/" || baseName == "." {
		baseName = req.CommitID
	}
	safeBr := strings.NewReplacer("/", "_", "\\", "_", "..", "_", ":", "_").Replace(brName)
	dstDir := filepath.Join(home, "AuroraDrive", "work", safeBr)
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	dstPath := filepath.Join(dstDir, baseName)
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if blob.PlainSize > 0 {
		err = s.drive.streamCommitRange(r.Context(), f, cObj.Blob, blob, 0, blob.PlainSize-1)
	}
	f.Close()
	if err != nil {
		_ = os.Remove(dstPath)
		code := http.StatusBadGateway
		if errors.Is(err, errDriveLocked) {
			code = http.StatusLocked
		}
		writeJSONResp(w, code, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "local_path": dstPath, "branch": brName, "commit_id": req.CommitID})
}

func (s *sidecarServer) handleDriveBranchMerge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path   string `json:"path"`
		Branch string `json:"branch"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	cid, err := s.drive.index.mergeBranchToMain(req.Path, req.Branch)
	if err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	go s.drive.pushPinnedIndexAsync()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "path": normalizeDrivePath(req.Path), "merged_commit": cid})
}

func (s *sidecarServer) handleDriveBranchDrop(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path   string `json:"path"`
		Branch string `json:"branch"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if err := s.drive.index.dropBranch(req.Path, req.Branch); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	go s.drive.pushPinnedIndexAsync()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *sidecarServer) handleDriveDrafts(w http.ResponseWriter, _ *http.Request) {
	drafts := s.drive.index.draftsSnapshot()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "drafts": drafts, "count": len(drafts)})
}

func (s *sidecarServer) handleDriveDraftsMergeAll(w http.ResponseWriter, _ *http.Request) {
	merged, err := s.drive.index.mergeAllDrafts()
	if err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if merged > 0 {
		go s.drive.pushPinnedIndexAsync()
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "merged": merged})
}

func (s *sidecarServer) handleDriveFileDelete(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if strings.TrimSpace(p) == "" {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "path query param required"})
		return
	}
	if err := s.drive.index.setTrashed(p, true); err != nil {
		writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	go s.drive.pushPinnedIndexAsync()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "trashed": true})
}

func (s *sidecarServer) handleDriveFileRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "path required"})
		return
	}
	if err := s.drive.index.setTrashed(req.Path, false); err != nil {
		writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	go s.drive.pushPinnedIndexAsync()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "trashed": false})
}

func (s *sidecarServer) handleDriveGC(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EmptyTrash  bool `json:"empty_trash"`
		KeepHistory bool `json:"keep_history"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req)
	removed, msgIDs, err := s.drive.index.collectUnreferencedBlobs(req.EmptyTrash, req.KeepHistory)
	if err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var tgDeleted int
	if len(msgIDs) > 0 {
		if dErr := s.drive.deleteChannelMessagesBatched(r.Context(), msgIDs); dErr == nil {
			tgDeleted = len(msgIDs)
		} else {
			s.drive.log.Warn("drive GC telegram delete error", zap.Error(dErr))
		}
	}
	go s.drive.pushPinnedIndexAsync()
	writeJSONResp(w, http.StatusOK, map[string]any{
		"ok":               true,
		"removed_blobs":    removed,
		"deleted_messages": tgDeleted,
	})
}

func (s *sidecarServer) handleDriveSync(w http.ResponseWriter, r *http.Request) {
	if err := s.drive.pullAndMergePinnedIndex(r.Context()); err != nil {
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if s.drive.index.isDirty() {
		s.drive.pushPinnedIndexAsync()
	}
	writeJSONResp(w, http.StatusOK, s.drive.statusMap())
}

func (s *sidecarServer) handleDriveTransfers(w http.ResponseWriter, _ *http.Request) {
	list := s.drive.xfers.list()
	if s.drive.debounce != nil {
		now := time.Now()
		queued := s.drive.debounce.pendingList()
		if len(queued) > 0 {
			prep := make([]driveTransferInfo, 0, len(queued)+len(list))
			for _, qit := range queued {
				rem := int(qit.DueAt.Sub(now).Seconds() + 0.9)
				if rem < 0 {
					rem = 0
				}
				prep = append(prep, driveTransferInfo{
					ID:            "q_" + path.Base(qit.StagingPath),
					Kind:          "upload",
					Path:          qit.RemotePath,
					DoneBytes:     0,
					TotalBytes:    qit.SizeBytes,
					Progress:      0,
					State:         "queued",
					RetryAfterSec: rem,
					UpdatedAt:     now.Unix(),
				})
			}
			list = append(prep, list...)
		}
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "transfers": list})
}

func (s *sidecarServer) handleDriveTransfersClear(w http.ResponseWriter, _ *http.Request) {
	removed := s.drive.xfers.clearFinished()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

func (s *sidecarServer) handleDriveCacheClear(w http.ResponseWriter, _ *http.Request) {
	s.drive.cache.clear()
	writeJSONResp(w, http.StatusOK, s.drive.statusMap())
}

func (s *sidecarServer) handleDriveDaemonStatus(w http.ResponseWriter, _ *http.Request) {
	s.drive.mu.RLock()
	dataDir := s.drive.dataDir
	letter := normalizeDriveLetter(s.drive.driveLetter)
	exposeRO := s.drive.exposeBranchesRO
	debounce := clampDriveDebounceSec(s.drive.debounceSec)
	dMode := s.drive.daemonMode
	s.drive.mu.RUnlock()
	_, vaultExists, _ := loadDriveVault(dataDir)
	writeJSONResp(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"daemon_mode":        dMode,
		"autostart":          isDaemonAutostartEnabled(),
		"sync_paused":        s.drive.syncPaused.Load(),
		"drive_letter":       letter,
		"expose_branches_ro": exposeRO,
		"debounce_sec":       debounce,
		"vault_exists":       vaultExists,
	})
}

func (s *sidecarServer) handleDriveVaultSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Clear bool              `json:"clear"`
		Vault driveVaultSecrets `json:"vault"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	s.drive.mu.RLock()
	dataDir := s.drive.dataDir
	s.drive.mu.RUnlock()
	if req.Clear {
		if err := clearDriveVault(dataDir); err != nil {
			writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "cleared": true})
		return
	}
	if err := s.drive.validateIsolation(req.Vault.DriveChannelID, req.Vault.ForbiddenPersonalChannelID); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := saveDriveVault(dataDir, req.Vault); err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "saved": true})
}

func (s *sidecarServer) handleDriveAutostart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	exe, err := os.Executable()
	if err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := setDaemonAutostart(exe, req.Enable); err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "autostart": isDaemonAutostartEnabled()})
}

func (s *sidecarServer) handleDriveSyncPause(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paused bool `json:"paused"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	s.drive.syncPaused.Store(req.Paused)
	if !req.Paused && s.drive.index.isDirty() {
		go s.drive.pushPinnedIndexAsync()
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "sync_paused": s.drive.syncPaused.Load()})
}

func (s *sidecarServer) handleDriveSplitMode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SplitForSpeed bool `json:"split_for_speed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	s.drive.mu.Lock()
	s.drive.splitForSpeed = req.SplitForSpeed
	dataDir := s.drive.dataDir
	s.drive.mu.Unlock()
	if sec, exists, err := loadDriveVault(dataDir); err == nil && exists && sec != nil {
		sec.SplitForSpeed = req.SplitForSpeed
		_ = saveDriveVault(dataDir, *sec)
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "split_for_speed": req.SplitForSpeed})
}

func (s *sidecarServer) handleDriveMount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Letter           string `json:"letter"`
		ExposeBranchesRO *bool  `json:"expose_branches_ro"`
		DebounceSec      int    `json:"debounce_sec"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req)

	s.drive.mu.Lock()
	if strings.TrimSpace(req.Letter) != "" {
		s.drive.driveLetter = normalizeDriveLetter(req.Letter)
	}
	if req.ExposeBranchesRO != nil {
		s.drive.exposeBranchesRO = *req.ExposeBranchesRO
	}
	if req.DebounceSec > 0 {
		s.drive.debounceSec = clampDriveDebounceSec(req.DebounceSec)
		if s.drive.debounce != nil {
			s.drive.debounce.setDelay(time.Duration(s.drive.debounceSec) * time.Second)
		}
	}
	letter := s.drive.driveLetter
	s.drive.mu.Unlock()

	wc := queryWebClientStatus()
	if !wc.ServiceRunning {
		msg := fmt.Sprintf("Windows WebClient service is stopped — click 'Start WebClient & Raise Limit' in Drive Settings, then retry mounting %s:.", letter)
		writeJSONResp(w, http.StatusBadGateway, map[string]any{
			"ok":                false,
			"webclient_stopped": true,
			"webclient":         wc,
			"error":             msg,
			"mount":             s.drive.fs.Status(),
		})
		return
	}

	mp, err := s.drive.fs.Mount(letter)
	if err != nil {
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error(), "mount": s.drive.fs.Status()})
		return
	}
	s.drive.notify("AuroraDrive Mounted", "Accessible in Windows Explorer at "+mp)
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "mount_path": mp, "mount": s.drive.fs.Status()})
}

func (s *sidecarServer) handleDriveUnmount(w http.ResponseWriter, _ *http.Request) {
	_ = s.drive.fs.Unmount()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "mount": s.drive.fs.Status()})
}

func (s *sidecarServer) handleDriveWebClientStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "webclient": queryWebClientStatus()})
}

func (s *sidecarServer) handleDriveRaiseWebClientLimit(w http.ResponseWriter, _ *http.Request) {
	if err := raiseWebClientFileSizeLimit(); err != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "prompted": true})
}
