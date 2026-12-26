package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"

	"tg-dirl/internal/db"
	tginternal "tg-dirl/internal/tg"
)

const personalConsentNoticeText = "I understand that new video files I post into this linked private channel are automatically checked and copied once to the global AuroraPlay catalog (duplicates already in the catalog are skipped). Deleting a file from my private channel will not remove copies already in the server catalog."

// PersonalChannelStore exposes PostgreSQL operations for personal Telegram channels.
type PersonalChannelStore interface {
	CreateOrUpdatePendingPersonalChannel(ctx context.Context, userKey string, optionalChannelID int64, codeHash string, expiresAt time.Time, bridgeBotUsername string) error
	FindPendingChannelByCodeHash(ctx context.Context, codeHash string) (string, int64, error)
	ConfirmPersonalChannelVerified(ctx context.Context, userKey string, channelID, accessHash int64, title, bridgeBotUsername string) (*db.PersonalChannelRecord, error)
	GetPersonalChannelByUserKey(ctx context.Context, userKey string) (*db.PersonalChannelRecord, error)
	ListPersonalChannels(ctx context.Context) ([]db.PersonalChannelRecord, error)
	SetPersonalChannelAdminQuarantine(ctx context.Context, userKey string, disabled bool, reason string) (*db.PersonalChannelRecord, error)
	UpdatePersonalChannelPinnedIndex(ctx context.Context, userKey string, pinnedMsgID int) error
	UnlinkPersonalChannel(ctx context.Context, userKey string) (int64, error)
	TryConsumeForwardQuota(ctx context.Context, userKey string, perHour, perDay int) (bool, int, int, int, error)
	LookupChannelMediaMap(ctx context.Context, userChannelID, srcChannelID int64, srcMsgID int) (*db.ChannelMediaMapRecord, error)
	UpsertChannelMediaMap(ctx context.Context, rec db.ChannelMediaMapRecord) error
}

// PersonalBridgeHook abstracts catalog vice-versa sync refresh when channels link/unlink/quarantine.
type PersonalBridgeHook interface {
	RefreshPersonalSources(ctx context.Context)
	SetPersonalSourceState(channelID int64, syncEnabled, adminDisabled bool, remove bool)
}

// AttachPersonalBridge wires the Personal Channel Bridge store, bot forwarder, and catalog listener hook.
func (s *Server) AttachPersonalBridge(store PersonalChannelStore, bridge *tginternal.BridgeClient, syncHook PersonalBridgeHook) {
	if s == nil {
		return
	}
	s.personalStore = store
	s.personalBridge = bridge
	s.personalSyncHook = syncHook
}

func personalOwnerKey(auth appAuthContext) string {
	if strings.TrimSpace(auth.OwnerKey) != "" {
		return auth.OwnerKey
	}
	return auth.UserKey
}

func generatePersonalVerifyCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	out := make([]byte, 8)
	for i := 0; i < 8; i++ {
		out[i] = alphabet[int(raw[i])%len(alphabet)]
	}
	return fmt.Sprintf("AP-%s-%s", string(out[:4]), string(out[4:]))
}

func (s *Server) personalBridgeUsername() string {
	if s.personalBridge != nil {
		if u := strings.TrimSpace(s.personalBridge.BotUsername()); u != "" {
			return u
		}
	}
	if s.botUserFn != nil {
		return strings.TrimSpace(s.botUserFn())
	}
	return ""
}

func (s *Server) personalStatusDTO(rec *db.PersonalChannelRecord) map[string]any {
	hrLim, dayLim := 30, 150
	if s.cfg != nil {
		if s.cfg.PersonalForwardPerHour > 0 {
			hrLim = s.cfg.PersonalForwardPerHour
		}
		if s.cfg.PersonalForwardPerDay > 0 {
			dayLim = s.cfg.PersonalForwardPerDay
		}
	}
	dto := map[string]any{
		"ok":                     true,
		"linked":                 false,
		"bridge_bot_username":    s.personalBridgeUsername(),
		"bridge_ready":           s.personalBridge != nil && s.personalBridge.Ready(),
		"quota_hour_limit":       hrLim,
		"quota_day_limit":        dayLim,
		"consent_notice":         personalConsentNoticeText,
		"global_sync_enabled":    s.cfg == nil || s.cfg.PersonalChannelSyncEnabled,
	}
	if rec != nil {
		dto["linked"] = rec.VerifiedAt != nil && rec.ChannelID > 0
		dto["channel_id"] = rec.ChannelID
		dto["channel_title"] = rec.ChannelTitle
		dto["sync_enabled"] = rec.SyncEnabled
		dto["sync_disabled_by_admin"] = rec.SyncDisabledByAdmin
		dto["quarantine_reason"] = rec.QuarantineReason
		dto["pinned_index_msg_id"] = rec.PinnedIndexMsgID
		dto["quota_hour_used"] = rec.ForwardsHourCount
		dto["quota_day_used"] = rec.ForwardsDayCount
		dto["mapped_count"] = rec.MappedCount
		if rec.BridgeBotUsername != "" {
			dto["bridge_bot_username"] = rec.BridgeBotUsername
		}
		if rec.VerifiedAt != nil {
			dto["verified_at"] = rec.VerifiedAt.UTC().Format(time.RFC3339)
		}
	}
	return dto
}

func (s *Server) handlePersonalStatus(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if s.personalStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "personal channel bridge unavailable"})
		return
	}
	rec, err := s.personalStore.GetPersonalChannelByUserKey(r.Context(), personalOwnerKey(auth))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.personalStatusDTO(rec))
}

func (s *Server) handlePersonalLinkStart(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if s.personalStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "personal channel bridge unavailable"})
		return
	}
	var req struct {
		ChannelRef string `json:"channel_ref"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)

	var optChID int64
	ref := strings.TrimSpace(req.ChannelRef)
	if ref != "" && s.personalBridge != nil {
		chID, _, _, err := s.personalBridge.ConfirmChannelCanPost(r.Context(), ref, 0)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		optChID = chID
	}

	code := generatePersonalVerifyCode()
	codeHash := tginternal.HashVerifyCode(code)
	expires := time.Now().UTC().Add(15 * time.Minute)
	bridgeUser := s.personalBridgeUsername()

	if err := s.personalStore.CreateOrUpdatePendingPersonalChannel(r.Context(), personalOwnerKey(auth), optChID, codeHash, expires, bridgeUser); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"verify_code":         code,
		"expires_at":          expires.Format(time.RFC3339),
		"bridge_bot_username": bridgeUser,
		"channel_id":          optChID,
		"consent_notice":      personalConsentNoticeText,
	})
}

func (s *Server) handlePersonalLinkVerify(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if s.personalStore == nil || s.personalBridge == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "personal channel bridge unavailable"})
		return
	}
	var req struct {
		VerifyCode      string `json:"verify_code"`
		ChannelRef      string `json:"channel_ref"`
		ConsentAccepted bool   `json:"consent_accepted"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if !req.ConsentAccepted {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Please accept the global catalog sync consent notice to finish linking."})
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.VerifyCode))
	if code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "verify_code is required"})
		return
	}

	ownerKey := personalOwnerKey(auth)
	matchedUser, pendingChID, err := s.personalStore.FindPendingChannelByCodeHash(r.Context(), tginternal.HashVerifyCode(code))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if matchedUser == "" || matchedUser != ownerKey {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Verification code is invalid or expired. Start linking again."})
		return
	}

	var chID, accessHash int64
	var title string
	if det, found := s.personalBridge.LookupDetectedChannel(code); found {
		chID = det.ChannelID
		accessHash = det.AccessHash
		title = det.Title
		if !det.CanPost {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":    false,
				"error": fmt.Sprintf("Detected channel %q, but @%s needs Admin 'Post Messages' permission.", title, s.personalBridgeUsername()),
			})
			return
		}
		// Refresh title/accessHash & verify live post rights cleanly
		if liveID, liveHash, liveTitle, pErr := s.personalBridge.ConfirmChannelCanPost(r.Context(), strconv.FormatInt(chID, 10), accessHash); pErr == nil {
			chID, accessHash, title = liveID, liveHash, liveTitle
		}
	} else {
		fallbackRef := strings.TrimSpace(req.ChannelRef)
		if fallbackRef == "" && pendingChID > 0 {
			fallbackRef = strconv.FormatInt(pendingChID, 10)
		}
		if fallbackRef == "" {
			writeJSON(w, http.StatusAccepted, map[string]any{
				"ok":      false,
				"pending": true,
				"error":   fmt.Sprintf("Code not detected yet — make sure @%s is an Admin in your private channel, then post %s and click Verify again.", s.personalBridgeUsername(), code),
			})
			return
		}
		liveID, liveHash, liveTitle, pErr := s.personalBridge.ConfirmChannelCanPost(r.Context(), fallbackRef, 0)
		if pErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": pErr.Error()})
			return
		}
		chID, accessHash, title = liveID, liveHash, liveTitle
	}

	rec, err := s.personalStore.ConfirmPersonalChannelVerified(r.Context(), ownerKey, chID, accessHash, title, s.personalBridgeUsername())
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if s.personalSyncHook != nil {
		s.personalSyncHook.RefreshPersonalSources(r.Context())
	}
	writeJSON(w, http.StatusOK, s.personalStatusDTO(rec))
}

func (s *Server) handlePersonalEnsureMedia(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if s.personalStore == nil || s.personalBridge == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "personal channel bridge unavailable"})
		return
	}
	var req struct {
		TitleID         int64 `json:"title_id"`
		SourceChannelID int64 `json:"source_channel_id"`
		SourceMsgID     int   `json:"source_msg_id"`
		IsPrefetch      bool  `json:"is_prefetch"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.SourceMsgID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "valid source_msg_id is required"})
		return
	}

	ownerKey := personalOwnerKey(auth)
	pc, err := s.personalStore.GetPersonalChannelByUserKey(r.Context(), ownerKey)
	if err != nil || pc == nil || pc.VerifiedAt == nil || pc.ChannelID <= 0 {
		writeJSON(w, http.StatusPreconditionFailed, map[string]any{"ok": false, "error": "personal channel not linked"})
		return
	}

	// Fast path: already mapped (zero quota consumed, zero forward!)
	if mapped, mErr := s.personalStore.LookupChannelMediaMap(r.Context(), pc.ChannelID, req.SourceChannelID, req.SourceMsgID); mErr == nil && mapped != nil && mapped.UserMsgID > 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"already_mapped":  true,
			"user_channel_id": mapped.UserChannelID,
			"user_msg_id":     mapped.UserMsgID,
			"tg_doc_id":       mapped.TGDocID,
			"file_size":       mapped.FileSize,
			"media_id":        mapped.MediaID,
		})
		return
	}

	// Coalesce concurrent Play + Download requests for the same file into a single Telegram forward.
	sfKey := fmt.Sprintf("%d:%d:%d", pc.ChannelID, req.SourceChannelID, req.SourceMsgID)
	val, sfErr, _ := s.personalEnsureSF.Do(sfKey, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		// Re-check map inside singleflight
		if mapped, mErr := s.personalStore.LookupChannelMediaMap(ctx, pc.ChannelID, req.SourceChannelID, req.SourceMsgID); mErr == nil && mapped != nil && mapped.UserMsgID > 0 {
			return map[string]any{
				"ok":              true,
				"already_mapped":  true,
				"user_channel_id": mapped.UserChannelID,
				"user_msg_id":     mapped.UserMsgID,
				"tg_doc_id":       mapped.TGDocID,
				"file_size":       mapped.FileSize,
				"media_id":        mapped.MediaID,
			}, nil
		}

		// Apply forward quota (skipping quota for background next-episode prefetch!)
		if !req.IsPrefetch {
			hrLim, dayLim := 30, 150
			if s.cfg != nil {
				hrLim, dayLim = s.cfg.PersonalForwardPerHour, s.cfg.PersonalForwardPerDay
			}
			allowed, retryAfter, _, _, qErr := s.personalStore.TryConsumeForwardQuota(ctx, ownerKey, hrLim, dayLim)
			if qErr != nil {
				return nil, qErr
			}
			if !allowed {
				return map[string]any{
					"_status":         http.StatusTooManyRequests,
					"ok":              false,
					"retry_after_sec": retryAfter,
					"error":           fmt.Sprintf("Personal channel forward limit reached — try again in %ds", retryAfter),
				}, nil
			}
		}

		fwd, fErr := s.personalBridge.ForwardMediaToChannel(ctx, req.SourceChannelID, req.SourceMsgID, pc.ChannelID, pc.ChannelAccessHash)
		if fErr != nil {
			var fwErr *tginternal.FloodWaitError
			if errors.As(fErr, &fwErr) {
				return map[string]any{
					"_status":         http.StatusTooManyRequests,
					"ok":              false,
					"retry_after_sec": int(fwErr.RetryAfter.Seconds()),
					"error":           fErr.Error(),
				}, nil
			}
			return nil, fErr
		}

		rec := db.ChannelMediaMapRecord{
			UserChannelID:   pc.ChannelID,
			SourceChannelID: req.SourceChannelID,
			SourceMsgID:     req.SourceMsgID,
			TGDocID:         fwd.DocID,
			FileSize:        fwd.FileSize,
			UserMsgID:       fwd.MsgID,
			MediaID:         req.TitleID,
		}
		if err := s.personalStore.UpsertChannelMediaMap(ctx, rec); err != nil {
			s.log.Warn("Failed saving user_channel_media_map", zap.Error(err))
		}

		resp := map[string]any{
			"ok":              true,
			"already_mapped":  false,
			"user_channel_id": pc.ChannelID,
			"user_msg_id":     fwd.MsgID,
			"tg_doc_id":       fwd.DocID,
			"file_size":       fwd.FileSize,
			"media_id":        req.TitleID,
		}
		// Attach lightweight poster/title metadata so pinned index & offline cache recover cleanly.
		if req.TitleID > 0 && s.catalog != nil {
			if det, dErr := s.catalog.Detail(ctx, req.TitleID, auth.UserKey); dErr == nil && det != nil {
				resp["title"] = det.Title.Title
				resp["poster_meta"] = map[string]any{
					"poster_url": det.Title.PosterURL,
					"year":       det.Title.Year,
					"media_type": det.Title.MediaType,
				}
			}
		}
		return resp, nil
	})
	if sfErr != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": sfErr.Error()})
		return
	}
	payload := val.(map[string]any)
	status := http.StatusOK
	if st, ok := payload["_status"].(int); ok {
		status = st
		delete(payload, "_status")
	}
	writeJSON(w, status, payload)
}

func (s *Server) handlePersonalPinnedIndex(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if s.personalStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "personal channel bridge unavailable"})
		return
	}
	var req struct {
		PinnedIndexMsgID int `json:"pinned_index_msg_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || req.PinnedIndexMsgID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "valid pinned_index_msg_id required"})
		return
	}
	if err := s.personalStore.UpdatePersonalChannelPinnedIndex(r.Context(), personalOwnerKey(auth), req.PinnedIndexMsgID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pinned_index_msg_id": req.PinnedIndexMsgID})
}

func (s *Server) handlePersonalUnlink(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	if s.personalStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "personal channel bridge unavailable"})
		return
	}
	chID, err := s.personalStore.UnlinkPersonalChannel(r.Context(), personalOwnerKey(auth))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if chID > 0 && s.personalSyncHook != nil {
		s.personalSyncHook.SetPersonalSourceState(chID, false, false, true)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unlinked_channel_id": chID})
}

// Admin handlers
func (s *Server) handleAdminListPersonalChannels(w http.ResponseWriter, r *http.Request) {
	if s.personalStore == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "channels": []any{}})
		return
	}
	list, err := s.personalStore.ListPersonalChannels(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"channels":         list,
		"quota_hour_limit": s.cfg.PersonalForwardPerHour,
		"quota_day_limit":  s.cfg.PersonalForwardPerDay,
	})
}

func (s *Server) handleAdminTogglePersonalChannelSync(w http.ResponseWriter, r *http.Request) {
	if s.personalStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "personal store unavailable"})
		return
	}
	userKey, err := url.PathUnescape(r.PathValue("userKey"))
	if err != nil || strings.TrimSpace(userKey) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid userKey"})
		return
	}
	var req struct {
		Disabled bool   `json:"disabled"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	rec, err := s.personalStore.SetPersonalChannelAdminQuarantine(r.Context(), userKey, req.Disabled, strings.TrimSpace(req.Reason))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if rec != nil && rec.ChannelID > 0 && s.personalSyncHook != nil {
		s.personalSyncHook.SetPersonalSourceState(rec.ChannelID, rec.SyncEnabled, rec.SyncDisabledByAdmin, false)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "channel": rec})
}

// Keep unused import guard clean
var _ singleflight.Group
