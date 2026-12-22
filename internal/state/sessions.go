package state

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// ActiveSessionView describes one deduplicated active viewer/downloader/music session.
type ActiveSessionView struct {
	Key         string `json:"key"`
	User        string `json:"user"`
	IsGuest     bool   `json:"is_guest,omitempty"`
	Class       string `json:"class"` // app | watch | download | music
	MediaLabel  string `json:"media_label,omitempty"`
	NodeID      string `json:"node_id,omitempty"`
	Threads     int    `json:"threads"`
	BytesServed int64  `json:"bytes_served,omitempty"`
	StartedUnix int64  `json:"started_unix"`
	DurationSec int64  `json:"duration_sec"`
	ClientHint  string `json:"client_hint,omitempty"`
	ClientIP    string `json:"client_ip,omitempty"`
	MaskedIP    string `json:"masked_ip,omitempty"`
}

// LiveUsersSummary aggregates deduplicated unique user counts across streaming, downloading, and music.
type LiveUsersSummary struct {
	TotalUsers     int                 `json:"total_users"`
	StreamingApp   int                 `json:"streaming_app"`
	StreamingWatch int                 `json:"streaming_watch"`
	Downloading    int                 `json:"downloading"`
	Music          int                 `json:"music"`
	TotalThreads   int                 `json:"total_threads"`
	Sessions       []ActiveSessionView `json:"sessions,omitempty"`
}

type sessionEntry struct {
	key         string
	user        string
	isGuest     bool
	class       string
	mediaLabel  string
	nodeID      string
	threads     int
	bytesServed int64
	startedAt   time.Time
	clientHint  string
	clientIP    string
	maskedIP    string
}

// SessionTracker tracks active HTTP range connections and deduplicates them by viewer key
// (authenticated username when known, else client IP) so multi-thread downloaders count as 1 user.
type SessionTracker struct {
	mu      sync.Mutex
	maxRows int
	entries map[string]*sessionEntry
	nowFn   func() time.Time
}

// NewSessionTracker creates a bounded, thread-safe SessionTracker.
func NewSessionTracker() *SessionTracker {
	return &SessionTracker{
		maxRows: 120,
		entries: make(map[string]*sessionEntry),
		nowFn:   time.Now,
	}
}

// MaskIP obscures the trailing segments of IPv4 or IPv6 addresses for safer overview display.
func MaskIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return "unknown"
	}
	if strings.Contains(ip, ".") {
		parts := strings.Split(ip, ".")
		if len(parts) == 4 {
			return parts[0] + "." + parts[1] + ".x." + parts[3]
		}
	}
	if idx := strings.LastIndex(ip, ":"); idx > 0 {
		return ip[:idx] + ":*"
	}
	return ip
}

// NormalizeSessionClass coerces arbitrary trafficClass strings into canonical UI labels.
func NormalizeSessionClass(trafficClass string) string {
	switch strings.ToLower(strings.TrimSpace(trafficClass)) {
	case TrafficClassApp, "stream_app":
		return "app"
	case TrafficClassDownload, "attachment":
		return "download"
	case "music", "audio":
		return "music"
	default:
		return "watch"
	}
}

// Acquire registers one active connection thread for a viewer and returns a release closure.
func (st *SessionTracker) Acquire(user, clientIP, trafficClass, mediaLabel, nodeID, clientHint string) func(bytes int64) {
	if st == nil {
		return func(int64) {}
	}
	cls := NormalizeSessionClass(trafficClass)
	u := strings.TrimSpace(user)
	ip := strings.TrimSpace(clientIP)
	isGuest := false
	displayUser := u
	if displayUser == "" {
		isGuest = true
		displayUser = "guest·" + MaskIP(ip)
	} else if !strings.HasPrefix(displayUser, "@") {
		displayUser = "@" + displayUser
	}
	key := cls + "|" + strings.ToLower(displayUser) + "|" + ip
	now := st.nowFn().UTC()

	st.mu.Lock()
	e, ok := st.entries[key]
	if !ok {
		e = &sessionEntry{
			key:        key,
			user:       displayUser,
			isGuest:    isGuest,
			class:      cls,
			mediaLabel: truncateRunes(strings.TrimSpace(mediaLabel), 96),
			nodeID:     strings.TrimSpace(nodeID),
			startedAt:  now,
			clientHint: truncateRunes(strings.TrimSpace(clientHint), 48),
			clientIP:   ip,
			maskedIP:   MaskIP(ip),
		}
		st.entries[key] = e
	}
	e.threads++
	if mediaLabel != "" && e.mediaLabel == "" {
		e.mediaLabel = truncateRunes(strings.TrimSpace(mediaLabel), 96)
	}
	if clientHint != "" && e.clientHint == "" {
		e.clientHint = truncateRunes(strings.TrimSpace(clientHint), 48)
	}
	st.mu.Unlock()

	var once sync.Once
	return func(bytes int64) {
		once.Do(func() {
			st.mu.Lock()
			if cur, exists := st.entries[key]; exists {
				if bytes > 0 {
					cur.bytesServed += bytes
				}
				cur.threads--
				if cur.threads <= 0 {
					delete(st.entries, key)
				}
			}
			st.mu.Unlock()
		})
	}
}

// Snapshot returns deduplicated unique counts and up to limit session rows ordered by most threads / newest.
func (st *SessionTracker) Snapshot(limit int) LiveUsersSummary {
	if st == nil {
		return LiveUsersSummary{}
	}
	if limit <= 0 {
		limit = st.maxRows
	}
	now := st.nowFn().UTC()

	st.mu.Lock()
	uniqueAll := make(map[string]struct{}, len(st.entries))
	uniqueApp := make(map[string]struct{})
	uniqueWatch := make(map[string]struct{})
	uniqueDL := make(map[string]struct{})
	uniqueMusic := make(map[string]struct{})
	totalThreads := 0
	rows := make([]ActiveSessionView, 0, len(st.entries))
	for _, e := range st.entries {
		id := strings.ToLower(e.user)
		if e.isGuest {
			id = "ip:" + e.clientIP
		}
		uniqueAll[id] = struct{}{}
		switch e.class {
		case "app":
			uniqueApp[id] = struct{}{}
		case "download":
			uniqueDL[id] = struct{}{}
		case "music":
			uniqueMusic[id] = struct{}{}
		default:
			uniqueWatch[id] = struct{}{}
		}
		totalThreads += e.threads
		dur := int64(now.Sub(e.startedAt).Seconds())
		if dur < 0 {
			dur = 0
		}
		rows = append(rows, ActiveSessionView{
			Key:         e.key,
			User:        e.user,
			IsGuest:     e.isGuest,
			Class:       e.class,
			MediaLabel:  e.mediaLabel,
			NodeID:      e.nodeID,
			Threads:     e.threads,
			BytesServed: e.bytesServed,
			StartedUnix: e.startedAt.Unix(),
			DurationSec: dur,
			ClientHint:  e.clientHint,
			ClientIP:    e.clientIP,
			MaskedIP:    e.maskedIP,
		})
	}
	st.mu.Unlock()

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Threads != rows[j].Threads {
			return rows[i].Threads > rows[j].Threads
		}
		return rows[i].StartedUnix > rows[j].StartedUnix
	})
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return LiveUsersSummary{
		TotalUsers:     len(uniqueAll),
		StreamingApp:   len(uniqueApp),
		StreamingWatch: len(uniqueWatch),
		Downloading:    len(uniqueDL),
		Music:          len(uniqueMusic),
		TotalThreads:   totalThreads,
		Sessions:       rows,
	}
}

func truncateRunes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
