package tg

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	gotd "github.com/gotd/td/tg"
	"go.uber.org/zap"

	"tg-dirl/internal/config"
)

func TestBotPoolAcquireLeastLoadedAndCooldown(t *testing.T) {
	botPrimary := &Worker{ID: "bot-primary", Kind: WorkerBot}
	botPrimary.healthy.Store(true)
	bot1 := &Worker{ID: "bot-1", Kind: WorkerBot}
	bot1.healthy.Store(true)
	bot2 := &Worker{ID: "bot-2", Kind: WorkerBot}
	bot2.healthy.Store(true)

	pool := &Pool{
		primary:    botPrimary,
		botWorkers: []*Worker{botPrimary, bot1, bot2},
	}

	relPrimary := botPrimary.AcquireStream()
	defer relPrimary()
	bot2.MarkCooldown(30 * time.Second)

	// botPrimary has 1 stream and bot2 is in cooldown, so AcquireWorker picks idle healthy bot-1.
	w, err := pool.AcquireWorker(nil)
	if err != nil {
		t.Fatalf("AcquireWorker failed: %v", err)
	}
	if w.ID != "bot-1" {
		t.Fatalf("expected least-loaded bot-1, got %s", w.ID)
	}

	// Excluding bot-1 leaves botPrimary (healthy, not excluded) ahead of cooled-down bot-2.
	w2, err := pool.AcquireWorker(map[string]bool{"bot-1": true})
	if err != nil {
		t.Fatalf("AcquireWorker failover failed: %v", err)
	}
	if w2.ID != "bot-primary" {
		t.Fatalf("expected failover bot-primary, got %s", w2.ID)
	}

	if got := pool.HealthyBotCount(); got != 3 {
		t.Fatalf("expected HealthyBotCount=3, got %d", got)
	}
}

func TestMediaResolverGetFallbackAcrossBots(t *testing.T) {
	botPrimary := &Worker{ID: "bot-primary", Kind: WorkerBot}
	botPrimary.healthy.Store(true)
	bot1 := &Worker{ID: "bot-1", Kind: WorkerBot}
	bot1.healthy.Store(true)

	pool := &Pool{
		primary:    botPrimary,
		botWorkers: []*Worker{botPrimary, bot1},
	}

	mr := NewMediaResolver(pool)
	want := &FileMeta{
		MsgID:    145,
		FileName: "movie-4k.mkv",
		Size:     3500 * 1024 * 1024,
		MimeType: "video/x-matroska",
	}
	mr.PrimeForWorker(want, "bot-1")

	got, err := mr.Get(context.Background(), 145)
	if err != nil {
		t.Fatalf("MediaResolver.Get failed: %v", err)
	}
	if got.FileName != want.FileName || got.Size != want.Size {
		t.Fatalf("unexpected FileMeta: %+v", got)
	}
}

func TestWorkerFloodWaitPacing(t *testing.T) {
	w := &Worker{ID: "bot-1", Kind: WorkerBot}
	w.NoteFloodWait(120 * time.Millisecond)

	start := time.Now()
	if err := w.WaitFlood(context.Background()); err != nil {
		t.Fatalf("WaitFlood returned error: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 90*time.Millisecond {
		t.Fatalf("expected WaitFlood to wait near 120ms, got %v", elapsed)
	}
}

func TestPoolAssignAndGracefulReleaseWhileStreaming(t *testing.T) {
	sessDir := t.TempDir()
	cfg := &config.Config{
		BotMode:        "worker",
		BotPoolEnabled: true,
		MainBaseURL:    "https://main.example",
		SessionDir:     sessDir,
	}
	pool := NewPool(cfg, zap.NewNop(), gotd.NewUpdateDispatcher())
	pool.startWorkerFn = func(ctx context.Context, id, token string) (*Worker, error) {
		workerCtx, cancel := context.WithCancel(ctx)
		doneCh := make(chan struct{})
		// Simulate persisted MTProto session file on disk.
		sessPath := filepath.Join(sessDir, id+".session.json")
		if err := os.WriteFile(sessPath, []byte(`{"test":"`+id+`"}`), 0o600); err != nil {
			cancel()
			close(doneCh)
			return nil, err
		}
		w := &Worker{
			ID:     id,
			Kind:   WorkerBot,
			cancel: cancel,
			doneCh: doneCh,
		}
		w.healthy.Store(true)
		go func() {
			<-workerCtx.Done()
			w.healthy.Store(false)
			close(doneCh)
		}()
		return w, nil
	}

	if err := pool.Start(context.Background()); err != nil {
		t.Fatalf("Start in empty bot-pool mode failed: %v", err)
	}
	defer pool.Stop()

	if pool.Ready() || pool.HealthyBotCount() != 0 {
		t.Fatalf("expected empty standby pool before assignment: ready=%v count=%d", pool.Ready(), pool.HealthyBotCount())
	}

	if err := pool.AssignBotToken(context.Background(), "5768391364", "5768391364:tok1"); err != nil {
		t.Fatalf("AssignBotToken 1 failed: %v", err)
	}
	// Idempotent repeat assign must succeed cleanly.
	if err := pool.AssignBotToken(context.Background(), "5768391364", "5768391364:tok1"); err != nil {
		t.Fatalf("repeat AssignBotToken 1 failed: %v", err)
	}
	if err := pool.AssignBotToken(context.Background(), "5777777777", "5777777777:tok2"); err != nil {
		t.Fatalf("AssignBotToken 2 failed: %v", err)
	}
	if !pool.Ready() || pool.HealthyBotCount() != 2 {
		t.Fatalf("expected Ready=true HealthyBotCount=2, got ready=%v count=%d", pool.Ready(), pool.HealthyBotCount())
	}
	if ids := pool.ManagedBotIDs(); len(ids) != 2 {
		t.Fatalf("expected 2 ManagedBotIDs, got %v", ids)
	}

	w1, ok := pool.WorkerByID("5768391364")
	if !ok {
		t.Fatalf("WorkerByID 5768391364 missing")
	}
	relStream := w1.AcquireStream()

	releaseDone := make(chan error, 1)
	go func() {
		releaseDone <- pool.ReleaseBot(context.Background(), "5768391364")
	}()

	// Wait until draining flag is visible and ensure new streams never hit draining bot-1.
	deadline := time.Now().Add(2 * time.Second)
	for !w1.draining.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for draining flag")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-releaseDone:
		t.Fatalf("ReleaseBot returned before active stream finished: %v", err)
	case <-time.After(40 * time.Millisecond):
	}

	for i := 0; i < 6; i++ {
		picked, err := pool.AcquireWorker(nil)
		if err != nil {
			t.Fatalf("AcquireWorker during drain failed: %v", err)
		}
		if picked.ID != "5777777777" {
			t.Fatalf("expected non-draining bot 5777777777, got %s", picked.ID)
		}
	}

	// Complete the in-flight stream; ReleaseBot should finish and preserve .session.json.
	relStream()
	select {
	case err := <-releaseDone:
		if err != nil {
			t.Fatalf("ReleaseBot failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for ReleaseBot after stream ended")
	}

	if _, err := os.Stat(filepath.Join(sessDir, "5768391364.session.json")); err != nil {
		t.Fatalf("expected session file preserved after release: %v", err)
	}
	if pool.HealthyBotCount() != 1 {
		t.Fatalf("expected HealthyBotCount=1 after release, got %d", pool.HealthyBotCount())
	}

	if err := pool.ReleaseBot(context.Background(), "5777777777"); err != nil {
		t.Fatalf("ReleaseBot 2 failed: %v", err)
	}
	if pool.Ready() || pool.HealthyBotCount() != 0 {
		t.Fatalf("expected empty standby state after releasing last bot: ready=%v count=%d", pool.Ready(), pool.HealthyBotCount())
	}
}
