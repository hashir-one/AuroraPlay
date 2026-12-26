package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// driveMountStatus reports live DriveFS mount health across WebDAV v1 and future WinFsp v2 backends.
type driveMountStatus struct {
	Backend          string `json:"backend"` // "webdav" | "winfsp"
	Mounted          bool   `json:"mounted"`
	Letter           string `json:"letter"`
	MountPath        string `json:"mount_path,omitempty"`
	ExposeBranchesRO bool   `json:"expose_branches_ro"`
	LastError        string `json:"last_error,omitempty"`
}

// DriveFS abstracts the mounted Windows drive backend so WebDAV v1 and WinFsp v2 are hot-swappable.
type DriveFS interface {
	Mount(letter string) (string, error)
	Unmount() error
	Status() driveMountStatus
}

// isOSJunkFile matches Windows/macOS/Office/editor noise files that should live strictly in RAM
// and never trigger Telegram uploads or branch commits.
func isOSJunkFile(rawPath string) bool {
	base := strings.ToLower(strings.TrimSpace(path.Base(strings.ReplaceAll(rawPath, "\\", "/"))))
	if base == "" || base == "/" || base == "." {
		return false
	}
	switch base {
	case "desktop.ini", "thumbs.db", "ehthumbs.db", "ehthumbs_vista.db", ".ds_store", "icon\r":
		return true
	}
	if strings.HasPrefix(base, "._") || strings.HasPrefix(base, "~$") {
		return true
	}
	for _, suf := range []string{".tmp", ".part", ".crdownload", ".swp", ".swo", ".bak~", ".download"} {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	if strings.HasSuffix(base, "~") && len(base) > 1 {
		return true
	}
	return false
}

// pickFreeDriveLetter prefers wanted (if G..Z and unoccupied), else scans Z down to G.
func pickFreeDriveLetter(preferred string) string {
	pref := normalizeDriveLetter(preferred)
	if isDriveLetterFree(pref) {
		return pref
	}
	for ch := byte('Z'); ch >= byte('G'); ch-- {
		cand := string(ch)
		if isDriveLetterFree(cand) {
			return cand
		}
	}
	return pref
}

func isDriveLetterFree(letter string) bool {
	l := normalizeDriveLetter(letter)
	_, err := os.Stat(l + `:\`)
	return err != nil
}

type pendingDebounceItem struct {
	remotePath  string
	stagingPath string
	sizeBytes   int64
	dueAt       time.Time
	timer       *time.Timer
	seq         uint64
}

type driveQueuedItem struct {
	RemotePath  string
	StagingPath string
	SizeBytes   int64
	DueAt       time.Time
}

type driveUploadingItem struct {
	RemotePath  string
	StagingPath string
	SizeBytes   int64
}

// driveDebounceQueue coalesces rapid Explorer/editor saves (e.g. Notepad/Word) into a single
// draft-branch commit after an idle window (5-10s default 7s).
type driveDebounceQueue struct {
	mu            sync.Mutex
	stagingDir    string
	delay         time.Duration
	commitFn      func(ctx context.Context, stagingPath, remotePath, branch, note string) error
	onNotify      func(title, msg string)
	items         map[string]*pendingDebounceItem
	uploading     map[string]string
	uploadingSize map[string]int64
	seq           uint64
	fileSeq       uint64
	closed        bool
}

func newDriveDebounceQueue(stagingDir string, delay time.Duration, commitFn func(ctx context.Context, stagingPath, remotePath, branch, note string) error) *driveDebounceQueue {
	if delay <= 0 {
		delay = 7 * time.Second
	}
	if stagingDir != "" {
		_ = os.MkdirAll(stagingDir, 0o700)
	}
	return &driveDebounceQueue{
		stagingDir:    stagingDir,
		delay:         delay,
		commitFn:      commitFn,
		items:         make(map[string]*pendingDebounceItem),
		uploading:     make(map[string]string),
		uploadingSize: make(map[string]int64),
	}
}

func (q *driveDebounceQueue) setDelay(d time.Duration) {
	if d <= 0 {
		return
	}
	q.mu.Lock()
	q.delay = d
	q.mu.Unlock()
}

func (q *driveDebounceQueue) reopen() {
	q.mu.Lock()
	q.closed = false
	q.mu.Unlock()
}

func (q *driveDebounceQueue) stagingPathFor(remotePath string) string {
	sum := sha256.Sum256([]byte(normalizeDrivePath(remotePath)))
	return filepath.Join(q.stagingDir, hex.EncodeToString(sum[:16])+".stg")
}

// newStagingFilePath allocates a unique temp staging file per write handle so concurrent PUTs,
// Explorer reads, and in-flight Telegram uploads never truncate or lock-collide on Windows.
func (q *driveDebounceQueue) newStagingFilePath(remotePath string) string {
	sum := sha256.Sum256([]byte(normalizeDrivePath(remotePath)))
	q.mu.Lock()
	q.fileSeq++
	seq := q.fileSeq
	dir := q.stagingDir
	q.mu.Unlock()
	return filepath.Join(dir, fmt.Sprintf("%s.%d.stg", hex.EncodeToString(sum[:16]), seq))
}

func (q *driveDebounceQueue) pendingStagingPath(remotePath string) (string, bool) {
	norm := normalizeDrivePath(remotePath)
	q.mu.Lock()
	defer q.mu.Unlock()
	if it, ok := q.items[norm]; ok {
		return it.stagingPath, true
	}
	if up, ok := q.uploading[norm]; ok {
		return up, true
	}
	return "", false
}

func (q *driveDebounceQueue) pendingList() []driveQueuedItem {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]driveQueuedItem, 0, len(q.items))
	for _, it := range q.items {
		out = append(out, driveQueuedItem{
			RemotePath:  it.remotePath,
			StagingPath: it.stagingPath,
			SizeBytes:   it.sizeBytes,
			DueAt:       it.dueAt,
		})
	}
	return out
}

func (q *driveDebounceQueue) uploadingList() []driveUploadingItem {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]driveUploadingItem, 0, len(q.uploading))
	for rp, stg := range q.uploading {
		out = append(out, driveUploadingItem{
			RemotePath:  rp,
			StagingPath: stg,
			SizeBytes:   q.uploadingSize[rp],
		})
	}
	return out
}

func (q *driveDebounceQueue) cancelPath(remotePath string) {
	norm := normalizeDrivePath(remotePath)
	q.mu.Lock()
	it, ok := q.items[norm]
	if ok {
		if it.timer != nil {
			it.timer.Stop()
		}
		delete(q.items, norm)
	}
	q.mu.Unlock()
	if ok && it.stagingPath != "" {
		_ = os.Remove(it.stagingPath)
	}
}

// renamePath updates pending debounce and in-flight upload mappings when a file or folder is renamed.
func (q *driveDebounceQueue) renamePath(oldRaw, newRaw string) bool {
	oldNorm := normalizeDrivePath(oldRaw)
	newNorm := normalizeDrivePath(newRaw)
	if oldNorm == newNorm {
		return false
	}
	oldPfx := oldNorm + "/"
	moved := false
	q.mu.Lock()
	var itemMoves []struct {
		oldKey string
		newKey string
		it     *pendingDebounceItem
	}
	for k, it := range q.items {
		if k == oldNorm {
			itemMoves = append(itemMoves, struct {
				oldKey string
				newKey string
				it     *pendingDebounceItem
			}{k, newNorm, it})
		} else if strings.HasPrefix(k, oldPfx) {
			itemMoves = append(itemMoves, struct {
				oldKey string
				newKey string
				it     *pendingDebounceItem
			}{k, newNorm + strings.TrimPrefix(k, oldNorm), it})
		}
	}
	for _, mv := range itemMoves {
		if mv.it.timer != nil {
			mv.it.timer.Stop()
		}
		delete(q.items, mv.oldKey)
		q.seq++
		mySeq := q.seq
		mv.it.remotePath = mv.newKey
		mv.it.seq = mySeq
		rem := time.Until(mv.it.dueAt)
		if rem < 200*time.Millisecond {
			rem = q.delay
		}
		dst := mv.newKey
		mv.it.timer = time.AfterFunc(rem, func() {
			q.flushOne(dst, mySeq)
		})
		q.items[mv.newKey] = mv.it
		moved = true
	}
	for k, stg := range q.uploading {
		if k == oldNorm {
			delete(q.uploading, k)
			q.uploading[newNorm] = stg
			q.uploadingSize[newNorm] = q.uploadingSize[k]
			delete(q.uploadingSize, k)
			moved = true
		} else if strings.HasPrefix(k, oldPfx) {
			nk := newNorm + strings.TrimPrefix(k, oldNorm)
			delete(q.uploading, k)
			q.uploading[nk] = stg
			q.uploadingSize[nk] = q.uploadingSize[k]
			delete(q.uploadingSize, k)
			moved = true
		}
	}
	q.mu.Unlock()
	return moved
}

// schedule marks remotePath dirty after a handle closes and resets its idle commit timer.
func (q *driveDebounceQueue) schedule(remotePath, stagingPath string) {
	norm := normalizeDrivePath(remotePath)
	var sz int64
	if info, err := os.Stat(stagingPath); err == nil {
		sz = info.Size()
	}
	var oldStg string
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.seq++
	mySeq := q.seq
	if prev, ok := q.items[norm]; ok {
		if prev.timer != nil {
			prev.timer.Stop()
		}
		if prev.stagingPath != "" && prev.stagingPath != stagingPath {
			oldStg = prev.stagingPath
		}
	}
	delay := q.delay
	var it *pendingDebounceItem
	it = &pendingDebounceItem{
		remotePath:  norm,
		stagingPath: stagingPath,
		sizeBytes:   sz,
		dueAt:       time.Now().Add(delay),
		seq:         mySeq,
		timer: time.AfterFunc(delay, func() {
			q.flushOne(norm, mySeq)
		}),
	}
	q.items[norm] = it
	q.mu.Unlock()
	if oldStg != "" {
		_ = os.Remove(oldStg)
	}
}

func (q *driveDebounceQueue) flushOne(normPath string, expectedSeq uint64) {
	q.mu.Lock()
	it, ok := q.items[normPath]
	if !ok || it.seq != expectedSeq {
		q.mu.Unlock()
		return
	}
	stg := it.stagingPath
	sz := it.sizeBytes
	fn := q.commitFn
	notify := q.onNotify
	delete(q.items, normPath)
	if fn != nil {
		q.uploading[normPath] = stg
		q.uploadingSize[normPath] = sz
	}
	q.mu.Unlock()

	if fn == nil {
		return
	}
	br := "explorer-" + time.Now().UTC().Format("20060102-150405")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	err := fn(ctx, stg, normPath, br, "Saved from mounted drive")
	cancel()

	q.mu.Lock()
	if cur, ok := q.uploading[normPath]; ok && cur == stg {
		delete(q.uploading, normPath)
		delete(q.uploadingSize, normPath)
	}
	q.mu.Unlock()

	if err == nil {
		_ = os.Remove(stg)
		if notify != nil {
			notify("AuroraDrive — Synced", path.Base(normPath)+" saved to AuroraDrive.")
		}
	} else if notify != nil {
		notify("AuroraDrive — Upload Deferred", path.Base(normPath)+": "+err.Error())
	}
}

func (q *driveDebounceQueue) pendingCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (q *driveDebounceQueue) uploadingCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.uploading)
}

func (q *driveDebounceQueue) close() {
	q.mu.Lock()
	q.closed = true
	for _, it := range q.items {
		if it.timer != nil {
			it.timer.Stop()
		}
	}
	q.mu.Unlock()
}
