package state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	"tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
)

const (
	defaultLeaseTTL         = 120 * time.Second
	defaultReconcileTick    = 10 * time.Second
	defaultStreamAnchorBots = 5
	defaultHybridAnchorBots = 3
	defaultMaxBotsPerNode   = 12
)

// BotTokenStore defines the PostgreSQL lease and encrypted token operations used by BotPoolController.
type BotTokenStore interface {
	UpsertClusterBotToken(ctx context.Context, rec db.ClusterBotRecord) error
	ListClusterBotTokens(ctx context.Context) ([]db.ClusterBotRecord, error)
	GetClusterBotToken(ctx context.Context, botID string) (*db.ClusterBotRecord, error)
	DeleteClusterBotToken(ctx context.Context, botID string) (bool, error)
	SetClusterBotEnabled(ctx context.Context, botID string, enabled bool) (bool, error)
	SetClusterBotPinnedNode(ctx context.Context, botID, pinnedNode string) (bool, error)
	AcquireBotLeases(ctx context.Context, nodeURL string, count int, ttl time.Duration, now time.Time) ([]db.ClusterBotRecord, error)
	RenewNodeBotLeases(ctx context.Context, nodeURL string, activeBotIDs []string, ttl time.Duration, now time.Time) error
	ReleaseBotLease(ctx context.Context, nodeURL, botID string) error
	ExpireStaleBotLeases(ctx context.Context, now time.Time) (int64, error)
}

// AssignedBotToken represents a single bot assignment pushed to or pulled by a worker node.
type AssignedBotToken struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

// BotPoolTokenView is the safe, secret-free JSON view of a managed bot record for Admin UI.
type BotPoolTokenView struct {
	BotID          string     `json:"bot_id"`
	Username       string     `json:"username,omitempty"`
	PinnedNode     string     `json:"pinned_node,omitempty"`
	LeasedNode     string     `json:"leased_node,omitempty"`
	LastNode       string     `json:"last_node,omitempty"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at,omitempty"`
	Enabled        bool       `json:"enabled"`
	PromoStatus    string     `json:"promo_status,omitempty"`
	Notes          string     `json:"notes,omitempty"`
	CreatedAt      time.Time  `json:"created_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at,omitempty"`
}

// BotPoolSummary summarizes central bot pool capacity and live leases for /api/overview and /api/bot-pool.
type BotPoolSummary struct {
	Enabled         bool               `json:"enabled"`
	TotalTokens     int                `json:"total_tokens"`
	EnabledTokens   int                `json:"enabled_tokens"`
	LeasedTokens    int                `json:"leased_tokens"`
	FreeTokens      int                `json:"free_tokens"`
	VPSLoadPct      int                `json:"vps_load_pct"`
	StandbyPrearmed bool               `json:"standby_prearmed"`
	StandbySpill    bool               `json:"standby_spill"`
	ReconcileCount  int64              `json:"reconcile_count"`
	LastReconcileAt *time.Time         `json:"last_reconcile_at,omitempty"`
	Tokens          []BotPoolTokenView `json:"tokens"`
}

// WorkerBotRPC abstracts signed Main -> Worker bot assign/release calls for testing.
type WorkerBotRPC interface {
	AssignBots(ctx context.Context, nodeURL string, bots []AssignedBotToken) error
	ReleaseBots(ctx context.Context, nodeURL string, botIDs []string) error
}

// BotPoolController runs on Main to manage encrypted Telegram bot token leases across worker nodes
// ("assign only as needed"), prevent split-brain dual logins, and scale pools on load or FLOOD_WAIT.
type BotPoolController struct {
	store     BotTokenStore
	cfg       *config.Config
	signer    *crypto.Signer
	nodes     *NodePool
	log       *zap.Logger
	rpc       WorkerBotRPC
	nowFn     func() time.Time
	leaseTTL  time.Duration
	interval  time.Duration
	notifyCh  chan struct{}
	cancelMu   sync.Mutex
	mu         sync.Mutex
	lastBusy   map[string]time.Time // tracks last non-idle/cooldown timestamp per node for release hold
	rpcBackoff map[string]time.Time // throttles retries after failed worker assign RPCs (e.g. stale 405)
	reconCnt   int64
	lastRunAt  time.Time
}

// NewBotPoolController creates a central bot pool controller on Main.
func NewBotPoolController(store BotTokenStore, cfg *config.Config, signer *crypto.Signer, nodes *NodePool, log *zap.Logger) *BotPoolController {
	if log == nil {
		log = zap.NewNop()
	}
	ctrl := &BotPoolController{
		store:      store,
		cfg:        cfg,
		signer:     signer,
		nodes:      nodes,
		log:        log.Named("botpool"),
		nowFn:      time.Now,
		leaseTTL:   defaultLeaseTTL,
		interval:   defaultReconcileTick,
		notifyCh:   make(chan struct{}, 1),
		lastBusy:   make(map[string]time.Time),
		rpcBackoff: make(map[string]time.Time),
	}
	ctrl.rpc = &httpWorkerBotRPC{
		signer: signer,
		client: &http.Client{Timeout: 35 * time.Second},
	}
	return ctrl
}

// Start launches the periodic reconciliation loop until ctx is canceled.
func (c *BotPoolController) Start(ctx context.Context) {
	if c == nil {
		return
	}
	go func() {
		// Brief startup grace so initial heartbeats/probes populate node statuses before reconciling.
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		case <-c.notifyCh:
		}
		_ = c.ReconcileOnce(ctx)

		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = c.ReconcileOnce(ctx)
			case <-c.notifyCh:
				_ = c.ReconcileOnce(ctx)
			}
		}
	}()
}

// Notify triggers an out-of-band asynchronous reconcile pass cleanly (non-blocking).
func (c *BotPoolController) Notify() {
	if c == nil {
		return
	}
	select {
	case c.notifyCh <- struct{}{}:
	default:
	}
}

// NotifyHeartbeat triggers reconciliation promptly when a node reports cooldown, surge, or standby wakeup.
func (c *BotPoolController) NotifyHeartbeat(hb HeartbeatPayload) {
	if c == nil {
		return
	}
	if hb.BotCooldown > 0 ||
		(hb.BotReady > 0 && hb.ActiveStreams > int64(hb.BotReady)*2) ||
		(hb.MaxConcurrentStreams > 0 && hb.ActiveStreams*100 >= int64(hb.MaxConcurrentStreams)*60) {
		c.Notify()
		return
	}
	if c.nodes != nil && c.nodes.NeedStandbyPrearm() {
		c.Notify()
	}
}

// Summary returns safe metadata about all centrally managed tokens and leases for Admin UI.
func (c *BotPoolController) Summary(ctx context.Context) BotPoolSummary {
	out := BotPoolSummary{
		Tokens: []BotPoolTokenView{},
	}
	if c == nil || c.cfg == nil {
		return out
	}
	out.Enabled = c.cfg.IsBotPoolEnabled()
	if c.nodes != nil {
		out.VPSLoadPct = c.nodes.VPSLoadPct()
		out.StandbyPrearmed = c.nodes.NeedStandbyPrearm()
		out.StandbySpill = c.nodes.StandbySpillActive()
	}
	c.mu.Lock()
	out.ReconcileCount = c.reconCnt
	if !c.lastRunAt.IsZero() {
		t := c.lastRunAt
		out.LastReconcileAt = &t
	}
	c.mu.Unlock()

	if c.store == nil {
		return out
	}
	recs, err := c.store.ListClusterBotTokens(ctx)
	if err != nil {
		return out
	}
	now := c.nowFn().UTC()
	out.TotalTokens = len(recs)
	views := make([]BotPoolTokenView, 0, len(recs))
	for _, r := range recs {
		if r.Enabled {
			out.EnabledTokens++
		}
		activelyLeased := r.LeasedNode != "" && (r.LeaseExpiresAt == nil || r.LeaseExpiresAt.After(now))
		if activelyLeased {
			out.LeasedTokens++
		} else if r.Enabled {
			out.FreeTokens++
		}
		views = append(views, BotPoolTokenView{
			BotID:          r.BotID,
			Username:       r.Username,
			PinnedNode:     r.PinnedNode,
			LeasedNode:     r.LeasedNode,
			LastNode:       r.LastNode,
			LeaseExpiresAt: r.LeaseExpiresAt,
			Enabled:        r.Enabled,
			PromoStatus:    r.PromoStatus,
			Notes:          r.Notes,
			CreatedAt:      r.CreatedAt,
			UpdatedAt:      r.UpdatedAt,
		})
	}
	out.Tokens = views
	return out
}

// UpsertPlaintextToken validates, AES-GCM encrypts, and stores a Telegram bot token in PostgreSQL.
func (c *BotPoolController) UpsertPlaintextToken(ctx context.Context, rawToken, username, pinnedNode, notes string, enabled bool) (string, error) {
	if c == nil || c.store == nil || c.cfg == nil {
		return "", errors.New("bot pool controller unavailable")
	}
	botID, ok := crypto.ParseBotIDFromToken(rawToken)
	if !ok {
		return "", errors.New("invalid bot token format (expected <numeric_id>:<secret>)")
	}
	enc, err := crypto.EncryptSecretAESGCM([]byte(c.cfg.SecretKey), strings.TrimSpace(rawToken))
	if err != nil {
		return "", err
	}
	rec := db.ClusterBotRecord{
		BotID:          botID,
		Username:       strings.TrimPrefix(strings.TrimSpace(username), "@"),
		EncryptedToken: enc,
		PinnedNode:     strings.TrimRight(strings.TrimSpace(pinnedNode), "/"),
		Enabled:        enabled,
		Notes:          strings.TrimSpace(notes),
	}
	if err := c.store.UpsertClusterBotToken(ctx, rec); err != nil {
		return "", err
	}
	c.Notify()
	return botID, nil
}

// DeleteToken revokes any live lease from its worker cleanly and deletes the row from PostgreSQL.
func (c *BotPoolController) DeleteToken(ctx context.Context, botID string) (bool, error) {
	if c == nil || c.store == nil {
		return false, errors.New("bot pool controller unavailable")
	}
	rec, err := c.store.GetClusterBotToken(ctx, botID)
	if err != nil {
		return false, err
	}
	if rec != nil && rec.LeasedNode != "" && c.rpc != nil {
		_ = c.rpc.ReleaseBots(ctx, rec.LeasedNode, []string{rec.BotID})
	}
	return c.store.DeleteClusterBotToken(ctx, botID)
}

// SetEnabled enables or disables a bot token, immediately draining it off any active node when disabled.
func (c *BotPoolController) SetEnabled(ctx context.Context, botID string, enabled bool) (bool, error) {
	if c == nil || c.store == nil {
		return false, errors.New("bot pool controller unavailable")
	}
	if !enabled {
		if rec, err := c.store.GetClusterBotToken(ctx, botID); err == nil && rec != nil && rec.LeasedNode != "" && c.rpc != nil {
			_ = c.rpc.ReleaseBots(ctx, rec.LeasedNode, []string{rec.BotID})
		}
	}
	ok, err := c.store.SetClusterBotEnabled(ctx, botID, enabled)
	if ok {
		c.Notify()
	}
	return ok, err
}

// SetPinnedNode pins or unpins botID to/from a specific node URL cleanly.
func (c *BotPoolController) SetPinnedNode(ctx context.Context, botID, pinnedNode string) (bool, error) {
	if c == nil || c.store == nil {
		return false, errors.New("bot pool controller unavailable")
	}
	ok, err := c.store.SetClusterBotPinnedNode(ctx, botID, pinnedNode)
	if ok {
		c.Notify()
	}
	return ok, err
}

// DrainToken gracefully drains botID off its currently leased worker without disabling it,
// returning it immediately to Free Warm availability in PostgreSQL.
func (c *BotPoolController) DrainToken(ctx context.Context, botID string) (bool, error) {
	if c == nil || c.store == nil {
		return false, errors.New("bot pool controller unavailable")
	}
	rec, err := c.store.GetClusterBotToken(ctx, botID)
	if err != nil {
		return false, err
	}
	if rec == nil {
		return false, nil
	}
	if rec.LeasedNode != "" {
		if c.rpc != nil {
			if rErr := c.rpc.ReleaseBots(ctx, rec.LeasedNode, []string{rec.BotID}); rErr != nil {
				return false, rErr
			}
		}
		if relErr := c.store.ReleaseBotLease(ctx, rec.LeasedNode, rec.BotID); relErr != nil {
			return false, relErr
		}
		c.Notify()
	}
	return true, nil
}

// ReleaseAndUnpinNode releases all bot leases and pinned assignments referencing nodeURL cleanly.
func (c *BotPoolController) ReleaseAndUnpinNode(ctx context.Context, nodeURL string) (int64, int64, error) {
	if c == nil || c.store == nil {
		return 0, 0, nil
	}
	target := strings.TrimRight(strings.TrimSpace(nodeURL), "/")
	if target == "" {
		return 0, 0, nil
	}
	tokens, err := c.store.ListClusterBotTokens(ctx)
	if err != nil {
		return 0, 0, err
	}
	var leasedIDs, pinnedIDs []string
	for _, t := range tokens {
		if strings.EqualFold(strings.TrimRight(t.LeasedNode, "/"), target) {
			leasedIDs = append(leasedIDs, t.BotID)
		}
		if strings.EqualFold(strings.TrimRight(t.PinnedNode, "/"), target) {
			pinnedIDs = append(pinnedIDs, t.BotID)
		}
	}
	if len(leasedIDs) > 0 && c.rpc != nil {
		rCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = c.rpc.ReleaseBots(rCtx, target, leasedIDs)
		cancel()
	}

	type bulkNodeCleaner interface {
		ClearNodeBotLeasesAndPins(ctx context.Context, nodeURL string) (int64, int64, error)
	}
	var released, unpinned int64
	if bc, ok := c.store.(bulkNodeCleaner); ok {
		rel, unp, cErr := bc.ClearNodeBotLeasesAndPins(ctx, target)
		if cErr != nil {
			return 0, 0, cErr
		}
		released, unpinned = rel, unp
	} else {
		for _, id := range leasedIDs {
			if rErr := c.store.ReleaseBotLease(ctx, target, id); rErr == nil {
				released++
			}
		}
		for _, id := range pinnedIDs {
			if ok, pErr := c.store.SetClusterBotPinnedNode(ctx, id, ""); pErr == nil && ok {
				unpinned++
			}
		}
	}
	c.Notify()
	return released, unpinned, nil
}

// BootstrapNode leases (or returns existing live leases for) the initial anchor bots for nodeURL
// when a worker starts up and calls GET /internal/cluster/bots/bootstrap.
func (c *BotPoolController) BootstrapNode(ctx context.Context, nodeURL string, requestedAnchor int) ([]AssignedBotToken, error) {
	if c == nil || c.store == nil || c.cfg == nil {
		return nil, errors.New("bot pool controller unavailable")
	}
	if !c.cfg.IsBotPoolEnabled() {
		return []AssignedBotToken{}, nil
	}
	norm := strings.TrimRight(strings.TrimSpace(nodeURL), "/")
	if norm == "" {
		return nil, errors.New("node URL is required")
	}

	tier, known := "", false
	if c.nodes != nil {
		tier, known = c.nodes.TierOf(norm)
	}
	if !known {
		return nil, fmt.Errorf("unregistered worker node URL: %s", norm)
	}

	now := c.nowFn().UTC()
	_, _ = c.store.ExpireStaleBotLeases(ctx, now)

	// Standby nodes stay at 0 bots on cold startup unless cluster load >= prearm threshold.
	if tier == NodeTierStandby && c.nodes != nil && !c.nodes.NeedStandbyPrearm() {
		if all, err := c.store.ListClusterBotTokens(ctx); err == nil {
			for _, r := range all {
				if strings.EqualFold(r.LeasedNode, norm) {
					_ = c.store.ReleaseBotLease(ctx, norm, r.BotID)
				}
			}
		}
		return []AssignedBotToken{}, nil
	}

	desired := c.desiredAnchorForTier(tier, requestedAnchor)
	if desired <= 0 {
		return []AssignedBotToken{}, nil
	}

	all, err := c.store.ListClusterBotTokens(ctx)
	if err != nil {
		return nil, err
	}
	var current []db.ClusterBotRecord
	for _, r := range all {
		if r.Enabled && strings.EqualFold(r.LeasedNode, norm) && (r.LeaseExpiresAt == nil || r.LeaseExpiresAt.After(now)) {
			current = append(current, r)
		}
	}

	if len(current) > 0 {
		ids := make([]string, len(current))
		for i, r := range current {
			ids[i] = r.BotID
		}
		_ = c.store.RenewNodeBotLeases(ctx, norm, ids, c.leaseTTL, now)
	}

	if need := desired - len(current); need > 0 {
		leased, err := c.store.AcquireBotLeases(ctx, norm, need, c.leaseTTL, now)
		if err != nil {
			return nil, err
		}
		current = append(current, leased...)
	}

	return c.decryptRecords(current)
}

// ReconcileOnce runs a single lease synchronization, scale-up, scale-down, and split-brain cleanup cycle.
func (c *BotPoolController) ReconcileOnce(ctx context.Context) error {
	if c == nil || c.store == nil || c.cfg == nil || c.nodes == nil {
		return nil
	}
	if !c.cfg.IsBotPoolEnabled() {
		return nil
	}
	c.cancelMu.Lock()
	defer c.cancelMu.Unlock()

	now := c.nowFn().UTC()
	if _, err := c.store.ExpireStaleBotLeases(ctx, now); err != nil {
		return err
	}

	statuses := c.nodes.Statuses()
	prearm := c.nodes.NeedStandbyPrearm()
	spill := c.nodes.StandbySpillActive()
	_, _, releaseHold, _, _ := c.cfg.GetElasticPolicy()
	if releaseHold <= 0 {
		releaseHold = 300 * time.Second
	}

	statusByURL := make(map[string]RemoteNodeStatus, len(statuses))
	for _, st := range statuses {
		statusByURL[st.URL] = st
	}

	// 1. Renew live leases reported in node heartbeats and inspect PostgreSQL table state.
	recs, err := c.store.ListClusterBotTokens(ctx)
	if err != nil {
		return err
	}
	dbByID := make(map[string]db.ClusterBotRecord, len(recs))
	leasedByNode := make(map[string][]db.ClusterBotRecord)
	freeCount := 0
	for _, r := range recs {
		dbByID[r.BotID] = r
		if r.LeasedNode != "" && (r.LeaseExpiresAt == nil || r.LeaseExpiresAt.After(now)) && r.Enabled {
			leasedByNode[r.LeasedNode] = append(leasedByNode[r.LeasedNode], r)
		} else if r.Enabled && r.LeasedNode == "" {
			freeCount++
		}
	}

	for _, st := range statuses {
		if !st.Healthy && len(st.LeasedBotIDs) == 0 {
			continue
		}
		if len(st.LeasedBotIDs) == 0 {
			continue
		}
		var validIDs []string
		var rogueIDs []string
		for _, id := range st.LeasedBotIDs {
			rec, exists := dbByID[id]
			if !exists || !rec.Enabled || !strings.EqualFold(rec.LeasedNode, st.URL) {
				rogueIDs = append(rogueIDs, id)
				continue
			}
			validIDs = append(validIDs, id)
		}
		if len(rogueIDs) > 0 && c.rpc != nil {
			// Single-owner guarantee: instruct worker to drop disabled/revoked/foreign-owned bots cleanly.
			if rErr := c.rpc.ReleaseBots(ctx, st.URL, rogueIDs); rErr != nil {
				c.log.Warn("Revoke rogue bot on worker failed", zap.String("node", st.URL), zap.Strings("bots", rogueIDs), zap.Error(rErr))
			}
		}
		if len(validIDs) > 0 {
			_ = c.store.RenewNodeBotLeases(ctx, st.URL, validIDs, c.leaseTTL, now)
		}
	}

	// Re-read authoritative leases after renewals so desired/actual calculations stay exact.
	recs, err = c.store.ListClusterBotTokens(ctx)
	if err != nil {
		return err
	}
	leasedByNode = make(map[string][]db.ClusterBotRecord)
	freeCount = 0
	for _, r := range recs {
		if r.LeasedNode != "" && (r.LeaseExpiresAt == nil || r.LeaseExpiresAt.After(now)) && r.Enabled {
			leasedByNode[r.LeasedNode] = append(leasedByNode[r.LeasedNode], r)
		} else if r.Enabled && r.LeasedNode == "" {
			freeCount++
		}
	}

	// 2. Push any unattached DB leases down to healthy workers (e.g. if a worker missed an assign RPC).
	for nodeURL, held := range leasedByNode {
		st, ok := statusByURL[nodeURL]
		if !ok || (!st.Healthy && st.Tier != NodeTierStandby) {
			continue
		}
		if st.Tier == NodeTierStandby && !prearm {
			continue
		}
		runningSet := make(map[string]struct{}, len(st.LeasedBotIDs))
		for _, id := range st.LeasedBotIDs {
			runningSet[id] = struct{}{}
		}
		var missing []db.ClusterBotRecord
		for _, r := range held {
			if _, ok := runningSet[r.BotID]; !ok {
				missing = append(missing, r)
			}
		}
		if len(missing) > 0 && c.rpc != nil {
			if bots, dErr := c.decryptRecords(missing); dErr == nil && len(bots) > 0 {
				if aErr := c.rpc.AssignBots(ctx, nodeURL, bots); aErr != nil {
					c.log.Warn("Sync missing leased bots to worker failed", zap.String("node", nodeURL), zap.Error(aErr))
				}
			}
		}
	}

	// 3. Reclaim surplus or deactivated-standby bots BEFORE acquiring new leases (lets standby reclaim idle VPS surplus if pool is tight).
	for _, st := range statuses {
		held := leasedByNode[st.URL]
		if len(held) == 0 && len(st.LeasedBotIDs) == 0 {
			continue
		}
		if st.Tier == NodeTierStandby {
			if !prearm && len(held) > 0 {
				releaseIDs := recordBotIDs(held)
				if c.rpc == nil || c.rpc.ReleaseBots(ctx, st.URL, releaseIDs) == nil {
					for _, id := range releaseIDs {
						_ = c.store.ReleaseBotLease(ctx, st.URL, id)
					}
					delete(leasedByNode, st.URL)
					freeCount += len(releaseIDs)
				}
			}
			continue
		}

		anchor := c.desiredAnchorForTier(st.Tier, st.AnchorBots)
		keepCount := anchor
		if st.ActiveStreams > 0 {
			if sk := int(st.ActiveStreams) + 1; sk > keepCount {
				keepCount = sk
			}
		}
		isBusyOrHot := !st.Healthy || st.InflightChunks > 0 || st.BotCooldown > 0 || len(held) <= keepCount
		if isBusyOrHot {
			c.mu.Lock()
			c.lastBusy[st.URL] = now
			c.mu.Unlock()
			continue
		}

		c.mu.Lock()
		lastActive, seen := c.lastBusy[st.URL]
		if !seen {
			c.lastBusy[st.URL] = now
			c.mu.Unlock()
			continue
		}
		c.mu.Unlock()

		if now.Sub(lastActive) < releaseHold && !(prearm && freeCount == 0 && st.ActiveStreams == 0) {
			continue
		}

		// Eligible to release unpinned surplus above keepCount cleanly.
		var releaseIDs []string
		for i := len(held) - 1; i >= 0 && len(held)-len(releaseIDs) > keepCount; i-- {
			if strings.EqualFold(held[i].PinnedNode, st.URL) {
				continue
			}
			releaseIDs = append(releaseIDs, held[i].BotID)
		}
		if len(releaseIDs) > 0 && c.rpc != nil {
			if err := c.rpc.ReleaseBots(ctx, st.URL, releaseIDs); err != nil {
				c.log.Warn("Release idle surplus bots RPC failed", zap.String("node", st.URL), zap.Strings("bots", releaseIDs), zap.Error(err))
			} else {
				for _, id := range releaseIDs {
					_ = c.store.ReleaseBotLease(ctx, st.URL, id)
				}
				freeCount += len(releaseIDs)
				c.log.Info("Released idle surplus bots back to pool", zap.String("node", st.URL), zap.Strings("bots", releaseIDs))
			}
		}
	}

	// 4. Calculate demand and assign anchor / scale-up / standby prearm bots.
	type demandTarget struct {
		st      RemoteNodeStatus
		needed  int
		urgency int
	}
	var demands []demandTarget
	for _, st := range statuses {
		heldCount := len(leasedByNode[st.URL])
		desired := heldCount
		urgency := 0

		c.mu.Lock()
		backoffUntil := c.rpcBackoff[st.URL]
		c.mu.Unlock()
		if !backoffUntil.IsZero() && now.Before(backoffUntil) {
			continue
		}

		switch st.Tier {
		case NodeTierStandby:
			// Static non-pool standby containers (BOT_TOKEN hardcoded) already have >0 unmanaged bots -> don't push leases.
			if st.BotTotal > 0 && len(st.LeasedBotIDs) == 0 {
				continue
			}
			if !prearm {
				desired = 0
			} else {
				desired = 1
				urgency = 3
				if heldCount == 0 {
					urgency = 5
				}
				if spill {
					desired = 2
					if st.ActiveStreams > 8 || st.BotCooldown > 0 {
						desired = 4
					}
				}
			}
		default:
			// Allow reachable 0-bot worker VPS nodes ("standby" state, Error=="") to receive their anchor bots via push.
			awaitingBootstrap := !st.Healthy && st.Error == "" && st.BotTotal == 0 && !st.LastChecked.IsZero()
			if !st.Healthy && !awaitingBootstrap {
				continue
			}
			anchor := c.desiredAnchorForTier(st.Tier, st.AnchorBots)
			desired = anchor
			urgency = 2

			ratioTrigger := st.BotReady > 0 && st.ActiveStreams > int64(st.BotReady)*2
			util60 := st.MaxConcurrentStreams > 0 && st.ActiveStreams*100 >= int64(st.MaxConcurrentStreams)*60
			veryHighStreams := st.MaxConcurrentStreams > 0 && st.ActiveStreams*100 >= int64(st.MaxConcurrentStreams)*85
			highChunks := st.BotReady > 0 && st.InflightChunks >= int64(st.BotReady)*4

			if ratioTrigger || util60 || highChunks {
				step := anchor + 2
				if ratioTarget := int((st.ActiveStreams + 1) / 2); ratioTarget > step {
					step = ratioTarget
				}
				if step > desired {
					desired = step
				}
				urgency = 4
			}
			if veryHighStreams || st.BotReady <= 1 {
				if anchor+4 > desired {
					desired = anchor + 4
				}
				urgency = 4
			}
			if st.BotCooldown > 0 && (st.BotReady < anchor || st.ActiveStreams > 0) {
				cdNeed := anchor + st.BotCooldown + 1
				if st.ActiveStreams > 0 {
					if ratioCD := int((st.ActiveStreams+1)/2) + st.BotCooldown; ratioCD > cdNeed {
						cdNeed = ratioCD
					}
				}
				if cdNeed < anchor+2 {
					cdNeed = anchor + 2
				}
				if cdNeed > desired {
					desired = cdNeed
				}
				urgency = 4
			}
		}
		if desired > defaultMaxBotsPerNode {
			desired = defaultMaxBotsPerNode
		}
		if desired > heldCount {
			demands = append(demands, demandTarget{st: st, needed: desired - heldCount, urgency: urgency})
		}
	}

	sort.Slice(demands, func(i, j int) bool {
		if demands[i].urgency != demands[j].urgency {
			return demands[i].urgency > demands[j].urgency
		}
		return demands[i].needed > demands[j].needed
	})

	for _, d := range demands {
		if d.needed <= 0 {
			continue
		}
		leased, aErr := c.store.AcquireBotLeases(ctx, d.st.URL, d.needed, c.leaseTTL, now)
		if aErr != nil {
			c.log.Warn("AcquireBotLeases failed", zap.String("node", d.st.URL), zap.Error(aErr))
			continue
		}
		if len(leased) == 0 {
			continue
		}
		bots, decErr := c.decryptRecords(leased)
		if decErr != nil {
			for _, rec := range leased {
				_ = c.store.ReleaseBotLease(ctx, d.st.URL, rec.BotID)
			}
			continue
		}
		if c.rpc != nil {
			if pushErr := c.rpc.AssignBots(ctx, d.st.URL, bots); pushErr != nil {
				c.mu.Lock()
				if c.rpcBackoff == nil {
					c.rpcBackoff = make(map[string]time.Time)
				}
				c.rpcBackoff[d.st.URL] = now.Add(30 * time.Second)
				c.mu.Unlock()
				c.log.Warn("AssignBots RPC failed; rolling back lease", zap.String("node", d.st.URL), zap.Error(pushErr))
				for _, rec := range leased {
					_ = c.store.ReleaseBotLease(ctx, d.st.URL, rec.BotID)
				}
				continue
			}
			c.mu.Lock()
			delete(c.rpcBackoff, d.st.URL)
			c.mu.Unlock()
		}
		c.log.Info("Assigned dynamic pool bots to node", zap.String("node", d.st.URL), zap.Int("count", len(bots)), zap.Int("free_remaining", freeCount))
	}

	c.mu.Lock()
	c.reconCnt++
	c.lastRunAt = now
	c.mu.Unlock()
	return nil
}

func (c *BotPoolController) desiredAnchorForTier(tier string, nodeAnchor int) int {
	switch tier {
	case NodeTierStandby:
		return 0
	case NodeTierStreamApp:
		if nodeAnchor > 0 {
			return nodeAnchor
		}
		return defaultStreamAnchorBots
	default:
		if nodeAnchor > 0 {
			return nodeAnchor
		}
		return defaultHybridAnchorBots
	}
}

func (c *BotPoolController) decryptRecords(recs []db.ClusterBotRecord) ([]AssignedBotToken, error) {
	if c == nil || c.cfg == nil {
		return nil, errors.New("config unavailable")
	}
	out := make([]AssignedBotToken, 0, len(recs))
	key := []byte(c.cfg.SecretKey)
	for _, r := range recs {
		plain, err := crypto.DecryptSecretAESGCM(key, r.EncryptedToken)
		if err != nil {
			return nil, fmt.Errorf("decrypt %s: %w", r.BotID, err)
		}
		out = append(out, AssignedBotToken{ID: r.BotID, Token: plain})
	}
	return out, nil
}

func recordBotIDs(recs []db.ClusterBotRecord) []string {
	out := make([]string, 0, len(recs))
	for _, r := range recs {
		out = append(out, r.BotID)
	}
	return out
}

type httpWorkerBotRPC struct {
	signer *crypto.Signer
	client *http.Client
}

func (h *httpWorkerBotRPC) AssignBots(ctx context.Context, nodeURL string, bots []AssignedBotToken) error {
	return h.postSigned(ctx, strings.TrimRight(nodeURL, "/")+"/internal/worker/bots/assign", struct {
		Bots []AssignedBotToken `json:"bots"`
	}{Bots: bots})
}

func (h *httpWorkerBotRPC) ReleaseBots(ctx context.Context, nodeURL string, botIDs []string) error {
	return h.postSigned(ctx, strings.TrimRight(nodeURL, "/")+"/internal/worker/bots/release", struct {
		BotIDs []string `json:"bot_ids"`
	}{BotIDs: botIDs})
}

func (h *httpWorkerBotRPC) postSigned(ctx context.Context, endpoint string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if h.signer != nil {
		ts := time.Now().Unix()
		req.Header.Set("X-Aurora-TS", strconv.FormatInt(ts, 10))
		req.Header.Set("X-Aurora-Sig", h.signer.SignClusterPayload(ts, raw))
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("worker bot RPC %s status %d: %s", endpoint, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
