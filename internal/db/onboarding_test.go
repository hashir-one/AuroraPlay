package db

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestClusterVPSNodeViewRedactsPassword(t *testing.T) {
	now := time.Now().UTC()
	rec := ClusterVPSNode{
		NodeURL:          "https://node7.hxdev.in",
		SSHHost:          "1.2.3.4",
		SSHPort:          22,
		SSHUser:          "ubuntu",
		EncryptedSSHPass: "v1:secretciphertext",
		Role:             "hybrid",
		ServiceName:      "tg-dirl.service",
		Arch:             "amd64",
		InstalledCommit:  "abc1234",
		InstalledVersion: "2.3.0",
		Status:           "ready",
		UpdatedAt:        now,
	}

	view := rec.View()
	if !view.HasSSHPass {
		t.Fatalf("expected HasSSHPass=true when EncryptedSSHPass is populated")
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal ClusterVPSNode: %v", err)
	}
	if strings.Contains(string(raw), "secretciphertext") {
		t.Fatalf("ClusterVPSNode JSON leaked EncryptedSSHPass: %s", string(raw))
	}
	viewRaw, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal ClusterVPSNodeView: %v", err)
	}
	if strings.Contains(string(viewRaw), "secretciphertext") || !strings.Contains(string(viewRaw), `"has_ssh_pass":true`) {
		t.Fatalf("unexpected ClusterVPSNodeView JSON: %s", string(viewRaw))
	}
}

func TestPromoterStatusViewAndPhoneMasking(t *testing.T) {
	if got := MaskPhone("+919876543210"); got != "+91******3210" {
		t.Fatalf("unexpected masked phone: %q", got)
	}
	if got := MaskPhone(""); got != "" {
		t.Fatalf("expected empty masked phone, got %q", got)
	}

	now := time.Now().UTC()
	var nilRec *PromoterStateRecord
	if st := nilRec.StatusView(now); st.Linked {
		t.Fatalf("expected unlinked status for nil record")
	}

	fresh := &PromoterStateRecord{
		EncryptedSession: "v1:sess",
		OwnerTGUserID:    2139560486,
		OwnerUsername:    "hashir",
		PhoneMasked:      "+91******3210",
		SessionCreatedAt: now.Add(-2 * time.Hour),
		UpdatedAt:        now,
	}
	stFresh := fresh.StatusView(now)
	if !stFresh.Linked || stFresh.Aged24hReady {
		t.Fatalf("expected linked=true and aged_24h_ready=false, got %+v", stFresh)
	}
	raw, _ := json.Marshal(fresh)
	if strings.Contains(string(raw), "v1:sess") {
		t.Fatalf("PromoterStateRecord leaked session bytes: %s", string(raw))
	}

	aged := *fresh
	aged.SessionCreatedAt = now.Add(-25 * time.Hour)
	if !aged.StatusView(now).Aged24hReady {
		t.Fatalf("expected 25h session to report aged_24h_ready=true")
	}
}

func TestOnboardingHelpersAndNilStoreSafety(t *testing.T) {
	if NormalizeNodeRole("STREAM_APP") != "stream_app" {
		t.Fatalf("expected stream_app normalization")
	}
	if NormalizeNodeRole("standby") != "standby" {
		t.Fatalf("expected standby normalization")
	}
	if NormalizeNodeRole("anything") != "hybrid" {
		t.Fatalf("expected default hybrid role")
	}
	if DefaultServiceNameForRole("stream_app") != "tg-dirl-node3.service" {
		t.Fatalf("expected tg-dirl-node3.service for stream_app")
	}
	if DefaultServiceNameForRole("hybrid") != "tg-dirl.service" {
		t.Fatalf("expected tg-dirl.service for hybrid")
	}

	var nilStore *Store
	ctx := context.Background()
	if err := nilStore.UpsertClusterVPSNode(ctx, ClusterVPSNode{NodeURL: "https://x.hxdev.in"}); err == nil {
		t.Fatalf("expected error on nil store UpsertClusterVPSNode")
	}
	if nodes, err := nilStore.ListClusterVPSNodeViews(ctx); err != nil || len(nodes) != 0 {
		t.Fatalf("expected empty nil store node views, got %v %v", nodes, err)
	}
	if st, err := nilStore.LoadPromoterState(ctx); err != nil || st != nil {
		t.Fatalf("expected nil promoter state, got %v %v", st, err)
	}
	if jobs, err := nilStore.ListOnboardingJobs(ctx, 10); err != nil || len(jobs) != 0 {
		t.Fatalf("expected empty jobs, got %v %v", jobs, err)
	}
}
