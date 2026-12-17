package music

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/db"
)

const (
	coPlaySessionWindow = 10 * time.Minute
	coPlayBatchLimit    = 5000
	tasteLookbackDays   = 60
	tasteHalfLifeDays   = 30.0
	trendingLookback    = 7
	trendingPerLangCap  = 50
)

var eventTasteWeights = map[string]float64{
	"play_engaged":  0.65,
	"play_complete": 1.0,
	"like":          2.0,
	"unlike":        -2.0,
	"skip":          -1.5,
	"repeat":        0.5,
}

// Scheduler aggregates session co-occurrence pairs, computes UTC time-decayed taste profiles,
// refreshes 7-day rolling trending charts, and prunes historical telemetry.
type Scheduler struct {
	store Store
	log   *zap.Logger
	now   func() time.Time
}

// NewScheduler constructs a background analytics scheduler backed by store.
func NewScheduler(store Store, log *zap.Logger) *Scheduler {
	if log == nil {
		log = zap.NewNop()
	}
	return &Scheduler{
		store: store,
		log:   log.Named("music.scheduler"),
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// Start launches the periodic 20-minute maintenance loop until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context, interval time.Duration) {
	if s == nil || s.store == nil {
		return
	}
	if interval <= 0 {
		interval = 20 * time.Minute
	}
	go func() {
		// Initial delayed pass after startup so boot completes cleanly first.
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				if err := s.RunAll(runCtx); err != nil {
					s.log.Warn("Music scheduler pass failed", zap.Error(err))
				}
				cancel()
				timer.Reset(interval)
			}
		}
	}()
}

// RunAll executes one complete aggregation & pruning cycle synchronously.
func (s *Scheduler) RunAll(ctx context.Context) error {
	if s == nil || s.store == nil {
		return nil
	}
	if err := s.ProcessCoPlayPairs(ctx); err != nil {
		return err
	}
	if err := s.RecomputeUserTaste(ctx); err != nil {
		return err
	}
	if err := s.RecomputeTrending(ctx); err != nil {
		return err
	}
	return s.PruneOldData(ctx)
}

// ProcessCoPlayPairs processes bounded pages of unprocessed play_start events inside 10-minute session windows.
func (s *Scheduler) ProcessCoPlayPairs(ctx context.Context) error {
	lastRaw, err := s.store.GetState(ctx, "last_processed_event_id")
	if err != nil {
		return err
	}
	var lastID int64
	if lastRaw != "" {
		lastID, _ = strconv.ParseInt(lastRaw, 10, 64)
	}

	events, err := s.store.ListUnprocessedPlayStarts(ctx, lastID, coPlayBatchLimit)
	if err != nil || len(events) == 0 {
		return err
	}

	maxID := events[len(events)-1].ID
	sessions := make(map[string][]MusicEvent)
	for _, ev := range events {
		sess := ev.SessionID
		if sess == "" {
			sess = ev.UserKey
		}
		if sess == "" {
			continue
		}
		sessions[sess] = append(sessions[sess], ev)
	}

	pairCounts := make(map[[2]string]int64)
	for _, list := range sessions {
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.Before(list[j].CreatedAt) })
		for i := 0; i < len(list); i++ {
			e1 := list[i]
			for j := i + 1; j < len(list); j++ {
				e2 := list[j]
				if e2.CreatedAt.Sub(e1.CreatedAt) > coPlaySessionWindow {
					break
				}
				if e1.SongID == "" || e2.SongID == "" || e1.SongID == e2.SongID {
					continue
				}
				a, b := e1.SongID, e2.SongID
				if b < a {
					a, b = b, a
				}
				pairCounts[[2]string{a, b}]++
			}
		}
	}

	pairs := make([]db.MusicCoPlayPair, 0, len(pairCounts))
	for k, c := range pairCounts {
		pairs = append(pairs, db.MusicCoPlayPair{
			SongIDA:     k[0],
			SongIDB:     k[1],
			CoPlayCount: c,
		})
	}
	return s.store.UpsertCoOccurrences(ctx, pairs, maxID)
}

// RecomputeUserTaste updates per-profile decayed affinity scores using pure UTC math (30-day half-life).
func (s *Scheduler) RecomputeUserTaste(ctx context.Context) error {
	now := s.now().UTC()
	cutoff := now.AddDate(0, 0, -tasteLookbackDays)

	rows, err := s.store.ListRecentTasteEvents(ctx, cutoff)
	if err != nil {
		return err
	}

	type tasteKey struct {
		userKey string
		eType   string
		eVal    string
	}
	acc := make(map[tasteKey]float64)
	for _, r := range rows {
		weight, ok := eventTasteWeights[r.EventType]
		if !ok || r.UserKey == "" {
			continue
		}
		ageDays := now.Sub(r.CreatedAt.UTC()).Hours() / 24.0
		if ageDays < 0 {
			ageDays = 0
		}
		contrib := weight * math.Pow(0.5, ageDays/tasteHalfLifeDays)
		if r.PrimaryArtist != "" {
			acc[tasteKey{r.UserKey, "artist", r.PrimaryArtist}] += contrib
		}
		if r.Language != "" {
			acc[tasteKey{r.UserKey, "language", r.Language}] += contrib
		}
		if r.AlbumID != "" {
			acc[tasteKey{r.UserKey, "album", r.AlbumID}] += contrib
		}
	}

	// Merge persistent cold-start onboarding language & artist priors so scheduled refreshes retain explicit user selections.
	if states, err := s.store.ListStatePrefix(ctx, "onboarding:"); err == nil {
		for k, raw := range states {
			uk := strings.TrimPrefix(k, "onboarding:")
			if uk == "" || raw == "" {
				continue
			}
			var st OnboardingState
			if json.Unmarshal([]byte(raw), &st) != nil {
				continue
			}
			for _, lang := range st.Languages {
				lang = strings.TrimSpace(lang)
				if lang != "" {
					acc[tasteKey{uk, "language", lang}] += 3.0
				}
			}
			for _, ar := range st.Artists {
				name := strings.TrimSpace(ar.Name)
				if name != "" {
					acc[tasteKey{uk, "artist", name}] += 3.5
				}
			}
		}
	}

	out := make([]db.MusicTasteRecord, 0, len(acc))
	for k, score := range acc {
		out = append(out, db.MusicTasteRecord{
			UserKey:       k.userKey,
			EntityType:    k.eType,
			EntityValue:   k.eVal,
			AffinityScore: score,
			UpdatedAt:     now,
		})
	}
	return s.store.ReplaceUserTastes(ctx, cutoff, out)
}

// RecomputeTrending rebuilds the 7-day language trending chart cleanly inside one transaction.
func (s *Scheduler) RecomputeTrending(ctx context.Context) error {
	since := s.now().UTC().AddDate(0, 0, -trendingLookback)
	return s.store.RefreshTrending(ctx, since, trendingPerLangCap)
}

// PruneOldData enforces bounded retention windows for telemetry & history tables.
func (s *Scheduler) PruneOldData(ctx context.Context) error {
	now := s.now().UTC()
	return s.store.PruneOldData(ctx, now.AddDate(0, 0, -180), now.AddDate(0, 0, -365))
}
