package tg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/contrib/middleware/floodwait"
	"github.com/gotd/log/logzap"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"
	"golang.org/x/sync/semaphore"

	"tg-dirl/internal/config"
)

var ErrNoHealthyWorker = errors.New("no healthy Telegram streaming worker available")

// WorkerKind identifies the MTProto worker tier (bot-only 0-4 GB streaming pool).
type WorkerKind string

const WorkerBot WorkerKind = "bot"

// Worker represents an authenticated MTProto client able to stream chunks from LOG_CHANNEL.
type Worker struct {
	ID          string
	Kind        WorkerKind
	Client      *telegram.Client
	API         *tg.Client
	InflightSem *semaphore.Weighted

	logChannelMu sync.RWMutex
	logChannel   *tg.InputChannel
	extraChans   map[int64]*tg.InputChannel

	activeStreams atomic.Int64
	cooldownUntil atomic.Int64
	floodUntil    atomic.Int64
	healthy       atomic.Bool
	draining      atomic.Bool
	username      atomic.Value // string

	isPrimary bool
	managed   bool
	cancel    context.CancelFunc
	doneCh    chan struct{}
}

// IsHealthy reports whether the worker is connected, not draining, and not currently in FLOOD_WAIT cooldown.
func (w *Worker) IsHealthy(now time.Time) bool {
	if w == nil || !w.healthy.Load() || w.draining.Load() {
		return false
	}
	return now.UnixNano() >= w.cooldownUntil.Load()
}

func advanceAtomicDeadline(target *atomic.Int64, d time.Duration) {
	if d <= 0 || target == nil {
		return
	}
	until := time.Now().Add(d).UnixNano()
	for {
		cur := target.Load()
		if cur >= until {
			return
		}
		if target.CompareAndSwap(cur, until) {
			return
		}
	}
}

// MarkCooldown temporarily sidelines the worker for d after a FLOOD_WAIT or transient fault.
func (w *Worker) MarkCooldown(d time.Duration) {
	if w == nil {
		return
	}
	advanceAtomicDeadline(&w.cooldownUntil, d)
}

// NoteFloodWait paces all concurrent chunk goroutines sharing this worker until d elapses.
func (w *Worker) NoteFloodWait(d time.Duration) {
	if w == nil {
		return
	}
	advanceAtomicDeadline(&w.floodUntil, d)
}

// WaitFlood pauses briefly if another goroutine on this worker recently observed FLOOD_WAIT.
func (w *Worker) WaitFlood(ctx context.Context) error {
	if w == nil {
		return nil
	}
	until := w.floodUntil.Load()
	if until <= 0 {
		return nil
	}
	remaining := time.Until(time.Unix(0, until))
	if remaining <= 0 {
		return nil
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ClearCooldown clears any active cooldown so the worker can resume serving immediately.
func (w *Worker) ClearCooldown() {
	if w != nil {
		w.cooldownUntil.Store(0)
	}
}
// ActiveStreams returns the current number of active HTTP streams assigned to this worker.
func (w *Worker) ActiveStreams() int64 {
	return w.activeStreams.Load()
}

// AcquireStream increments active stream count and returns a release closure.
func (w *Worker) AcquireStream() func() {
	w.activeStreams.Add(1)
	return func() {
		w.activeStreams.Add(-1)
	}
}

// FileInvoker returns a DC-pinned media invoker for dcID (falling back to home Client when dcID <= 0).
func (w *Worker) FileInvoker(ctx context.Context, dcID int) (tg.Invoker, error) {
	if dcID > 0 {
		return w.Client.FileDC(ctx, dcID)
	}
	return w.Client, nil
}

// SetLogChannel stores this worker's resolved InputChannel for LOG_CHANNEL.
func (w *Worker) SetLogChannel(ch *tg.InputChannel) {
	w.logChannelMu.Lock()
	w.logChannel = ch
	w.logChannelMu.Unlock()
}

// LogChannel returns this worker's InputChannel for LOG_CHANNEL.
func (w *Worker) LogChannel() (*tg.InputChannel, bool) {
	w.logChannelMu.RLock()
	ch := w.logChannel
	w.logChannelMu.RUnlock()
	if ch == nil {
		return nil, false
	}
	return ch, true
}

// ResolveChannel returns this worker's InputChannel for channelID (or LOG_CHANNEL when channelID <= 0),
// lazily calling channels.getChannels and caching the worker-specific AccessHash in memory.
func (w *Worker) ResolveChannel(ctx context.Context, channelID int64) (*tg.InputChannel, error) {
	if channelID <= 0 {
		ch, ok := w.LogChannel()
		if !ok {
			return nil, fmt.Errorf("worker %s has no resolved LOG_CHANNEL", w.ID)
		}
		return ch, nil
	}
	w.logChannelMu.RLock()
	if w.logChannel != nil && w.logChannel.ChannelID == channelID {
		ch := w.logChannel
		w.logChannelMu.RUnlock()
		return ch, nil
	}
	if w.extraChans != nil {
		if ch, ok := w.extraChans[channelID]; ok && ch != nil {
			w.logChannelMu.RUnlock()
			return ch, nil
		}
	}
	w.logChannelMu.RUnlock()

	if w.API == nil {
		return nil, fmt.Errorf("worker %s API not ready", w.ID)
	}
	resolved, err := resolveLogChannel(ctx, w.API, strconv.FormatInt(channelID, 10), false)
	if err != nil {
		return nil, fmt.Errorf("worker %s resolve channel %d: %w", w.ID, channelID, err)
	}
	w.logChannelMu.Lock()
	if w.extraChans == nil {
		w.extraChans = make(map[int64]*tg.InputChannel)
	}
	w.extraChans[channelID] = resolved
	w.logChannelMu.Unlock()
	return resolved, nil
}

// WorkerSnapshot summarizes live worker health for /stats and readiness checks.
type WorkerSnapshot struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Healthy       bool   `json:"healthy"`
	ActiveStreams int64  `json:"active_streams"`
	CooldownSec   int64  `json:"cooldown_sec"`
}

// Pool coordinates the primary bot client and optional MULTI_TOKENS bot workers
// for multi-bot 0-4 GB streaming via Telegram MTProto.
type Pool struct {
	cfg        *config.Config
	log        *zap.Logger
	dispatcher tg.UpdateDispatcher

	mu         sync.RWMutex
	primary    *Worker
	botWorkers []*Worker
	pending    map[string]struct{}

	rrCursor atomic.Uint64
	ready    atomic.Bool

	poolCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup

	// startWorkerFn allows offline tests to stub MTProto worker startup cleanly.
	startWorkerFn func(ctx context.Context, id, token string) (*Worker, error)
}

// NewPool creates a Pool ready to be started with Start.
func NewPool(cfg *config.Config, log *zap.Logger, dispatcher tg.UpdateDispatcher) *Pool {
	return &Pool{
		cfg:        cfg,
		log:        log.Named("tgpool"),
		dispatcher: dispatcher,
		pending:    make(map[string]struct{}),
	}
}

// Start connects and authenticates the primary bot, worker bots, and user sessions,
// resolving LOG_CHANNEL access hashes for each healthy worker.
func (p *Pool) Start(ctx context.Context) error {
	if p.cfg.SessionDir != "" {
		if err := os.MkdirAll(p.cfg.SessionDir, 0o700); err != nil {
			return fmt.Errorf("create SESSION_DIR %s: %w", p.cfg.SessionDir, err)
		}
	}

	poolCtx, cancel := context.WithCancel(ctx)
	p.mu.Lock()
	p.poolCtx = poolCtx
	p.cancel = cancel
	p.mu.Unlock()

	if strings.TrimSpace(p.cfg.BotToken) == "" {
		if p.cfg.IsWorkerMode() && p.cfg.IsBotPoolEnabled() {
			p.ready.Store(false)
			p.log.Info("Telegram pool started in dynamic bot-pool mode (0 initial bots)",
				zap.Int("file_pool_size", p.cfg.TGFilePoolSize),
			)
			if len(p.cfg.MultiTokens) > 0 {
				p.startMultiTokensAsync(poolCtx, p.cfg.MultiTokens)
			}
			return nil
		}
		cancel()
		p.wg.Wait()
		return errors.New("BOT_TOKEN is empty")
	}

	primaryWorker, err := p.startPrimaryBot(poolCtx)
	if err != nil {
		cancel()
		p.wg.Wait()
		return fmt.Errorf("start primary bot: %w", err)
	}
	p.mu.Lock()
	p.primary = primaryWorker
	p.botWorkers = append(p.botWorkers, primaryWorker)
	p.mu.Unlock()

	p.ready.Store(true)
	p.log.Info("Primary bot ready; HTTP server marked healthy (0-4 GB)",
		zap.Int("extra_multi_tokens", len(p.cfg.MultiTokens)),
		zap.Int("file_pool_size", p.cfg.TGFilePoolSize),
	)

	if len(p.cfg.MultiTokens) > 0 {
		p.startMultiTokensAsync(poolCtx, p.cfg.MultiTokens)
	}
	return nil
}

func (p *Pool) startMultiTokensAsync(ctx context.Context, tokens []string) {
	const maxConcurrentLogins = 4
	sem := make(chan struct{}, maxConcurrentLogins)
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		var loginWG sync.WaitGroup
		for idx, tok := range tokens {
			select {
			case <-ctx.Done():
				loginWG.Wait()
				return
			case <-time.After(150 * time.Millisecond):
			}

			select {
			case <-ctx.Done():
				loginWG.Wait()
				return
			case sem <- struct{}{}:
			}

			loginWG.Add(1)
			go func(i int, token string) {
				defer loginWG.Done()
				defer func() { <-sem }()

				id := fmt.Sprintf("bot-%d", i+1)
				w, err := p.startBotWorker(ctx, id, token)
				if err != nil {
					if !errors.Is(err, context.Canceled) {
						p.log.Warn("Worker bot failed to start; skipping", zap.String("worker", id), zap.Error(err))
					}
					return
				}
				p.mu.Lock()
				p.botWorkers = append(p.botWorkers, w)
				total := len(p.botWorkers)
				p.mu.Unlock()
				p.log.Info("MULTI_TOKENS pool updated", zap.String("added", id), zap.Int("total_bots", total))
			}(idx, tok)
		}
		loginWG.Wait()
		p.log.Info("Telegram multi-bot pool warmup finished", zap.Int("bot_workers", p.HealthyBotCount()))
	}()
}

// Stop shuts down all Telegram clients gracefully.
func (p *Pool) Stop() {
	p.ready.Store(false)
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
}

// Ready reports whether the primary bot (or >= 1 pooled worker bot) is initialized and connected.
func (p *Pool) Ready() bool {
	if p == nil || !p.ready.Load() {
		return false
	}
	p.mu.RLock()
	primary := p.primary
	p.mu.RUnlock()
	if primary != nil {
		return primary.healthy.Load() && !primary.draining.Load()
	}
	return p.HealthyBotCount() > 0
}

// Primary returns the primary bot worker.
func (p *Pool) Primary() *Worker {
	return p.primary
}

// MetaCandidates returns connected healthy bot workers ordered for LOG_CHANNEL resolution:
// primary bot first, followed by additional MULTI_TOKENS bot workers.
func (p *Pool) MetaCandidates() []*Worker {
	p.mu.RLock()
	primary := p.primary
	bots := append([]*Worker(nil), p.botWorkers...)
	p.mu.RUnlock()

	seen := make(map[string]struct{}, len(bots)+1)
	out := make([]*Worker, 0, len(bots)+1)
	add := func(w *Worker) {
		if w == nil || !w.healthy.Load() || w.draining.Load() {
			return
		}
		if _, ok := seen[w.ID]; ok {
			return
		}
		seen[w.ID] = struct{}{}
		out = append(out, w)
	}
	add(primary)
	for _, w := range bots {
		add(w)
	}
	return out
}

// WorkerByID looks up a connected worker by its ID.
func (p *Pool) WorkerByID(id string) (*Worker, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, w := range p.botWorkers {
		if w.ID == id {
			return w, true
		}
	}
	return nil, false
}

// HealthyBotCount returns the number of healthy non-draining connected bot workers.
func (p *Pool) HealthyBotCount() int {
	p.mu.RLock()
	bots := append([]*Worker(nil), p.botWorkers...)
	p.mu.RUnlock()
	count := 0
	for _, w := range bots {
		if w != nil && w.healthy.Load() && !w.draining.Load() {
			count++
		}
	}
	return count
}

// PrimaryUsername returns the Telegram @username (without '@') of the primary bot when authenticated.
func (p *Pool) PrimaryUsername() string {
	if p == nil {
		return ""
	}
	p.mu.RLock()
	primary := p.primary
	p.mu.RUnlock()
	if primary == nil {
		return ""
	}
	if v, ok := primary.username.Load().(string); ok {
		return v
	}
	return ""
}

// LogInputChannel returns the primary bot's InputChannel for LOG_CHANNEL.
func (p *Pool) LogInputChannel() (*tg.InputChannel, error) {
	if p.primary == nil {
		return nil, errors.New("primary bot not initialized")
	}
	ch, ok := p.primary.LogChannel()
	if !ok {
		return nil, errors.New("LOG_CHANNEL not resolved")
	}
	return ch, nil
}

// ResolveChannelRef resolves a numeric ID ("-100...") or "@username" channel via the primary bot.
func (p *Pool) ResolveChannelRef(ctx context.Context, raw string) (*tg.InputChannel, string, error) {
	if p == nil || p.primary == nil || p.primary.API == nil {
		return nil, "", errors.New("primary bot not initialized")
	}
	ch, err := resolveLogChannel(ctx, p.primary.API, raw, false)
	if err != nil {
		return nil, "", err
	}
	title := raw
	if chats, cErr := p.primary.API.ChannelsGetChannels(ctx, []tg.InputChannelClass{ch}); cErr == nil {
		for _, c := range chats.GetChats() {
			if fullCh, ok := c.(*tg.Channel); ok && fullCh.ID == ch.ChannelID {
				if strings.TrimSpace(fullCh.Title) != "" {
					title = fullCh.Title
				}
				break
			}
		}
	}
	p.primary.logChannelMu.Lock()
	if p.primary.extraChans == nil {
		p.primary.extraChans = make(map[int64]*tg.InputChannel)
	}
	p.primary.extraChans[ch.ChannelID] = ch
	p.primary.logChannelMu.Unlock()
	return ch, title, nil
}

// MetaClient picks a healthy raw *tg.Client to query channels.getMessages.
func (p *Pool) MetaClient(_ int64) *tg.Client {
	p.mu.RLock()
	bots := append([]*Worker(nil), p.botWorkers...)
	primary := p.primary
	p.mu.RUnlock()

	if primary != nil && primary.healthy.Load() && !primary.draining.Load() {
		return primary.API
	}
	if w, err := p.pickBest(bots, nil); err == nil {
		return w.API
	}
	return nil
}

// AcquireWorker selects the least-loaded healthy bot worker across the 0-4 GB pool,
// excluding any workers in exclude (used during failover).
func (p *Pool) AcquireWorker(exclude map[string]bool) (*Worker, error) {
	p.mu.RLock()
	bots := append([]*Worker(nil), p.botWorkers...)
	p.mu.RUnlock()

	return p.pickBest(bots, exclude)
}

// AcquireDistinctWorkers selects up to count distinct healthy (non-cooldown) workers
// ordered least-loaded first for multi-bot parallel chunk striping.
func (p *Pool) AcquireDistinctWorkers(exclude map[string]bool, count int) ([]*Worker, error) {
	if count <= 1 {
		w, err := p.AcquireWorker(exclude)
		if err != nil {
			return nil, err
		}
		return []*Worker{w}, nil
	}
	p.mu.RLock()
	bots := append([]*Worker(nil), p.botWorkers...)
	p.mu.RUnlock()

	first, err := p.pickBest(bots, exclude)
	if err != nil {
		return nil, err
	}
	chosen := make([]*Worker, 0, count)
	chosen = append(chosen, first)

	seen := make(map[string]bool, len(exclude)+count)
	for k, v := range exclude {
		if v {
			seen[k] = true
		}
	}
	seen[first.ID] = true

	now := time.Now()
	for len(chosen) < count {
		var next *Worker
		var bestLoad int64 = 1<<62 - 1
		for _, w := range bots {
			if seen[w.ID] || !w.IsHealthy(now) {
				continue
			}
			load := w.ActiveStreams()
			if load < bestLoad {
				next = w
				bestLoad = load
			}
		}
		if next == nil {
			break
		}
		seen[next.ID] = true
		chosen = append(chosen, next)
	}
	return chosen, nil
}

// BotHealthSummary returns connected bot pool counts: total connected, currently ready
// (not on cooldown), and currently resting in FLOOD_WAIT cooldown.
func (p *Pool) BotHealthSummary() (total, ready, cooldown int) {
	if p == nil {
		return 0, 0, 0
	}
	p.mu.RLock()
	bots := append([]*Worker(nil), p.botWorkers...)
	p.mu.RUnlock()

	now := time.Now().UnixNano()
	for _, w := range bots {
		if w == nil || !w.healthy.Load() || w.draining.Load() {
			continue
		}
		total++
		if now >= w.cooldownUntil.Load() && now >= w.floodUntil.Load() {
			ready++
		} else {
			cooldown++
		}
	}
	return total, ready, cooldown
}

// AssignBotToken dynamically connects a leased Telegram bot token and joins it into the live pool.
// Calling AssignBotToken with an ID that is already connected and not draining is an idempotent no-op.
func (p *Pool) AssignBotToken(ctx context.Context, id, token string) error {
	id = sanitizeBotSessionID(id)
	token = strings.TrimSpace(token)
	if id == "" || token == "" {
		return errors.New("bot id and token are required")
	}
	if p == nil {
		return errors.New("tg pool is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var drainWaitCh chan struct{}
	for {
		p.mu.Lock()
		if p.poolCtx == nil {
			p.mu.Unlock()
			return errors.New("tg pool not started")
		}
		if p.poolCtx.Err() != nil {
			p.mu.Unlock()
			return p.poolCtx.Err()
		}

		var existing *Worker
		for _, w := range p.botWorkers {
			if w != nil && w.ID == id {
				existing = w
				break
			}
		}
		if existing != nil {
			if !existing.draining.Load() {
				p.mu.Unlock()
				return nil
			}
			drainWaitCh = existing.doneCh
			p.mu.Unlock()
		} else {
			if p.pending == nil {
				p.pending = make(map[string]struct{})
			}
			if _, busy := p.pending[id]; busy {
				p.mu.Unlock()
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(25 * time.Millisecond):
					continue
				}
			}
			p.pending[id] = struct{}{}
			poolCtx := p.poolCtx
			startFn := p.startWorkerFn
			p.mu.Unlock()

			clearPending := func() {
				p.mu.Lock()
				delete(p.pending, id)
				p.mu.Unlock()
			}

			workerCtx, workerCancel := context.WithCancel(poolCtx)
			if startFn == nil {
				startFn = p.startBotWorker
			}

			type startRes struct {
				w   *Worker
				err error
			}
			resCh := make(chan startRes, 1)
			go func() {
				w, err := startFn(workerCtx, id, token)
				resCh <- startRes{w: w, err: err}
			}()

			var res startRes
			select {
			case res = <-resCh:
			case <-ctx.Done():
				workerCancel()
				res = <-resCh
				if res.w != nil && res.w.cancel != nil {
					res.w.cancel()
				}
				clearPending()
				return ctx.Err()
			}

			if res.err != nil {
				workerCancel()
				clearPending()
				return res.err
			}

			w := res.w
			innerCancel := w.cancel
			w.cancel = func() {
				if innerCancel != nil {
					innerCancel()
				}
				workerCancel()
			}
			w.managed = true

			p.mu.Lock()
			delete(p.pending, id)
			if p.poolCtx.Err() != nil {
				p.mu.Unlock()
				w.cancel()
				return p.poolCtx.Err()
			}
			p.botWorkers = append(p.botWorkers, w)
			total := len(p.botWorkers)
			p.mu.Unlock()

			p.ready.Store(true)
			p.log.Info("Dynamic bot pool assigned worker", zap.String("worker", id), zap.Int("total_bots", total))
			return nil
		}

		if drainWaitCh != nil {
			select {
			case <-drainWaitCh:
			case <-ctx.Done():
				return ctx.Err()
			}
			drainWaitCh = nil
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
}

// ReleaseBot marks a dynamically leased worker bot as draining so new streams avoid it,
// waits for ActiveStreams() == 0, closes its MTProto client, and removes it from the pool
// while leaving any .session.json file intact on disk for fast re-login later.
func (p *Pool) ReleaseBot(ctx context.Context, id string) error {
	id = sanitizeBotSessionID(id)
	if p == nil || id == "" {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	p.mu.Lock()
	var target *Worker
	for _, w := range p.botWorkers {
		if w != nil && w.ID == id {
			target = w
			break
		}
	}
	if target == nil {
		p.mu.Unlock()
		return nil
	}
	if target.isPrimary {
		p.mu.Unlock()
		return errors.New("cannot release pinned primary bot")
	}
	target.draining.Store(true)
	doneCh := target.doneCh
	cancelFn := target.cancel
	p.mu.Unlock()

	if target.ActiveStreams() > 0 {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for target.ActiveStreams() > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	}

	if cancelFn != nil {
		cancelFn()
	}
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	p.mu.Lock()
	filtered := p.botWorkers[:0]
	for _, w := range p.botWorkers {
		if w != target {
			filtered = append(filtered, w)
		}
	}
	p.botWorkers = filtered
	remaining := len(p.botWorkers)
	hasPrimary := p.primary != nil
	p.mu.Unlock()

	if !hasPrimary && remaining == 0 {
		p.ready.Store(false)
	}
	p.log.Info("Dynamic bot pool released worker", zap.String("worker", id), zap.Int("remaining_bots", remaining))
	return nil
}

// ManagedBotIDs returns IDs of currently connected, non-draining dynamically leased bots.
func (p *Pool) ManagedBotIDs() []string {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	bots := append([]*Worker(nil), p.botWorkers...)
	p.mu.RUnlock()

	out := make([]string, 0, len(bots))
	for _, w := range bots {
		if w != nil && w.managed && !w.draining.Load() && w.healthy.Load() {
			out = append(out, w.ID)
		}
	}
	return out
}

func sanitizeBotSessionID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func (p *Pool) pickBest(candidates []*Worker, exclude map[string]bool) (*Worker, error) {
	if len(candidates) == 0 {
		return nil, ErrNoHealthyWorker
	}
	now := time.Now()
	start := int(p.rrCursor.Add(1) % uint64(len(candidates)))

	var best *Worker
	var bestLoad int64 = 1<<62 - 1

	for i := 0; i < len(candidates); i++ {
		w := candidates[(start+i)%len(candidates)]
		if exclude != nil && exclude[w.ID] {
			continue
		}
		if !w.IsHealthy(now) {
			continue
		}
		load := w.ActiveStreams()
		if load < bestLoad {
			best = w
			bestLoad = load
		}
	}
	if best != nil {
		return best, nil
	}

	// Second pass: if every candidate is in cooldown (not excluded), pick the one closest to expiry.
	var soonest *Worker
	var soonestUntil int64 = 1<<62 - 1
	for _, w := range candidates {
		if exclude != nil && exclude[w.ID] || !w.healthy.Load() || w.draining.Load() {
			continue
		}
		until := w.cooldownUntil.Load()
		if until < soonestUntil {
			soonest = w
			soonestUntil = until
		}
	}
	if soonest != nil {
		return soonest, nil
	}
	return nil, ErrNoHealthyWorker
}

// TotalActiveStreams returns the sum of currently active streams across all connected bot workers.
func (p *Pool) TotalActiveStreams() int64 {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	bots := append([]*Worker(nil), p.botWorkers...)
	p.mu.RUnlock()
	var total int64
	for _, w := range bots {
		total += w.ActiveStreams()
	}
	return total
}

// Snapshots returns live telemetry for all configured bot workers.
func (p *Pool) Snapshots() []WorkerSnapshot {
	p.mu.RLock()
	all := make([]*Worker, len(p.botWorkers))
	copy(all, p.botWorkers)
	p.mu.RUnlock()

	now := time.Now()
	out := make([]WorkerSnapshot, 0, len(all))
	for _, w := range all {
		var cd int64
		if until := w.cooldownUntil.Load(); until > now.UnixNano() {
			cd = int64(time.Until(time.Unix(0, until)).Seconds()) + 1
		}
		out = append(out, WorkerSnapshot{
			ID:            w.ID,
			Kind:          string(w.Kind),
			Healthy:       w.healthy.Load() && !w.draining.Load(),
			ActiveStreams: w.ActiveStreams(),
			CooldownSec:   cd,
		})
	}
	return out
}

// WorkerPing describes a live MTProto ping check against one worker.
type WorkerPing struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// ClearWorkerCooldown resets the active FLOOD_WAIT cooldown on worker id.
func (p *Pool) ClearWorkerCooldown(id string) bool {
	w, ok := p.WorkerByID(id)
	if !ok {
		return false
	}
	w.ClearCooldown()
	return true
}

// PingWorkers measures MTProto Ping latency across all configured bot workers.
func (p *Pool) PingWorkers(ctx context.Context) []WorkerPing {
	p.mu.RLock()
	all := make([]*Worker, len(p.botWorkers))
	copy(all, p.botWorkers)
	p.mu.RUnlock()

	results := make([]WorkerPing, len(all))
	var wg sync.WaitGroup
	for i, w := range all {
		wg.Add(1)
		go func(idx int, wrk *Worker) {
			defer wg.Done()
			res := WorkerPing{ID: wrk.ID, Kind: string(wrk.Kind)}
			if wrk.Client == nil || !wrk.healthy.Load() {
				res.Error = "not connected"
				results[idx] = res
				return
			}
			pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			start := time.Now()
			if err := wrk.Client.Ping(pCtx); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
				res.LatencyMS = time.Since(start).Milliseconds()
			}
			results[idx] = res
		}(i, w)
	}
	wg.Wait()
	return results
}

func (p *Pool) sessionStorage(name string) telegram.SessionStorage {
	if p.cfg.SessionDir == "" {
		return &session.StorageMemory{}
	}
	safe := sanitizeBotSessionID(name)
	if safe == "" {
		safe = "session"
	}
	return &session.FileStorage{
		Path: filepath.Join(p.cfg.SessionDir, safe+".session.json"),
	}
}

func (p *Pool) startPrimaryBot(ctx context.Context) (*Worker, error) {
	waiter := floodwait.NewWaiter().
		WithMaxWait(15 * time.Second).
		WithServerErrorRetries(2).
		WithExempt(tg.UploadGetFileRequestTypeID)

	workerOnly := p.cfg.IsWorkerMode()
	var gaps *updates.Manager
	if !workerOnly {
		gaps = updates.New(updates.Config{
			Handler: p.dispatcher,
			Logger:  logzap.New(p.log.Named("gaps")),
		})
	}

	primaryCtx, primaryCancel := context.WithCancel(ctx)
	primaryDone := make(chan struct{})
	w := &Worker{
		ID:          "bot-primary",
		Kind:        WorkerBot,
		InflightSem: semaphore.NewWeighted(p.cfg.MaxInflightChunksPerWorker),
		isPrimary:   true,
		cancel:      primaryCancel,
		doneCh:      primaryDone,
	}

	opts := telegram.Options{
		Logger:            logzap.New(p.log.Named("primary")),
		SessionStorage:    p.sessionStorage("primary"),
		NoUpdates:         workerOnly,
		Resolver:          dcs.Plain(dcs.PlainOptions{Network: "tcp4"}),
		FilePoolSize:      int64(p.cfg.TGFilePoolSize),
		FileDCRegularOnly: true,
		MigrationTimeout:  15 * time.Second,
		Middlewares:       []telegram.Middleware{waiter},
	}
	if gaps != nil {
		opts.UpdateHandler = gaps
	}
	client := telegram.NewClient(p.cfg.APIID, p.cfg.APIHash, opts)
	w.Client = client
	w.API = client.API()

	readyCh := make(chan error, 1)
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer close(primaryDone)
		defer w.healthy.Store(false)

		runErr := waiter.Run(primaryCtx, func(ctx context.Context) error {
			return client.Run(ctx, func(ctx context.Context) error {
				self, err := authenticateBot(ctx, client, p.cfg.BotToken)
				if err != nil {
					readyCh <- err
					return err
				}
				ch, err := resolveLogChannel(ctx, client.API(), p.cfg.LogChannel, false)
				if err != nil {
					readyCh <- fmt.Errorf("primary bot cannot access LOG_CHANNEL %q: %w", p.cfg.LogChannel, err)
					return err
				}
				w.SetLogChannel(ch)
				if u := strings.TrimSpace(self.Username); u != "" {
					w.username.Store(u)
				}
				w.healthy.Store(true)
				p.log.Info("Primary bot connected",
					zap.Int64("bot_id", self.ID),
					zap.String("username", self.Username),
					zap.Int64("log_channel_id", ch.ChannelID),
					zap.Bool("worker_only", workerOnly),
				)
				readyCh <- nil

				if workerOnly {
					<-ctx.Done()
					return nil
				}
				return gaps.Run(ctx, client.API(), self.ID, updates.AuthOptions{
					IsBot:  true,
					Forget: true,
				})
			})
		})
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			select {
			case readyCh <- runErr:
			default:
			}
			p.log.Error("Primary bot exited with error", zap.Error(runErr))
		}
	}()

	select {
	case err := <-readyCh:
		if err != nil {
			primaryCancel()
			return nil, err
		}
		return w, nil
	case <-primaryCtx.Done():
		primaryCancel()
		return nil, primaryCtx.Err()
	}
}

func (p *Pool) startBotWorker(ctx context.Context, id, token string) (*Worker, error) {
	waiter := floodwait.NewWaiter().
		WithMaxWait(10 * time.Second).
		WithServerErrorRetries(2).
		WithExempt(tg.UploadGetFileRequestTypeID)

	workerCtx, workerCancel := context.WithCancel(ctx)
	doneCh := make(chan struct{})
	w := &Worker{
		ID:          id,
		Kind:        WorkerBot,
		InflightSem: semaphore.NewWeighted(p.cfg.MaxInflightChunksPerWorker),
		cancel:      workerCancel,
		doneCh:      doneCh,
	}

	opts := telegram.Options{
		Logger:            logzap.New(p.log.Named(id)),
		SessionStorage:    p.sessionStorage(id),
		NoUpdates:         true,
		Resolver:          dcs.Plain(dcs.PlainOptions{Network: "tcp4"}),
		FilePoolSize:      int64(p.cfg.TGFilePoolSize),
		FileDCRegularOnly: true,
		MigrationTimeout:  15 * time.Second,
		Middlewares:       []telegram.Middleware{waiter},
	}
	client := telegram.NewClient(p.cfg.APIID, p.cfg.APIHash, opts)
	w.Client = client
	w.API = client.API()

	readyCh := make(chan error, 1)
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer close(doneCh)
		defer w.healthy.Store(false)

		runErr := waiter.Run(workerCtx, func(ctx context.Context) error {
			return client.Run(ctx, func(ctx context.Context) error {
				self, err := authenticateBot(ctx, client, token)
				if err != nil {
					readyCh <- err
					return err
				}
				ch, err := resolveLogChannel(ctx, client.API(), p.cfg.LogChannel, false)
				if err != nil {
					readyCh <- fmt.Errorf("%s cannot access LOG_CHANNEL %q: %w", id, p.cfg.LogChannel, err)
					return err
				}
				w.SetLogChannel(ch)
				if u := strings.TrimSpace(self.Username); u != "" {
					w.username.Store(u)
				}
				w.healthy.Store(true)
				p.log.Info("Worker bot connected",
					zap.String("worker", id),
					zap.String("username", self.Username),
				)
				readyCh <- nil
				<-ctx.Done()
				return nil
			})
		})
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			select {
			case readyCh <- runErr:
			default:
			}
			p.log.Warn("Worker bot stopped", zap.String("worker", id), zap.Error(runErr))
		}
	}()

	select {
	case err := <-readyCh:
		if err != nil {
			workerCancel()
			return nil, err
		}
		return w, nil
	case <-workerCtx.Done():
		workerCancel()
		return nil, workerCtx.Err()
	}
}

func authenticateBot(ctx context.Context, client *telegram.Client, token string) (*tg.User, error) {
	if self, err := client.Self(ctx); err == nil && self.Bot {
		return self, nil
	}
	if _, err := client.Auth().Bot(ctx, token); err != nil {
		return nil, fmt.Errorf("bot auth: %w", err)
	}
	self, err := client.Self(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch bot self: %w", err)
	}
	return self, nil
}

func resolveLogChannel(ctx context.Context, api *tg.Client, raw string, allowDialogsFallback bool) (*tg.InputChannel, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("LOG_CHANNEL is empty")
	}

	if strings.HasPrefix(trimmed, "@") || !isNumericChatID(trimmed) {
		username := strings.TrimPrefix(trimmed, "@")
		res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{
			Username: username,
		})
		if err != nil {
			return nil, fmt.Errorf("resolve username @%s: %w", username, err)
		}
		for _, chat := range res.Chats {
			if ch, ok := chat.(*tg.Channel); ok {
				return &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, nil
			}
		}
		return nil, fmt.Errorf("@%s is not a channel/supergroup", username)
	}

	cleaned := strings.TrimPrefix(trimmed, "-100")
	cleaned = strings.TrimPrefix(cleaned, "-")
	channelID, err := strconv.ParseInt(cleaned, 10, 64)
	if err != nil || channelID <= 0 {
		return nil, fmt.Errorf("invalid channel ID %q", raw)
	}

	chats, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{
		&tg.InputChannel{ChannelID: channelID, AccessHash: 0},
	})
	if err == nil {
		for _, chat := range chats.GetChats() {
			if ch, ok := chat.(*tg.Channel); ok && ch.ID == channelID {
				return &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, nil
			}
		}
	}

	if allowDialogsFallback {
		dialogs, dErr := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetPeer: &tg.InputPeerEmpty{},
			Limit:      100,
		})
		if dErr == nil {
			var list []tg.ChatClass
			switch d := dialogs.(type) {
			case *tg.MessagesDialogs:
				list = d.Chats
			case *tg.MessagesDialogsSlice:
				list = d.Chats
			}
			for _, chat := range list {
				if ch, ok := chat.(*tg.Channel); ok && ch.ID == channelID {
					return &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, nil
				}
			}
		}
	}

	if err != nil {
		return nil, fmt.Errorf("channels.getChannels(%d): %w", channelID, err)
	}
	return nil, fmt.Errorf("channel %d not accessible; ensure this account/bot is a member/admin", channelID)
}

func isNumericChatID(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '-' {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
