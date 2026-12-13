package db

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ClusterBotRecord stores an encrypted Telegram bot token managed by Main's Central Bot Pool.
type ClusterBotRecord struct {
	BotID          string     `json:"bot_id"`
	Username       string     `json:"username,omitempty"`
	EncryptedToken string     `json:"-"`
	PinnedNode     string     `json:"pinned_node,omitempty"`
	LeasedNode     string     `json:"leased_node,omitempty"`
	LastNode       string     `json:"last_node,omitempty"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at,omitempty"`
	Enabled        bool       `json:"enabled"`
	PromoStatus    string     `json:"promo_status,omitempty"`
	Notes          string     `json:"notes,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func normPoolNodeURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

// UpsertClusterBotToken registers or updates an encrypted cluster bot token.
// Existing active leases are preserved unless pinned_node restricts ownership cleanly.
func (s *Store) UpsertClusterBotToken(ctx context.Context, rec ClusterBotRecord) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres unavailable")
	}
	botID := strings.TrimSpace(rec.BotID)
	if botID == "" || strings.TrimSpace(rec.EncryptedToken) == "" {
		return errors.New("bot_id and encrypted_token are required")
	}
	pinned := normPoolNodeURL(rec.PinnedNode)
	promoStatus := strings.TrimSpace(rec.PromoStatus)
	if promoStatus == "" {
		promoStatus = "ready"
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO cluster_bot_tokens (bot_id, username, encrypted_token, pinned_node, enabled, promo_status, notes, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
ON CONFLICT (bot_id) DO UPDATE SET
	username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE cluster_bot_tokens.username END,
	encrypted_token = EXCLUDED.encrypted_token,
	pinned_node = CASE WHEN $8 THEN EXCLUDED.pinned_node ELSE cluster_bot_tokens.pinned_node END,
	enabled = EXCLUDED.enabled,
	promo_status = CASE WHEN $9 <> '' THEN EXCLUDED.promo_status ELSE cluster_bot_tokens.promo_status END,
	notes = CASE WHEN EXCLUDED.notes <> '' THEN EXCLUDED.notes ELSE cluster_bot_tokens.notes END,
	updated_at = NOW()`,
		botID,
		strings.TrimPrefix(strings.TrimSpace(rec.Username), "@"),
		rec.EncryptedToken,
		pinned,
		rec.Enabled,
		promoStatus,
		strings.TrimSpace(rec.Notes),
		pinned != "",
		strings.TrimSpace(rec.PromoStatus),
	)
	return err
}

// ListClusterBotTokens lists every centrally managed cluster bot token record (excluding secrets).
func (s *Store) ListClusterBotTokens(ctx context.Context) ([]ClusterBotRecord, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT bot_id, username, encrypted_token, pinned_node, leased_node, last_node, lease_expires_at, enabled, promo_status, notes, created_at, updated_at
FROM cluster_bot_tokens
ORDER BY bot_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ClusterBotRecord
	for rows.Next() {
		var r ClusterBotRecord
		if err := rows.Scan(
			&r.BotID, &r.Username, &r.EncryptedToken, &r.PinnedNode,
			&r.LeasedNode, &r.LastNode, &r.LeaseExpiresAt, &r.Enabled, &r.PromoStatus, &r.Notes,
			&r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return out, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetClusterBotToken loads one bot record by bot_id.
func (s *Store) GetClusterBotToken(ctx context.Context, botID string) (*ClusterBotRecord, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	var r ClusterBotRecord
	err := s.pool.QueryRow(ctx, `
SELECT bot_id, username, encrypted_token, pinned_node, leased_node, last_node, lease_expires_at, enabled, promo_status, notes, created_at, updated_at
FROM cluster_bot_tokens
WHERE bot_id = $1`, strings.TrimSpace(botID)).Scan(
		&r.BotID, &r.Username, &r.EncryptedToken, &r.PinnedNode,
		&r.LeasedNode, &r.LastNode, &r.LeaseExpiresAt, &r.Enabled, &r.PromoStatus, &r.Notes,
		&r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// DeleteClusterBotToken deletes a bot token record from PostgreSQL.
func (s *Store) DeleteClusterBotToken(ctx context.Context, botID string) (bool, error) {
	if s == nil || s.pool == nil {
		return false, nil
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM cluster_bot_tokens WHERE bot_id = $1`, strings.TrimSpace(botID))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// SetClusterBotEnabled enables or disables a managed bot token, clearing any lease when disabled.
func (s *Store) SetClusterBotEnabled(ctx context.Context, botID string, enabled bool) (bool, error) {
	if s == nil || s.pool == nil {
		return false, nil
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET enabled = $2,
    leased_node = CASE WHEN $2 THEN leased_node ELSE '' END,
    lease_expires_at = CASE WHEN $2 THEN lease_expires_at ELSE NULL END,
    updated_at = NOW()
WHERE bot_id = $1`, strings.TrimSpace(botID), enabled)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// SetClusterBotPinnedNode updates pinned_node for a token in the pool.
func (s *Store) SetClusterBotPinnedNode(ctx context.Context, botID, pinnedNode string) (bool, error) {
	if s == nil || s.pool == nil {
		return false, nil
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET pinned_node = $2, updated_at = NOW()
WHERE bot_id = $1`, strings.TrimSpace(botID), normPoolNodeURL(pinnedNode))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// AcquireBotLeases atomically leases up to count available bot tokens for nodeURL using
// FOR UPDATE SKIP LOCKED, prioritizing pinned tokens and previous session-cache affinity (last_node).
func (s *Store) AcquireBotLeases(ctx context.Context, nodeURL string, count int, ttl time.Duration, now time.Time) ([]ClusterBotRecord, error) {
	if s == nil || s.pool == nil || count <= 0 {
		return nil, nil
	}
	target := normPoolNodeURL(nodeURL)
	if target == "" {
		return nil, errors.New("nodeURL is required")
	}
	if ttl <= 0 {
		ttl = 120 * time.Second
	}
	nowUTC := now.UTC()
	exp := nowUTC.Add(ttl)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
SELECT bot_id, username, encrypted_token, pinned_node, leased_node, last_node, lease_expires_at, enabled, promo_status, notes, created_at, updated_at
FROM cluster_bot_tokens
WHERE enabled = TRUE
  AND (pinned_node = '' OR pinned_node = $1)
  AND (leased_node = '' OR lease_expires_at IS NULL OR lease_expires_at <= $2)
ORDER BY
  (pinned_node = $1) DESC,
  (last_node = $1) DESC,
  COALESCE(lease_expires_at, '1970-01-01T00:00:00Z'::timestamptz) ASC,
  bot_id ASC
LIMIT $3
FOR UPDATE SKIP LOCKED`, target, nowUTC, count)
	if err != nil {
		return nil, err
	}
	var picked []ClusterBotRecord
	for rows.Next() {
		var r ClusterBotRecord
		if sErr := rows.Scan(
			&r.BotID, &r.Username, &r.EncryptedToken, &r.PinnedNode,
			&r.LeasedNode, &r.LastNode, &r.LeaseExpiresAt, &r.Enabled, &r.PromoStatus, &r.Notes,
			&r.CreatedAt, &r.UpdatedAt,
		); sErr != nil {
			rows.Close()
			return nil, sErr
		}
		picked = append(picked, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return nil, tx.Commit(ctx)
	}

	ids := make([]string, len(picked))
	for i := range picked {
		ids[i] = picked[i].BotID
		picked[i].LeasedNode = target
		picked[i].LastNode = target
		picked[i].LeaseExpiresAt = &exp
	}
	if _, err := tx.Exec(ctx, `
UPDATE cluster_bot_tokens
SET leased_node = $1,
    last_node = $1,
    lease_expires_at = $2,
    updated_at = NOW()
WHERE bot_id = ANY($3)`, target, exp, ids); err != nil {
		return nil, err
	}
	return picked, tx.Commit(ctx)
}

// RenewNodeBotLeases refreshes lease_expires_at only for bot_ids still reported live by nodeURL.
func (s *Store) RenewNodeBotLeases(ctx context.Context, nodeURL string, activeBotIDs []string, ttl time.Duration, now time.Time) error {
	if s == nil || s.pool == nil || len(activeBotIDs) == 0 {
		return nil
	}
	target := normPoolNodeURL(nodeURL)
	if target == "" {
		return nil
	}
	if ttl <= 0 {
		ttl = 120 * time.Second
	}
	exp := now.UTC().Add(ttl)
	_, err := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET lease_expires_at = $2,
    last_node = $1,
    updated_at = NOW()
WHERE leased_node = $1 AND enabled = TRUE AND bot_id = ANY($3)`, target, exp, activeBotIDs)
	return err
}

// ReleaseBotLease releases botID held by nodeURL back to the available pool while retaining last_node affinity.
func (s *Store) ReleaseBotLease(ctx context.Context, nodeURL, botID string) error {
	if s == nil || s.pool == nil {
		return nil
	}
	target := normPoolNodeURL(nodeURL)
	_, err := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET leased_node = '',
    lease_expires_at = NULL,
    last_node = CASE WHEN $1 <> '' THEN $1 ELSE last_node END,
    updated_at = NOW()
WHERE bot_id = $2 AND ($1 = '' OR leased_node = $1)`, target, strings.TrimSpace(botID))
	return err
}

// ExpireStaleBotLeases frees expired leases back into the central pool cleanly.
func (s *Store) ExpireStaleBotLeases(ctx context.Context, now time.Time) (int64, error) {
	if s == nil || s.pool == nil {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET leased_node = '',
    lease_expires_at = NULL,
    updated_at = NOW()
WHERE leased_node <> '' AND (lease_expires_at IS NULL OR lease_expires_at <= $1)`, now.UTC())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ClearNodeBotLeasesAndPins releases active bot leases and clears pinned_node assignments for a removed node URL.
func (s *Store) ClearNodeBotLeasesAndPins(ctx context.Context, nodeURL string) (released int64, unpinned int64, err error) {
	if s == nil || s.pool == nil {
		return 0, 0, nil
	}
	target := normPoolNodeURL(nodeURL)
	if target == "" {
		return 0, 0, nil
	}
	relTag, relErr := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET leased_node = '',
    lease_expires_at = NULL,
    last_node = $1,
    updated_at = NOW()
WHERE LOWER(leased_node) = LOWER($1)`, target)
	if relErr != nil {
		return 0, 0, relErr
	}
	pinTag, pinErr := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET pinned_node = '',
    updated_at = NOW()
WHERE LOWER(pinned_node) = LOWER($1)`, target)
	if pinErr != nil {
		return relTag.RowsAffected(), 0, pinErr
	}
	return relTag.RowsAffected(), pinTag.RowsAffected(), nil
}
