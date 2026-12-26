package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsOSJunkFile(t *testing.T) {
	junk := []string{
		"/desktop.ini",
		"/Projects/Thumbs.db",
		"/Docs/~$report.docx",
		"/Docs/file.tmp",
		"/Downloads/movie.part",
		"/mac/._photo.jpg",
		"/mac/.DS_Store",
	}
	for _, p := range junk {
		if !isOSJunkFile(p) {
			t.Fatalf("expected %q classified as OS junk", p)
		}
	}
	valid := []string{"/Projects/report.docx", "/notes.txt", "/Photos/IMG_001.JPG"}
	for _, p := range valid {
		if isOSJunkFile(p) {
			t.Fatalf("did not expect %q classified as OS junk", p)
		}
	}
}

func TestDebounceQueueCoalescesSaves(t *testing.T) {
	var commits atomic.Int32
	var lastContent atomic.Value
	q := newDriveDebounceQueue(t.TempDir(), 120*time.Millisecond, func(_ context.Context, stgPath, remotePath, branch, _ string) error {
		b, _ := os.ReadFile(stgPath)
		lastContent.Store(string(b))
		commits.Add(1)
		if !strings.HasPrefix(branch, "explorer-") || remotePath != "/note.txt" {
			t.Errorf("unexpected branch/path: %q %q", branch, remotePath)
		}
		return nil
	})
	defer q.close()

	stg := q.stagingPathFor("/note.txt")
	_ = os.WriteFile(stg, []byte("v1"), 0o600)
	q.schedule("/note.txt", stg)
	time.Sleep(40 * time.Millisecond)
	_ = os.WriteFile(stg, []byte("v2-final"), 0o600)
	q.schedule("/note.txt", stg)

	time.Sleep(280 * time.Millisecond)
	if commits.Load() != 1 {
		t.Fatalf("expected 1 coalesced commit, got %d", commits.Load())
	}
	if got, _ := lastContent.Load().(string); got != "v2-final" {
		t.Fatalf("expected latest content v2-final, got %q", got)
	}
}

func TestWebDAVJunkStagingBranchesAndDelete(t *testing.T) {
	dir := t.TempDir()
	drive := newDriveService(filepath.Join(dir, "sessions"), nil)
	drive.setDataDir(dir, 2)
	drive.mu.Lock()
	drive.exposeBranchesRO = true
	drive.mu.Unlock()

	var commits atomic.Int32
	q := newDriveDebounceQueue(filepath.Join(dir, "staging"), 90*time.Millisecond, func(_ context.Context, stgPath, remotePath, branch, _ string) error {
		b, _ := os.ReadFile(stgPath)
		commits.Add(1)
		_, _, err := drive.index.recordCommit(remotePath, branch, "dav test", "dev1", "sha256:"+string(b), driveBlob{
			Size: int64(len(b)), PlainSize: int64(len(b)), Parts: []int{500 + int(commits.Load())}, PartSizes: []int64{int64(len(b))},
		})
		return err
	})
	defer q.close()

	wfs := newWebDAVDriveFS(drive, q, func() int { return 0 })
	srv := httptest.NewServer(wfs)
	defer srv.Close()
	base := srv.URL + wfs.httpPrefix()

	// Seed an existing main file in index
	_, _, err := drive.index.recordCommit("/notes.txt", "main", "initial", "dev1", "sha256:orig", driveBlob{
		Size: 4, PlainSize: 4, Parts: []int{1}, PartSizes: []int64{4},
	})
	if err != nil {
		t.Fatalf("seed main: %v", err)
	}

	// 1. Junk file PUT/GET stays in RAM and NEVER triggers debounce commit
	putJunk, _ := http.NewRequest(http.MethodPut, base+"/desktop.ini", strings.NewReader("[ViewState]"))
	respJ, err := http.DefaultClient.Do(putJunk)
	if err != nil || respJ.StatusCode >= 300 {
		t.Fatalf("junk PUT failed: %v %v", err, respJ)
	}
	respJ.Body.Close()

	// 2. PUT real file writes staging -> debounces to explorer-* branch while main stays untouched
	putReq, _ := http.NewRequest(http.MethodPut, base+"/notes.txt", strings.NewReader("edited-text"))
	respP, err := http.DefaultClient.Do(putReq)
	if err != nil || respP.StatusCode >= 300 {
		t.Fatalf("PUT failed: %v %v", err, respP)
	}
	respP.Body.Close()

	// Immediate GET reads back local staged content seamlessly
	getStg, err := http.Get(base + "/notes.txt")
	if err != nil {
		t.Fatalf("GET staged failed: %v", err)
	}
	gotBody, _ := io.ReadAll(getStg.Body)
	getStg.Body.Close()
	if string(gotBody) != "edited-text" {
		t.Fatalf("expected immediate read of staged content, got %q", string(gotBody))
	}

	// Wait for debounce commit -> draft branch created, main still points at sha256:orig!
	time.Sleep(260 * time.Millisecond)
	if commits.Load() != 1 {
		t.Fatalf("expected 1 branch commit (junk ignored), got %d", commits.Load())
	}
	snap := drive.index.snapshot()
	fe := snap.Files["/notes.txt"]
	mainCID := fe.Branches["main"]
	if snap.Commits[mainCID].Blob != "sha256:orig" {
		t.Fatalf("main branch was overwritten! blob=%s", snap.Commits[mainCID].Blob)
	}
	if len(fe.Branches) != 2 {
		t.Fatalf("expected main + 1 explorer draft branch, got %+v", fe.Branches)
	}

	// 3. Read-only /.branches/ rejects PUT
	putRO, _ := http.NewRequest(http.MethodPut, base+"/.branches/main/notes.txt", strings.NewReader("nope"))
	respRO, err := http.DefaultClient.Do(putRO)
	if err != nil || respRO.StatusCode < 400 {
		t.Fatalf("expected write to /.branches rejected, got status=%v err=%v", respRO, err)
	}
	respRO.Body.Close()

	// 4. DELETE soft-trashes without removing blob from index
	delReq, _ := http.NewRequest(http.MethodDelete, base+"/notes.txt", nil)
	respD, err := http.DefaultClient.Do(delReq)
	if err != nil || respD.StatusCode >= 300 {
		t.Fatalf("DELETE failed: %v %v", err, respD)
	}
	respD.Body.Close()
	afterDel := drive.index.snapshot()
	if !afterDel.Files["/notes.txt"].Trashed || len(afterDel.Blobs) == 0 {
		t.Fatalf("expected soft-trash preserving blobs, got trashed=%v blobs=%d", afterDel.Files["/notes.txt"].Trashed, len(afterDel.Blobs))
	}
}

func TestWebDAVRootOptionsProbe(t *testing.T) {
	sc := newSidecarServer("opt-secret", t.TempDir(), nil)
	h := sc.handler()
	for _, p := range []string{"/", "/dav", "/dav/"} {
		req := httptest.NewRequest(http.MethodOptions, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("OPTIONS %s: got %d, want 200", p, rec.Code)
		}
		if rec.Header().Get("DAV") == "" || rec.Header().Get("MS-Author-Via") != "DAV" {
			t.Fatalf("OPTIONS %s missing WebDAV headers: %+v", p, rec.Header())
		}
	}
}

func TestWebDAVClosePoolOnlyAndStaleLockRecovery(t *testing.T) {
	dir := t.TempDir()
	drive := newDriveService(filepath.Join(dir, "sessions"), nil)
	drive.setDataDir(dir, 2)
	defer drive.close()

	var committed atomic.Int32
	drive.debounce.mu.Lock()
	drive.debounce.delay = 80 * time.Millisecond
	drive.debounce.commitFn = func(_ context.Context, stgPath, remotePath, branch, _ string) error {
		b, err := os.ReadFile(stgPath)
		if err != nil {
			return err
		}
		committed.Add(1)
		_, _, err = drive.index.recordCommit(remotePath, branch, "reconf test", "dev1", "sha256:"+string(b), driveBlob{
			Size: int64(len(b)), PlainSize: int64(len(b)), Parts: []int{900}, PartSizes: []int64{int64(len(b))},
		})
		return err
	}
	drive.debounce.mu.Unlock()

	// Simulating bootstrapDaemonVault / handleDriveConfigure calling closePoolOnly() must NOT close debounce queue!
	drive.closePoolOnly()

	srv := httptest.NewServer(drive.fs)
	defer srv.Close()
	base := srv.URL + drive.fs.httpPrefix()

	// 1. LOCK creates exclusive lock on /archive.zip
	lockXML := `<?xml version="1.0" encoding="utf-8"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`
	lockReq, _ := http.NewRequest("LOCK", base+"/archive.zip", strings.NewReader(lockXML))
	lockReq.Header.Set("Content-Type", "application/xml")
	lockReq.Header.Set("Depth", "0")
	lockResp, err := http.DefaultClient.Do(lockReq)
	if err != nil || lockResp.StatusCode >= 300 {
		t.Fatalf("LOCK failed: err=%v status=%v", err, lockResp)
	}
	lockResp.Body.Close()

	// 2. PUT without If: header (Windows WebClient / Files.exe stale lock case) must recover cleanly instead of 423 Locked
	putReq, _ := http.NewRequest(http.MethodPut, base+"/archive.zip", strings.NewReader("zip-payload-bytes"))
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode >= 300 {
		t.Fatalf("PUT over stale lock failed: err=%v status=%v", err, putResp)
	}
	putResp.Body.Close()

	// 3. Debounce queue MUST still be alive and commit the file after closePoolOnly()
	time.Sleep(240 * time.Millisecond)
	if committed.Load() != 1 {
		t.Fatalf("expected debounce queue to commit 1 file after closePoolOnly(), got %d", committed.Load())
	}
	snap := drive.index.snapshot()
	if _, ok := snap.Files["/archive.zip"]; !ok {
		t.Fatalf("expected /archive.zip committed in index")
	}

	// 4. Verify transfer progress math helpers
	if got := calcTransferProgress(50, 100); got != 0.5 {
		t.Fatalf("calcTransferProgress(50,100)=%v want 0.5", got)
	}
	if got := calcTransferETA(50, 150, 25); got != 4 {
		t.Fatalf("calcTransferETA(50,150,25)=%d want 4", got)
	}
}

func TestWebDAVFolderLifecycleNoGhostFilesAndSingleFilePlan(t *testing.T) {
	dir := t.TempDir()
	drive := newDriveService(filepath.Join(dir, "sessions"), nil)
	drive.setDataDir(dir, 2)
	defer drive.close()

	var commits atomic.Int32
	drive.debounce.mu.Lock()
	drive.debounce.delay = 60 * time.Millisecond
	drive.debounce.commitFn = func(_ context.Context, stgPath, remotePath, branch, _ string) error {
		b, err := os.ReadFile(stgPath)
		if err != nil {
			return err
		}
		commits.Add(1)
		_, _, err = drive.index.recordCommit(remotePath, branch, "lifecycle", "dev1", "sha256:"+string(b), driveBlob{
			Size: int64(len(b)), PlainSize: int64(len(b)), Parts: []int{1000 + int(commits.Load())}, PartSizes: []int64{int64(len(b))},
		})
		return err
	}
	drive.debounce.mu.Unlock()

	srv := httptest.NewServer(drive.fs)
	defer srv.Close()
	base := srv.URL + drive.fs.httpPrefix()

	// 1. Simulate Windows/rustyfiles LOCK probe BEFORE MKCOL (must NOT create ghost 0-byte file after MKCOL!)
	lockXML := `<?xml version="1.0" encoding="utf-8"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`
	lr, _ := http.NewRequest("LOCK", base+"/New%20folder%20(4)", strings.NewReader(lockXML))
	lr.Header.Set("Content-Type", "application/xml")
	lr.Header.Set("Depth", "0")
	lResp, err := http.DefaultClient.Do(lr)
	if err != nil || lResp.StatusCode >= 300 {
		t.Fatalf("LOCK failed: err=%v resp=%v", err, lResp)
	}
	lResp.Body.Close()

	mk, _ := http.NewRequest("MKCOL", base+"/New%20folder%20(4)", nil)
	mkResp, err := http.DefaultClient.Do(mk)
	if err != nil || mkResp.StatusCode >= 300 {
		t.Fatalf("MKCOL failed: err=%v resp=%v", err, mkResp)
	}
	mkResp.Body.Close()

	// PUT inside folder works cleanly; 0-byte PUT reservation MUST NOT commit ghost file!
	p0, _ := http.NewRequest(http.MethodPut, base+"/New%20folder%20(4)/song.mp3", strings.NewReader(""))
	p0Resp, err := http.DefaultClient.Do(p0)
	if err != nil || p0Resp.StatusCode >= 300 {
		t.Fatalf("0-byte PUT failed: err=%v resp=%v", err, p0Resp)
	}
	p0Resp.Body.Close()
	time.Sleep(150 * time.Millisecond)
	if commits.Load() != 0 {
		t.Fatalf("expected 0 commits for 0-byte LOCK/PUT probes, got %d", commits.Load())
	}

	// Real PUT commits straight to main
	p1, _ := http.NewRequest(http.MethodPut, base+"/New%20folder%20(4)/song.mp3", strings.NewReader("real-mp3-data"))
	p1Resp, err := http.DefaultClient.Do(p1)
	if err != nil || p1Resp.StatusCode >= 300 {
		t.Fatalf("real PUT failed: err=%v resp=%v", err, p1Resp)
	}
	p1Resp.Body.Close()
	time.Sleep(180 * time.Millisecond)
	if commits.Load() != 1 {
		t.Fatalf("expected 1 commit for real PUT, got %d", commits.Load())
	}

	// Verify listMainDir has NO duplicates and reports New folder (4) as a dir!
	afs := drive.fs.handler.FileSystem.(*auroraWebDAVFS)
	rootEntries := afs.listMainDir("/")
	foundDirs := 0
	for _, e := range rootEntries {
		if e.Name() == "New folder (4)" {
			if !e.IsDir() {
				t.Fatalf("expected New folder (4) to be dir, got file size=%d", e.Size())
			}
			foundDirs++
		}
	}
	if foundDirs != 1 {
		t.Fatalf("expected exactly 1 'New folder (4)' entry, got %d", foundDirs)
	}

	// 2. Rename folder via WebDAV MOVE -> moves folder and nested song.mp3 recursively!
	mv, _ := http.NewRequest("MOVE", base+"/New%20folder%20(4)", nil)
	mv.Header.Set("Destination", base+"/My%20Songs")
	mv.Header.Set("Overwrite", "T")
	mvResp, err := http.DefaultClient.Do(mv)
	if err != nil || mvResp.StatusCode >= 300 {
		t.Fatalf("MOVE folder failed: err=%v resp=%v", err, mvResp)
	}
	mvResp.Body.Close()
	snap := drive.index.snapshot()
	if _, ok := snap.Files["/My Songs/song.mp3"]; !ok {
		t.Fatalf("expected /My Songs/song.mp3 after folder rename, got files=%+v folders=%+v", snap.Files, snap.Folders)
	}
	if _, ok := snap.Files["/My Songs/song.mp3"].Branches["main"]; !ok {
		t.Fatalf("expected renamed file committed on main")
	}

	// 3. DELETE folder removes it from Folders and soft-trashes nested file
	del, _ := http.NewRequest(http.MethodDelete, base+"/My%20Songs", nil)
	delResp, err := http.DefaultClient.Do(del)
	if err != nil || delResp.StatusCode >= 300 {
		t.Fatalf("DELETE folder failed: err=%v resp=%v", err, delResp)
	}
	delResp.Body.Close()
	if drive.index.isDir("/My Songs") {
		t.Fatalf("expected /My Songs removed after DELETE")
	}
	snap2 := drive.index.snapshot()
	if !snap2.Files["/My Songs/song.mp3"].Trashed {
		t.Fatalf("expected nested file soft-trashed after folder DELETE")
	}

	// 4. Default single-file upload mode MUST NOT split a 430 MiB file across 2 bots!
	singlePlan := planDrivePartsWithMode(430*1024*1024, 2, false)
	if len(singlePlan) != 1 || singlePlan[0].Size != 430*1024*1024 {
		t.Fatalf("expected 1 unsplit part under 1900 MiB when splitForSpeed=false, got %+v", singlePlan)
	}
	// Files > 1900 MiB still split cleanly to obey Telegram's 2 GB ceiling
	hugePlan := planDrivePartsWithMode(2560*1024*1024, 2, false)
	if len(hugePlan) != 2 || hugePlan[0].Size != driveMaxSinglePartBytes {
		t.Fatalf("expected 2 parts above 1900 MiB ceiling, got %+v", hugePlan)
	}

	// 5. Upgrading a 0-byte main placeholder goes straight to main (no draft branch)
	_, _, _ = drive.index.recordCommit("/placeholder.mp3", "main", "0b", "dev1", "sha256:empty", driveBlob{Size: 0, PlainSize: 0})
	_, brUp, err := drive.index.recordCommit("/placeholder.mp3", "explorer-20261227-013000", "real", "dev1", "sha256:real", driveBlob{Size: 99, PlainSize: 99, Parts: []int{77}, PartSizes: []int64{99}})
	if err != nil || brUp != "main" {
		t.Fatalf("expected upgrade over 0-byte placeholder directly on main, got br=%q err=%v", brUp, err)
	}
}
