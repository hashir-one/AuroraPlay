package db

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestShouldResetPersonalChannelMap(t *testing.T) {
	idA := int64(5950727020)
	idB := int64(5950727099)
	zero := int64(0)

	cases := []struct {
		name string
		prev *int64
		next int64
		want bool
	}{
		{"nil previous", nil, idA, false},
		{"zero previous", &zero, idA, false},
		{"same channel", &idA, idA, false},
		{"switch channel", &idA, idB, true},
		{"zero next", &idA, 0, false},
	}
	for _, tc := range cases {
		if got := shouldResetPersonalChannelMap(tc.prev, tc.next); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPersonalChannelRelinkIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	s, err := Open(ctx, dsn, nil)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	const userKey = "__unit_test_personal_relink__"
	const chA = int64(9999000011)
	const chB = int64(9999000022)
	defer func() {
		_, _ = s.UnlinkPersonalChannel(context.Background(), userKey)
	}()

	exp := time.Now().UTC().Add(15 * time.Minute)
	if err := s.CreateOrUpdatePendingPersonalChannel(ctx, userKey, chA, "hash-a", exp, "testbot"); err != nil {
		t.Fatalf("CreateOrUpdatePending chA: %v", err)
	}
	if _, err := s.ConfirmPersonalChannelVerified(ctx, userKey, chA, 101, "Vault A", "testbot"); err != nil {
		t.Fatalf("Confirm chA: %v", err)
	}
	if err := s.UpsertChannelMediaMap(ctx, ChannelMediaMapRecord{
		UserChannelID:   chA,
		SourceChannelID: 123,
		SourceMsgID:     456,
		TGDocID:         789,
		FileSize:        1024,
		UserMsgID:       10,
		MediaID:         1,
	}); err != nil {
		t.Fatalf("UpsertChannelMediaMap: %v", err)
	}
	if err := s.UpdatePersonalChannelPinnedIndex(ctx, userKey, 77); err != nil {
		t.Fatalf("UpdatePersonalChannelPinnedIndex: %v", err)
	}

	// Re-starting link for a different channel must NOT clobber verified chA or trip FK.
	if err := s.CreateOrUpdatePendingPersonalChannel(ctx, userKey, chB, "hash-b", exp, "testbot"); err != nil {
		t.Fatalf("CreateOrUpdatePending chB while chA verified: %v", err)
	}
	cur, err := s.GetPersonalChannelByUserKey(ctx, userKey)
	if err != nil || cur == nil || cur.ChannelID != chA {
		t.Fatalf("expected verified channel to stay %d during pending link, got %+v err=%v", chA, cur, err)
	}

	// Re-verifying the same channel preserves mapped items and pinned index.
	sameRec, err := s.ConfirmPersonalChannelVerified(ctx, userKey, chA, 102, "Vault A Renamed", "testbot")
	if err != nil {
		t.Fatalf("Confirm same chA: %v", err)
	}
	if sameRec.MappedCount != 1 || sameRec.PinnedIndexMsgID != 77 {
		t.Fatalf("expected map & pin preserved on same-channel re-verify, got mapped=%d pin=%d", sameRec.MappedCount, sameRec.PinnedIndexMsgID)
	}

	// Switching to a different channel clears stale map rows before updating channel_id (no SQLSTATE 23503).
	newRec, err := s.ConfirmPersonalChannelVerified(ctx, userKey, chB, 202, "Vault B", "testbot")
	if err != nil {
		t.Fatalf("Confirm switch chA -> chB failed: %v", err)
	}
	if newRec.ChannelID != chB || newRec.MappedCount != 0 || newRec.PinnedIndexMsgID != 0 {
		t.Fatalf("expected switched channel %d with cleared map & pin, got %+v", chB, newRec)
	}
}
