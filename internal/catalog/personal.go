package catalog

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"go.uber.org/zap"

	"tg-dirl/internal/db"
	tginternal "tg-dirl/internal/tg"
)

// PersonalChannelMeta tracks active linked personal channels for vice-versa auto-sync gating.
type PersonalChannelMeta struct {
	UserKey       string
	ChannelID     int64
	AccessHash    int64
	SyncEnabled   bool
	AdminDisabled bool
}

// PersonalChannelStore exposes the DB queries needed by vice-versa catalog sync.
type PersonalChannelStore interface {
	ListPersonalChannels(ctx context.Context) ([]db.PersonalChannelRecord, error)
	UpsertChannelMediaMap(ctx context.Context, rec db.ChannelMediaMapRecord) error
	DeleteChannelMediaMapByUserMsgID(ctx context.Context, userChannelID int64, userMsgID int) error
}

// AttachPersonalBridge wires the personal-channel store and bridge forwarder into catalog.Service
// so brand-new videos dropped into linked channels are deduped first and copied ONCE to LOG_CHANNEL.
func (s *Service) AttachPersonalBridge(store PersonalChannelStore, bridge *tginternal.BridgeClient) {
	if s == nil {
		return
	}
	s.personalStore = store
	s.personalBridge = bridge
	if bridge != nil && bridge.UsingDedicatedBot() {
		bridge.SetMessageHooks(
			func(chID int64, msg *tg.Message) {
				s.HandlePersonalChannelMessage(context.Background(), chID, msg)
			},
			func(chID int64, msgIDs []int) {
				s.HandlePersonalChannelDelete(context.Background(), chID, msgIDs)
			},
		)
	}
}

// RefreshPersonalSources reloads verified linked personal channels into memory.
func (s *Service) RefreshPersonalSources(ctx context.Context) {
	if s == nil || s.personalStore == nil {
		return
	}
	list, err := s.personalStore.ListPersonalChannels(ctx)
	if err != nil {
		s.log.Warn("Failed refreshing personal sync sources", zap.Error(err))
		return
	}
	keep := make(map[int64]bool, len(list))
	for _, rec := range list {
		if rec.ChannelID <= 0 {
			continue
		}
		keep[rec.ChannelID] = true
		s.personalSources.Store(rec.ChannelID, PersonalChannelMeta{
			UserKey:       rec.UserKey,
			ChannelID:     rec.ChannelID,
			AccessHash:    rec.ChannelAccessHash,
			SyncEnabled:   rec.SyncEnabled,
			AdminDisabled: rec.SyncDisabledByAdmin,
		})
	}
	s.personalSources.Range(func(k, _ any) bool {
		if id, ok := k.(int64); ok && !keep[id] {
			s.personalSources.Delete(id)
		}
		return true
	})
}

// SetPersonalSourceState immediately enables, disables, or removes a personal channel from vice-versa sync.
func (s *Service) SetPersonalSourceState(channelID int64, syncEnabled, adminDisabled bool, remove bool) {
	if s == nil || channelID <= 0 {
		return
	}
	if remove {
		s.personalSources.Delete(channelID)
		return
	}
	if cur, ok := s.personalSources.Load(channelID); ok {
		m := cur.(PersonalChannelMeta)
		m.SyncEnabled = syncEnabled
		m.AdminDisabled = adminDisabled
		s.personalSources.Store(channelID, m)
		return
	}
	s.personalSources.Store(channelID, PersonalChannelMeta{
		ChannelID:     channelID,
		SyncEnabled:   syncEnabled,
		AdminDisabled: adminDisabled,
	})
}

// IsVideoContainerMessage returns true only for video files (.mkv/.mp4/.webm/.mov/.avi/.m4v/.ts or video/* MIME).
// Excludes photos, stickers, voice notes, APKs, generic docs, and pinned aurora_index.json messages.
func IsVideoContainerMessage(msg *tg.Message) bool {
	if msg == nil || msg.Media == nil {
		return false
	}
	docMedia, ok := msg.Media.(*tg.MessageMediaDocument)
	if !ok || docMedia.Document == nil {
		return false
	}
	doc, ok := docMedia.Document.(*tg.Document)
	if !ok || doc == nil {
		return false
	}
	mime := strings.ToLower(strings.TrimSpace(doc.MimeType))
	if strings.HasPrefix(mime, "video/") {
		return true
	}
	var fileName string
	for _, attr := range doc.Attributes {
		if fn, ok := attr.(*tg.DocumentAttributeFilename); ok {
			fileName = strings.ToLower(strings.TrimSpace(fn.FileName))
			break
		}
	}
	if fileName == "" || fileName == "aurora_index.json" {
		return false
	}
	switch filepath.Ext(fileName) {
	case ".mkv", ".mp4", ".webm", ".mov", ".avi", ".m4v", ".ts", ".m2ts":
		return true
	default:
		return false
	}
}

// HandlePersonalChannelMessage implements dedup-first vice-versa catalog auto-sync:
//   - Skips completely when sync is disabled, globally off, admin-quarantined, or non-video.
//   - Checks tg_doc_id / size dedup against tg_catalog_files FIRST — if already in catalog (or an echo
//     of a Bridge Bot forward), records the map row if helpful and skips forwarding completely.
//   - If brand-new, copies ONCE into LOG_CHANNEL (DropAuthor: true) and indexes the LOG_CHANNEL copy
//     globally so playback survives even if the user later deletes their private channel copy.
func (s *Service) HandlePersonalChannelMessage(ctx context.Context, channelID int64, msg *tg.Message) {
	if s == nil || msg == nil || channelID <= 0 {
		return
	}
	if s.cfg != nil && !s.cfg.PersonalChannelSyncEnabled {
		return
	}
	raw, ok := s.personalSources.Load(channelID)
	if !ok {
		return
	}
	metaCfg := raw.(PersonalChannelMeta)
	if !metaCfg.SyncEnabled || metaCfg.AdminDisabled {
		return
	}
	if !IsVideoContainerMessage(msg) {
		return
	}
	meta, err := tginternal.ExtractFileMeta(msg)
	if err != nil || meta == nil || meta.DocID <= 0 {
		return
	}
	// Skip tiny sample/test clips under 2 MiB
	if meta.Size > 0 && meta.Size < 2*1024*1024 {
		return
	}

	cCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// Dedup check FIRST: if already in global catalog (exact tg_doc_id or keep_best dup), SKIP copy completely!
	if existing, _ := s.db.FindCatalogDuplicateForUpload(cCtx, meta.DocID, nil, "", "", 0, 0, 0, "", 0, false, "keep_all_versions"); existing != nil {
		if s.personalStore != nil {
			_ = s.personalStore.UpsertChannelMediaMap(cCtx, db.ChannelMediaMapRecord{
				UserChannelID:   channelID,
				SourceChannelID: existing.ChannelID,
				SourceMsgID:     existing.MsgID,
				TGDocID:         meta.DocID,
				FileSize:        meta.Size,
				UserMsgID:       msg.ID,
				MediaID:         existing.TitleID,
			})
		}
		s.log.Debug("Personal channel video already in catalog — skipping copy",
			zap.Int64("channel_id", channelID), zap.Int("msg_id", msg.ID), zap.Int64("doc_id", meta.DocID))
		return
	}

	// Brand-new video: copy ONCE into LOG_CHANNEL (DropAuthor: true) so global playback survives deletions!
	if s.personalBridge == nil || s.pool == nil {
		return
	}
	logCh, lErr := s.pool.LogInputChannel()
	if lErr != nil || logCh == nil {
		return
	}
	fwd, fErr := s.personalBridge.ForwardMediaToChannel(cCtx, channelID, msg.ID, logCh.ChannelID, logCh.AccessHash)
	if fErr != nil || fwd.MsgID <= 0 {
		s.log.Warn("Failed copying brand-new personal video to LOG_CHANNEL",
			zap.Int64("user_channel_id", channelID), zap.Int("msg_id", msg.ID), zap.Error(fErr))
		return
	}

	indexMsg := fwd.Message
	if indexMsg == nil {
		// Construct minimal copy reference so IndexChannelMessageInChannel indexes the LOG_CHANNEL message ID cleanly.
		cp := *msg
		cp.ID = fwd.MsgID
		cp.PeerID = &tg.PeerChannel{ChannelID: logCh.ChannelID}
		indexMsg = &cp
	}
	res, iErr := s.IndexChannelMessageInChannel(cCtx, 0, indexMsg, false)
	if iErr != nil {
		s.log.Warn("Indexed LOG_CHANNEL copy failed", zap.Int("log_msg_id", fwd.MsgID), zap.Error(iErr))
		return
	}
	var mediaID int64
	if res != nil {
		mediaID = res.TitleID
	}
	if s.personalStore != nil {
		_ = s.personalStore.UpsertChannelMediaMap(cCtx, db.ChannelMediaMapRecord{
			UserChannelID:   channelID,
			SourceChannelID: 0,
			SourceMsgID:     fwd.MsgID,
			TGDocID:         meta.DocID,
			FileSize:        meta.Size,
			UserMsgID:       msg.ID,
			MediaID:         mediaID,
		})
	}
	s.log.Info("Vice-versa synced brand-new personal video into LOG_CHANNEL",
		zap.Int64("user_channel_id", channelID), zap.Int("user_msg_id", msg.ID), zap.Int("log_msg_id", fwd.MsgID))
}

// HandlePersonalChannelDelete removes stale mappings from user_channel_media_map only;
// global LOG_CHANNEL copies remain untouched so other users' playback survives.
func (s *Service) HandlePersonalChannelDelete(ctx context.Context, channelID int64, msgIDs []int) {
	if s == nil || s.personalStore == nil || channelID <= 0 || len(msgIDs) == 0 {
		return
	}
	if _, ok := s.personalSources.Load(channelID); !ok {
		return
	}
	dCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, id := range msgIDs {
		_ = s.personalStore.DeleteChannelMediaMapByUserMsgID(dCtx, channelID, id)
	}
}
