package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	drivePinnedTextPrefix  = "AURORA_DRV_GZ:v1:"
	drivePinnedDocFileName = "aurora_drive_index.json"
	driveMainBranch        = "main"
	maxDrivePinnedTextLen  = 3500
)

// driveBlob stores immutable Telegram storage references for a unique content hash.
type driveBlob struct {
	Size       int64   `json:"size"`        // Stored Telegram byte size (ciphertext size if encrypted)
	PlainSize  int64   `json:"plain_size"`  // Original plaintext byte size
	Parts      []int   `json:"parts"`       // Ordered Telegram message IDs in the dedicated Drive channel
	PartSizes  []int64 `json:"part_sizes"`  // Byte length of each part message
	Encrypted  bool    `json:"encrypted,omitempty"`
	HeaderB64  string  `json:"header_b64,omitempty"`
	CreatedAt  string  `json:"created_at,omitempty"`
}

// driveCommit is an immutable version node pointing at a blob hash.
type driveCommit struct {
	Parent       string `json:"parent,omitempty"`
	Blob         string `json:"blob"`
	Note         string `json:"note,omitempty"`
	CreatedAt    string `json:"created_at"`
	AuthorDevice string `json:"author_device,omitempty"`
}

// driveFileEntry tracks named branch pointers for a logical path. `main` is never overwritten in place on upload/edit.
type driveFileEntry struct {
	Mime      string            `json:"mime,omitempty"`
	Head      string            `json:"head"`
	Branches  map[string]string `json:"branches"`
	Trashed   bool              `json:"trashed,omitempty"`
	TrashedAt string            `json:"trashed_at,omitempty"`
	UpdatedAt string            `json:"updated_at"`
}

// driveIndex is the complete Git-style metadata graph persisted locally and pinned to the Drive channel.
type driveIndex struct {
	Version   int                        `json:"version"`
	Rev       uint64                     `json:"rev"`
	UpdatedAt string                     `json:"updated_at"`
	Crypto    *driveCryptoParams         `json:"crypto,omitempty"`
	Blobs     map[string]driveBlob       `json:"blobs"`
	Commits   map[string]driveCommit     `json:"commits"`
	Files     map[string]driveFileEntry  `json:"files"`
	Folders   []string                   `json:"folders"`
}

func newEmptyDriveIndex() driveIndex {
	return driveIndex{
		Version:   1,
		Rev:       0,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Blobs:     make(map[string]driveBlob),
		Commits:   make(map[string]driveCommit),
		Files:     make(map[string]driveFileEntry),
		Folders:   []string{"/"},
	}
}

func normalizeDrivePath(raw string) string {
	p := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = path.Clean(p)
	if p == "." {
		return "/"
	}
	return p
}

func ensureDriveMaps(idx *driveIndex) {
	if idx.Version == 0 {
		idx.Version = 1
	}
	if idx.Blobs == nil {
		idx.Blobs = make(map[string]driveBlob)
	}
	if idx.Commits == nil {
		idx.Commits = make(map[string]driveCommit)
	}
	if idx.Files == nil {
		idx.Files = make(map[string]driveFileEntry)
	}
	if len(idx.Folders) == 0 {
		idx.Folders = []string{"/"}
	}
}

func cloneDriveIndex(src driveIndex) driveIndex {
	raw, _ := json.Marshal(src)
	var cp driveIndex
	_ = json.Unmarshal(raw, &cp)
	ensureDriveMaps(&cp)
	return cp
}

// encodeDrivePinnedIndex compresses the Drive index with gzip+base64 under AURORA_DRV_GZ:v1:
// (completely separate from Personal Mode's AURORA_IDX_GZ:v1: prefix).
func encodeDrivePinnedIndex(indexJSON []byte) (string, bool, error) {
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", false, err
	}
	if _, err := gz.Write(indexJSON); err != nil {
		return "", false, err
	}
	if err := gz.Close(); err != nil {
		return "", false, err
	}
	encoded := drivePinnedTextPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes())
	if len(encoded) <= maxDrivePinnedTextLen {
		return encoded, false, nil
	}
	return "", true, nil
}

func decodeDrivePinnedIndexText(text string) ([]byte, error) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, drivePinnedTextPrefix) {
		return nil, errors.New("not an aurora drive pinned index message")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, drivePinnedTextPrefix))
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	return io.ReadAll(io.LimitReader(gz, 16*1024*1024))
}

// mergeDriveIndexes performs a lossless union-merge between two divergent indexes (e.g., two PCs).
// Divergent branch pointers are preserved under "<branch>-remote-<remoteRev>" instead of clobbering commits.
func mergeDriveIndexes(local, remote driveIndex) (driveIndex, bool) {
	out := cloneDriveIndex(local)
	ensureDriveMaps(&remote)
	changed := false

	for k, rb := range remote.Blobs {
		if _, ok := out.Blobs[k]; !ok {
			out.Blobs[k] = rb
			changed = true
		}
	}
	for k, rc := range remote.Commits {
		if _, ok := out.Commits[k]; !ok {
			out.Commits[k] = rc
			changed = true
		}
	}

	folderSet := make(map[string]bool, len(out.Folders)+len(remote.Folders))
	for _, f := range out.Folders {
		folderSet[normalizeDrivePath(f)] = true
	}
	for _, f := range remote.Folders {
		nf := normalizeDrivePath(f)
		if !folderSet[nf] {
			folderSet[nf] = true
			out.Folders = append(out.Folders, nf)
			changed = true
		}
	}
	sort.Strings(out.Folders)

	for fPath, rf := range remote.Files {
		nf := normalizeDrivePath(fPath)
		lf, exists := out.Files[nf]
		if !exists {
			if rf.Branches == nil {
				rf.Branches = make(map[string]string)
			}
			out.Files[nf] = rf
			changed = true
			continue
		}
		if lf.Branches == nil {
			lf.Branches = make(map[string]string)
		}
		for br, rCommit := range rf.Branches {
			lCommit, ok := lf.Branches[br]
			if !ok {
				lf.Branches[br] = rCommit
				changed = true
			} else if lCommit != rCommit {
				conflictBr := fmt.Sprintf("%s-remote-%d", br, remote.Rev)
				if existingConflict, cOk := lf.Branches[conflictBr]; !cOk || existingConflict != rCommit {
					lf.Branches[conflictBr] = rCommit
					changed = true
				}
			}
		}
		if rf.UpdatedAt > lf.UpdatedAt {
			lf.Trashed = rf.Trashed
			lf.TrashedAt = rf.TrashedAt
			lf.UpdatedAt = rf.UpdatedAt
			if rf.Mime != "" {
				lf.Mime = rf.Mime
			}
			changed = true
		}
		out.Files[nf] = lf
	}

	if out.Crypto == nil && remote.Crypto != nil {
		cp := *remote.Crypto
		out.Crypto = &cp
		changed = true
	}
	if remote.Rev > out.Rev {
		out.Rev = remote.Rev
	}
	if changed {
		out.Rev++
		out.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	return out, changed
}

type driveIndexStore struct {
	mu      sync.RWMutex
	path    string
	dirty   bool
	idx     driveIndex
}

func newDriveIndexStore(indexPath string) *driveIndexStore {
	s := &driveIndexStore{
		path: indexPath,
		idx:  newEmptyDriveIndex(),
	}
	if indexPath != "" {
		if raw, err := os.ReadFile(indexPath); err == nil && len(raw) > 0 {
			var loaded driveIndex
			if json.Unmarshal(raw, &loaded) == nil {
				ensureDriveMaps(&loaded)
				s.idx = loaded
			}
		}
	}
	return s
}

func (s *driveIndexStore) snapshot() driveIndex {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneDriveIndex(s.idx)
}

func (s *driveIndexStore) isDirty() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dirty
}

func (s *driveIndexStore) markSynced() {
	s.mu.Lock()
	s.dirty = false
	s.mu.Unlock()
}

func (s *driveIndexStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.idx, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *driveIndexStore) ensureFolderLocked(folder string) {
	norm := normalizeDrivePath(folder)
	for cur := norm; ; {
		found := false
		for _, f := range s.idx.Folders {
			if f == cur {
				found = true
				break
			}
		}
		if !found {
			s.idx.Folders = append(s.idx.Folders, cur)
		}
		if cur == "/" {
			break
		}
		cur = path.Dir(cur)
	}
	sort.Strings(s.idx.Folders)
}

func (s *driveIndexStore) mkdir(rawPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	norm := normalizeDrivePath(rawPath)
	s.ensureFolderLocked(norm)
	// Remove any accidental 0-byte placeholder file shadow created by WebClient LOCK/PUT probes.
	if fe, ok := s.idx.Files[norm]; ok && s.isEmptyPlaceholderLocked(fe) {
		delete(s.idx.Files, norm)
	}
	s.idx.Rev++
	s.idx.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.dirty = true
	return s.saveLocked()
}

func (s *driveIndexStore) isEmptyPlaceholderLocked(fe driveFileEntry) bool {
	if len(fe.Branches) == 0 {
		return true
	}
	for _, cid := range fe.Branches {
		c, ok := s.idx.Commits[cid]
		if !ok {
			continue
		}
		if b, okB := s.idx.Blobs[c.Blob]; okB && b.PlainSize > 0 {
			return false
		}
	}
	return true
}

func (s *driveIndexStore) isDir(rawPath string) bool {
	norm := normalizeDrivePath(rawPath)
	if norm == "/" {
		return true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, f := range s.idx.Folders {
		if normalizeDrivePath(f) == norm {
			return true
		}
	}
	pfx := norm + "/"
	for fp, fe := range s.idx.Files {
		if !fe.Trashed && strings.HasPrefix(fp, pfx) {
			return true
		}
	}
	return false
}

// removeFolder removes dirPath (and descendant folder entries) from Folders and soft-trashes
// any files nested under dirPath/. Also cleans up any accidental 0-byte shadow file at dirPath.
func (s *driveIndexStore) removeFolder(rawPath string) error {
	norm := normalizeDrivePath(rawPath)
	if norm == "/" {
		return os.ErrPermission
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pfx := norm + "/"
	nowStr := time.Now().UTC().Format(time.RFC3339)
	changed := false

	keptFolders := make([]string, 0, len(s.idx.Folders))
	for _, f := range s.idx.Folders {
		nf := normalizeDrivePath(f)
		if nf == norm || strings.HasPrefix(nf, pfx) {
			changed = true
			continue
		}
		keptFolders = append(keptFolders, nf)
	}
	if len(keptFolders) == 0 {
		keptFolders = []string{"/"}
	}
	s.idx.Folders = keptFolders

	if fe, ok := s.idx.Files[norm]; ok && s.isEmptyPlaceholderLocked(fe) {
		delete(s.idx.Files, norm)
		changed = true
	}
	for fp, fe := range s.idx.Files {
		if strings.HasPrefix(fp, pfx) && !fe.Trashed {
			fe.Trashed = true
			fe.TrashedAt = nowStr
			fe.UpdatedAt = nowStr
			s.idx.Files[fp] = fe
			changed = true
		}
	}
	if !changed {
		return os.ErrNotExist
	}
	s.idx.Rev++
	s.idx.UpdatedAt = nowStr
	s.dirty = true
	return s.saveLocked()
}

// renamePath renames/moves either a single file or an entire folder tree recursively.
func (s *driveIndexStore) renamePath(oldRaw, newRaw string) error {
	oldNorm := normalizeDrivePath(oldRaw)
	newNorm := normalizeDrivePath(newRaw)
	if oldNorm == "/" || newNorm == "/" {
		return os.ErrInvalid
	}
	if oldNorm == newNorm {
		return nil
	}
	if strings.HasPrefix(newNorm, oldNorm+"/") {
		return os.ErrInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	nowStr := time.Now().UTC().Format(time.RFC3339)

	// 1. Check if oldNorm is a folder (explicit or implicit prefix)
	oldPfx := oldNorm + "/"
	isFolder := false
	for _, f := range s.idx.Folders {
		nf := normalizeDrivePath(f)
		if nf == oldNorm || strings.HasPrefix(nf, oldPfx) {
			isFolder = true
			break
		}
	}
	if !isFolder {
		for fp, fe := range s.idx.Files {
			if !fe.Trashed && strings.HasPrefix(fp, oldPfx) {
				isFolder = true
				break
			}
		}
	}

	// 2. Check if oldNorm is a real non-trashed file (when not matched as a folder)
	oldFile, hasOldFile := s.idx.Files[oldNorm]
	if isFolder && (!hasOldFile || s.isEmptyPlaceholderLocked(oldFile)) {
		if hasOldFile {
			delete(s.idx.Files, oldNorm)
		}
		if nf, ok := s.idx.Files[newNorm]; ok && s.isEmptyPlaceholderLocked(nf) {
			delete(s.idx.Files, newNorm)
		}
		// Move folders
		folderSet := make(map[string]bool, len(s.idx.Folders)+1)
		for _, f := range s.idx.Folders {
			nf := normalizeDrivePath(f)
			if nf == oldNorm {
				folderSet[newNorm] = true
			} else if strings.HasPrefix(nf, oldPfx) {
				folderSet[newNorm+strings.TrimPrefix(nf, oldNorm)] = true
			} else {
				folderSet[nf] = true
			}
		}
		s.idx.Folders = s.idx.Folders[:0]
		for f := range folderSet {
			s.idx.Folders = append(s.idx.Folders, f)
		}
		s.ensureFolderLocked(newNorm)
		// Move nested files
		type kv struct {
			oldKey string
			newKey string
			entry  driveFileEntry
		}
		var moves []kv
		for fp, fe := range s.idx.Files {
			if strings.HasPrefix(fp, oldPfx) {
				moves = append(moves, kv{oldKey: fp, newKey: newNorm + strings.TrimPrefix(fp, oldNorm), entry: fe})
			}
		}
		for _, mv := range moves {
			delete(s.idx.Files, mv.oldKey)
			mv.entry.UpdatedAt = nowStr
			s.idx.Files[mv.newKey] = mv.entry
		}
		s.idx.Rev++
		s.idx.UpdatedAt = nowStr
		s.dirty = true
		return s.saveLocked()
	}

	if !hasOldFile || oldFile.Trashed {
		return os.ErrNotExist
	}
	delete(s.idx.Files, oldNorm)
	oldFile.UpdatedAt = nowStr
	oldFile.Mime = mime.TypeByExtension(strings.ToLower(path.Ext(newNorm)))
	if oldFile.Mime == "" {
		oldFile.Mime = "application/octet-stream"
	}
	s.ensureFolderLocked(path.Dir(newNorm))
	s.idx.Files[newNorm] = oldFile
	s.idx.Rev++
	s.idx.UpdatedAt = nowStr
	s.dirty = true
	return s.saveLocked()
}

func (s *driveIndexStore) setCryptoParams(p driveCryptoParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := p
	s.idx.Crypto = &cp
	s.idx.Rev++
	s.idx.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.dirty = true
	return s.saveLocked()
}

func (s *driveIndexStore) hasBlob(hash string) (driveBlob, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.idx.Blobs[hash]
	return b, ok
}

// recordCommit stores blob (if new) and creates an immutable commit on branch.
// When uploading to an existing file without an explicit branch name, creates a draft branch
// (never overwriting `main` silently).
func (s *driveIndexStore) recordCommit(rawPath, branch, note, authorDevice, blobHash string, blob driveBlob) (commitID, effectiveBranch string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	normPath := normalizeDrivePath(rawPath)
	if normPath == "/" {
		return "", "", errors.New("file path cannot be root '/'")
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	s.ensureFolderLocked(path.Dir(normPath))

	if _, exists := s.idx.Blobs[blobHash]; !exists {
		if blob.CreatedAt == "" {
			blob.CreatedAt = nowStr
		}
		s.idx.Blobs[blobHash] = blob
	}

	entry, exists := s.idx.Files[normPath]
	if !exists {
		entry = driveFileEntry{
			Mime:     mime.TypeByExtension(strings.ToLower(path.Ext(normPath))),
			Head:     driveMainBranch,
			Branches: make(map[string]string),
		}
	}
	if entry.Branches == nil {
		entry.Branches = make(map[string]string)
	}

	br := strings.TrimSpace(branch)
	mainIsEmptyPlaceholder := false
	if mainCID, hasMain := entry.Branches[driveMainBranch]; hasMain {
		if mc, okC := s.idx.Commits[mainCID]; okC {
			if mb, okB := s.idx.Blobs[mc.Blob]; okB && mb.PlainSize == 0 && blob.PlainSize > 0 {
				mainIsEmptyPlaceholder = true
			}
		}
	}
	if br == "" || br == driveMainBranch || strings.HasPrefix(br, "explorer-") {
		if _, hasMain := entry.Branches[driveMainBranch]; !hasMain || mainIsEmptyPlaceholder {
			// Brand-new files (or upgrades over accidental 0-byte placeholders) go directly to main.
			br = driveMainBranch
		} else if br == "" || br == driveMainBranch {
			// Existing real file on main stays immutable: edits create a draft branch for review.
			br = "draft-" + now.Format("20060102-150405")
		}
	}

	// Ensure branch name uniqueness if two edits land within the same second
	baseBr := br
	for suffix := 2; ; suffix++ {
		if _, taken := entry.Branches[br]; !taken || baseBr == driveMainBranch {
			break
		}
		br = fmt.Sprintf("%s-%d", baseBr, suffix)
	}

	parent := entry.Branches[driveMainBranch]
	if prevOnBr, ok := entry.Branches[br]; ok {
		parent = prevOnBr
	}
	commitID = fmt.Sprintf("c_%s", randomHexShort(6))
	s.idx.Commits[commitID] = driveCommit{
		Parent:       parent,
		Blob:         blobHash,
		Note:         strings.TrimSpace(note),
		CreatedAt:    nowStr,
		AuthorDevice: authorDevice,
	}

	entry.Branches[br] = commitID
	if entry.Head == "" {
		entry.Head = driveMainBranch
	}
	entry.Trashed = false
	entry.TrashedAt = ""
	entry.UpdatedAt = nowStr
	if entry.Mime == "" {
		entry.Mime = "application/octet-stream"
	}
	s.idx.Files[normPath] = entry
	s.idx.Rev++
	s.idx.UpdatedAt = nowStr
	s.dirty = true
	if err := s.saveLocked(); err != nil {
		return "", "", err
	}
	return commitID, br, nil
}

// mergeBranchToMain performs an instant 0-byte pointer swap of branch -> main.
func (s *driveIndexStore) mergeBranchToMain(rawPath, branch string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	normPath := normalizeDrivePath(rawPath)
	br := strings.TrimSpace(branch)
	if br == "" || br == driveMainBranch {
		return "", errors.New("specify a non-main branch to merge")
	}
	entry, ok := s.idx.Files[normPath]
	if !ok {
		return "", errors.New("file not found")
	}
	cid, ok := entry.Branches[br]
	if !ok || cid == "" {
		return "", fmt.Errorf("branch %q not found on %s", br, normPath)
	}
	entry.Branches[driveMainBranch] = cid
	entry.Head = driveMainBranch
	delete(entry.Branches, br)
	entry.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.idx.Files[normPath] = entry
	s.idx.Rev++
	s.idx.UpdatedAt = entry.UpdatedAt
	s.dirty = true
	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return cid, nil
}

func (s *driveIndexStore) dropBranch(rawPath, branch string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	normPath := normalizeDrivePath(rawPath)
	br := strings.TrimSpace(branch)
	if br == "" || br == driveMainBranch {
		return errors.New("cannot drop main branch — delete/trash the file instead")
	}
	entry, ok := s.idx.Files[normPath]
	if !ok {
		return errors.New("file not found")
	}
	if _, ok := entry.Branches[br]; !ok {
		return fmt.Errorf("branch %q not found", br)
	}
	delete(entry.Branches, br)
	entry.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.idx.Files[normPath] = entry
	s.idx.Rev++
	s.idx.UpdatedAt = entry.UpdatedAt
	s.dirty = true
	return s.saveLocked()
}

func (s *driveIndexStore) setTrashed(rawPath string, trashed bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	normPath := normalizeDrivePath(rawPath)
	entry, ok := s.idx.Files[normPath]
	if !ok {
		return errors.New("file not found")
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	entry.Trashed = trashed
	if trashed {
		entry.TrashedAt = nowStr
	} else {
		entry.TrashedAt = ""
	}
	entry.UpdatedAt = nowStr
	s.idx.Files[normPath] = entry
	s.idx.Rev++
	s.idx.UpdatedAt = nowStr
	s.dirty = true
	return s.saveLocked()
}

// collectUnreferencedBlobs optionally empties Trash, then deletes unreachable commits/blobs
// and returns the Telegram message IDs safe to remove in batches of <= 100.
// When keepHistory is false (explicit GC), only commits directly pointed to by live branches are kept.
func (s *driveIndexStore) collectUnreferencedBlobs(emptyTrash, keepHistory bool) (removedBlobs int, tgMsgIDs []int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if emptyTrash {
		for p, fe := range s.idx.Files {
			if fe.Trashed {
				delete(s.idx.Files, p)
			}
		}
	}

	liveCommits := make(map[string]bool)
	for _, fe := range s.idx.Files {
		for _, cid := range fe.Branches {
			if !keepHistory {
				if cid != "" {
					liveCommits[cid] = true
				}
				continue
			}
			cur := cid
			for cur != "" && !liveCommits[cur] {
				liveCommits[cur] = true
				c, ok := s.idx.Commits[cur]
				if !ok {
					break
				}
				cur = c.Parent
			}
		}
	}

	liveBlobs := make(map[string]bool)
	for cid, c := range s.idx.Commits {
		if !liveCommits[cid] {
			delete(s.idx.Commits, cid)
			continue
		}
		liveBlobs[c.Blob] = true
	}

	msgSet := make(map[int]bool)
	for bh, b := range s.idx.Blobs {
		if liveBlobs[bh] {
			continue
		}
		for _, mid := range b.Parts {
			if mid > 0 {
				msgSet[mid] = true
			}
		}
		delete(s.idx.Blobs, bh)
		removedBlobs++
	}
	for mid := range msgSet {
		tgMsgIDs = append(tgMsgIDs, mid)
	}
	sort.Ints(tgMsgIDs)

	if removedBlobs > 0 || emptyTrash {
		s.idx.Rev++
		s.idx.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		s.dirty = true
		if err := s.saveLocked(); err != nil {
			return 0, nil, err
		}
	}
	return removedBlobs, tgMsgIDs, nil
}

func (s *driveIndexStore) lookupCommit(commitID string) (commit driveCommit, blob driveBlob, filePath, branch string, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, exists := s.idx.Commits[commitID]
	if !exists {
		return driveCommit{}, driveBlob{}, "", "", false
	}
	b, bOk := s.idx.Blobs[c.Blob]
	if !bOk {
		return driveCommit{}, driveBlob{}, "", "", false
	}
	for p, fe := range s.idx.Files {
		for br, cid := range fe.Branches {
			if cid == commitID {
				return c, b, p, br, true
			}
		}
	}
	return c, b, "", "", true
}

func (s *driveIndexStore) pendingDraftCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, fe := range s.idx.Files {
		if fe.Trashed {
			continue
		}
		for br := range fe.Branches {
			if br != driveMainBranch {
				n++
			}
		}
	}
	return n
}

func (s *driveIndexStore) draftsSnapshot() []map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]map[string]any, 0, 16)
	for fp, fe := range s.idx.Files {
		if fe.Trashed {
			continue
		}
		mainCID := fe.Branches[driveMainBranch]
		hasMain := mainCID != ""
		var mainSize int64
		if hasMain {
			if mc, ok := s.idx.Commits[mainCID]; ok {
				if mb, okB := s.idx.Blobs[mc.Blob]; okB {
					mainSize = mb.PlainSize
				}
			}
		}
		for br, cid := range fe.Branches {
			if br == driveMainBranch {
				continue
			}
			c := s.idx.Commits[cid]
			b := s.idx.Blobs[c.Blob]
			out = append(out, map[string]any{
				"path":       fp,
				"name":       path.Base(fp),
				"branch":     br,
				"commit_id":  cid,
				"has_main":   hasMain,
				"plain_size": b.PlainSize,
				"main_size":  mainSize,
				"encrypted":  b.Encrypted,
				"note":       c.Note,
				"created_at": c.CreatedAt,
				"updated_at": fe.UpdatedAt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ci, _ := out[i]["created_at"].(string)
		cj, _ := out[j]["created_at"].(string)
		if ci != cj {
			return ci > cj
		}
		pi, _ := out[i]["path"].(string)
		pj, _ := out[j]["path"].(string)
		return pi < pj
	})
	return out
}

// mergeAllDrafts promotes the newest non-main draft branch of every file directly to main (0-byte swap).
func (s *driveIndexStore) mergeAllDrafts() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	merged := 0
	nowStr := time.Now().UTC().Format(time.RFC3339)
	for fp, fe := range s.idx.Files {
		if fe.Trashed {
			continue
		}
		bestBr := ""
		bestCID := ""
		bestTime := ""
		var dropList []string
		for br, cid := range fe.Branches {
			if br == driveMainBranch {
				continue
			}
			dropList = append(dropList, br)
			ct := s.idx.Commits[cid].CreatedAt
			if bestBr == "" || ct > bestTime || (ct == bestTime && br > bestBr) {
				bestBr = br
				bestCID = cid
				bestTime = ct
			}
		}
		if bestBr == "" || bestCID == "" {
			continue
		}
		fe.Branches[driveMainBranch] = bestCID
		fe.Head = driveMainBranch
		for _, br := range dropList {
			delete(fe.Branches, br)
		}
		fe.UpdatedAt = nowStr
		s.idx.Files[fp] = fe
		merged++
	}
	if merged > 0 {
		s.idx.Rev++
		s.idx.UpdatedAt = nowStr
		s.dirty = true
		if err := s.saveLocked(); err != nil {
			return 0, err
		}
	}
	return merged, nil
}

func (s *driveIndexStore) mergeRemote(remote driveIndex) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	merged, changed := mergeDriveIndexes(s.idx, remote)
	if !changed {
		return false, nil
	}
	s.idx = merged
	s.dirty = true
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *driveIndexStore) treeSnapshot(dirPath string, includeTrashed bool) (folders []string, files []map[string]any) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	normDir := normalizeDrivePath(dirPath)
	prefix := normDir
	if prefix != "/" {
		prefix += "/"
	}

	childFolderSet := make(map[string]bool)
	for _, f := range s.idx.Folders {
		nf := normalizeDrivePath(f)
		if nf == normDir || !strings.HasPrefix(nf, prefix) {
			continue
		}
		rest := strings.TrimPrefix(nf, prefix)
		name := strings.SplitN(rest, "/", 2)[0]
		if name != "" {
			childFolderSet[prefix+name] = true
		}
	}

	files = make([]map[string]any, 0, 16)
	for fp, fe := range s.idx.Files {
		if fe.Trashed && !includeTrashed {
			continue
		}
		if includeTrashed && !fe.Trashed && dirPath == "__trash__" {
			continue
		}
		if dirPath != "__trash__" {
			parent := path.Dir(fp)
			if parent != normDir {
				if strings.HasPrefix(fp, prefix) {
					rest := strings.TrimPrefix(fp, prefix)
					if idx := strings.IndexByte(rest, '/'); idx > 0 {
						childFolderSet[prefix+rest[:idx]] = true
					}
				}
				continue
			}
		}

		mainCID := fe.Branches[driveMainBranch]
		var plainSize int64
		var encrypted bool
		if mainCID != "" {
			if c, ok := s.idx.Commits[mainCID]; ok {
				if b, bOk := s.idx.Blobs[c.Blob]; bOk {
					plainSize = b.PlainSize
					encrypted = b.Encrypted
				}
			}
		}

		branchList := make([]map[string]any, 0, len(fe.Branches))
		draftCount := 0
		for br, cid := range fe.Branches {
			if br != driveMainBranch {
				draftCount++
			}
			c := s.idx.Commits[cid]
			b := s.idx.Blobs[c.Blob]
			branchList = append(branchList, map[string]any{
				"name":          br,
				"commit_id":     cid,
				"parent":        c.Parent,
				"blob":          c.Blob,
				"note":          c.Note,
				"created_at":    c.CreatedAt,
				"author_device": c.AuthorDevice,
				"plain_size":    b.PlainSize,
				"encrypted":     b.Encrypted,
			})
		}
		sort.SliceStable(branchList, func(i, j int) bool {
			ni := branchList[i]["name"].(string)
			nj := branchList[j]["name"].(string)
			if ni == driveMainBranch {
				return true
			}
			if nj == driveMainBranch {
				return false
			}
			return ni < nj
		})
		files = append(files, map[string]any{
			"path":           fp,
			"name":           path.Base(fp),
			"mime":           fe.Mime,
			"head":           fe.Head,
			"main_commit_id": mainCID,
			"plain_size":     plainSize,
			"encrypted":      encrypted,
			"draft_count":    draftCount,
			"branches":       branchList,
			"trashed":        fe.Trashed,
			"trashed_at":     fe.TrashedAt,
			"updated_at":     fe.UpdatedAt,
		})
	}
	sort.SliceStable(files, func(i, j int) bool {
		return files[i]["name"].(string) < files[j]["name"].(string)
	})
	folders = make([]string, 0, len(childFolderSet))
	for f := range childFolderSet {
		folders = append(folders, f)
	}
	sort.Strings(folders)
	return folders, files
}
