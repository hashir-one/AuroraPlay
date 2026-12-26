package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestDrivePinnedIndexCodec(t *testing.T) {
	small := []byte(`{"version":1,"rev":3,"files":{}}`)
	txt, useDoc, err := encodeDrivePinnedIndex(small)
	if err != nil || useDoc {
		t.Fatalf("expected text payload, got useDoc=%v err=%v", useDoc, err)
	}
	if !strings.HasPrefix(txt, drivePinnedTextPrefix) {
		t.Fatalf("missing prefix %q in %q", drivePinnedTextPrefix, txt)
	}
	out, err := decodeDrivePinnedIndexText(txt)
	if err != nil || !bytes.Equal(out, small) {
		t.Fatalf("decode mismatch: %q err=%v", string(out), err)
	}
	// Must NOT collide with Personal Mode's AURORA_IDX_GZ:v1: prefix
	if _, err := decodePinnedIndexText(txt); err == nil {
		t.Fatal("drive pinned text must not decode as personal movie index")
	}
}

func TestDriveIndexBranchMergeTrashGCAndConflictMerge(t *testing.T) {
	tmp := t.TempDir()
	store := newDriveIndexStore(filepath.Join(tmp, "index.json"))

	// Initial upload goes to main
	c1, br1, err := store.recordCommit("/Projects/spec.md", "", "Initial", "dev1", "sha256:aaa", driveBlob{
		Size: 100, PlainSize: 100, Parts: []int{10}, PartSizes: []int64{100},
	})
	if err != nil || br1 != "main" {
		t.Fatalf("expected initial commit on main, got br=%q err=%v", br1, err)
	}

	// Second edit without explicit branch MUST create a draft branch (main stays immutable)
	c2, br2, err := store.recordCommit("/Projects/spec.md", "main", "Explorer edit", "dev1", "sha256:bbb", driveBlob{
		Size: 120, PlainSize: 120, Parts: []int{11}, PartSizes: []int64{120},
	})
	if err != nil || br2 == "main" || c2 == c1 {
		t.Fatalf("expected draft branch preserving main, got br=%q c2=%q err=%v", br2, c2, err)
	}
	if store.pendingDraftCount() != 1 {
		t.Fatalf("expected 1 pending draft, got %d", store.pendingDraftCount())
	}

	// Merge branch -> main (0-byte pointer swap)
	if merged, err := store.mergeBranchToMain("/Projects/spec.md", br2); err != nil || merged != c2 {
		t.Fatalf("mergeBranchToMain got %q err=%v", merged, err)
	}
	if store.pendingDraftCount() != 0 {
		t.Fatalf("expected 0 drafts after merge, got %d", store.pendingDraftCount())
	}

	// Explicit GC with keepHistory=false prunes superseded blob sha256:aaa (msg 10) only
	removed, msgIDs, err := store.collectUnreferencedBlobs(false, false)
	if err != nil || removed != 1 || len(msgIDs) != 1 || msgIDs[0] != 10 {
		t.Fatalf("GC unexpected: removed=%d msgIDs=%v err=%v", removed, msgIDs, err)
	}

	// Soft-trash preserves blob until emptyTrash=true
	if err := store.setTrashed("/Projects/spec.md", true); err != nil {
		t.Fatalf("setTrashed: %v", err)
	}
	rem2, ids2, err := store.collectUnreferencedBlobs(false, false)
	if err != nil || rem2 != 0 || len(ids2) != 0 {
		t.Fatalf("soft-trashed file should survive GC without emptyTrash: rem=%d ids=%v err=%v", rem2, ids2, err)
	}
	rem3, ids3, err := store.collectUnreferencedBlobs(true, false)
	if err != nil || rem3 != 1 || len(ids3) != 1 || ids3[0] != 11 {
		t.Fatalf("emptyTrash GC unexpected: rem=%d ids=%v err=%v", rem3, ids3, err)
	}

	// Divergent two-device union merge preserves both branches without dropping commits
	local := newEmptyDriveIndex()
	local.Rev = 5
	local.Blobs["sha256:l"] = driveBlob{Size: 10, PlainSize: 10, Parts: []int{1}, PartSizes: []int64{10}}
	local.Commits["c_l"] = driveCommit{Blob: "sha256:l", CreatedAt: "2026-12-27T00:00:00Z"}
	local.Files["/notes.txt"] = driveFileEntry{Head: "main", Branches: map[string]string{"main": "c_l"}, UpdatedAt: "2026-12-27T00:00:00Z"}

	remote := newEmptyDriveIndex()
	remote.Rev = 6
	remote.Blobs["sha256:r"] = driveBlob{Size: 20, PlainSize: 20, Parts: []int{2}, PartSizes: []int64{20}}
	remote.Commits["c_r"] = driveCommit{Blob: "sha256:r", CreatedAt: "2026-12-27T00:01:00Z"}
	remote.Files["/notes.txt"] = driveFileEntry{Head: "main", Branches: map[string]string{"main": "c_r"}, UpdatedAt: "2026-12-27T00:01:00Z"}

	mergedIdx, changed := mergeDriveIndexes(local, remote)
	if !changed {
		t.Fatal("expected merged index change")
	}
	fe := mergedIdx.Files["/notes.txt"]
	if fe.Branches["main"] != "c_l" || fe.Branches["main-remote-6"] != "c_r" {
		t.Fatalf("expected conflict branch preserved, got branches=%+v", fe.Branches)
	}

	// Brand-new file coming from Explorer ("explorer-*") commits directly to main (no draft branch!)
	_, brNew, err := store.recordCommit("/Fresh/video.mp4", "explorer-20261227-010000", "From Explorer", "dev1", "sha256:fresh", driveBlob{
		Size: 50, PlainSize: 50, Parts: []int{20}, PartSizes: []int64{50},
	})
	if err != nil || brNew != "main" {
		t.Fatalf("expected new explorer upload directly on main, got br=%q err=%v", brNew, err)
	}

	// Overwriting an existing file on main from Explorer creates a draft branch visible in draftsSnapshot()
	_, brEdit, err := store.recordCommit("/Fresh/video.mp4", "explorer-20261227-010100", "Edit from Explorer", "dev1", "sha256:edited", driveBlob{
		Size: 60, PlainSize: 60, Parts: []int{21}, PartSizes: []int64{60},
	})
	if err != nil || !strings.HasPrefix(brEdit, "explorer-") {
		t.Fatalf("expected edit to existing main file on explorer draft branch, got br=%q err=%v", brEdit, err)
	}
	drafts := store.draftsSnapshot()
	if len(drafts) != 1 || drafts[0]["path"] != "/Fresh/video.mp4" || drafts[0]["has_main"] != true {
		t.Fatalf("unexpected draftsSnapshot: %+v", drafts)
	}
	mergedN, err := store.mergeAllDrafts()
	if err != nil || mergedN != 1 || store.pendingDraftCount() != 0 {
		t.Fatalf("mergeAllDrafts got merged=%d pending=%d err=%v", mergedN, store.pendingDraftCount(), err)
	}
}
