package server

import (
	"fmt"
	"net/http"
	"strings"

	"tg-dirl/internal/state"
)

type cacheByteStatsProvider interface {
	CacheByteStats() (chunkBytes int64, subHits, subMisses, subBytes int64)
}

func (s *Server) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	var b strings.Builder

	addMetric := func(name, mtype string, val any) {
		fmt.Fprintf(&b, "# TYPE %s %s\n%s %v\n", name, mtype, name, val)
	}

	addMetric("aurora_active_streams", "gauge", s.activeStreams.Load())
	addMetric("aurora_active_downloads", "gauge", s.activeDownloads.Load())
	addMetric("aurora_active_app_streams", "gauge", s.activeAppStreams.Load())
	addMetric("aurora_active_watch_streams", "gauge", s.activeWatchStreams.Load())
	addMetric("aurora_total_requests_total", "counter", s.totalRequests.Load())
	addMetric("aurora_bytes_served_total", "counter", s.bytesServed.Load())

	type cacheStatProvider interface {
		CacheStats() (entries int, capacityMB int, hits, misses int64)
	}
	var cacheStats cacheStatProvider
	if s.cacheCtrl != nil {
		cacheStats = s.cacheCtrl
	} else if sp, ok := s.streamer.(cacheStatProvider); ok {
		cacheStats = sp
	}
	if cacheStats != nil {
		entries, capMB, hits, misses := cacheStats.CacheStats()
		addMetric("aurora_chunk_cache_entries", "gauge", entries)
		addMetric("aurora_chunk_cache_capacity_mb", "gauge", capMB)
		addMetric("aurora_chunk_cache_hits_total", "counter", hits)
		addMetric("aurora_chunk_cache_misses_total", "counter", misses)
		if bp, ok := cacheStats.(cacheByteStatsProvider); ok {
			chunkBytes, subHits, subMisses, subBytes := bp.CacheByteStats()
			addMetric("aurora_chunk_cache_bytes", "gauge", chunkBytes)
			addMetric("aurora_subchunk_cache_hits_total", "counter", subHits)
			addMetric("aurora_subchunk_cache_misses_total", "counter", subMisses)
			addMetric("aurora_subchunk_cache_bytes", "gauge", subBytes)
		}
	}

	if s.music != nil && s.music.Proxy != nil {
		entries, bytesUsed, hits, misses := s.music.Proxy.BlockCacheStats()
		addMetric("aurora_music_block_cache_entries", "gauge", entries)
		addMetric("aurora_music_block_cache_bytes", "gauge", bytesUsed)
		addMetric("aurora_music_block_cache_hits_total", "counter", hits)
		addMetric("aurora_music_block_cache_misses_total", "counter", misses)
	}

	botsTotal, botsHealthy, botsCooldown := s.collectBotHealthSummary()
	addMetric("aurora_bots_total", "gauge", botsTotal)
	addMetric("aurora_bots_healthy", "gauge", botsHealthy)
	addMetric("aurora_bots_cooldown", "gauge", botsCooldown)

	var nodesOnline, nodesStandby, nodesOffline int
	if s.nodes != nil {
		for _, rn := range s.nodes.Statuses() {
			switch {
			case rn.Healthy:
				nodesOnline++
			case rn.Standby || rn.ElasticState == "standby" || rn.ElasticState == "standby_idle" || rn.ElasticState == "standby_prearmed":
				nodesStandby++
			default:
				nodesOffline++
			}
		}
	}
	fmt.Fprintf(&b, "# TYPE aurora_cluster_nodes gauge\n")
	fmt.Fprintf(&b, "aurora_cluster_nodes{state=\"online\"} %d\n", nodesOnline)
	fmt.Fprintf(&b, "aurora_cluster_nodes{state=\"standby\"} %d\n", nodesStandby)
	fmt.Fprintf(&b, "aurora_cluster_nodes{state=\"offline\"} %d\n", nodesOffline)

	tt := s.collectTransferTelemetry()
	addMetric("aurora_transfer_ewma_bps", "gauge", tt.EWMAChunkBPS)
	addMetric("aurora_transfer_ewma_ttfb_ms", "gauge", tt.EWMATTFBMS)
	addMetric("aurora_transfer_flood_waits_1m", "gauge", tt.FloodWaits1m)

	addMetric("aurora_party_active_rooms", "gauge", s.party.activeCount())
	rssMB, _ := state.ReadProcessMemoryMB()
	addMetric("aurora_process_rss_bytes", "gauge", rssMB*1024*1024)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}
