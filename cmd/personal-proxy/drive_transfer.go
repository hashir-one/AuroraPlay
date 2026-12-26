package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"

	tginternal "tg-dirl/internal/tg"
)

const (
	driveMaxSinglePartBytes int64 = 1900 * 1024 * 1024 // Stay comfortably below Telegram's 2 GB bot message limit
	driveStripePartBytes    int64 = 64 * 1024 * 1024   // 64 MiB parts for parallel multi-bot upload striping
)

// drivePartPlan describes one byte slice of a file uploaded as a Telegram message.
type drivePartPlan struct {
	Index  int
	Offset int64
	Size   int64
}

// drivePartSpan describes a slice inside one Telegram part satisfying a virtual byte range read.
type drivePartSpan struct {
	PartIndex int
	Start     int64
	End       int64 // inclusive within that part
}

// driveTransferInfo tracks live upload/download progress and FLOOD_WAIT backoff.
type driveTransferInfo struct {
	ID            string  `json:"id"`
	Kind          string  `json:"kind"` // "upload" | "download" | "gc"
	Path          string  `json:"path"`
	Branch        string  `json:"branch,omitempty"`
	DoneBytes     int64   `json:"done_bytes"`
	TotalBytes    int64   `json:"total_bytes"`
	Progress      float64 `json:"progress"`
	SpeedBps      int64   `json:"speed_bps"`
	EtaSec        int     `json:"eta_sec,omitempty"`
	PartsDone     int     `json:"parts_done,omitempty"`
	PartsTotal    int     `json:"parts_total,omitempty"`
	State         string  `json:"state"` // "queued" | "running" | "cooldown" | "completed" | "failed" | "deduped"
	RetryAfterSec int     `json:"retry_after_sec,omitempty"`
	Error         string  `json:"error,omitempty"`
	UpdatedAt     int64   `json:"updated_at"`
}

// computeDeviceSlotOffset deterministically hashes deviceID into [0, botCount)
// so multiple paired devices start on distinct bots without any central lock server.
func computeDeviceSlotOffset(deviceID string, botCount int) int {
	if botCount <= 1 || deviceID == "" {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(deviceID))
	return int(h.Sum64() % uint64(botCount))
}

// rotateTokensForDevice rotates bot token ordering by computeDeviceSlotOffset(deviceID, len(tokens)).
func rotateTokensForDevice(tokens []string, deviceID string) []string {
	if len(tokens) <= 1 {
		return append([]string(nil), tokens...)
	}
	off := computeDeviceSlotOffset(deviceID, len(tokens))
	if off == 0 {
		return append([]string(nil), tokens...)
	}
	out := make([]string, len(tokens))
	for i := range tokens {
		out[i] = tokens[(i+off)%len(tokens)]
	}
	return out
}

// planDrivePartsWithMode splits totalSize into Telegram-safe part messages (<= 1900 MiB).
// When splitForSpeed is false (default), files up to 1900 MiB upload as 1 single unsplit message
// so they stay cleanly playable/downloadable in Telegram. When true, files > 64 MiB split evenly
// across min(botCount, 4) bots for parallel multi-bot upload speed.
func planDrivePartsWithMode(totalSize int64, botCount int, splitForSpeed bool) []drivePartPlan {
	if totalSize <= 0 {
		return nil
	}
	partSize := driveMaxSinglePartBytes
	if splitForSpeed && botCount >= 2 && totalSize > driveStripePartBytes {
		workers := botCount
		if workers > 4 {
			workers = 4
		}
		balanced := (totalSize + int64(workers) - 1) / int64(workers)
		if balanced < driveMaxSinglePartBytes {
			partSize = balanced
		}
	}
	var out []drivePartPlan
	idx := 0
	for off := int64(0); off < totalSize; off += partSize {
		sz := totalSize - off
		if sz > partSize {
			sz = partSize
		}
		out = append(out, drivePartPlan{Index: idx, Offset: off, Size: sz})
		idx++
	}
	return out
}

func planDriveParts(totalSize int64, botCount int) []drivePartPlan {
	return planDrivePartsWithMode(totalSize, botCount, true)
}

// sliceVirtualParts translates an inclusive virtual byte range [start, end]
// into ordered spans inside each underlying Telegram part message.
func sliceVirtualParts(partSizes []int64, start, end int64) ([]drivePartSpan, error) {
	if start < 0 || end < start {
		return nil, errors.New("invalid virtual byte range")
	}
	var cursor int64
	var spans []drivePartSpan
	for i, sz := range partSizes {
		if sz <= 0 {
			continue
		}
		partStart := cursor
		partEnd := cursor + sz - 1
		cursor += sz
		if end < partStart || start > partEnd {
			continue
		}
		s := start - partStart
		if s < 0 {
			s = 0
		}
		e := end - partStart
		if e >= sz {
			e = sz - 1
		}
		spans = append(spans, drivePartSpan{PartIndex: i, Start: s, End: e})
	}
	if len(spans) == 0 {
		return nil, errors.New("byte range exceeds stored blob size")
	}
	return spans, nil
}

func computeFileSHA256(filePath string) (string, int64, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), n, nil
}

type uploadProgressTracker struct {
	done  *atomic.Int64
	onPct func(done int64)
}

func (u *uploadProgressTracker) Chunk(_ context.Context, state uploader.ProgressState) error {
	// uploader reports cumulative bytes uploaded across chunks for one part.
	if u.onPct != nil {
		u.onPct(state.Uploaded)
	}
	return nil
}

type driveTransferManager struct {
	log *zap.Logger

	mu        sync.Mutex
	transfers map[string]*driveTransferInfo
	order     []string
}

func newDriveTransferManager(log *zap.Logger) *driveTransferManager {
	if log == nil {
		log = zap.NewNop()
	}
	return &driveTransferManager{
		log:       log.Named("drive-xfer"),
		transfers: make(map[string]*driveTransferInfo),
	}
}

func (m *driveTransferManager) upsert(id string, fn func(info *driveTransferInfo)) {
	m.mu.Lock()
	info, ok := m.transfers[id]
	if !ok {
		info = &driveTransferInfo{ID: id}
		m.transfers[id] = info
		m.order = append(m.order, id)
		// Keep last 40 transfer records
		for len(m.order) > 40 {
			old := m.order[0]
			m.order = m.order[1:]
			delete(m.transfers, old)
		}
	}
	fn(info)
	info.UpdatedAt = time.Now().Unix()
	m.mu.Unlock()
}

func (m *driveTransferManager) list() []driveTransferInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]driveTransferInfo, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if info, ok := m.transfers[m.order[i]]; ok {
			out = append(out, *info)
		}
	}
	return out
}

func (m *driveTransferManager) clearFinished() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := make([]string, 0, len(m.order))
	removed := 0
	for _, id := range m.order {
		info, ok := m.transfers[id]
		if !ok {
			continue
		}
		if info.State == "completed" || info.State == "deduped" || info.State == "failed" {
			delete(m.transfers, id)
			removed++
			continue
		}
		kept = append(kept, id)
	}
	m.order = kept
	return removed
}

func calcTransferProgress(done, total int64) float64 {
	if total <= 0 {
		return 0
	}
	p := float64(done) / float64(total)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

func calcTransferETA(done, total, bps int64) int {
	if bps <= 0 || done >= total {
		return 0
	}
	rem := float64(total-done) / float64(bps)
	if rem < 1 {
		return 1
	}
	return int(rem + 0.5)
}

func (d *driveService) startUploadAsync(localPath, remotePath, branch, note string, encrypt bool) (string, error) {
	d.mu.RLock()
	pool := d.pool
	index := d.index
	masterKeyLen := len(d.masterKey)
	d.mu.RUnlock()
	if pool == nil || !pool.Ready() || index == nil {
		return "", errors.New("AuroraDrive is not configured or bots are still connecting")
	}
	if encrypt && masterKeyLen != driveKeyLen {
		return "", errDriveLocked
	}
	info, err := os.Stat(localPath)
	if err != nil || info.IsDir() {
		return "", errors.New("source file not found or is a directory")
	}
	normPath := normalizeDrivePath(remotePath)
	if normPath == "/" {
		normPath = "/" + filepath.Base(localPath)
	}
	xferID := "up_" + randomHexShort(4)
	d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
		ti.Kind = "upload"
		ti.Path = normPath
		ti.Branch = branch
		ti.TotalBytes = info.Size()
		ti.DoneBytes = 0
		ti.Progress = 0
		ti.State = "running"
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if _, uErr := d.uploadLocalFileWithID(ctx, xferID, localPath, normPath, branch, note, encrypt); uErr != nil {
			d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
				ti.State = "failed"
				ti.Error = uErr.Error()
				ti.EtaSec = 0
			})
			d.notify("AuroraDrive — Upload Failed", filepath.Base(normPath)+": "+uErr.Error())
		}
	}()
	return xferID, nil
}

func (d *driveService) uploadLocalFile(ctx context.Context, localPath, remotePath, branch, note string, encrypt bool) (map[string]any, error) {
	return d.uploadLocalFileWithID(ctx, "", localPath, remotePath, branch, note, encrypt)
}

func (d *driveService) uploadLocalFileWithID(ctx context.Context, presetXferID, localPath, remotePath, branch, note string, encrypt bool) (map[string]any, error) {
	d.mu.RLock()
	pool := d.pool
	index := d.index
	deviceID := d.deviceID
	masterKey := append([]byte(nil), d.masterKey...)
	d.mu.RUnlock()

	if pool == nil || !pool.Ready() || index == nil {
		return nil, errors.New("AuroraDrive is not configured or bots are still connecting")
	}
	if encrypt && len(masterKey) != driveKeyLen {
		return nil, errDriveLocked
	}
	info, err := os.Stat(localPath)
	if err != nil || info.IsDir() {
		return nil, errors.New("source file not found or is a directory")
	}

	plainHash, plainSize, err := computeFileSHA256(localPath)
	if err != nil {
		return nil, err
	}
	normPath := normalizeDrivePath(remotePath)
	if normPath == "/" {
		normPath = "/" + filepath.Base(localPath)
	}

	xferID := presetXferID
	if xferID == "" {
		xferID = "up_" + randomHexShort(4)
	}
	d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
		ti.Kind = "upload"
		ti.Path = normPath
		ti.Branch = branch
		ti.TotalBytes = plainSize
		ti.State = "running"
	})

	// Dedup fast-path: identical plaintext SHA-256 reuses existing blob with 0 bytes uploaded.
	if existing, ok := index.hasBlob(plainHash); ok && existing.Encrypted == encrypt {
		cid, effBr, cErr := index.recordCommit(normPath, branch, note, deviceID, plainHash, existing)
		if cErr != nil {
			d.xfers.upsert(xferID, func(ti *driveTransferInfo) { ti.State = "failed"; ti.Error = cErr.Error(); ti.EtaSec = 0 })
			return nil, cErr
		}
		d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
			ti.DoneBytes = plainSize
			ti.Progress = 1.0
			ti.EtaSec = 0
			ti.State = "deduped"
			ti.Branch = effBr
		})
		go d.pushPinnedIndexAsync()
		return map[string]any{
			"ok":          true,
			"deduped":     true,
			"commit_id":   cid,
			"branch":      effBr,
			"path":        normPath,
			"blob_hash":   plainHash,
			"plain_size":  plainSize,
			"transfer_id": xferID,
		}, nil
	}

	// Prepare upload source (optionally encrypt into temp staging file for exact part sizing & parallel bot striping).
	uploadPath := localPath
	storedSize := plainSize
	var headerB64 string
	var tempEncPath string
	if encrypt && plainSize > 0 {
		h, hErr := newDriveBlobHeader(plainSize)
		if hErr != nil {
			return nil, hErr
		}
		headerB64 = encodeDriveBlobHeader(h)
		encDir := filepath.Join(d.dataDir, "staging")
		_ = os.MkdirAll(encDir, 0o700)
		tempEncPath = filepath.Join(encDir, xferID+".enc")
		srcF, sErr := os.Open(localPath)
		if sErr != nil {
			return nil, sErr
		}
		dstF, dErr := os.OpenFile(tempEncPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if dErr != nil {
			srcF.Close()
			return nil, dErr
		}
		nEnc, eErr := encryptDriveReader(masterKey, h, srcF, dstF)
		srcF.Close()
		dstF.Close()
		if eErr != nil {
			_ = os.Remove(tempEncPath)
			return nil, eErr
		}
		uploadPath = tempEncPath
		storedSize = nEnc
		defer func() { _ = os.Remove(tempEncPath) }()
	}

	snaps := pool.Snapshots()
	botCount := len(snaps)
	if botCount == 0 {
		botCount = 1
	}
	d.mu.RLock()
	splitSpeed := d.splitForSpeed
	d.mu.RUnlock()
	plans := planDrivePartsWithMode(storedSize, botCount, splitSpeed)
	if len(plans) == 0 {
		// Empty 0-byte file: commit metadata only (0 Telegram messages)
		blob := driveBlob{Size: 0, PlainSize: 0, Parts: nil, PartSizes: nil, Encrypted: encrypt, HeaderB64: headerB64}
		cid, effBr, cErr := index.recordCommit(normPath, branch, note, deviceID, plainHash, blob)
		if cErr != nil {
			return nil, cErr
		}
		d.xfers.upsert(xferID, func(ti *driveTransferInfo) { ti.State = "completed"; ti.Progress = 1.0; ti.EtaSec = 0; ti.Branch = effBr })
		go d.pushPinnedIndexAsync()
		return map[string]any{
			"ok":          true,
			"deduped":     false,
			"commit_id":   cid,
			"branch":      effBr,
			"path":        normPath,
			"blob_hash":   plainHash,
			"plain_size":  0,
			"transfer_id": xferID,
		}, nil
	}

	partMsgIDs := make([]int, len(plans))
	partSizes := make([]int64, len(plans))
	partDone := make([]atomic.Int64, len(plans))
	var completedParts atomic.Int32
	var lastUpdateNano atomic.Int64
	startTime := time.Now()
	d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
		ti.TotalBytes = storedSize
		ti.PartsTotal = len(plans)
		ti.PartsDone = 0
		ti.Progress = 0
	})

	// Acquire up to 4 distinct healthy workers for parallel part striping.
	maxConc := botCount
	if maxConc > 4 {
		maxConc = 4
	}
	if maxConc > len(plans) {
		maxConc = len(plans)
	}
	if maxConc < 1 {
		maxConc = 1
	}
	workers, wErr := pool.AcquireDistinctWorkers(nil, maxConc)
	if wErr != nil || len(workers) == 0 {
		return nil, errors.New("no healthy Drive bot available")
	}

	jobs := make(chan drivePartPlan, len(plans))
	for _, p := range plans {
		jobs <- p
	}
	close(jobs)

	var firstErr error
	var errOnce sync.Once
	uCtx, uCancel := context.WithCancel(ctx)
	defer uCancel()

	var wg sync.WaitGroup
	for wi, wkr := range workers {
		wg.Add(1)
		go func(slot int, w *tginternal.Worker) {
			defer wg.Done()
			release := w.AcquireStream()
			defer release()
			ch, ok := w.LogChannel()
			if !ok {
				errOnce.Do(func() { firstErr = errors.New("drive channel not resolved on bot"); uCancel() })
				return
			}
			peer := &tg.InputPeerChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}
			for part := range jobs {
				if uCtx.Err() != nil {
					return
				}
				msgID, uErr := d.uploadSinglePart(uCtx, w, peer, uploadPath, filepath.Base(normPath), part, len(plans), storedSize, xferID, partDone, &completedParts, &lastUpdateNano, startTime)
				if uErr != nil {
					errOnce.Do(func() { firstErr = uErr; uCancel() })
					return
				}
				partMsgIDs[part.Index] = msgID
				partSizes[part.Index] = part.Size
				completedParts.Add(1)
			}
		}(wi, wkr)
	}
	wg.Wait()

	if firstErr != nil {
		d.xfers.upsert(xferID, func(ti *driveTransferInfo) { ti.State = "failed"; ti.Error = firstErr.Error() })
		return nil, firstErr
	}

	blob := driveBlob{
		Size:      storedSize,
		PlainSize: plainSize,
		Parts:     partMsgIDs,
		PartSizes: partSizes,
		Encrypted: encrypt,
		HeaderB64: headerB64,
	}
	cid, effBr, cErr := index.recordCommit(normPath, branch, note, deviceID, plainHash, blob)
	if cErr != nil {
		d.xfers.upsert(xferID, func(ti *driveTransferInfo) { ti.State = "failed"; ti.Error = cErr.Error() })
		return nil, cErr
	}
	d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
		ti.DoneBytes = storedSize
		ti.Progress = 1.0
		ti.EtaSec = 0
		ti.PartsDone = len(plans)
		ti.PartsTotal = len(plans)
		ti.State = "completed"
		ti.Branch = effBr
	})
	go d.pushPinnedIndexAsync()
	return map[string]any{
		"ok":          true,
		"deduped":     false,
		"commit_id":   cid,
		"branch":      effBr,
		"path":        normPath,
		"blob_hash":   plainHash,
		"plain_size":  plainSize,
		"parts":       len(partMsgIDs),
		"encrypted":   encrypt,
		"transfer_id": xferID,
	}, nil
}

func (d *driveService) uploadSinglePart(ctx context.Context, wkr *tginternal.Worker, peer *tg.InputPeerChannel,
	filePath, baseName string, part drivePartPlan, totalParts int, totalStoredSize int64, xferID string, partDone []atomic.Int64, completedParts *atomic.Int32, lastUpdateNano *atomic.Int64, startTime time.Time) (int, error) {
	partName := baseName
	if totalParts > 1 {
		partName = fmt.Sprintf("%s.part%03d", baseName, part.Index+1)
	}
	for attempt := 0; attempt < 4; attempt++ {
		if err := wkr.WaitFlood(ctx); err != nil {
			return 0, err
		}
		f, err := os.Open(filePath)
		if err != nil {
			return 0, err
		}
		sr := io.NewSectionReader(f, part.Offset, part.Size)
		up := uploader.NewUploader(wkr.API)
		if part.Size > 10*1024*1024 {
			up = up.WithPartSize(uploader.MaximumPartSize).WithThreads(16)
		} else {
			up = up.WithThreads(8)
		}
		up = up.WithProgress(&uploadProgressTracker{
				onPct: func(uploaded int64) {
					partDone[part.Index].Store(uploaded)
					nowNano := time.Now().UnixNano()
					prev := lastUpdateNano.Load()
					if uploaded < part.Size && nowNano-prev < int64(80*time.Millisecond) {
						return
					}
					lastUpdateNano.Store(nowNano)
					var total int64
					for i := range partDone {
						total += partDone[i].Load()
					}
					if total > totalStoredSize {
						total = totalStoredSize
					}
					elapsed := time.Since(startTime).Seconds()
					var bps int64
					if elapsed > 0.1 {
						bps = int64(float64(total) / elapsed)
					}
					pDone := int(completedParts.Load())
					d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
						ti.DoneBytes = total
						ti.TotalBytes = totalStoredSize
						ti.Progress = calcTransferProgress(total, totalStoredSize)
						ti.SpeedBps = bps
						ti.EtaSec = calcTransferETA(total, totalStoredSize, bps)
						ti.PartsDone = pDone
						ti.PartsTotal = totalParts
						ti.State = "running"
						ti.RetryAfterSec = 0
					})
				},
			})
		inFile, uErr := up.Upload(ctx, uploader.NewUpload(partName, sr, part.Size))
		f.Close()
		if uErr != nil {
			if fw, ok := tgerr.AsFloodWait(uErr); ok {
				wkr.NoteFloodWait(fw)
				d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
					ti.State = "cooldown"
					ti.RetryAfterSec = int(fw.Seconds())
				})
				if fw > 2*time.Minute {
					return 0, fmt.Errorf("telegram FLOOD_WAIT %ds during upload", int(fw.Seconds()))
				}
				continue
			}
			if attempt == 3 {
				return 0, uErr
			}
			select {
			case <-time.After(time.Duration(attempt+1) * time.Second):
			case <-ctx.Done():
				return 0, ctx.Err()
			}
			continue
		}

		upd, sErr := wkr.API.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer:     peer,
			RandomID: randomInt64(),
			Message:  "",
			Media: &tg.InputMediaUploadedDocument{
				File:     inFile,
				MimeType: "application/octet-stream",
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: partName},
				},
			},
		})
		if sErr != nil {
			if fw, ok := tgerr.AsFloodWait(sErr); ok {
				wkr.NoteFloodWait(fw)
				d.xfers.upsert(xferID, func(ti *driveTransferInfo) {
					ti.State = "cooldown"
					ti.RetryAfterSec = int(fw.Seconds())
				})
				if fw > 2*time.Minute {
					return 0, fmt.Errorf("telegram FLOOD_WAIT %ds sending part", int(fw.Seconds()))
				}
				continue
			}
			return 0, sErr
		}
		chID := peer.ChannelID
		msgID, _, eErr := tginternal.ExtractForwardedMessage(upd, chID)
		if eErr != nil || msgID <= 0 {
			return 0, fmt.Errorf("failed extracting uploaded part message id: %v", eErr)
		}
		partDone[part.Index].Store(part.Size)
		return msgID, nil
	}
	return 0, errors.New("part upload exceeded retry limit")
}

// readRawBlobRange fetches an inclusive ciphertext/raw byte range across Telegram part messages.
func (d *driveService) readRawBlobRange(ctx context.Context, blob driveBlob, start, end int64) ([]byte, error) {
	d.mu.RLock()
	resolver := d.resolver
	streamer := d.streamer
	d.mu.RUnlock()
	if resolver == nil || streamer == nil {
		return nil, errors.New("AuroraDrive stream pool unavailable")
	}
	spans, err := sliceVirtualParts(blob.PartSizes, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, end-start+1)
	for _, sp := range spans {
		if sp.PartIndex < 0 || sp.PartIndex >= len(blob.Parts) {
			return nil, errors.New("blob part index out of bounds")
		}
		msgID := blob.Parts[sp.PartIndex]
		meta, mErr := resolver.GetInChannel(ctx, 0, msgID)
		if mErr != nil || meta == nil {
			return nil, fmt.Errorf("resolve drive part msg %d: %w", msgID, mErr)
		}
		buf := &memRespWriter{header: make(http.Header)}
		rCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
		_, sErr := streamer.StreamRange(rCtx, buf, meta, sp.Start, sp.End)
		cancel()
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, buf.buf.Bytes()...)
	}
	return out, nil
}

// streamCommitRange writes plaintext bytes [start, end] (inclusive) for commitID onto w,
// using the local SSD LRU cache per 1 MiB block and decrypting ADRV1 frames on the fly.
func (d *driveService) streamCommitRange(ctx context.Context, w io.Writer, blobHash string, blob driveBlob, start, end int64) error {
	if blob.PlainSize == 0 {
		return nil
	}
	d.mu.RLock()
	cache := d.cache
	masterKey := append([]byte(nil), d.masterKey...)
	d.mu.RUnlock()

	if blob.Encrypted {
		if len(masterKey) != driveKeyLen {
			return errDriveLocked
		}
		h, err := decodeDriveBlobHeader(blob.HeaderB64)
		if err != nil {
			return err
		}
		aead, prefix, err := deriveDriveBlobAEAD(masterKey, h)
		if err != nil {
			return err
		}
		ranges, err := plainRangeToCipherFrames(h, start, end)
		if err != nil {
			return err
		}
		for _, fr := range ranges {
			cKey := cache.keyFor(blobHash, fr.FrameIndex, "dec")
			plain, hit := cache.get(cKey)
			if !hit {
				sealed, rErr := d.readRawBlobRange(ctx, blob, fr.CipherStart, fr.CipherEnd)
				if rErr != nil {
					return rErr
				}
				var dErr error
				plain, dErr = decryptDriveFrame(aead, prefix, h.PlainSize, fr.FrameIndex, sealed)
				if dErr != nil {
					return dErr
				}
				cache.put(cKey, plain)
			}
			if _, wErr := w.Write(plain[fr.PlainSkip : fr.PlainSkip+fr.PlainTake]); wErr != nil {
				return wErr
			}
		}
		return nil
	}

	// Unencrypted path: read and cache aligned 1 MiB plaintext blocks cleanly.
	fs := int64(driveFramePlainSize)
	firstBlock := uint32(start / fs)
	lastBlock := uint32(end / fs)
	for bi := firstBlock; bi <= lastBlock; bi++ {
		bStart := int64(bi) * fs
		bEnd := bStart + fs - 1
		if bEnd >= blob.PlainSize {
			bEnd = blob.PlainSize - 1
		}
		cKey := cache.keyFor(blobHash, bi, "raw")
		block, hit := cache.get(cKey)
		if !hit {
			var rErr error
			block, rErr = d.readRawBlobRange(ctx, blob, bStart, bEnd)
			if rErr != nil {
				return rErr
			}
			cache.put(cKey, block)
		}
		skip := start - bStart
		if skip < 0 {
			skip = 0
		}
		sliceEnd := end - bStart
		if sliceEnd >= int64(len(block)) {
			sliceEnd = int64(len(block)) - 1
		}
		if _, wErr := w.Write(block[skip : sliceEnd+1]); wErr != nil {
			return wErr
		}
	}
	return nil
}

// pushPinnedIndexAsync debounces/pushes the Drive index under AURORA_DRV_GZ:v1: (never colliding with Personal Mode!).
func (d *driveService) pushPinnedIndexAsync() {
	if d.syncPaused.Load() {
		return
	}
	d.mu.RLock()
	pool := d.pool
	index := d.index
	pinnedMsgID := d.pinnedMsgID
	d.mu.RUnlock()
	if pool == nil || !pool.Ready() || index == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// Pull & union-merge remote pinned index first if another device updated rev.
	if pinnedMsgID > 0 {
		_ = d.pullAndMergePinnedIndex(ctx)
	}

	snap := index.snapshot()
	raw, err := json.Marshal(snap)
	if err != nil {
		return
	}
	textPayload, useDoc, err := encodeDrivePinnedIndex(raw)
	if err != nil {
		return
	}
	wkr, err := pool.AcquireWorker(nil)
	if err != nil {
		return
	}
	defer wkr.AcquireStream()()
	ch, ok := wkr.LogChannel()
	if !ok {
		return
	}
	peer := &tg.InputPeerChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}

	var newMsgID int
	if !useDoc {
		if pinnedMsgID > 0 {
			if _, edErr := wkr.API.MessagesEditMessage(ctx, &tg.MessagesEditMessageRequest{
				Peer:    peer,
				ID:      pinnedMsgID,
				Message: textPayload,
			}); edErr == nil {
				index.markSynced()
				return
			}
		}
		upd, sErr := wkr.API.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
			Peer:     peer,
			Message:  textPayload,
			RandomID: randomInt64(),
		})
		if sErr != nil {
			d.log.Warn("drive pinned index push failed", zap.Error(sErr))
			return
		}
		newMsgID, _, _ = tginternal.ExtractForwardedMessage(upd, ch.ChannelID)
	} else {
		up := uploader.NewUploader(wkr.API)
		inFile, uErr := up.FromBytes(ctx, drivePinnedDocFileName, raw)
		if uErr != nil {
			d.log.Warn("drive pinned index upload failed", zap.Error(uErr))
			return
		}
		upd, sErr := wkr.API.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer:     peer,
			RandomID: randomInt64(),
			Message:  "AuroraDrive Immutable Index",
			Media: &tg.InputMediaUploadedDocument{
				File:     inFile,
				MimeType: "application/json",
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: drivePinnedDocFileName},
				},
			},
		})
		if sErr != nil {
			d.log.Warn("drive pinned index doc send failed", zap.Error(sErr))
			return
		}
		newMsgID, _, _ = tginternal.ExtractForwardedMessage(upd, ch.ChannelID)
	}
	if newMsgID > 0 {
		_, _ = wkr.API.MessagesUpdatePinnedMessage(ctx, &tg.MessagesUpdatePinnedMessageRequest{
			Peer:   peer,
			ID:     newMsgID,
			Silent: true,
		})
		d.mu.Lock()
		d.pinnedMsgID = newMsgID
		d.mu.Unlock()
	}
	index.markSynced()
}

func (d *driveService) pullAndMergePinnedIndex(ctx context.Context) error {
	d.mu.RLock()
	pool := d.pool
	resolver := d.resolver
	streamer := d.streamer
	index := d.index
	pinnedID := d.pinnedMsgID
	d.mu.RUnlock()
	if pool == nil || !pool.Ready() || index == nil {
		return errors.New("drive not ready")
	}
	wkr, err := pool.AcquireWorker(nil)
	if err != nil {
		return err
	}
	ch, ok := wkr.LogChannel()
	if !ok {
		return errors.New("drive channel not resolved")
	}
	if pinnedID <= 0 {
		if full, fErr := wkr.API.ChannelsGetFullChannel(ctx, ch); fErr == nil {
			if cf, ok := full.FullChat.(*tg.ChannelFull); ok {
				pinnedID = cf.PinnedMsgID
			}
		}
	}
	if pinnedID <= 0 {
		return nil
	}

	msgsRes, mErr := wkr.API.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
		Channel: ch,
		ID:      []tg.InputMessageClass{&tg.InputMessageID{ID: pinnedID}},
	})
	if mErr != nil {
		return mErr
	}
	chMsgs, ok := msgsRes.(*tg.MessagesChannelMessages)
	if !ok || len(chMsgs.Messages) == 0 {
		return nil
	}
	msg, ok := chMsgs.Messages[0].(*tg.Message)
	if !ok || msg == nil {
		return nil
	}
	var raw []byte
	if bytes.HasPrefix([]byte(msg.Message), []byte(drivePinnedTextPrefix)) {
		raw, err = decodeDrivePinnedIndexText(msg.Message)
		if err != nil {
			return err
		}
	} else if resolver != nil && streamer != nil {
		meta, metaErr := resolver.GetInChannel(ctx, 0, pinnedID)
		if metaErr == nil && meta != nil && meta.Size > 0 && meta.Size <= 16*1024*1024 {
			buf := &memRespWriter{header: make(http.Header)}
			if _, sErr := streamer.StreamRange(ctx, buf, meta, 0, meta.Size-1); sErr == nil {
				raw = buf.buf.Bytes()
			}
		}
	}
	if len(raw) == 0 {
		return nil
	}
	var remote driveIndex
	if err := json.Unmarshal(raw, &remote); err != nil {
		return err
	}
	if _, err := index.mergeRemote(remote); err != nil {
		return err
	}
	d.mu.Lock()
	d.pinnedMsgID = pinnedID
	d.mu.Unlock()
	return nil
}

func (d *driveService) deleteChannelMessagesBatched(ctx context.Context, msgIDs []int) error {
	if len(msgIDs) == 0 {
		return nil
	}
	d.mu.RLock()
	pool := d.pool
	d.mu.RUnlock()
	if pool == nil || !pool.Ready() {
		return errors.New("drive pool not ready")
	}
	wkr, err := pool.AcquireWorker(nil)
	if err != nil {
		return err
	}
	ch, ok := wkr.LogChannel()
	if !ok {
		return errors.New("drive channel not resolved")
	}
	sorted := append([]int(nil), msgIDs...)
	sort.Ints(sorted)
	for i := 0; i < len(sorted); i += 100 {
		end := i + 100
		if end > len(sorted) {
			end = len(sorted)
		}
		if _, dErr := wkr.API.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: ch,
			ID:      sorted[i:end],
		}); dErr != nil {
			return dErr
		}
	}
	return nil
}
