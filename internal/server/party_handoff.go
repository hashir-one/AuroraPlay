package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	lru "github.com/hashicorp/golang-lru/v2"
)

const (
	partyCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	partyRoomIdleTTL  = 25 * time.Minute
	partyMaxChatMsgs  = 40
)

// WatchPartyChatMessage represents a compact synced message or reaction in a Watch Party room.
type WatchPartyChatMessage struct {
	SenderName string    `json:"sender_name"`
	ClientID   string    `json:"client_id"`
	Action     string    `json:"action"` // "chat" or "react"
	Message    string    `json:"message"`
	CreatedAt  time.Time `json:"created_at"`
}

// WatchPartyRoomSnapshot serializes the live state of a Watch Party room.
type WatchPartyRoomSnapshot struct {
	Code        string                  `json:"code"`
	Title       string                  `json:"title"`
	TitleID     int64                   `json:"title_id,omitempty"`
	StreamURL   string                  `json:"stream_url,omitempty"`
	MediaType   string                  `json:"media_type,omitempty"`
	HostClient  string                  `json:"host_client_id,omitempty"`
	PositionMs  int64                   `json:"position_ms"`
	Playing     bool                    `json:"playing"`
	Speed       float64                 `json:"speed"`
	MemberCount int                     `json:"member_count"`
	UpdatedAt   time.Time               `json:"updated_at"`
	Chat        []WatchPartyChatMessage `json:"chat,omitempty"`
}

// WatchPartyEvent is broadcast to all room WebSocket & SSE subscribers on state changes.
type WatchPartyEvent struct {
	Type           string                 `json:"type"` // "state", "chat", "react", "presence"
	Action         string                 `json:"action,omitempty"`
	SenderClientID string                 `json:"sender_client_id,omitempty"`
	SenderName     string                 `json:"sender_name,omitempty"`
	Message        string                 `json:"message,omitempty"`
	Room           WatchPartyRoomSnapshot `json:"room"`
	Timestamp      time.Time              `json:"timestamp"`
}

type partySubscriber struct {
	clientID string
	name     string
	ch       chan WatchPartyEvent
	once     sync.Once
}

func (ps *partySubscriber) close() {
	ps.once.Do(func() { close(ps.ch) })
}

type partyRoom struct {
	mu          sync.Mutex
	code        string
	title       string
	titleID     int64
	streamURL   string
	mediaType   string
	hostClient  string
	positionMs  int64
	playing     bool
	speed       float64
	updatedAt   time.Time
	createdAt   time.Time
	chat        []WatchPartyChatMessage
	subscribers map[*partySubscriber]struct{}
}

func (r *partyRoom) snapshotLocked() WatchPartyRoomSnapshot {
	speed := r.speed
	if speed <= 0 {
		speed = 1.0
	}
	chatCopy := append([]WatchPartyChatMessage(nil), r.chat...)
	return WatchPartyRoomSnapshot{
		Code:        r.code,
		Title:       r.title,
		TitleID:     r.titleID,
		StreamURL:   r.streamURL,
		MediaType:   r.mediaType,
		HostClient:  r.hostClient,
		PositionMs:  r.estimatedPositionLocked(time.Now().UTC()),
		Playing:     r.playing,
		Speed:       speed,
		MemberCount: len(r.subscribers),
		UpdatedAt:   r.updatedAt,
		Chat:        chatCopy,
	}
}

func (r *partyRoom) estimatedPositionLocked(now time.Time) int64 {
	pos := r.positionMs
	if r.playing && !r.updatedAt.IsZero() && now.After(r.updatedAt) {
		speed := r.speed
		if speed <= 0 {
			speed = 1.0
		}
		elapsed := now.Sub(r.updatedAt).Milliseconds()
		if elapsed > 0 && elapsed < 12*3600*1000 {
			pos += int64(float64(elapsed) * speed)
		}
	}
	if pos < 0 {
		pos = 0
	}
	return pos
}

func (r *partyRoom) broadcastLocked(ev WatchPartyEvent) {
	for sub := range r.subscribers {
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

type partyHub struct {
	mu    sync.RWMutex
	rooms *lru.Cache[string, *partyRoom]
}

func newPartyHub() *partyHub {
	cache, _ := lru.New[string, *partyRoom](256)
	return &partyHub{rooms: cache}
}

func (h *partyHub) activeCount() int {
	if h == nil || h.rooms == nil {
		return 0
	}
	h.mu.RLock()
	n := h.rooms.Len()
	h.mu.RUnlock()
	return n
}

func generatePartyCode() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	var out [6]byte
	for i := range out {
		out[i] = partyCodeAlphabet[int(b[i])%len(partyCodeAlphabet)]
	}
	return string(out[:])
}

func (h *partyHub) createRoom(title string, titleID int64, streamURL, mediaType, clientID string, posMs int64, playing bool) *partyRoom {
	now := time.Now().UTC()
	h.mu.Lock()
	defer h.mu.Unlock()
	code := generatePartyCode()
	for i := 0; i < 8 && h.rooms.Contains(code); i++ {
		code = generatePartyCode()
	}
	if posMs < 0 {
		posMs = 0
	}
	room := &partyRoom{
		code:        code,
		title:       truncateStr(strings.TrimSpace(title), 160),
		titleID:     titleID,
		streamURL:   strings.TrimSpace(streamURL),
		mediaType:   strings.TrimSpace(mediaType),
		hostClient:  strings.TrimSpace(clientID),
		positionMs:  posMs,
		playing:     playing,
		speed:       1.0,
		updatedAt:   now,
		createdAt:   now,
		subscribers: make(map[*partySubscriber]struct{}),
	}
	h.rooms.Add(code, room)
	return room
}

func (h *partyHub) getRoom(code string) (*partyRoom, bool) {
	norm := strings.ToUpper(strings.TrimSpace(code))
	if norm == "" || h == nil || h.rooms == nil {
		return nil, false
	}
	h.mu.RLock()
	room, ok := h.rooms.Get(norm)
	h.mu.RUnlock()
	if !ok || room == nil {
		return nil, false
	}
	room.mu.Lock()
	expired := len(room.subscribers) == 0 && time.Since(room.updatedAt) > partyRoomIdleTTL
	room.mu.Unlock()
	if expired {
		h.mu.Lock()
		h.rooms.Remove(norm)
		h.mu.Unlock()
		return nil, false
	}
	return room, true
}

// HandoffDevice tracks an active listening client belonging to one AuroraPlay account.
type HandoffDevice struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Platform   string    `json:"platform"`
	LastSeen   time.Time `json:"last_seen"`
}

// HandoffEnvelope carries playable Video, Music, or Live TV handoff state between user devices.
type HandoffEnvelope struct {
	ID             string    `json:"id"`
	SourceDevice   string    `json:"source_device"`
	TargetDeviceID string    `json:"target_device_id,omitempty"`
	Kind           string    `json:"kind"` // "video", "music", "live"
	Title          string    `json:"title"`
	Subtitle       string    `json:"subtitle,omitempty"`
	TitleID        int64     `json:"title_id,omitempty"`
	MsgID          int       `json:"msg_id,omitempty"`
	ChannelID      int64     `json:"channel_id,omitempty"`
	SongID         string    `json:"song_id,omitempty"`
	LiveChannelID  string    `json:"live_channel_id,omitempty"`
	StreamURL      string    `json:"stream_url,omitempty"`
	CoverURL       string    `json:"cover_url,omitempty"`
	PositionMs     int64     `json:"position_ms,omitempty"`
	QueueSongIDs   []string  `json:"queue_song_ids,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// HandoffEvent is delivered in real time over SSE or WebSocket to account devices.
type HandoffEvent struct {
	Type      string           `json:"type"` // "state", "handoff", "handoff_cleared", "presence"
	Pending   *HandoffEnvelope `json:"pending,omitempty"`
	Devices   []HandoffDevice  `json:"devices"`
	Timestamp time.Time        `json:"timestamp"`
}

type handoffSubscriber struct {
	deviceID string
	ch       chan HandoffEvent
	once     sync.Once
}

func (hs *handoffSubscriber) close() {
	hs.once.Do(func() { close(hs.ch) })
}

type ownerHandoffState struct {
	mu      sync.Mutex
	pending *HandoffEnvelope
	devices map[string]HandoffDevice
	subs    map[*handoffSubscriber]struct{}
}

func (o *ownerHandoffState) activeDevicesLocked(now time.Time) []HandoffDevice {
	out := make([]HandoffDevice, 0, len(o.devices))
	for k, d := range o.devices {
		if now.Sub(d.LastSeen) > 10*time.Minute {
			delete(o.devices, k)
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].LastSeen.After(out[j].LastSeen)
	})
	return out
}

func (o *ownerHandoffState) broadcastLocked(ev HandoffEvent, skip *handoffSubscriber) {
	for sub := range o.subs {
		if skip != nil && sub == skip {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

type handoffHub struct {
	mu     sync.Mutex
	owners *lru.Cache[string, *ownerHandoffState]
}

func newHandoffHub() *handoffHub {
	cache, _ := lru.New[string, *ownerHandoffState](512)
	return &handoffHub{owners: cache}
}

func (h *handoffHub) getOrCreate(ownerKey string) *ownerHandoffState {
	h.mu.Lock()
	defer h.mu.Unlock()
	if st, ok := h.owners.Get(ownerKey); ok && st != nil {
		return st
	}
	st := &ownerHandoffState{
		devices: make(map[string]HandoffDevice),
		subs:    make(map[*handoffSubscriber]struct{}),
	}
	h.owners.Add(ownerKey, st)
	return st
}

func truncateStr(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}

func (s *Server) authorizePartyRequest(r *http.Request, bodyWatchToken string) (clientName string, ok bool) {
	if auth, authed := s.resolveAppAuth(r); authed {
		return auth.UserKey, true
	}
	wt := strings.TrimSpace(bodyWatchToken)
	if wt == "" {
		wt = strings.TrimSpace(r.URL.Query().Get("watch_token"))
	}
	if wt != "" && s.signer != nil {
		if _, _, err := s.signer.VerifyWithChannel(wt); err == nil {
			return "guest", true
		}
	}
	return "", false
}

func (s *Server) applyPartyMessage(room *partyRoom, clientID, senderName, action, chatMsg string, posMs int64, playing *bool, speed float64) WatchPartyEvent {
	now := time.Now().UTC()
	room.mu.Lock()
	defer room.mu.Unlock()

	if strings.TrimSpace(senderName) == "" {
		senderName = "Viewer"
	}
	senderName = truncateStr(strings.TrimSpace(senderName), 40)
	if room.hostClient == "" && clientID != "" {
		room.hostClient = clientID
	}

	evType := "state"
	normAct := strings.ToLower(strings.TrimSpace(action))
	switch normAct {
	case "play":
		if posMs >= 0 {
			room.positionMs = posMs
		}
		room.playing = true
		room.updatedAt = now
	case "pause":
		if posMs >= 0 {
			room.positionMs = posMs
		} else {
			room.positionMs = room.estimatedPositionLocked(now)
		}
		room.playing = false
		room.updatedAt = now
	case "seek":
		if posMs >= 0 {
			room.positionMs = posMs
		}
		if playing != nil {
			room.playing = *playing
		}
		room.updatedAt = now
	case "speed":
		if speed >= 0.25 && speed <= 4.0 {
			room.positionMs = room.estimatedPositionLocked(now)
			room.speed = speed
			room.updatedAt = now
		}
	case "chat", "react":
		evType = normAct
		msg := truncateStr(strings.TrimSpace(chatMsg), 300)
		if msg != "" {
			room.chat = append(room.chat, WatchPartyChatMessage{
				SenderName: senderName,
				ClientID:   clientID,
				Action:     normAct,
				Message:    msg,
				CreatedAt:  now,
			})
			if len(room.chat) > partyMaxChatMsgs {
				room.chat = append([]WatchPartyChatMessage(nil), room.chat[len(room.chat)-partyMaxChatMsgs:]...)
			}
			room.updatedAt = now
		}
		ev := WatchPartyEvent{
			Type:           evType,
			Action:         normAct,
			SenderClientID: clientID,
			SenderName:     senderName,
			Message:        msg,
			Room:           room.snapshotLocked(),
			Timestamp:      now,
		}
		room.broadcastLocked(ev)
		return ev
	default:
		if posMs >= 0 {
			room.positionMs = posMs
		}
		if playing != nil {
			room.playing = *playing
		}
		if speed >= 0.25 && speed <= 4.0 {
			room.speed = speed
		}
		room.updatedAt = now
	}

	ev := WatchPartyEvent{
		Type:           evType,
		Action:         normAct,
		SenderClientID: clientID,
		SenderName:     senderName,
		Room:           room.snapshotLocked(),
		Timestamp:      now,
	}
	room.broadcastLocked(ev)
	return ev
}

func (s *Server) handleCreatePartyRoom(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title      string `json:"title"`
		TitleID    int64  `json:"title_id"`
		StreamURL  string `json:"stream_url"`
		MediaType  string `json:"media_type"`
		ClientID   string `json:"client_id"`
		PositionMs int64  `json:"position_ms"`
		Playing    bool   `json:"playing"`
		WatchToken string `json:"watch_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	if _, ok := s.authorizePartyRequest(r, req.WatchToken); !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication or valid watch token required"})
		return
	}
	if s.party == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "party hub unavailable"})
		return
	}
	if req.ClientID == "" {
		req.ClientID = "host-" + generatePartyCode()
	}
	room := s.party.createRoom(req.Title, req.TitleID, req.StreamURL, req.MediaType, req.ClientID, req.PositionMs, req.Playing)
	room.mu.Lock()
	snap := room.snapshotLocked()
	room.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"room":    snap,
		"ws_url":  fmt.Sprintf("/api/app/party/%s/ws", snap.Code),
		"sse_url": fmt.Sprintf("/api/app/party/%s/events", snap.Code),
	})
}

func (s *Server) handleGetPartyRoom(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizePartyRequest(r, ""); !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	code := r.PathValue("code")
	room, ok := s.party.getRoom(code)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "watch party room not found"})
		return
	}
	room.mu.Lock()
	snap := room.snapshotLocked()
	room.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "room": snap})
}

func (s *Server) handlePartyControl(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientID   string  `json:"client_id"`
		SenderName string  `json:"sender_name"`
		Action     string  `json:"action"`
		PositionMs int64   `json:"position_ms"`
		Playing    *bool   `json:"playing"`
		Speed      float64 `json:"speed"`
		Message    string  `json:"message"`
		WatchToken string  `json:"watch_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	fallbackName, ok := s.authorizePartyRequest(r, req.WatchToken)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	if strings.TrimSpace(req.SenderName) == "" {
		req.SenderName = fallbackName
	}
	room, exists := s.party.getRoom(r.PathValue("code"))
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "watch party room not found"})
		return
	}
	ev := s.applyPartyMessage(room, req.ClientID, req.SenderName, req.Action, req.Message, req.PositionMs, req.Playing, req.Speed)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "event": ev})
}

func (s *Server) handlePartySSE(w http.ResponseWriter, r *http.Request) {
	fallbackName, ok := s.authorizePartyRequest(r, "")
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	room, exists := s.party.getRoom(r.PathValue("code"))
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "watch party room not found"})
		return
	}
	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported"})
		return
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = fallbackName
	}

	sub := &partySubscriber{
		clientID: clientID,
		name:     name,
		ch:       make(chan WatchPartyEvent, 32),
	}
	room.mu.Lock()
	room.subscribers[sub] = struct{}{}
	initEv := WatchPartyEvent{Type: "state", Action: "join", Room: room.snapshotLocked(), Timestamp: time.Now().UTC()}
	room.broadcastLocked(WatchPartyEvent{Type: "presence", Action: "join", SenderClientID: clientID, SenderName: name, Room: initEv.Room, Timestamp: initEv.Timestamp})
	room.mu.Unlock()

	defer func() {
		room.mu.Lock()
		delete(room.subscribers, sub)
		sub.close()
		snap := room.snapshotLocked()
		room.broadcastLocked(WatchPartyEvent{Type: "presence", Action: "leave", SenderClientID: clientID, SenderName: name, Room: snap, Timestamp: time.Now().UTC()})
		room.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeSSE := func(ev WatchPartyEvent) bool {
		raw, _ := json.Marshal(ev)
		_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(raw))
		if err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !writeSSE(initEv) {
		return
	}

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-sub.ch:
			if !open || !writeSSE(ev) {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handlePartyWS(w http.ResponseWriter, r *http.Request) {
	fallbackName, ok := s.authorizePartyRequest(r, "")
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
		return
	}
	room, exists := s.party.getRoom(r.PathValue("code"))
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "watch party room not found"})
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = fallbackName
	}

	sub := &partySubscriber{
		clientID: clientID,
		name:     name,
		ch:       make(chan WatchPartyEvent, 32),
	}
	room.mu.Lock()
	room.subscribers[sub] = struct{}{}
	initEv := WatchPartyEvent{Type: "state", Action: "join", Room: room.snapshotLocked(), Timestamp: time.Now().UTC()}
	room.broadcastLocked(WatchPartyEvent{Type: "presence", Action: "join", SenderClientID: clientID, SenderName: name, Room: initEv.Room, Timestamp: initEv.Timestamp})
	room.mu.Unlock()

	defer func() {
		room.mu.Lock()
		delete(room.subscribers, sub)
		sub.close()
		snap := room.snapshotLocked()
		room.broadcastLocked(WatchPartyEvent{Type: "presence", Action: "leave", SenderClientID: clientID, SenderName: name, Room: snap, Timestamp: time.Now().UTC()})
		room.mu.Unlock()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Writer loop delivers initial room snapshot + real-time events cleanly.
	go func() {
		defer cancel()
		writeEv := func(ev WatchPartyEvent) error {
			raw, _ := json.Marshal(ev)
			wCtx, wCancel := context.WithTimeout(ctx, 10*time.Second)
			defer wCancel()
			return conn.Write(wCtx, websocket.MessageText, raw)
		}
		if err := writeEv(initEv); err != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case ev, open := <-sub.ch:
				if !open || writeEv(ev) != nil {
					return
				}
			}
		}
	}()

	// Reader loop consumes client sync/chat/ping JSON frames.
	for {
		_, data, rErr := conn.Read(ctx)
		if rErr != nil {
			return
		}
		var msg struct {
			ClientID   string  `json:"client_id"`
			SenderName string  `json:"sender_name"`
			Action     string  `json:"action"`
			PositionMs int64   `json:"position_ms"`
			Playing    *bool   `json:"playing"`
			Speed      float64 `json:"speed"`
			Message    string  `json:"message"`
		}
		if json.Unmarshal(data, &msg) != nil || msg.Action == "ping" {
			continue
		}
		cid := strings.TrimSpace(msg.ClientID)
		if cid == "" {
			cid = clientID
		}
		sname := strings.TrimSpace(msg.SenderName)
		if sname == "" {
			sname = name
		}
		s.applyPartyMessage(room, cid, sname, msg.Action, msg.Message, msg.PositionMs, msg.Playing, msg.Speed)
	}
}

func (s *Server) handlePostHandoff(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	var req HandoffEnvelope
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	now := time.Now().UTC()
	if req.ID == "" {
		req.ID = generatePartyCode() + fmt.Sprintf("-%d", now.UnixMilli())
	}
	if req.Kind == "" {
		req.Kind = "video"
	}
	req.Title = truncateStr(strings.TrimSpace(req.Title), 160)
	req.Subtitle = truncateStr(strings.TrimSpace(req.Subtitle), 160)
	req.UpdatedAt = now

	ownerState := s.handoff.getOrCreate(auth.OwnerKey)
	ownerState.mu.Lock()
	ownerState.pending = &req
	if devName := strings.TrimSpace(req.SourceDevice); devName != "" {
		devKey := strings.ToLower(devName)
		ownerState.devices[devKey] = HandoffDevice{
			DeviceID:   devKey,
			DeviceName: devName,
			Platform:   "client",
			LastSeen:   now,
		}
	}
	devs := ownerState.activeDevicesLocked(now)
	ownerState.broadcastLocked(HandoffEvent{
		Type:      "handoff",
		Pending:   &req,
		Devices:   devs,
		Timestamp: now,
	}, nil)
	ownerState.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"pending": req,
		"devices": devs,
	})
}

func (s *Server) handleGetHandoff(w http.ResponseWriter, _ *http.Request, auth appAuthContext) {
	now := time.Now().UTC()
	ownerState := s.handoff.getOrCreate(auth.OwnerKey)
	ownerState.mu.Lock()
	pending := ownerState.pending
	if pending != nil && now.Sub(pending.UpdatedAt) > 24*time.Hour {
		ownerState.pending = nil
		pending = nil
	}
	devs := ownerState.activeDevicesLocked(now)
	ownerState.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"pending": pending,
		"devices": devs,
	})
}

func (s *Server) handleDeleteHandoff(w http.ResponseWriter, _ *http.Request, auth appAuthContext) {
	now := time.Now().UTC()
	ownerState := s.handoff.getOrCreate(auth.OwnerKey)
	ownerState.mu.Lock()
	ownerState.pending = nil
	devs := ownerState.activeDevicesLocked(now)
	ownerState.broadcastLocked(HandoffEvent{
		Type:      "handoff_cleared",
		Pending:   nil,
		Devices:   devs,
		Timestamp: now,
	}, nil)
	ownerState.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) subscribeOwnerHandoff(ownerKey, devID, devName, platform string) (*ownerHandoffState, *handoffSubscriber, HandoffEvent) {
	now := time.Now().UTC()
	if devID == "" {
		devID = strings.ToLower(strings.TrimSpace(devName))
	}
	if devID == "" {
		devID = "dev-" + generatePartyCode()
	}
	if devName == "" {
		devName = devID
	}
	if platform == "" {
		platform = "client"
	}

	ownerState := s.handoff.getOrCreate(ownerKey)
	sub := &handoffSubscriber{
		deviceID: devID,
		ch:       make(chan HandoffEvent, 24),
	}
	ownerState.mu.Lock()
	ownerState.subs[sub] = struct{}{}
	ownerState.devices[devID] = HandoffDevice{
		DeviceID:   devID,
		DeviceName: truncateStr(devName, 64),
		Platform:   truncateStr(platform, 24),
		LastSeen:   now,
	}
	if ownerState.pending != nil && now.Sub(ownerState.pending.UpdatedAt) > 24*time.Hour {
		ownerState.pending = nil
	}
	devs := ownerState.activeDevicesLocked(now)
	initEv := HandoffEvent{
		Type:      "state",
		Pending:   ownerState.pending,
		Devices:   devs,
		Timestamp: now,
	}
	ownerState.broadcastLocked(HandoffEvent{
		Type:      "presence",
		Pending:   ownerState.pending,
		Devices:   devs,
		Timestamp: now,
	}, sub)
	ownerState.mu.Unlock()
	return ownerState, sub, initEv
}

func (s *Server) handleHandoffSSE(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported"})
		return
	}
	q := r.URL.Query()
	ownerState, sub, initEv := s.subscribeOwnerHandoff(auth.OwnerKey, q.Get("device_id"), q.Get("device_name"), q.Get("platform"))
	defer func() {
		ownerState.mu.Lock()
		delete(ownerState.subs, sub)
		sub.close()
		ownerState.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeSSE := func(ev HandoffEvent) bool {
		raw, _ := json.Marshal(ev)
		_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(raw))
		if err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !writeSSE(initEv) {
		return
	}

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-sub.ch:
			if !open || !writeSSE(ev) {
				return
			}
		case <-ping.C:
			ownerState.mu.Lock()
			if d, ok := ownerState.devices[sub.deviceID]; ok {
				d.LastSeen = time.Now().UTC()
				ownerState.devices[sub.deviceID] = d
			}
			ownerState.mu.Unlock()
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleHandoffWS(w http.ResponseWriter, r *http.Request, auth appAuthContext) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	q := r.URL.Query()
	ownerState, sub, initEv := s.subscribeOwnerHandoff(auth.OwnerKey, q.Get("device_id"), q.Get("device_name"), q.Get("platform"))
	defer func() {
		ownerState.mu.Lock()
		delete(ownerState.subs, sub)
		sub.close()
		ownerState.mu.Unlock()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	go func() {
		defer cancel()
		writeEv := func(ev HandoffEvent) error {
			raw, _ := json.Marshal(ev)
			wCtx, wCancel := context.WithTimeout(ctx, 10*time.Second)
			defer wCancel()
			return conn.Write(wCtx, websocket.MessageText, raw)
		}
		if err := writeEv(initEv); err != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case ev, open := <-sub.ch:
				if !open || writeEv(ev) != nil {
					return
				}
			}
		}
	}()

	for {
		_, data, rErr := conn.Read(ctx)
		if rErr != nil {
			return
		}
		var cmd struct {
			Action string `json:"action"`
		}
		if json.Unmarshal(data, &cmd) == nil && cmd.Action == "ack" {
			now := time.Now().UTC()
			ownerState.mu.Lock()
			ownerState.pending = nil
			devs := ownerState.activeDevicesLocked(now)
			ownerState.broadcastLocked(HandoffEvent{Type: "handoff_cleared", Devices: devs, Timestamp: now}, nil)
			ownerState.mu.Unlock()
		}
	}
}
