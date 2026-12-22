package state

import (
	"testing"
	"time"
)

func TestSessionTrackerDedupesMultiThreadUsers(t *testing.T) {
	tr := NewSessionTracker()

	// Single downloader opening 4 parallel IDM threads counts as 1 user, 4 threads.
	rels := make([]func(int64), 0, 4)
	for i := 0; i < 4; i++ {
		rels = append(rels, tr.Acquire("kiran_p", "103.82.44.19", TrafficClassDownload, "Movie.mkv", "n1", "IDM"))
	}
	// One app viewer + one guest watch + one music listener.
	rApp := tr.Acquire("arjun_k", "10.0.0.2", TrafficClassApp, "Dune", "n1", "Android")
	rWatch := tr.Acquire("", "49.37.12.99", TrafficClassWatch, "Blade Runner", "main", "Chrome")
	rMusic := tr.Acquire("dev_x", "10.0.0.9", "music", "Midnight City", "main", "Desktop")

	snap := tr.Snapshot(50)
	if snap.TotalUsers != 4 || snap.Downloading != 1 || snap.StreamingApp != 1 || snap.StreamingWatch != 1 || snap.Music != 1 {
		t.Fatalf("unexpected unique counts: %+v", snap)
	}
	if snap.TotalThreads != 7 {
		t.Fatalf("expected 7 total threads, got %d", snap.TotalThreads)
	}
	if MaskIP("103.82.44.19") != "103.82.x.19" {
		t.Fatalf("unexpected masked IP: %s", MaskIP("103.82.44.19"))
	}

	// Release 3 of 4 download threads -> user must still count as active!
	rels[0](1024)
	rels[1](1024)
	rels[2](1024)
	snap2 := tr.Snapshot(50)
	if snap2.Downloading != 1 || snap2.TotalThreads != 4 {
		t.Fatalf("expected downloader still active with 1 thread, got %+v", snap2)
	}
	rels[3](1024)
	rApp(0)
	rWatch(0)
	rMusic(0)
	snap3 := tr.Snapshot(50)
	if snap3.TotalUsers != 0 || snap3.TotalThreads != 0 {
		t.Fatalf("expected empty tracker after releases, got %+v", snap3)
	}
}

func TestMetricHistoryDownsampleAndSysMetrics(t *testing.T) {
	h := NewMetricHistory()
	base := time.Now().UTC().Add(-20 * time.Minute).Unix()
	for i := 0; i < 120; i++ {
		h.Record(MetricPoint{
			UnixSec: base + int64(i*10),
			BPS:     float64(i),
			Users:   i % 10,
		})
	}
	pts := h.Slice("1h")
	if len(pts) == 0 || len(pts) > 60 {
		t.Fatalf("expected downsampled slice in (0,60], got %d", len(pts))
	}
	sys := CollectSystemMetrics()
	if sys.CPUCores <= 0 || sys.Goroutines <= 0 {
		t.Fatalf("expected valid runtime metrics: %+v", sys)
	}
}
