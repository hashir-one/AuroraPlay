package state

import (
	"context"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	"tg-dirl/internal/db"
)

type memBotTokenStore struct {
	mu   sync.Mutex
	rows map[string]db.ClusterBotRecord
}

func newMemBotTokenStore() *memBotTokenStore {
	return &memBotTokenStore{rows: make(map[string]db.ClusterBotRecord)}
}

func (m *memBotTokenStore) UpsertClusterBotToken(_ context.Context, rec db.ClusterBotRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if existing, ok := m.rows[rec.BotID]; ok {
		existing.EncryptedToken = rec.EncryptedToken
		if rec.Username != "" {
			existing.Username = rec.Username
		}
		if rec.PinnedNode != "" {
			existing.PinnedNode = rec.PinnedNode
		}
		existing.Enabled = rec.Enabled
		if rec.Notes != "" {
			existing.Notes = rec.Notes
		}
		existing.UpdatedAt = now
		m.rows[rec.BotID] = existing
		return nil
	}
	rec.CreatedAt = now
	rec.UpdatedAt = now
	m.rows[rec.BotID] = rec
	return nil
}

func (m *memBotTokenStore) ListClusterBotTokens(_ context.Context) ([]db.ClusterBotRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]db.ClusterBotRecord, 0, len(m.rows))
	for _, r := range m.rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BotID < out[j].BotID })
	return out, nil
}

func (m *memBotTokenStore) GetClusterBotToken(_ context.Context, botID string) (*db.ClusterBotRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[botID]
	if !ok {
		return nil, nil
	}
	cp := r
	return &cp, nil
}

func (m *memBotTokenStore) DeleteClusterBotToken(_ context.Context, botID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.rows[botID]
	delete(m.rows, botID)
	return ok, nil
}

func (m *memBotTokenStore) SetClusterBotEnabled(_ context.Context, botID string, enabled bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[botID]
	if !ok {
		return false, nil
	}
	r.Enabled = enabled
	if !enabled {
		r.LeasedNode = ""
		r.LeaseExpiresAt = nil
	}
	m.rows[botID] = r
	return true, nil
}

func (m *memBotTokenStore) SetClusterBotPinnedNode(_ context.Context, botID, pinnedNode string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[botID]
	if !ok {
		return false, nil
	}
	r.PinnedNode = strings.TrimRight(strings.TrimSpace(pinnedNode), "/")
	m.rows[botID] = r
	return true, nil
}

func (m *memBotTokenStore) AcquireBotLeases(_ context.Context, nodeURL string, count int, ttl time.Duration, now time.Time) ([]db.ClusterBotRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	target := strings.TrimRight(strings.TrimSpace(nodeURL), "/")
	nowUTC := now.UTC()
	exp := nowUTC.Add(ttl)

	var candidates []db.ClusterBotRecord
	for _, r := range m.rows {
		if !r.Enabled {
			continue
		}
		if r.PinnedNode != "" && !strings.EqualFold(r.PinnedNode, target) {
			continue
		}
		if r.LeasedNode != "" && r.LeaseExpiresAt != nil && r.LeaseExpiresAt.After(nowUTC) {
			continue
		}
		candidates = append(candidates, r)
	}
	sort.Slice(candidates, func(i, j int) bool {
		pi := strings.EqualFold(candidates[i].PinnedNode, target)
		pj := strings.EqualFold(candidates[j].PinnedNode, target)
		if pi != pj {
			return pi
		}
		li := strings.EqualFold(candidates[i].LastNode, target)
		lj := strings.EqualFold(candidates[j].LastNode, target)
		if li != lj {
			return li
		}
		return candidates[i].BotID < candidates[j].BotID
	})
	if len(candidates) > count {
		candidates = candidates[:count]
	}
	for i := range candidates {
		candidates[i].LeasedNode = target
		candidates[i].LastNode = target
		candidates[i].LeaseExpiresAt = &exp
		m.rows[candidates[i].BotID] = candidates[i]
	}
	return candidates, nil
}

func (m *memBotTokenStore) RenewNodeBotLeases(_ context.Context, nodeURL string, activeBotIDs []string, ttl time.Duration, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	target := strings.TrimRight(strings.TrimSpace(nodeURL), "/")
	exp := now.UTC().Add(ttl)
	set := make(map[string]struct{}, len(activeBotIDs))
	for _, id := range activeBotIDs {
		set[id] = struct{}{}
	}
	for id, r := range m.rows {
		if _, ok := set[id]; ok && r.Enabled && strings.EqualFold(r.LeasedNode, target) {
			r.LeaseExpiresAt = &exp
			r.LastNode = target
			m.rows[id] = r
		}
	}
	return nil
}

func (m *memBotTokenStore) ReleaseBotLease(_ context.Context, nodeURL, botID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	target := strings.TrimRight(strings.TrimSpace(nodeURL), "/")
	r, ok := m.rows[botID]
	if !ok {
		return nil
	}
	if target == "" || strings.EqualFold(r.LeasedNode, target) {
		if target != "" {
			r.LastNode = target
		}
		r.LeasedNode = ""
		r.LeaseExpiresAt = nil
		m.rows[botID] = r
	}
	return nil
}

func (m *memBotTokenStore) ExpireStaleBotLeases(_ context.Context, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	nowUTC := now.UTC()
	for id, r := range m.rows {
		if r.LeasedNode != "" && (r.LeaseExpiresAt == nil || !r.LeaseExpiresAt.After(nowUTC)) {
			r.LeasedNode = ""
			r.LeaseExpiresAt = nil
			m.rows[id] = r
			n++
		}
	}
	return n, nil
}

type fakeWorkerBotRPC struct {
	mu      sync.Mutex
	onNode  map[string]map[string]bool
	revoked []string
}

func newFakeWorkerBotRPC() *fakeWorkerBotRPC {
	return &fakeWorkerBotRPC{onNode: make(map[string]map[string]bool)}
}

func (f *fakeWorkerBotRPC) AssignBots(_ context.Context, nodeURL string, bots []AssignedBotToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onNode[nodeURL] == nil {
		f.onNode[nodeURL] = make(map[string]bool)
	}
	for _, b := range bots {
		f.onNode[nodeURL][b.ID] = true
	}
	return nil
}

func (f *fakeWorkerBotRPC) ReleaseBots(_ context.Context, nodeURL string, botIDs []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range botIDs {
		f.revoked = append(f.revoked, nodeURL+":"+id)
		if f.onNode[nodeURL] != nil {
			delete(f.onNode[nodeURL], id)
		}
	}
	return nil
}

func TestBotPoolControllerSingleOwnerScalingHoldAndStandby(t *testing.T) {
	clockMu := sync.Mutex{}
	fakeNow := time.Unix(1_700_300_000, 0).UTC()
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return fakeNow
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		fakeNow = fakeNow.Add(d)
		clockMu.Unlock()
	}

	node3 := "https://node3.example"
	node6 := "https://node6.example"
	standby := "https://files.example"

	cfg := &config.Config{
		SecretKey:         []byte("test-secret-key-for-aes-gcm-32b!!"),
		BotPoolEnabled:    true,
		BotReleaseHoldSec: 300,
	}
	np := NewElasticNodePool(
		func() string { return "https://oracle.example" },
		[]string{node3},
		[]string{node6},
		[]string{standby},
		true,
		15*time.Second,
		75,
		85,
	)
	np.mu.Lock()
	np.nowFn = now
	np.mu.Unlock()

	store := newMemBotTokenStore()
	rpc := newFakeWorkerBotRPC()
	ctrl := NewBotPoolController(store, cfg, nil, np, zap.NewNop())
	ctrl.nowFn = now
	ctrl.rpc = rpc

	// Add 12 tokens to Central Pool (plaintexts start with numeric bot IDs).
	tokens := []string{
		"100001:aa", "100002:bb", "100003:cc", "100004:dd", "100005:ee",
		"100006:ff", "100007:gg", "100008:hh", "100009:ii", "100010:jj",
		"100011:kk", "100012:ll",
	}
	for _, tok := range tokens {
		if _, err := ctrl.UpsertPlaintextToken(context.Background(), tok, "", "", "", true); err != nil {
			t.Fatalf("UpsertPlaintextToken failed: %v", err)
		}
	}

	// Verify Summary never exposes plaintext tokens and reports 12 free tokens.
	sum := ctrl.Summary(context.Background())
	if sum.TotalTokens != 12 || sum.FreeTokens != 12 || sum.LeasedTokens != 0 {
		t.Fatalf("unexpected initial BotPoolSummary: %+v", sum)
	}

	// Concurrent bootstrap across node3 (5 anchor), node6 (3 anchor), and standby (0 below 75%).
	var wg sync.WaitGroup
	var err3, err6, errS error
	var b3, b6, bS []AssignedBotToken
	wg.Add(3)
	go func() { defer wg.Done(); b3, err3 = ctrl.BootstrapNode(context.Background(), node3, 5) }()
	go func() { defer wg.Done(); b6, err6 = ctrl.BootstrapNode(context.Background(), node6, 3) }()
	go func() { defer wg.Done(); bS, errS = ctrl.BootstrapNode(context.Background(), standby, 0) }()
	wg.Wait()

	if err3 != nil || err6 != nil || errS != nil {
		t.Fatalf("bootstrap errors: node3=%v node6=%v standby=%v", err3, err6, errS)
	}
	if len(b3) != 5 || len(b6) != 3 || len(bS) != 0 {
		t.Fatalf("unexpected anchor counts: node3=%d node6=%d standby=%d", len(b3), len(b6), len(bS))
	}

	// Single-owner verification: zero overlapping bot IDs across node3 & node6.
	seen := map[string]string{}
	ids3 := make([]string, 0, len(b3))
	for _, b := range b3 {
		seen[b.ID] = node3
		ids3 = append(ids3, b.ID)
	}
	ids6 := make([]string, 0, len(b6))
	for _, b := range b6 {
		if owner, dup := seen[b.ID]; dup {
			t.Fatalf("split-brain! bot %s leased to both %s and %s", b.ID, owner, node6)
		}
		seen[b.ID] = node6
		ids6 = append(ids6, b.ID)
	}

	// Report live heartbeats with FLOOD_WAIT cooldown on node6 -> ReconcileOnce assigns +2 scale-up bots to node6!
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node3, Ready: true, Mode: "worker", BotTotal: 5, BotReady: 5, AnchorBots: 5,
		LeasedBotIDs: ids3, ActiveStreams: 4, MaxConcurrentStreams: 48,
	})
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node6, Ready: true, Mode: "worker", BotTotal: 3, BotReady: 2, BotCooldown: 1, AnchorBots: 3,
		LeasedBotIDs: ids6, ActiveStreams: 6, MaxConcurrentStreams: 32,
	})
	if err := ctrl.ReconcileOnce(context.Background()); err != nil {
		t.Fatalf("ReconcileOnce scale-up failed: %v", err)
	}
	if got := len(rpc.onNode[node6]); got != 2 {
		t.Fatalf("expected +2 scale-up bots pushed to node6, got %d (%v)", got, rpc.onNode[node6])
	}

	// Split-brain guard: if node3 rogue-reports a bot leased by node6, Main immediately revokes it from node3.
	rogueID := ids6[0]
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node3, Ready: true, Mode: "worker", BotTotal: 6, BotReady: 6, AnchorBots: 5,
		LeasedBotIDs: append(append([]string(nil), ids3...), rogueID), ActiveStreams: 2, MaxConcurrentStreams: 48,
	})
	if err := ctrl.ReconcileOnce(context.Background()); err != nil {
		t.Fatalf("ReconcileOnce split-brain guard failed: %v", err)
	}
	foundRevoke := false
	for _, ev := range rpc.revoked {
		if ev == node3+":"+rogueID {
			foundRevoke = true
		}
	}
	if !foundRevoke {
		t.Fatalf("expected split-brain revoke on %s:%s, got %v", node3, rogueID, rpc.revoked)
	}

	// Clear node6 streams & cooldown -> surplus bots MUST NOT be released until BOT_RELEASE_HOLD_SEC (300s) elapses.
	all6 := append([]string(nil), ids6...)
	for id := range rpc.onNode[node6] {
		all6 = append(all6, id)
	}
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node3, Ready: true, Mode: "worker", BotTotal: 5, BotReady: 5, AnchorBots: 5,
		LeasedBotIDs: ids3, ActiveStreams: 0, MaxConcurrentStreams: 48,
	})
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node6, Ready: true, Mode: "worker", BotTotal: len(all6), BotReady: len(all6), AnchorBots: 3,
		LeasedBotIDs: all6, ActiveStreams: 0, MaxConcurrentStreams: 32,
	})
	_ = ctrl.ReconcileOnce(context.Background())
	if sum := ctrl.Summary(context.Background()); sum.LeasedTokens != 10 {
		t.Fatalf("expected 10 leased bots held immediately after idle (0s < 300s hold), got %d", sum.LeasedTokens)
	}
	advance(301 * time.Second)
	_ = ctrl.ReconcileOnce(context.Background())
	if sum := ctrl.Summary(context.Background()); sum.LeasedTokens != 8 {
		t.Fatalf("expected surplus 2 bots released back to free pool after 300s hold leaving 8 anchors, got leased=%d", sum.LeasedTokens)
	}

	// Surge VPS cluster >= 75% (64/80) -> Standby prearms cleanly with >= 1 bot; drop < 75% past 20s -> returns to 0!
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node3, Ready: true, Mode: "worker", BotTotal: 5, BotReady: 5, AnchorBots: 5,
		LeasedBotIDs: ids3, ActiveStreams: 40, MaxConcurrentStreams: 48,
	})
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node6, Ready: true, Mode: "worker", BotTotal: 3, BotReady: 3, AnchorBots: 3,
		LeasedBotIDs: ids6, ActiveStreams: 24, MaxConcurrentStreams: 32,
	})
	_ = ctrl.ReconcileOnce(context.Background())
	if got := len(rpc.onNode[standby]); got < 1 {
		t.Fatalf("expected standby prearmed with >= 1 bot at 80%% VPS load, got %d", got)
	}

	// Recover VPS load below 75% and pass 20s recovery hold -> standby returns to 0 bots!
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node3, Ready: true, Mode: "worker", BotTotal: 5, BotReady: 5, AnchorBots: 5,
		LeasedBotIDs: ids3, ActiveStreams: 5, MaxConcurrentStreams: 48,
	})
	np.ApplyHeartbeat(HeartbeatPayload{
		URL: node6, Ready: true, Mode: "worker", BotTotal: 3, BotReady: 3, AnchorBots: 3,
		LeasedBotIDs: ids6, ActiveStreams: 5, MaxConcurrentStreams: 32,
	})
	advance(25 * time.Second)
	_ = ctrl.ReconcileOnce(context.Background())
	if got := len(rpc.onNode[standby]); got != 0 {
		t.Fatalf("expected standby bots released back to 0 after recovery hold, got %d", got)
	}

	// Verify 0-bot reachable Hybrid worker (Ready=false, Error=="") receives anchor bots via ReconcileOnce push.
	hybridZero := "https://node6.example"
	np2 := NewElasticNodePool(func() string { return "https://oracle.example" }, nil, []string{hybridZero}, nil, true, 15*time.Second, 75, 85)
	np2.mu.Lock()
	np2.nowFn = now
	np2.statuses[hybridZero] = RemoteNodeStatus{
		URL:         hybridZero,
		Tier:        NodeTierHybrid,
		Healthy:     false,
		Ready:       false,
		BotTotal:    0,
		AnchorBots:  3,
		LastChecked: now(),
		Error:       "",
	}
	np2.mu.Unlock()
	store2 := newMemBotTokenStore()
	rpc2 := newFakeWorkerBotRPC()
	ctrl2 := NewBotPoolController(store2, cfg, nil, np2, zap.NewNop())
	ctrl2.nowFn = now
	ctrl2.rpc = rpc2
	for _, tok := range []string{"200001:aa", "200002:bb", "200003:cc"} {
		if _, err := ctrl2.UpsertPlaintextToken(context.Background(), tok, "", "", "", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := ctrl2.ReconcileOnce(context.Background()); err != nil {
		t.Fatalf("ReconcileOnce standby hybrid bootstrap push failed: %v", err)
	}
	if got := len(rpc2.onNode[hybridZero]); got != 3 {
		t.Fatalf("expected 3 anchor bots pushed to 0-bot reachable Hybrid node, got %d", got)
	}

	// Verify active_streams > ready_bots * 2 (7 streams on 3 bots, even at 22% of cap=32) triggers +2 scaling,
	// and DrainToken gracefully returns a leased bot back to Free Warm without disabling it.
	for _, tok := range []string{"200004:dd", "200005:ee"} {
		if _, err := ctrl2.UpsertPlaintextToken(context.Background(), tok, "", "", "", true); err != nil {
			t.Fatal(err)
		}
	}
	np2.ApplyHeartbeat(HeartbeatPayload{
		URL:                  hybridZero,
		Ready:                true,
		Mode:                 "worker",
		BotTotal:             3,
		BotReady:             3,
		AnchorBots:           3,
		LeasedBotIDs:         []string{"bot-200001", "bot-200002", "bot-200003"},
		ActiveStreams:        7,
		MaxConcurrentStreams: 32,
	})
	if err := ctrl2.ReconcileOnce(context.Background()); err != nil {
		t.Fatalf("ReconcileOnce ratioTrigger failed: %v", err)
	}
	if got := len(rpc2.onNode[hybridZero]); got != 5 {
		t.Fatalf("expected active_streams=7 > 3*2 to scale hybridZero to 5 bots, got %d", got)
	}

	ok, err := ctrl2.DrainToken(context.Background(), "bot-200004")
	if err != nil || !ok {
		t.Fatalf("DrainToken failed: ok=%v err=%v", ok, err)
	}
	sum2 := ctrl2.Summary(context.Background())
	if sum2.EnabledTokens != 5 || sum2.LeasedTokens != 4 || sum2.FreeTokens != 1 {
		t.Fatalf("expected 5 enabled, 4 leased, 1 free warm after DrainToken, got %+v", sum2)
	}
}
