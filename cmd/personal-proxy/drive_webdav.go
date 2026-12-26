package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/webdav"
	"go.uber.org/zap"
)

const driveBranchesVirtualDir = "/.branches"

type junkMemEntry struct {
	data    []byte
	modTime time.Time
}

// auroraWebDAVFS implements webdav.FileSystem over AuroraDrive's immutable index,
// local SSD LRU cache, and debounced branch-commit staging queue.
type auroraWebDAVFS struct {
	drive    *driveService
	debounce *driveDebounceQueue

	junkMu            sync.RWMutex
	junk              map[string]*junkMemEntry
	emptyPlaceholders map[string]time.Time
}

func newAuroraWebDAVFS(drive *driveService, debounce *driveDebounceQueue) *auroraWebDAVFS {
	return &auroraWebDAVFS{
		drive:             drive,
		debounce:          debounce,
		junk:              make(map[string]*junkMemEntry),
		emptyPlaceholders: make(map[string]time.Time),
	}
}

func (afs *auroraWebDAVFS) exposeBranchesRO() bool {
	if afs.drive == nil {
		return false
	}
	afs.drive.mu.RLock()
	defer afs.drive.mu.RUnlock()
	return afs.drive.exposeBranchesRO
}

func parseVirtualBranchPath(normPath string) (isBranches bool, branch string, innerPath string) {
	if normPath == driveBranchesVirtualDir {
		return true, "", "/"
	}
	if !strings.HasPrefix(normPath, driveBranchesVirtualDir+"/") {
		return false, "", normPath
	}
	rest := strings.TrimPrefix(normPath, driveBranchesVirtualDir+"/")
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) == 1 {
		return true, parts[0], "/"
	}
	return true, parts[0], normalizeDrivePath(parts[1])
}

func (afs *auroraWebDAVFS) Mkdir(_ context.Context, name string, _ os.FileMode) error {
	norm := normalizeDrivePath(name)
	if isBr, _, _ := parseVirtualBranchPath(norm); isBr {
		return os.ErrPermission
	}
	if isOSJunkFile(norm) {
		return nil
	}
	afs.junkMu.Lock()
	delete(afs.emptyPlaceholders, norm)
	afs.junkMu.Unlock()
	if afs.debounce != nil {
		afs.debounce.cancelPath(norm)
	}
	err := afs.drive.index.mkdir(norm)
	if err == nil {
		go afs.drive.pushPinnedIndexAsync()
	}
	return err
}

func (afs *auroraWebDAVFS) RemoveAll(_ context.Context, name string) error {
	norm := normalizeDrivePath(name)
	if isBr, _, _ := parseVirtualBranchPath(norm); isBr {
		return os.ErrPermission
	}
	if isOSJunkFile(norm) {
		afs.junkMu.Lock()
		delete(afs.junk, norm)
		afs.junkMu.Unlock()
		return nil
	}
	afs.junkMu.Lock()
	delete(afs.emptyPlaceholders, norm)
	afs.junkMu.Unlock()
	if afs.debounce != nil {
		afs.debounce.cancelPath(norm)
	}
	var err error
	if afs.drive.index.isDir(norm) {
		err = afs.drive.index.removeFolder(norm)
	} else {
		err = afs.drive.index.setTrashed(norm, true)
	}
	if err != nil {
		// Allow removing empty virtual/placeholder items gracefully
		return nil
	}
	go afs.drive.pushPinnedIndexAsync()
	return nil
}

func (afs *auroraWebDAVFS) Rename(_ context.Context, oldName, newName string) error {
	oldNorm := normalizeDrivePath(oldName)
	newNorm := normalizeDrivePath(newName)
	if isBr, _, _ := parseVirtualBranchPath(oldNorm); isBr {
		return os.ErrPermission
	}
	if isBr, _, _ := parseVirtualBranchPath(newNorm); isBr {
		return os.ErrPermission
	}
	if isOSJunkFile(oldNorm) || isOSJunkFile(newNorm) {
		afs.junkMu.Lock()
		if e, ok := afs.junk[oldNorm]; ok {
			afs.junk[newNorm] = e
			delete(afs.junk, oldNorm)
		}
		afs.junkMu.Unlock()
		return nil
	}
	if oldNorm == "/" || newNorm == "/" || strings.HasPrefix(newNorm, oldNorm+"/") {
		return os.ErrInvalid
	}

	movedMem := false
	afs.junkMu.Lock()
	if t, ok := afs.emptyPlaceholders[oldNorm]; ok {
		delete(afs.emptyPlaceholders, oldNorm)
		afs.emptyPlaceholders[newNorm] = t
		movedMem = true
	}
	afs.junkMu.Unlock()

	movedDeb := false
	if afs.debounce != nil {
		movedDeb = afs.debounce.renamePath(oldNorm, newNorm)
	}

	err := afs.drive.index.renamePath(oldNorm, newNorm)
	if err == nil {
		go afs.drive.pushPinnedIndexAsync()
		return nil
	}
	if movedDeb || movedMem {
		return nil
	}
	return err
}

func (afs *auroraWebDAVFS) Stat(_ context.Context, name string) (os.FileInfo, error) {
	norm := normalizeDrivePath(name)
	if isOSJunkFile(norm) {
		afs.junkMu.RLock()
		e, ok := afs.junk[norm]
		afs.junkMu.RUnlock()
		if !ok {
			return nil, os.ErrNotExist
		}
		return &memFileInfo{name: path.Base(norm), size: int64(len(e.data)), mod: e.modTime}, nil
	}
	if isBr, brName, inner := parseVirtualBranchPath(norm); isBr {
		if !afs.exposeBranchesRO() {
			return nil, os.ErrNotExist
		}
		return afs.statBranchPath(brName, inner)
	}
	// Always report real directories as directories so stray LOCK/PUT probes can never mask a folder.
	if fi, err := afs.statMainPath(norm); err == nil && fi.IsDir() {
		return fi, nil
	}
	if stgPath, ok := afs.pendingStaging(norm); ok {
		if info, err := os.Stat(stgPath); err == nil {
			return &memFileInfo{name: path.Base(norm), size: info.Size(), mod: info.ModTime()}, nil
		}
	}
	afs.junkMu.RLock()
	phTime, hasPH := afs.emptyPlaceholders[norm]
	afs.junkMu.RUnlock()
	if hasPH {
		return &memFileInfo{name: path.Base(norm), size: 0, mod: phTime}, nil
	}
	return afs.statMainPath(norm)
}

func (afs *auroraWebDAVFS) pendingStaging(norm string) (string, bool) {
	if afs.debounce == nil {
		return "", false
	}
	return afs.debounce.pendingStagingPath(norm)
}

func (afs *auroraWebDAVFS) statMainPath(norm string) (os.FileInfo, error) {
	snap := afs.drive.index.snapshot()
	if norm == "/" {
		return &memFileInfo{name: "/", dir: true, mod: parseRFC3339OrNow(snap.UpdatedAt)}, nil
	}
	if fe, ok := snap.Files[norm]; ok && !fe.Trashed {
		if cid, hasMain := fe.Branches[driveMainBranch]; hasMain {
			c := snap.Commits[cid]
			b := snap.Blobs[c.Blob]
			return &memFileInfo{name: path.Base(norm), size: b.PlainSize, mod: parseRFC3339OrNow(fe.UpdatedAt)}, nil
		}
	}
	for _, f := range snap.Folders {
		if normalizeDrivePath(f) == norm {
			return &memFileInfo{name: path.Base(norm), dir: true, mod: parseRFC3339OrNow(snap.UpdatedAt)}, nil
		}
	}
	// Check implicit folder prefix of any live main file
	pfx := norm + "/"
	for fp, fe := range snap.Files {
		if !fe.Trashed && strings.HasPrefix(fp, pfx) {
			if _, hasMain := fe.Branches[driveMainBranch]; hasMain {
				return &memFileInfo{name: path.Base(norm), dir: true, mod: parseRFC3339OrNow(fe.UpdatedAt)}, nil
			}
		}
	}
	return nil, os.ErrNotExist
}

func (afs *auroraWebDAVFS) statBranchPath(branch, inner string) (os.FileInfo, error) {
	snap := afs.drive.index.snapshot()
	now := parseRFC3339OrNow(snap.UpdatedAt)
	if branch == "" {
		return &memFileInfo{name: ".branches", dir: true, mod: now}, nil
	}
	if inner == "/" {
		return &memFileInfo{name: branch, dir: true, mod: now}, nil
	}
	if fe, ok := snap.Files[inner]; ok {
		if cid, hasBr := fe.Branches[branch]; hasBr {
			c := snap.Commits[cid]
			b := snap.Blobs[c.Blob]
			return &memFileInfo{name: path.Base(inner), size: b.PlainSize, mod: parseRFC3339OrNow(c.CreatedAt)}, nil
		}
	}
	pfx := inner + "/"
	for fp, fe := range snap.Files {
		if _, hasBr := fe.Branches[branch]; hasBr && strings.HasPrefix(fp, pfx) {
			return &memFileInfo{name: path.Base(inner), dir: true, mod: now}, nil
		}
	}
	return nil, os.ErrNotExist
}

func (afs *auroraWebDAVFS) OpenFile(ctx context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	norm := normalizeDrivePath(name)
	isWrite := (flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0)

	if isOSJunkFile(norm) {
		return &junkMemFile{fs: afs, path: norm, writable: isWrite, trunc: flag&os.O_TRUNC != 0}, nil
	}
	if isBr, brName, inner := parseVirtualBranchPath(norm); isBr {
		if !afs.exposeBranchesRO() {
			return nil, os.ErrNotExist
		}
		if isWrite {
			return nil, os.ErrPermission
		}
		return afs.openBranchReadOnly(ctx, brName, inner)
	}

	if isWrite {
		// Never allow LOCK/PUT probes to create a 0-byte file shadowing an existing directory.
		if afs.drive.index.isDir(norm) {
			return nil, os.ErrInvalid
		}
		if afs.debounce == nil {
			return nil, errors.New("write staging unavailable")
		}
		stgPath := afs.debounce.newStagingFilePath(norm)
		_ = os.MkdirAll(filepath.Dir(stgPath), 0o700)
		f, err := os.OpenFile(stgPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, err
		}
		return &stagedWriteFile{
			fs:         afs,
			remotePath: norm,
			stgPath:    stgPath,
			f:          f,
		}, nil
	}

	// Read from local pending staging first so editors immediately see their just-saved changes.
	if !afs.drive.index.isDir(norm) {
		if stgPath, ok := afs.pendingStaging(norm); ok {
			if f, err := os.Open(stgPath); err == nil {
				return f, nil
			}
		}
		afs.junkMu.RLock()
		_, hasPH := afs.emptyPlaceholders[norm]
		afs.junkMu.RUnlock()
		if hasPH {
			return &junkMemFile{fs: afs, path: norm, writable: false}, nil
		}
	}

	return afs.openMainRead(ctx, norm)
}

func (afs *auroraWebDAVFS) openMainRead(ctx context.Context, norm string) (webdav.File, error) {
	fi, err := afs.statMainPath(norm)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return &virtualDirFile{
			info:    fi,
			entries: afs.listMainDir(norm),
		}, nil
	}
	snap := afs.drive.index.snapshot()
	fe := snap.Files[norm]
	cid := fe.Branches[driveMainBranch]
	c := snap.Commits[cid]
	b := snap.Blobs[c.Blob]
	return &blobReadFile{
		ctx:      ctx,
		drive:    afs.drive,
		info:     fi,
		blobHash: c.Blob,
		blob:     b,
	}, nil
}

func (afs *auroraWebDAVFS) openBranchReadOnly(ctx context.Context, branch, inner string) (webdav.File, error) {
	fi, err := afs.statBranchPath(branch, inner)
	if err != nil {
		return nil, err
	}
	snap := afs.drive.index.snapshot()
	if branch == "" {
		brSet := make(map[string]bool)
		for _, fe := range snap.Files {
			for br := range fe.Branches {
				if br != driveMainBranch {
					brSet[br] = true
				}
			}
		}
		var names []string
		for br := range brSet {
			names = append(names, br)
		}
		sort.Strings(names)
		entries := make([]fs.FileInfo, 0, len(names))
		now := parseRFC3339OrNow(snap.UpdatedAt)
		for _, br := range names {
			entries = append(entries, &memFileInfo{name: br, dir: true, mod: now})
		}
		return &virtualDirFile{info: fi, entries: entries}, nil
	}
	if fi.IsDir() {
		entries := afs.listBranchDir(branch, inner)
		return &virtualDirFile{info: fi, entries: entries}, nil
	}
	fe := snap.Files[inner]
	cid := fe.Branches[branch]
	c := snap.Commits[cid]
	b := snap.Blobs[c.Blob]
	return &blobReadFile{
		ctx:      ctx,
		drive:    afs.drive,
		info:     fi,
		blobHash: c.Blob,
		blob:     b,
	}, nil
}

func (afs *auroraWebDAVFS) listMainDir(normDir string) []fs.FileInfo {
	folders, files := afs.drive.index.treeSnapshot(normDir, false)
	snap := afs.drive.index.snapshot()
	now := parseRFC3339OrNow(snap.UpdatedAt)
	out := make([]fs.FileInfo, 0, len(folders)+len(files)+1)
	seen := make(map[string]bool)
	if normDir == "/" && afs.exposeBranchesRO() {
		seen[driveBranchesVirtualDir] = true
		out = append(out, &memFileInfo{name: ".branches", dir: true, mod: now})
	}
	for _, f := range folders {
		nf := normalizeDrivePath(f)
		if seen[nf] {
			continue
		}
		seen[nf] = true
		out = append(out, &memFileInfo{name: path.Base(nf), dir: true, mod: now})
	}
	for _, fm := range files {
		mainCID, _ := fm["main_commit_id"].(string)
		if mainCID == "" {
			continue
		}
		name, _ := fm["name"].(string)
		fp, _ := fm["path"].(string)
		nf := normalizeDrivePath(fp)
		if seen[nf] {
			continue
		}
		sz, _ := fm["plain_size"].(int64)
		modStr, _ := fm["updated_at"].(string)
		seen[nf] = true
		out = append(out, &memFileInfo{name: name, size: sz, mod: parseRFC3339OrNow(modStr)})
	}
	// Surface newly written staged and in-flight uploading files in directory listing immediately
	if afs.debounce != nil {
		for _, it := range afs.debounce.pendingList() {
			if seen[it.RemotePath] || path.Dir(it.RemotePath) != normDir {
				continue
			}
			if st, err := os.Stat(it.StagingPath); err == nil {
				seen[it.RemotePath] = true
				out = append(out, &memFileInfo{name: path.Base(it.RemotePath), size: st.Size(), mod: st.ModTime()})
			}
		}
		for _, it := range afs.debounce.uploadingList() {
			if seen[it.RemotePath] || path.Dir(it.RemotePath) != normDir {
				continue
			}
			if st, err := os.Stat(it.StagingPath); err == nil {
				seen[it.RemotePath] = true
				out = append(out, &memFileInfo{name: path.Base(it.RemotePath), size: st.Size(), mod: st.ModTime()})
			}
		}
	}
	// Surface ephemeral 0-byte WebClient LOCK/PUT placeholders strictly in RAM (never committed as ghost files!)
	afs.junkMu.RLock()
	for fp, mod := range afs.emptyPlaceholders {
		if seen[fp] || path.Dir(fp) != normDir {
			continue
		}
		seen[fp] = true
		out = append(out, &memFileInfo{name: path.Base(fp), size: 0, mod: mod})
	}
	afs.junkMu.RUnlock()
	return out
}

func (afs *auroraWebDAVFS) listBranchDir(branch, innerDir string) []fs.FileInfo {
	snap := afs.drive.index.snapshot()
	pfx := innerDir
	if pfx != "/" {
		pfx += "/"
	}
	seenDirs := make(map[string]bool)
	var out []fs.FileInfo
	for fp, fe := range snap.Files {
		cid, ok := fe.Branches[branch]
		if !ok || !strings.HasPrefix(fp, pfx) {
			continue
		}
		parent := path.Dir(fp)
		if parent != innerDir {
			rest := strings.TrimPrefix(fp, pfx)
			if i := strings.IndexByte(rest, '/'); i > 0 {
				dName := rest[:i]
				if !seenDirs[dName] {
					seenDirs[dName] = true
					out = append(out, &memFileInfo{name: dName, dir: true, mod: parseRFC3339OrNow(snap.UpdatedAt)})
				}
			}
			continue
		}
		c := snap.Commits[cid]
		b := snap.Blobs[c.Blob]
		out = append(out, &memFileInfo{name: path.Base(fp), size: b.PlainSize, mod: parseRFC3339OrNow(c.CreatedAt)})
	}
	return out
}

func parseRFC3339OrNow(raw string) time.Time {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	return time.Now()
}

// --- webdav.File helpers ---

type memFileInfo struct {
	name string
	size int64
	dir  bool
	mod  time.Time
}

func (m *memFileInfo) Name() string { return m.name }
func (m *memFileInfo) Size() int64  { return m.size }
func (m *memFileInfo) Mode() fs.FileMode {
	if m.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (m *memFileInfo) ModTime() time.Time { return m.mod }
func (m *memFileInfo) IsDir() bool        { return m.dir }
func (m *memFileInfo) Sys() any           { return nil }

type virtualDirFile struct {
	info    fs.FileInfo
	entries []fs.FileInfo
	pos     int
}

func (d *virtualDirFile) Close() error                       { return nil }
func (d *virtualDirFile) Read([]byte) (int, error)           { return 0, os.ErrInvalid }
func (d *virtualDirFile) Write([]byte) (int, error)          { return 0, os.ErrPermission }
func (d *virtualDirFile) Seek(int64, int) (int64, error)     { return 0, nil }
func (d *virtualDirFile) Stat() (fs.FileInfo, error)         { return d.info, nil }
func (d *virtualDirFile) Readdir(count int) ([]fs.FileInfo, error) {
	if d.pos >= len(d.entries) {
		if count <= 0 {
			return nil, nil
		}
		return nil, io.EOF
	}
	if count <= 0 {
		out := d.entries[d.pos:]
		d.pos = len(d.entries)
		return out, nil
	}
	end := d.pos + count
	if end > len(d.entries) {
		end = len(d.entries)
	}
	out := d.entries[d.pos:end]
	d.pos = end
	return out, nil
}

type stagedWriteFile struct {
	fs         *auroraWebDAVFS
	remotePath string
	stgPath    string
	f          *os.File
	dirty      bool
}

func (s *stagedWriteFile) Read(p []byte) (int, error)          { return s.f.Read(p) }
func (s *stagedWriteFile) Write(p []byte) (int, error)         { s.dirty = true; return s.f.Write(p) }
func (s *stagedWriteFile) Seek(o int64, w int) (int64, error)  { return s.f.Seek(o, w) }
func (s *stagedWriteFile) Readdir(int) ([]fs.FileInfo, error)  { return nil, os.ErrInvalid }
func (s *stagedWriteFile) Stat() (fs.FileInfo, error)          { return s.f.Stat() }
func (s *stagedWriteFile) Close() error {
	err := s.f.Close()
	if err != nil {
		_ = os.Remove(s.stgPath)
		return err
	}
	if !s.dirty {
		// WebClient LOCK/PUT 0-byte reservation probe: keep in RAM only so we never pollute
		// Telegram or index.Files with ghost 0-byte files!
		_ = os.Remove(s.stgPath)
		if !s.fs.drive.index.isDir(s.remotePath) {
			s.fs.junkMu.Lock()
			s.fs.emptyPlaceholders[s.remotePath] = time.Now()
			s.fs.junkMu.Unlock()
		}
		return nil
	}
	s.fs.junkMu.Lock()
	delete(s.fs.emptyPlaceholders, s.remotePath)
	s.fs.junkMu.Unlock()
	s.fs.debounce.schedule(s.remotePath, s.stgPath)
	return nil
}

type blobReadFile struct {
	ctx      context.Context
	drive    *driveService
	info     fs.FileInfo
	blobHash string
	blob     driveBlob
	offset   int64
}

func (b *blobReadFile) Close() error                      { return nil }
func (b *blobReadFile) Write([]byte) (int, error)         { return 0, os.ErrPermission }
func (b *blobReadFile) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }
func (b *blobReadFile) Stat() (fs.FileInfo, error)        { return b.info, nil }
func (b *blobReadFile) Seek(off int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = off
	case io.SeekCurrent:
		next = b.offset + off
	case io.SeekEnd:
		next = b.blob.PlainSize + off
	default:
		return 0, os.ErrInvalid
	}
	if next < 0 {
		return 0, os.ErrInvalid
	}
	b.offset = next
	return next, nil
}
func (b *blobReadFile) Read(p []byte) (int, error) {
	if b.offset >= b.blob.PlainSize || len(p) == 0 {
		return 0, io.EOF
	}
	end := b.offset + int64(len(p)) - 1
	if end >= b.blob.PlainSize {
		end = b.blob.PlainSize - 1
	}
	var buf bytes.Buffer
	if err := b.drive.streamCommitRange(b.ctx, &buf, b.blobHash, b.blob, b.offset, end); err != nil {
		return 0, err
	}
	n := copy(p, buf.Bytes())
	b.offset += int64(n)
	return n, nil
}

type junkMemFile struct {
	fs       *auroraWebDAVFS
	path     string
	writable bool
	trunc    bool
	buf      []byte
	pos      int64
	loaded   bool
}

func (j *junkMemFile) ensureLoaded() {
	if j.loaded {
		return
	}
	j.loaded = true
	if j.trunc {
		return
	}
	j.fs.junkMu.RLock()
	if e, ok := j.fs.junk[j.path]; ok {
		j.buf = append([]byte(nil), e.data...)
	}
	j.fs.junkMu.RUnlock()
}

func (j *junkMemFile) Read(p []byte) (int, error) {
	j.ensureLoaded()
	if j.pos >= int64(len(j.buf)) {
		return 0, io.EOF
	}
	n := copy(p, j.buf[j.pos:])
	j.pos += int64(n)
	return n, nil
}

func (j *junkMemFile) Write(p []byte) (int, error) {
	if !j.writable {
		return 0, os.ErrPermission
	}
	j.ensureLoaded()
	end := int(j.pos) + len(p)
	if end > len(j.buf) {
		grow := make([]byte, end)
		copy(grow, j.buf)
		j.buf = grow
	}
	n := copy(j.buf[j.pos:], p)
	j.pos += int64(n)
	return n, nil
}

func (j *junkMemFile) Seek(off int64, whence int) (int64, error) {
	j.ensureLoaded()
	switch whence {
	case io.SeekStart:
		j.pos = off
	case io.SeekCurrent:
		j.pos += off
	case io.SeekEnd:
		j.pos = int64(len(j.buf)) + off
	}
	if j.pos < 0 {
		j.pos = 0
	}
	return j.pos, nil
}

func (j *junkMemFile) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }
func (j *junkMemFile) Stat() (fs.FileInfo, error) {
	j.ensureLoaded()
	return &memFileInfo{name: path.Base(j.path), size: int64(len(j.buf)), mod: time.Now()}, nil
}
func (j *junkMemFile) Close() error {
	if j.writable {
		j.fs.junkMu.Lock()
		j.fs.junk[j.path] = &junkMemEntry{data: append([]byte(nil), j.buf...), modTime: time.Now()}
		j.fs.junkMu.Unlock()
	}
	return nil
}

// auroraSingleUserLS wraps webdav.NewMemLS for a single-user local loopback mount.
// Windows WebClient / Files.exe can occasionally collide with stale locks on folder/ZIP copies,
// causing HTTP 423 Locked -> Error 0x80070021. If Create returns ErrLocked for an existing root,
// we expire the stale lock token cleanly and retry once.
type auroraSingleUserLS struct {
	inner  webdav.LockSystem
	mu     sync.Mutex
	tokens map[string]string
}

func newAuroraSingleUserLS() *auroraSingleUserLS {
	return &auroraSingleUserLS{
		inner:  webdav.NewMemLS(),
		tokens: make(map[string]string),
	}
}

func (l *auroraSingleUserLS) Confirm(now time.Time, name0, name1 string, conditions ...webdav.Condition) (func(), error) {
	return l.inner.Confirm(now, name0, name1, conditions...)
}

func (l *auroraSingleUserLS) Create(now time.Time, details webdav.LockDetails) (string, error) {
	tok, err := l.inner.Create(now, details)
	if errors.Is(err, webdav.ErrLocked) {
		root := normalizeDrivePath(details.Root)
		l.mu.Lock()
		var stale []string
		for p, t := range l.tokens {
			if p == root || strings.HasPrefix(p, root+"/") || strings.HasPrefix(root, p+"/") || p == "/" {
				stale = append(stale, t)
				delete(l.tokens, p)
			}
		}
		l.mu.Unlock()
		for _, t := range stale {
			_ = l.inner.Unlock(now, t)
		}
		tok, err = l.inner.Create(now, details)
	}
	if err == nil && tok != "" {
		l.mu.Lock()
		l.tokens[normalizeDrivePath(details.Root)] = tok
		l.mu.Unlock()
	}
	return tok, err
}

func (l *auroraSingleUserLS) Refresh(now time.Time, token string, duration time.Duration) (webdav.LockDetails, error) {
	return l.inner.Refresh(now, token, duration)
}

func (l *auroraSingleUserLS) Unlock(now time.Time, token string) error {
	err := l.inner.Unlock(now, token)
	l.mu.Lock()
	for p, t := range l.tokens {
		if t == token {
			delete(l.tokens, p)
		}
	}
	l.mu.Unlock()
	return err
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// --- WebDAV DriveFS Mount Backend ---

type webdavDriveFS struct {
	drive    *driveService
	debounce *driveDebounceQueue
	handler  *webdav.Handler
	slug     string
	portFn   func() int

	mu      sync.Mutex
	mounted bool
	letter  string
	lastErr string
}

func newWebDAVDriveFS(drive *driveService, debounce *driveDebounceQueue, portFn func() int) *webdavDriveFS {
	slug := randomHexShort(12)
	prefix := "/dav/" + slug
	fsAdapter := newAuroraWebDAVFS(drive, debounce)
	return &webdavDriveFS{
		drive:    drive,
		debounce: debounce,
		slug:     slug,
		portFn:   portFn,
		handler: &webdav.Handler{
			Prefix:     prefix,
			FileSystem: fsAdapter,
			LockSystem: newAuroraSingleUserLS(),
		},
	}
}

func (w *webdavDriveFS) httpPrefix() string {
	return w.handler.Prefix
}

func (w *webdavDriveFS) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	scw := &statusCaptureWriter{ResponseWriter: rw, status: http.StatusOK}
	w.handler.ServeHTTP(scw, r)
	if scw.status >= 400 && scw.status != http.StatusNotFound && w.drive != nil && w.drive.log != nil {
		w.drive.log.Warn("webdav non-ok response",
			zap.String("method", r.Method),
			zap.String("path", r.URL.Path),
			zap.Int("status", scw.status),
		)
	}
}

func (w *webdavDriveFS) Mount(requestedLetter string) (string, error) {
	port := 0
	if w.portFn != nil {
		port = w.portFn()
	}
	if port <= 0 {
		return "", errors.New("daemon loopback HTTP port is not ready yet")
	}
	letter := pickFreeDriveLetter(requestedLetter)
	driveTarget := letter + ":"
	httpURL := fmt.Sprintf("http://127.0.0.1:%d%s", port, w.handler.Prefix)
	uncFallback := fmt.Sprintf(`\\127.0.0.1@%d\DavWWWRoot\dav\%s`, port, w.slug)

	cleanNetErr := func(b []byte) string {
		return strings.Join(strings.Fields(string(b)), " ")
	}
	out, err := exec.Command("net", "use", driveTarget, httpURL, "/persistent:no").CombinedOutput()
	if err != nil {
		out2, err2 := exec.Command("net", "use", driveTarget, uncFallback, "/persistent:no").CombinedOutput()
		if err2 != nil {
			msg := cleanNetErr(out)
			if msg2 := cleanNetErr(out2); msg2 != "" && msg2 != msg {
				msg = msg + " / " + msg2
			}
			w.mu.Lock()
			w.lastErr = msg
			w.mu.Unlock()
			return "", fmt.Errorf("failed mounting %s: %s", driveTarget, msg)
		}
	}

	setWebDAVExplorerLabel(port, w.slug, "AuroraDrive")
	w.mu.Lock()
	w.mounted = true
	w.letter = letter
	w.lastErr = ""
	w.mu.Unlock()
	return letter + `:\`, nil
}

func (w *webdavDriveFS) Unmount() error {
	w.mu.Lock()
	mounted := w.mounted
	letter := w.letter
	w.mu.Unlock()
	if !mounted || letter == "" {
		return nil
	}
	_ = exec.Command("net", "use", letter+":", "/delete", "/y").Run()
	w.mu.Lock()
	w.mounted = false
	w.mu.Unlock()
	return nil
}

func (w *webdavDriveFS) Status() driveMountStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	mp := ""
	if w.mounted && w.letter != "" {
		mp = w.letter + `:\`
	}
	return driveMountStatus{
		Backend:          "webdav",
		Mounted:          w.mounted,
		Letter:           normalizeDriveLetter(w.letter),
		MountPath:        mp,
		ExposeBranchesRO: w.drive.exposeBranchesRO,
		LastError:        w.lastErr,
	}
}
