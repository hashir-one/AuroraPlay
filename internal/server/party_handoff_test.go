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

	// Drain join event on WS & SSE then send play command from Desktop and chat from Phone.
	ctrlReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/app/party/"+created.Room.Code+"/control", strings.NewReader(`{"client_id":"desk-sse","sender_name":"Desktop","action":"play","position_ms":45000,"watch_token":"`+watchTok+`"}`))
	ctrlReq.Header.Set("Content-Type", "application/json")
	ctrlRes, err := http.DefaultClient.Do(ctrlReq)
	if err != nil || ctrlRes.StatusCode != http.StatusOK {
		t.Fatalf("party control play failed: %v", err)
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
