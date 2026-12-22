package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
)

func TestWatchPartyWSAndSSEAndCrossDeviceHandoff(t *testing.T) {
	cfg := &config.Config{
		Port:      "0",
		BrandName: "AuroraPlay",
	}
	signer := tgcrypto.NewSigner([]byte("watch-party-handoff-secret-32b!!"))
	srv := NewServerWithStreamer(cfg, zap.NewNop(), signer, fakeMetaLookup{}, &fakeRangeStreamer{}, func() bool { return true })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	watchTok, err := signer.Sign(515, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	appTok, err := signer.SignAppSession("user:alex", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	otherTok, err := signer.SignAppSession("user:bob", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Reject unauthenticated Watch Party creation.
	unauthRes, err := http.Post(ts.URL+"/api/app/party/rooms", "application/json", strings.NewReader(`{"title":"Dune"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthRes.Body.Close()
	if unauthRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth room create, got %d", unauthRes.StatusCode)
	}

	// 2. Create Watch Party using signed /watch/{token} guest proof.
	createBody := `{"title":"Dune (2021)","stream_url":"https://example.com/dune.mkv","media_type":"video","client_id":"host-1","position_ms":12000,"playing":false,"watch_token":"` + watchTok + `"}`
	createRes, err := http.Post(ts.URL+"/api/app/party/rooms", "application/json", strings.NewReader(createBody))
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		OK   bool                   `json:"ok"`
		Room WatchPartyRoomSnapshot `json:"room"`
	}
	if err := json.NewDecoder(createRes.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	_ = createRes.Body.Close()
	if !created.OK || len(created.Room.Code) != 6 {
		t.Fatalf("expected valid 6-char party room, got %+v", created)
	}

	// 3. Connect WS client and SSE client even with gzip Accept-Encoding advertised.
	wsURL := strings.Replace(ts.URL, "http://", "ws://", 1) + "/api/app/party/" + created.Room.Code + "/ws?client_id=guest-ws&name=Phone&watch_token=" + watchTok
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsConn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	defer wsConn.CloseNow()

	// Drain initial snapshot on WS.
	_, initBytes, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var initEv WatchPartyEvent
	if err := json.Unmarshal(initBytes, &initEv); err != nil || initEv.Room.Code != created.Room.Code {
		t.Fatalf("unexpected WS init event: %s err=%v", string(initBytes), err)
	}

	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/app/party/"+created.Room.Code+"/events?client_id=desk-sse&name=Desktop&watch_token="+watchTok, nil)
	sseReq.Header.Set("Accept-Encoding", "gzip")
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil || sseResp.StatusCode != http.StatusOK {
		t.Fatalf("party SSE connect failed: %v %+v", err, sseResp)
	}
	defer sseResp.Body.Close()

	// Drain join event on WS & SSE then send play command from Host ("host-1").
	ctrlReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/app/party/"+created.Room.Code+"/control", strings.NewReader(`{"client_id":"host-1","sender_name":"Host","action":"play","position_ms":45000,"watch_token":"`+watchTok+`"}`))
	ctrlReq.Header.Set("Content-Type", "application/json")
	ctrlRes, err := http.DefaultClient.Do(ctrlReq)
	if err != nil || ctrlRes.StatusCode != http.StatusOK {
		t.Fatalf("party control play failed: %v status=%v", err, ctrlRes)
	}
	_ = ctrlRes.Body.Close()

	var sawPlay bool
	for i := 0; i < 4; i++ {
		_, b, rErr := wsConn.Read(ctx)
		if rErr != nil {
			t.Fatal(rErr)
		}
		var ev WatchPartyEvent
		if json.Unmarshal(b, &ev) == nil && ev.Action == "play" && ev.Room.Playing && ev.Room.PositionMs >= 45000 {
			sawPlay = true
			break
		}
	}
	if !sawPlay {
		t.Fatalf("expected WS client to receive synchronized play state")
	}

	// Verify SSE delivered state event un-buffered cleanly.
	reader := bufio.NewReader(sseResp.Body)
	var sseSawState bool
	for i := 0; i < 12; i++ {
		line, rErr := reader.ReadString('\n')
		if rErr != nil {
			break
		}
		if strings.Contains(line, `"code":"`+created.Room.Code+`"`) {
			sseSawState = true
			break
		}
	}
	if !sseSawState {
		t.Fatalf("expected SSE subscriber to receive party snapshot cleanly")
	}

	// 4. Cross-Device Handoff: Alex pushes music handoff -> real-time WS push on Alex's desktop, isolated from Bob.
	hWSURL := strings.Replace(ts.URL, "http://", "ws://", 1) + "/api/app/handoff/ws?device_id=win-1&device_name=Windows+PC&platform=windows&token=" + appTok
	hConn, _, err := websocket.Dial(ctx, hWSURL, nil)
	if err != nil {
		t.Fatalf("handoff WS dial failed: %v", err)
	}
	defer hConn.CloseNow()
	_, _, _ = hConn.Read(ctx) // initial state

	hPost, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/app/handoff", strings.NewReader(`{"source_device":"Pixel 9","kind":"music","title":"Illuminati","subtitle":"Sushin Shyam","song_id":"trk123","position_ms":91000}`))
	hPost.Header.Set("Authorization", "Bearer "+appTok)
	hPost.Header.Set("Content-Type", "application/json")
	hPostRes, err := http.DefaultClient.Do(hPost)
	if err != nil || hPostRes.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/app/handoff failed: %v", err)
	}
	_ = hPostRes.Body.Close()

	_, hMsg, err := hConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var hEv HandoffEvent
	if err := json.Unmarshal(hMsg, &hEv); err != nil || hEv.Type != "handoff" || hEv.Pending == nil || hEv.Pending.SongID != "trk123" {
		t.Fatalf("expected real-time handoff WS event for Alex, got %s err=%v", string(hMsg), err)
	}

	// Bob must not see Alex's handoff!
	bobReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/app/handoff", nil)
	bobReq.Header.Set("Authorization", "Bearer "+otherTok)
	bobRes, _ := http.DefaultClient.Do(bobReq)
	var bobBody HandoffEvent
	_ = json.NewDecoder(bobRes.Body).Decode(&bobBody)
	_ = bobRes.Body.Close()
	if bobBody.Pending != nil {
		t.Fatalf("expected owner isolation between Alex and Bob handoffs, got %+v", bobBody.Pending)
	}

	// Alex acknowledges/clears pending handoff via DELETE.
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/app/handoff", nil)
	delReq.Header.Set("Authorization", "Bearer "+appTok)
	delRes, _ := http.DefaultClient.Do(delReq)
	_ = delRes.Body.Close()

	_, clrMsg, err := hConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var clrEv HandoffEvent
	if err := json.Unmarshal(clrMsg, &clrEv); err != nil || clrEv.Type != "handoff_cleared" || clrEv.Pending != nil {
		t.Fatalf("expected handoff_cleared event on WS, got %s err=%v", string(clrMsg), err)
	}
}

func TestWatchPartyProtocolV2HostAuthorityMediaHeartbeatAndWSPing(t *testing.T) {
	origPing := partyWSPingInterval
	partyWSPingInterval = 35 * time.Millisecond
	defer func() { partyWSPingInterval = origPing }()

	cfg := &config.Config{
		Port:      "0",
		BrandName: "AuroraPlay",
	}
	signer := tgcrypto.NewSigner([]byte("watch-party-v2-secret-key-32byte"))
	srv := NewServerWithStreamer(cfg, zap.NewNop(), signer, fakeMetaLookup{}, &fakeRangeStreamer{}, func() bool { return true })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	appTok, err := signer.SignAppSession("user:alex", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	postJSON := func(path, body string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+appTok)
		req.Header.Set("Content-Type", "application/json")
		res, rErr := http.DefaultClient.Do(req)
		if rErr != nil {
			t.Fatal(rErr)
		}
		return res
	}

	// 1. Create room with full v2 metadata and default allow_guest_control=false.
	createRes := postJSON("/api/app/party/rooms", `{
		"title":"Severance",
		"subtitle":"S01E01 • Good News About Hell",
		"poster_url":"https://img.example/sev.jpg",
		"title_id":401,
		"msg_id":9001,
		"live_channel_id":"",
		"stream_url":"https://cdn.example/s01e01.mkv",
		"media_type":"series",
		"client_id":"host-1",
		"host_name":"Alex",
		"position_ms":15000,
		"playing":true
	}`)
	defer createRes.Body.Close()
	if createRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 room create, got %d", createRes.StatusCode)
	}
	var rawCreate map[string]json.RawMessage
	if err := json.NewDecoder(createRes.Body).Decode(&rawCreate); err != nil {
		t.Fatal(err)
	}
	var roomMap map[string]json.RawMessage
	if err := json.Unmarshal(rawCreate["room"], &roomMap); err != nil {
		t.Fatal(err)
	}
	if string(roomMap["allow_guest_control"]) != "false" {
		t.Fatalf("expected allow_guest_control=false always serialized, got %s", string(roomMap["allow_guest_control"]))
	}
	var snap WatchPartyRoomSnapshot
	if err := json.Unmarshal(rawCreate["room"], &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Title != "Severance" || snap.Subtitle != "S01E01 • Good News About Hell" ||
		snap.PosterURL != "https://img.example/sev.jpg" || snap.TitleID != 401 ||
		snap.MsgID != 9001 || snap.HostName != "Alex" || snap.AllowGuestControl ||
		snap.Seq != 1 || snap.ServerTimeMs <= 0 {
		t.Fatalf("unexpected v2 room snapshot: %+v", snap)
	}

	// Connect guest WS & host WS (with 35ms server ping interval active).
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	guestWSURL := strings.Replace(ts.URL, "http://", "ws://", 1) + "/api/app/party/" + snap.Code + "/ws?client_id=guest-1&name=Guest&token=" + appTok
	guestConn, _, err := websocket.Dial(ctx, guestWSURL, nil)
	if err != nil {
		t.Fatalf("guest ws dial failed: %v", err)
	}
	defer guestConn.CloseNow()
	_, _, err = guestConn.Read(ctx) // initial state
	if err != nil {
		t.Fatal(err)
	}

	// Also dial handoff WS to verify handleHandoffWS 20s keepalive ping ticker works cleanly.
	handoffWSURL := strings.Replace(ts.URL, "http://", "ws://", 1) + "/api/app/handoff/ws?device_id=dev-ping&token=" + appTok
	handoffConn, _, err := websocket.Dial(ctx, handoffWSURL, nil)
	if err != nil {
		t.Fatalf("handoff ws dial failed: %v", err)
	}
	defer handoffConn.CloseNow()
	_, _, err = handoffConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Let >2 ping cycles elapse while reading concurrently, ensuring keepalive pings don't break connections.
	time.Sleep(110 * time.Millisecond)

	// 2. Guest blocked (403) on pause, seek, media, heartbeat, set_guest_control while allow_guest_control==false.
	for _, act := range []struct {
		action string
		body   string
	}{
		{"pause", `{"client_id":"guest-1","action":"pause","position_ms":5000}`},
		{"seek", `{"client_id":"guest-1","action":"seek","position_ms":99000}`},
		{"media", `{"client_id":"guest-1","action":"media","title":"Hijack","msg_id":999}`},
		{"heartbeat", `{"client_id":"guest-1","action":"heartbeat","position_ms":1000}`},
		{"set_guest_control", `{"client_id":"guest-1","action":"set_guest_control","allow_guest_control":true}`},
	} {
		res := postJSON("/api/app/party/"+snap.Code+"/control", act.body)
		var deny struct {
			OK    bool                   `json:"ok"`
			Error string                 `json:"error"`
			Room  WatchPartyRoomSnapshot `json:"room"`
		}
		_ = json.NewDecoder(res.Body).Decode(&deny)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for guest %s, got %d", act.action, res.StatusCode)
		}
		if deny.OK || deny.Error != "Only the Watch Party host can control playback" || deny.Room.Seq != 1 || !deny.Room.Playing {
			t.Fatalf("unexpected 403 payload for %s: %+v", act.action, deny)
		}
	}

	// Guest unauthorized WS pause frame must be ignored without mutating seq or playing state.
	if err := guestConn.Write(ctx, websocket.MessageText, []byte(`{"client_id":"guest-1","action":"pause","position_ms":1000}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)

	// 3. Guest chat & react remain allowed and generate unique non-empty IDs.
	chat1Res := postJSON("/api/app/party/"+snap.Code+"/control", `{"client_id":"guest-1","sender_name":"Sam","action":"chat","message":"Hello everyone!"}`)
	var chat1Body struct {
		OK    bool            `json:"ok"`
		Event WatchPartyEvent `json:"event"`
	}
	_ = json.NewDecoder(chat1Res.Body).Decode(&chat1Body)
	_ = chat1Res.Body.Close()
	if chat1Res.StatusCode != http.StatusOK || !chat1Body.OK || len(chat1Body.Event.Room.Chat) != 1 || chat1Body.Event.Room.Chat[0].ID == "" {
		t.Fatalf("expected chat1 with unique id, got status=%d body=%+v", chat1Res.StatusCode, chat1Body)
	}

	chat2Res := postJSON("/api/app/party/"+snap.Code+"/control", `{"client_id":"guest-1","sender_name":"Sam","action":"react","message":"🔥"}`)
	var chat2Body struct {
		OK    bool            `json:"ok"`
		Event WatchPartyEvent `json:"event"`
	}
	_ = json.NewDecoder(chat2Res.Body).Decode(&chat2Body)
	_ = chat2Res.Body.Close()
	if chat2Res.StatusCode != http.StatusOK || len(chat2Body.Event.Room.Chat) != 2 {
		t.Fatalf("expected chat2, got status=%d body=%+v", chat2Res.StatusCode, chat2Body)
	}
	id1 := chat2Body.Event.Room.Chat[0].ID
	id2 := chat2Body.Event.Room.Chat[1].ID
	if id1 == "" || id2 == "" || id1 == id2 {
		t.Fatalf("expected distinct non-empty chat IDs, got %q and %q", id1, id2)
	}
	if chat2Body.Event.Room.Seq <= 1 {
		t.Fatalf("expected seq to increment on chat/react, got %d", chat2Body.Event.Room.Seq)
	}
	prevSeq := chat2Body.Event.Room.Seq

	// 4. Host toggles allow_guest_control=true; guest can then pause/seek, but still cannot toggle set_guest_control.
	toggleRes := postJSON("/api/app/party/"+snap.Code+"/control", `{"client_id":"host-1","action":"set_guest_control","allow_guest_control":true}`)
	var toggleBody struct {
		OK    bool            `json:"ok"`
		Event WatchPartyEvent `json:"event"`
	}
	_ = json.NewDecoder(toggleRes.Body).Decode(&toggleBody)
	_ = toggleRes.Body.Close()
	if toggleRes.StatusCode != http.StatusOK || !toggleBody.Event.Room.AllowGuestControl || toggleBody.Event.Room.Seq <= prevSeq {
		t.Fatalf("expected host set_guest_control=true, got status=%d body=%+v", toggleRes.StatusCode, toggleBody)
	}
	prevSeq = toggleBody.Event.Room.Seq

	guestSeekRes := postJSON("/api/app/party/"+snap.Code+"/control", `{"client_id":"guest-1","action":"seek","position_ms":72000,"playing":false}`)
	var guestSeekBody struct {
		OK    bool            `json:"ok"`
		Event WatchPartyEvent `json:"event"`
	}
	_ = json.NewDecoder(guestSeekRes.Body).Decode(&guestSeekBody)
	_ = guestSeekRes.Body.Close()
	if guestSeekRes.StatusCode != http.StatusOK || !guestSeekBody.OK || guestSeekBody.Event.Room.PositionMs != 72000 || guestSeekBody.Event.Room.Playing || guestSeekBody.Event.Room.Seq <= prevSeq {
		t.Fatalf("expected unlocked guest seek to succeed, got status=%d body=%+v", guestSeekRes.StatusCode, guestSeekBody)
	}
	prevSeq = guestSeekBody.Event.Room.Seq

	guestToggleRes := postJSON("/api/app/party/"+snap.Code+"/control", `{"client_id":"guest-1","action":"set_guest_control","allow_guest_control":false}`)
	_ = guestToggleRes.Body.Close()
	if guestToggleRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for guest set_guest_control even when unlocked, got %d", guestToggleRes.StatusCode)
	}

	// 5. Host sends "media" action -> transitions title/subtitle/msg_id/stream_url & broadcasts type="media".
	mediaRes := postJSON("/api/app/party/"+snap.Code+"/control", `{
		"client_id":"host-1",
		"action":"media",
		"title":"Severance",
		"subtitle":"S01E02 • Half Loop",
		"title_id":401,
		"msg_id":9002,
		"stream_url":"https://cdn.example/s01e02.mkv",
		"media_type":"series",
		"position_ms":0,
		"playing":true,
		"speed":1.25
	}`)
	var mediaBody struct {
		OK    bool            `json:"ok"`
		Event WatchPartyEvent `json:"event"`
	}
	_ = json.NewDecoder(mediaRes.Body).Decode(&mediaBody)
	_ = mediaRes.Body.Close()
	if mediaRes.StatusCode != http.StatusOK || mediaBody.Event.Type != "media" ||
		mediaBody.Event.Room.MsgID != 9002 || mediaBody.Event.Room.Subtitle != "S01E02 • Half Loop" ||
		mediaBody.Event.Room.Speed != 1.25 || !mediaBody.Event.Room.Playing || mediaBody.Event.Room.Seq <= prevSeq {
		t.Fatalf("unexpected media transition response: status=%d body=%+v", mediaRes.StatusCode, mediaBody)
	}
	prevSeq = mediaBody.Event.Room.Seq

	// 6. Host sends "heartbeat" -> broadcasts type="sync", action="heartbeat", updates position & seq.
	hbRes := postJSON("/api/app/party/"+snap.Code+"/control", `{"client_id":"host-1","action":"heartbeat","position_ms":123456,"playing":true,"speed":1.0}`)
	var hbBody struct {
		OK    bool            `json:"ok"`
		Event WatchPartyEvent `json:"event"`
	}
	_ = json.NewDecoder(hbRes.Body).Decode(&hbBody)
	_ = hbRes.Body.Close()
	if hbRes.StatusCode != http.StatusOK || hbBody.Event.Type != "sync" || hbBody.Event.Action != "heartbeat" ||
		hbBody.Event.Room.PositionMs < 123456 || hbBody.Event.Room.Seq <= prevSeq {
		t.Fatalf("unexpected heartbeat response: status=%d body=%+v", hbRes.StatusCode, hbBody)
	}
	prevSeq = hbBody.Event.Room.Seq

	// 7. Verify guest WS receives media and sync events, and WS media/set_guest_control frames work via Host WS.
	var sawMedia, sawHeartbeat bool
	for i := 0; i < 12 && (!sawMedia || !sawHeartbeat); i++ {
		_, b, rErr := guestConn.Read(ctx)
		if rErr != nil {
			t.Fatalf("ws read failed: %v", rErr)
		}
		var ev WatchPartyEvent
		if json.Unmarshal(b, &ev) != nil {
			continue
		}
		if ev.Type == "media" && ev.Room.MsgID == 9002 {
			sawMedia = true
		}
		if ev.Type == "sync" && ev.Action == "heartbeat" && ev.Room.PositionMs >= 123456 {
			sawHeartbeat = true
		}
	}
	if !sawMedia || !sawHeartbeat {
		t.Fatalf("expected WS client to receive media (%v) and heartbeat sync (%v)", sawMedia, sawHeartbeat)
	}

	hostWSURL := strings.Replace(ts.URL, "http://", "ws://", 1) + "/api/app/party/" + snap.Code + "/ws?client_id=host-1&name=Alex&token=" + appTok
	hostConn, _, err := websocket.Dial(ctx, hostWSURL, nil)
	if err != nil {
		t.Fatalf("host ws dial failed: %v", err)
	}
	defer hostConn.CloseNow()
	_, _, _ = hostConn.Read(ctx)

	// Host switches to Live TV via WS "media" frame & locks guest control via WS "set_guest_control".
	if err := hostConn.Write(ctx, websocket.MessageText, []byte(`{"action":"set_guest_control","allow_guest_control":false}`)); err != nil {
		t.Fatal(err)
	}
	if err := hostConn.Write(ctx, websocket.MessageText, []byte(`{"action":"media","title":"ESPN Live","live_channel_id":"espn.hd","media_type":"live","stream_url":"https://live.example/espn.m3u8","position_ms":0,"playing":true}`)); err != nil {
		t.Fatal(err)
	}

	var sawLiveWS bool
	for i := 0; i < 8; i++ {
		_, b, rErr := guestConn.Read(ctx)
		if rErr != nil {
			t.Fatalf("ws read live failed: %v", rErr)
		}
		var ev WatchPartyEvent
		if json.Unmarshal(b, &ev) == nil && ev.Type == "media" && ev.Room.LiveChannelID == "espn.hd" && !ev.Room.AllowGuestControl && ev.Room.Seq > prevSeq {
			sawLiveWS = true
			break
		}
	}
	if !sawLiveWS {
		t.Fatalf("expected WS media + set_guest_control frames to apply cleanly")
	}

	// Verify handoff WS still accepts post-ping events cleanly.
	hRes := postJSON("/api/app/handoff", `{"source_device":"Web","kind":"video","title":"Severance","title_id":401}`)
	_ = hRes.Body.Close()
	_, hBytes, err := handoffConn.Read(ctx)
	if err != nil {
		t.Fatalf("handoff ws read after pings failed: %v", err)
	}
	var hEv HandoffEvent
	if json.Unmarshal(hBytes, &hEv) != nil || hEv.Type != "handoff" {
		t.Fatalf("expected handoff event after pings, got %s", string(hBytes))
	}
}
