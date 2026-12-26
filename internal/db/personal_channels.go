package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// PersonalChannelRecord stores a user's linked private Telegram channel metadata.
// Bot tokens are NEVER stored in PostgreSQL — they remain exclusively in the client's DPAPI vault.
type PersonalChannelRecord struct {
	ID                  int64      `json:"id"`
	UserKey             string     `json:"user_key"`
	ChannelID           int64      `json:"channel_id"`
	ChannelTitle        string     `json:"channel_title"`
	ChannelAccessHash   int64      `json:"-"`
	VerifyExpiresAt     *time.Time `json:"verify_expires_at,omitempty"`
	VerifiedAt          *time.Time `json:"verified_at,omitempty"`
	BridgeBotUsername   string     `json:"bridge_bot_username"`
	SyncEnabled         bool       `json:"sync_enabled"`
	SyncDisabledByAdmin bool       `json:"sync_disabled_by_admin"`
	QuarantineReason    string     `json:"quarantine_reason"`
	ConsentAcceptedAt   *time.Time `json:"consent_accepted_at,omitempty"`
	PinnedIndexMsgID    int        `json:"pinned_index_msg_id"`
	ForwardsHourCount   int        `json:"forwards_hour_count"`
	ForwardsDayCount    int        `json:"forwards_day_count"`
	MappedCount         int        `json:"mapped_count"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// ChannelMediaMapRecord maps a server archive (source_channel_id, source_msg_id) onto a user's channel msg_id.
type ChannelMediaMapRecord struct {
	UserChannelID   int64     `json:"user_channel_id"`
	SourceChannelID int64     `json:"source_channel_id"`
	SourceMsgID     int       `json:"source_msg_id"`
	TGDocID         int64     `json:"tg_doc_id"`
	FileSize        int64     `json:"file_size"`
	UserMsgID       int       `json:"user_msg_id"`
	MediaID         int64     `json:"media_id"`
	CreatedAt       time.Time `json:"created_at"`
}

// CreateOrUpdatePendingPersonalChannel stores a 1-time verification code hash (15-min TTL) for userKey.
// optionalChannelID may be 0 when using auto-detection from the Bridge Bot's channel-post listener.
func (s *Store) CreateOrUpdatePendingPersonalChannel(ctx context.Context, userKey string, optionalChannelID int64, codeHash string, expiresAt time.Time, bridgeBotUsername string) error {
	if s == nil || s.pool == nil || userKey == "" {
		return errors.New("database unavailable")
	}
	var chPtr *int64
	if optionalChannelID > 0 {
		chPtr = &optionalChannelID
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO user_personal_channels (
	user_key, channel_id, verify_code_hash, verify_expires_at, bridge_bot_username, updated_at
) VALUES ($1, $2, $3, $4, $5, NOW())
ON CONFLICT (user_key) DO UPDATE SET
	channel_id = CASE
		WHEN user_personal_channels.verified_at IS NULL THEN COALESCE(EXCLUDED.channel_id, user_personal_channels.channel_id)
		ELSE user_personal_channels.channel_id
	END,
	verify_code_hash = EXCLUDED.verify_code_hash,
	verify_expires_at = EXCLUDED.verify_expires_at,
	bridge_bot_username = CASE WHEN EXCLUDED.bridge_bot_username <> '' THEN EXCLUDED.bridge_bot_username ELSE user_personal_channels.bridge_bot_username END,
	updated_at = NOW()`,
		userKey, chPtr, codeHash, expiresAt, bridgeBotUsername)
	return err
}

// FindPendingChannelByCodeHash returns the user_key whose active unexpired verification code matches codeHash.
func (s *Store) FindPendingChannelByCodeHash(ctx context.Context, codeHash string) (string, int64, error) {
	if s == nil || s.pool == nil || codeHash == "" {
		return "", 0, nil
	}
	var userKey string
	var chID *int64
	err := s.pool.QueryRow(ctx, `
SELECT user_key, channel_id
FROM user_personal_channels
WHERE verify_code_hash = $1 AND verify_expires_at IS NOT NULL AND verify_expires_at > NOW()
LIMIT 1`, codeHash).Scan(&userKey, &chID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	var resolved int64
	if chID != nil {
		resolved = *chID
	}
	return userKey, resolved, nil
}

func shouldResetPersonalChannelMap(prevChannelID *int64, nextChannelID int64) bool {
	return prevChannelID != nil && *prevChannelID > 0 && nextChannelID > 0 && *prevChannelID != nextChannelID
}

// ConfirmPersonalChannelVerified marks userKey's private channel verified after ownership code & consent check.
// When switching from a previously linked channel to a different channel_id, stale user_channel_media_map
// rows (whose user_msg_id values belong to the old channel) are deleted first in the same transaction so
// the foreign key constraint user_channel_media_map_user_channel_id_fkey is never violated.
func (s *Store) ConfirmPersonalChannelVerified(ctx context.Context, userKey string, channelID, accessHash int64, title, bridgeBotUsername string) (*PersonalChannelRecord, error) {
	if s == nil || s.pool == nil || userKey == "" || channelID <= 0 {
		return nil, errors.New("invalid personal channel confirmation")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var conflictUser string
	err = tx.QueryRow(ctx, `SELECT user_key FROM user_personal_channels WHERE channel_id = $1 AND user_key <> $2 LIMIT 1`, channelID, userKey).Scan(&conflictUser)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if conflictUser != "" {
		return nil, errors.New("this Telegram channel is already linked to another account")
	}

	var prevChannelID *int64
	err = tx.QueryRow(ctx, `SELECT channel_id FROM user_personal_channels WHERE user_key = $1 FOR UPDATE`, userKey).Scan(&prevChannelID)
	if err != nil {
		return nil, err
	}

	if shouldResetPersonalChannelMap(prevChannelID, channelID) {
		if _, err := tx.Exec(ctx, `DELETE FROM user_channel_media_map WHERE user_channel_id = $1`, *prevChannelID); err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `
UPDATE user_personal_channels SET
	channel_id = $2,
	channel_access_hash = $3,
	channel_title = $4,
	bridge_bot_username = CASE WHEN $5 <> '' THEN $5 ELSE bridge_bot_username END,
	verify_code_hash = '',
	verify_expires_at = NULL,
	verified_at = NOW(),
	consent_accepted_at = NOW(),
	sync_enabled = TRUE,
	pinned_index_msg_id = 0,
	updated_at = NOW()
WHERE user_key = $1`, userKey, channelID, accessHash, title, bridgeBotUsername)
	} else if prevChannelID != nil && *prevChannelID == channelID {
		_, err = tx.Exec(ctx, `
UPDATE user_personal_channels SET
	channel_access_hash = $2,
	channel_title = $3,
	bridge_bot_username = CASE WHEN $4 <> '' THEN $4 ELSE bridge_bot_username END,
	verify_code_hash = '',
	verify_expires_at = NULL,
	verified_at = NOW(),
	consent_accepted_at = NOW(),
	sync_enabled = TRUE,
	updated_at = NOW()
WHERE user_key = $1`, userKey, accessHash, title, bridgeBotUsername)
	} else {
		_, err = tx.Exec(ctx, `
UPDATE user_personal_channels SET
	channel_id = $2,
	channel_access_hash = $3,
	channel_title = $4,
	bridge_bot_username = CASE WHEN $5 <> '' THEN $5 ELSE bridge_bot_username END,
	verify_code_hash = '',
	verify_expires_at = NULL,
	verified_at = NOW(),
	consent_accepted_at = NOW(),
	sync_enabled = TRUE,
	updated_at = NOW()
WHERE user_key = $1`, userKey, channelID, accessHash, title, bridgeBotUsername)
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetPersonalChannelByUserKey(ctx, userKey)
}

func scanPersonalChannel(row pgx.Row) (*PersonalChannelRecord, error) {
	var r PersonalChannelRecord
	var chID *int64
	err := row.Scan(
		&r.ID, &r.UserKey, &chID, &r.ChannelTitle, &r.ChannelAccessHash,
		&r.VerifyExpiresAt, &r.VerifiedAt, &r.BridgeBotUsername,
		&r.SyncEnabled, &r.SyncDisabledByAdmin, &r.QuarantineReason,
		&r.ConsentAcceptedAt, &r.PinnedIndexMsgID,
		&r.ForwardsHourCount, &r.ForwardsDayCount, &r.MappedCount, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if chID != nil {
		r.ChannelID = *chID
	}
	return &r, nil
}

const personalChannelSelectCols = `
SELECT c.id, c.user_key, c.channel_id, c.channel_title, c.channel_access_hash,
       c.verify_expires_at, c.verified_at, c.bridge_bot_username,
       c.sync_enabled, c.sync_disabled_by_admin, c.quarantine_reason,
       c.consent_accepted_at, c.pinned_index_msg_id,
       CASE WHEN c.forwards_hour_reset < NOW() - INTERVAL '1 hour' THEN 0 ELSE c.forwards_hour_count END,
       CASE WHEN c.forwards_day_reset < NOW() - INTERVAL '24 hours' THEN 0 ELSE c.forwards_day_count END,
       COALESCE((SELECT COUNT(*)::int FROM user_channel_media_map m WHERE m.user_channel_id = c.channel_id), 0),
       c.updated_at
FROM user_personal_channels c`

// GetPersonalChannelByUserKey fetches the user's personal channel record (nil if none).
func (s *Store) GetPersonalChannelByUserKey(ctx context.Context, userKey string) (*PersonalChannelRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return nil, nil
	}
	return scanPersonalChannel(s.pool.QueryRow(ctx, personalChannelSelectCols+` WHERE c.user_key = $1`, userKey))
}

// GetPersonalChannelByChannelID fetches a verified personal channel record by raw Telegram channel ID.
func (s *Store) GetPersonalChannelByChannelID(ctx context.Context, channelID int64) (*PersonalChannelRecord, error) {
	if s == nil || s.pool == nil || channelID <= 0 {
		return nil, nil
	}
	return scanPersonalChannel(s.pool.QueryRow(ctx, personalChannelSelectCols+` WHERE c.channel_id = $1 AND c.verified_at IS NOT NULL`, channelID))
}

// ListPersonalChannels returns all verified linked personal channels for Admin UI and listener hydration.
func (s *Store) ListPersonalChannels(ctx context.Context) ([]PersonalChannelRecord, error) {
	if s == nil || s.pool == nil {
		return []PersonalChannelRecord{}, nil
	}
	rows, err := s.pool.Query(ctx, personalChannelSelectCols+` WHERE c.verified_at IS NOT NULL ORDER BY c.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PersonalChannelRecord, 0, 16)
	for rows.Next() {
		rec, err := scanPersonalChannel(rows)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			out = append(out, *rec)
		}
	}
	return out, rows.Err()
}

// SetPersonalChannelAdminQuarantine toggles the Admin kill-switch for vice-versa channel sync.
func (s *Store) SetPersonalChannelAdminQuarantine(ctx context.Context, userKey string, disabled bool, reason string) (*PersonalChannelRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return nil, errors.New("database unavailable")
	}
	_, err := s.pool.Exec(ctx, `
UPDATE user_personal_channels SET
	sync_disabled_by_admin = $2,
	quarantine_reason = $3,
	updated_at = NOW()
WHERE user_key = $1`, userKey, disabled, reason)
	if err != nil {
		return nil, err
	}
	return s.GetPersonalChannelByUserKey(ctx, userKey)
}

// UpdatePersonalChannelPinnedIndex persists the pinned JSON index message ID (metadata only).
func (s *Store) UpdatePersonalChannelPinnedIndex(ctx context.Context, userKey string, pinnedMsgID int) error {
	if s == nil || s.pool == nil || userKey == "" || pinnedMsgID < 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
UPDATE user_personal_channels SET pinned_index_msg_id = $2, updated_at = NOW()
WHERE user_key = $1`, userKey, pinnedMsgID)
	return err
}

// UnlinkPersonalChannel removes the user's linked personal channel and cascades media map cleanup.
func (s *Store) UnlinkPersonalChannel(ctx context.Context, userKey string) (int64, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return 0, nil
	}
	var chID *int64
	_ = s.pool.QueryRow(ctx, `DELETE FROM user_personal_channels WHERE user_key = $1 RETURNING channel_id`, userKey).Scan(&chID)
	if chID != nil {
		return *chID, nil
	}
	return 0, nil
}

// TryConsumeForwardQuota atomically checks and increments hour/day forward counters for userKey.
// Returns (allowed, retryAfterSec, hourUsed, dayUsed, err).
func (s *Store) TryConsumeForwardQuota(ctx context.Context, userKey string, perHour, perDay int) (bool, int, int, int, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return false, 60, 0, 0, errors.New("database unavailable")
	}
	if perHour <= 0 {
		perHour = 30
	}
	if perDay <= 0 {
		perDay = 150
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 60, 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var hrCnt, dayCnt int
	var hrReset, dayReset time.Time
	err = tx.QueryRow(ctx, `
SELECT forwards_hour_count, forwards_hour_reset, forwards_day_count, forwards_day_reset
FROM user_personal_channels
WHERE user_key = $1 AND verified_at IS NOT NULL
FOR UPDATE`, userKey).Scan(&hrCnt, &hrReset, &dayCnt, &dayReset)
	if err != nil {
		return false, 60, 0, 0, err
	}

	now := time.Now().UTC()
	if now.Sub(hrReset) >= time.Hour {
		hrCnt = 0
		hrReset = now
	}
	if now.Sub(dayReset) >= 24*time.Hour {
		dayCnt = 0
		dayReset = now
	}

	if hrCnt >= perHour {
		retry := int((time.Hour - now.Sub(hrReset)).Seconds())
		if retry < 1 {
			retry = 1
		}
		return false, retry, hrCnt, dayCnt, nil
	}
	if dayCnt >= perDay {
		retry := int((24*time.Hour - now.Sub(dayReset)).Seconds())
		if retry < 1 {
			retry = 1
		}
		return false, retry, hrCnt, dayCnt, nil
	}

	hrCnt++
	dayCnt++
	if _, err := tx.Exec(ctx, `
UPDATE user_personal_channels SET
	forwards_hour_count = $2,
	forwards_hour_reset = $3,
	forwards_day_count = $4,
	forwards_day_reset = $5,
	updated_at = NOW()
WHERE user_key = $1`, userKey, hrCnt, hrReset, dayCnt, dayReset); err != nil {
		return false, 60, hrCnt, dayCnt, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, 60, hrCnt, dayCnt, err
	}
	return true, 0, hrCnt, dayCnt, nil
}

// LookupChannelMediaMap checks if (source_channel_id, source_msg_id) is already mapped into userChannelID.
func (s *Store) LookupChannelMediaMap(ctx context.Context, userChannelID, srcChannelID int64, srcMsgID int) (*ChannelMediaMapRecord, error) {
	if s == nil || s.pool == nil || userChannelID <= 0 || srcMsgID <= 0 {
		return nil, nil
	}
	var r ChannelMediaMapRecord
	err := s.pool.QueryRow(ctx, `
SELECT user_channel_id, source_channel_id, source_msg_id, tg_doc_id, file_size, user_msg_id, media_id, created_at
FROM user_channel_media_map
WHERE user_channel_id = $1 AND source_channel_id = $2 AND source_msg_id = $3`,
		userChannelID, srcChannelID, srcMsgID).Scan(
		&r.UserChannelID, &r.SourceChannelID, &r.SourceMsgID, &r.TGDocID, &r.FileSize, &r.UserMsgID, &r.MediaID, &r.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LookupChannelMediaMapByDocID avoids duplicate forwards when the same Telegram Document ID is already present.
func (s *Store) LookupChannelMediaMapByDocID(ctx context.Context, userChannelID, docID int64) (*ChannelMediaMapRecord, error) {
	if s == nil || s.pool == nil || userChannelID <= 0 || docID <= 0 {
		return nil, nil
	}
	var r ChannelMediaMapRecord
	err := s.pool.QueryRow(ctx, `
SELECT user_channel_id, source_channel_id, source_msg_id, tg_doc_id, file_size, user_msg_id, media_id, created_at
FROM user_channel_media_map
WHERE user_channel_id = $1 AND tg_doc_id = $2
LIMIT 1`, userChannelID, docID).Scan(
		&r.UserChannelID, &r.SourceChannelID, &r.SourceMsgID, &r.TGDocID, &r.FileSize, &r.UserMsgID, &r.MediaID, &r.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// UpsertChannelMediaMap stores the mapping between a catalog source message and the user's private channel msg_id.
func (s *Store) UpsertChannelMediaMap(ctx context.Context, rec ChannelMediaMapRecord) error {
	if s == nil || s.pool == nil || rec.UserChannelID <= 0 || rec.SourceMsgID <= 0 || rec.UserMsgID <= 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO user_channel_media_map (
	user_channel_id, source_channel_id, source_msg_id, tg_doc_id, file_size, user_msg_id, media_id, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
ON CONFLICT (user_channel_id, source_channel_id, source_msg_id) DO UPDATE SET
	tg_doc_id = CASE WHEN EXCLUDED.tg_doc_id > 0 THEN EXCLUDED.tg_doc_id ELSE user_channel_media_map.tg_doc_id END,
	file_size = CASE WHEN EXCLUDED.file_size > 0 THEN EXCLUDED.file_size ELSE user_channel_media_map.file_size END,
	user_msg_id = EXCLUDED.user_msg_id,
	media_id = CASE WHEN EXCLUDED.media_id > 0 THEN EXCLUDED.media_id ELSE user_channel_media_map.media_id END`,
		rec.UserChannelID, rec.SourceChannelID, rec.SourceMsgID, rec.TGDocID, rec.FileSize, rec.UserMsgID, rec.MediaID)
	return err
}

// DeleteChannelMediaMapByUserMsgID cleans stale map entries when a user deletes a message from their private channel.
func (s *Store) DeleteChannelMediaMapByUserMsgID(ctx context.Context, userChannelID int64, userMsgID int) error {
	if s == nil || s.pool == nil || userChannelID <= 0 || userMsgID <= 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM user_channel_media_map WHERE user_channel_id = $1 AND user_msg_id = $2`, userChannelID, userMsgID)
	return err
}
