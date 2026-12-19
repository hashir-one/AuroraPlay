package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/web"
)

const maxAPKUploadBytes int64 = 512 << 20 // 512 MiB ceiling for streaming APK / desktop installer uploads

// AppAPKPublisher optionally mirrors an uploaded local APK into LOG_CHANNEL so Telegram /app sends instantaneously.
type AppAPKPublisher interface {
	PublishAPKFromDisk(ctx context.Context, localPath, fileName, version string, size int64) (int, error)
}

// AppDesktopPublisher optionally mirrors an uploaded Windows desktop installer into LOG_CHANNEL.
type AppDesktopPublisher interface {
	PublishDesktopFromDisk(ctx context.Context, localPath, fileName, version string, size int64) (int, error)
}

// AppReleaseAnnouncer optionally pushes newly published APK releases to Telegram owners or bot users.
type AppReleaseAnnouncer interface {
	AnnounceAPKRelease(ctx context.Context, rel config.AppReleaseInfo, notifyOwners, broadcastUsers bool)
}

func parseTruthyFormFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// AttachBotUsernameFn supplies the primary Telegram bot @username for website deep-links.
func (s *Server) AttachBotUsernameFn(fn func() string) {
	s.botUserFn = fn
}

// AttachAPKPublisher attaches an optional publisher capable of syncing uploaded APKs into LOG_CHANNEL.
func (s *Server) AttachAPKPublisher(pub AppAPKPublisher) {
	s.apkPubFn = pub
}

func (s *Server) localAPKPath() string {
	dir := strings.TrimSpace(s.cfg.GetDataDir())
	if dir == "" {
		return ""
	}
	primary := filepath.Join(dir, "auroraplay.apk")
	if fi, err := os.Stat(primary); err == nil && !fi.IsDir() && fi.Size() > 0 {
		return primary
	}
	legacy := filepath.Join(dir, "auroraflix.apk")
	if fi, err := os.Stat(legacy); err == nil && !fi.IsDir() && fi.Size() > 0 {
		return legacy
	}
	return primary
}

func (s *Server) localAPKWritePath() string {
	dir := strings.TrimSpace(s.cfg.GetDataDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "auroraplay.apk")
}

func (s *Server) inspectAPKAvailability() (config.AppReleaseInfo, bool, os.FileInfo) {
	rel := s.cfg.GetAppReleaseInfo()
	p := s.localAPKPath()
	if p != "" {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			if rel.Size == 0 {
				rel.Size = fi.Size()
			}
			return rel, true, fi
		}
	}
	if rel.MsgID > 0 || rel.URL != "" {
		return rel, true, nil
	}
	return rel, false, nil
}

func (s *Server) effectiveAPKFileName(rel config.AppReleaseInfo) string {
	v := strings.TrimSpace(rel.Version)
	if v != "" && !strings.EqualFold(v, "1.0.0") {
		return tgcrypto.SanitizeFilename(fmt.Sprintf("AuroraPlay-v%s.apk", v))
	}
	name := strings.TrimSpace(rel.FileName)
	if name == "" {
		return "AuroraPlay.apk"
	}
	return tgcrypto.SanitizeFilename(name)
}

func (s *Server) localDesktopPath() string {
	dir := strings.TrimSpace(s.cfg.GetDataDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "auroraplay-setup.exe")
}

func (s *Server) localDesktopMSIPath() string {
	dir := strings.TrimSpace(s.cfg.GetDataDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "auroraplay-setup.msi")
}

func (s *Server) localDesktopZIPPath() string {
	dir := strings.TrimSpace(s.cfg.GetDataDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "auroraplay-win.zip")
}

func (s *Server) desktopCompanionsMetaPath() string {
	dir := strings.TrimSpace(s.cfg.GetDataDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "desktop-companions.json")
}

type desktopCompanionArtifact struct {
	FileName string `json:"file_name"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}

type desktopCompanionsMeta struct {
	Version string                    `json:"version"`
	MSI     *desktopCompanionArtifact `json:"msi,omitempty"`
	ZIP     *desktopCompanionArtifact `json:"zip,omitempty"`
}

func (s *Server) loadDesktopCompanions() desktopCompanionsMeta {
	var out desktopCompanionsMeta
	p := s.desktopCompanionsMetaPath()
	if p == "" {
		return out
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (s *Server) inspectCompanionOnDisk(path string, meta *desktopCompanionArtifact, defaultName string) (config.AppReleaseInfo, bool) {
	if path == "" {
		return config.AppReleaseInfo{}, false
	}
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() || fi.Size() <= 0 {
		return config.AppReleaseInfo{}, false
	}
	rel := s.cfg.GetDesktopReleaseInfo()
	info := config.AppReleaseInfo{
		Version:  rel.Version,
		FileName: defaultName,
		Size:     fi.Size(),
	}
	if meta != nil {
		if meta.FileName != "" {
			info.FileName = meta.FileName
		}
		if meta.Size > 0 {
			info.Size = meta.Size
		}
		info.SHA256 = meta.SHA256
	}
	return info, true
}

func (s *Server) inspectDesktopAvailability() (config.AppReleaseInfo, bool, os.FileInfo) {
	rel := s.cfg.GetDesktopReleaseInfo()
	p := s.localDesktopPath()
	if p != "" {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			if rel.Size == 0 {
				rel.Size = fi.Size()
			}
			return rel, true, fi
		}
	}
	if rel.MsgID > 0 || rel.URL != "" {
		return rel, true, nil
	}
	return rel, false, nil
}

func (s *Server) effectiveDesktopFileName(rel config.AppReleaseInfo) string {
	v := strings.TrimSpace(rel.Version)
	if v != "" && !strings.EqualFold(v, "1.0.0") {
		return tgcrypto.SanitizeFilename(fmt.Sprintf("AuroraPlay-Setup-v%s.exe", v))
	}
	name := strings.TrimSpace(rel.FileName)
	if name == "" {
		return "AuroraPlay-Setup.exe"
	}
	return tgcrypto.SanitizeFilename(name)
}

type releaseBinaryDownloadSpec struct {
	localPath       string
	dlName          string
	mimeType        string
	rel             config.AppReleaseInfo
	available       bool
	notPublishedMsg string
	unavailableMsg  string
}

func (s *Server) handleAppAPKDownload(w http.ResponseWriter, r *http.Request) {
	rel, available, _ := s.inspectAPKAvailability()
	s.serveReleaseBinaryDownload(w, r, releaseBinaryDownloadSpec{
		localPath:       s.localAPKPath(),
		dlName:          s.effectiveAPKFileName(rel),
		mimeType:        "application/vnd.android.package-archive",
		rel:             rel,
		available:       available,
		notPublishedMsg: "AuroraPlay APK has not been published yet.",
		unavailableMsg:  "AuroraPlay APK unavailable.",
	})
}

func (s *Server) handleDesktopSetupDownload(w http.ResponseWriter, r *http.Request) {
	rel, available, _ := s.inspectDesktopAvailability()
	s.serveReleaseBinaryDownload(w, r, releaseBinaryDownloadSpec{
		localPath:       s.localDesktopPath(),
		dlName:          s.effectiveDesktopFileName(rel),
		mimeType:        "application/vnd.microsoft.portable-executable",
		rel:             rel,
		available:       available,
		notPublishedMsg: "AuroraPlay Windows Desktop installer has not been published yet.",
		unavailableMsg:  "AuroraPlay Windows Desktop installer unavailable.",
	})
}

func (s *Server) handleDesktopMSIDownload(w http.ResponseWriter, r *http.Request) {
	comp := s.loadDesktopCompanions()
	rel, ok := s.inspectCompanionOnDisk(s.localDesktopMSIPath(), comp.MSI, "AuroraPlay-Setup.msi")
	if ok && rel.Version != "" && !strings.EqualFold(rel.Version, "1.0.0") {
		rel.FileName = tgcrypto.SanitizeFilename(fmt.Sprintf("AuroraPlay-Setup-v%s.msi", rel.Version))
	}
	s.serveReleaseBinaryDownload(w, r, releaseBinaryDownloadSpec{
		localPath:       s.localDesktopMSIPath(),
		dlName:          rel.FileName,
		mimeType:        "application/x-msi",
		rel:             rel,
		available:       ok,
		notPublishedMsg: "AuroraPlay Windows MSI installer has not been published yet.",
		unavailableMsg:  "AuroraPlay Windows MSI installer unavailable.",
	})
}

func (s *Server) handleDesktopZIPDownload(w http.ResponseWriter, r *http.Request) {
	comp := s.loadDesktopCompanions()
	rel, ok := s.inspectCompanionOnDisk(s.localDesktopZIPPath(), comp.ZIP, "AuroraPlay-win-x64.zip")
	if ok && rel.Version != "" && !strings.EqualFold(rel.Version, "1.0.0") {
		rel.FileName = tgcrypto.SanitizeFilename(fmt.Sprintf("AuroraPlay-v%s-win-x64.zip", rel.Version))
	}
	s.serveReleaseBinaryDownload(w, r, releaseBinaryDownloadSpec{
		localPath:       s.localDesktopZIPPath(),
		dlName:          rel.FileName,
		mimeType:        "application/zip",
		rel:             rel,
		available:       ok,
		notPublishedMsg: "AuroraPlay Windows Portable ZIP has not been published yet.",
		unavailableMsg:  "AuroraPlay Windows Portable ZIP unavailable.",
	})
}

func (s *Server) handleDesktopPreferredDownload(w http.ResponseWriter, r *http.Request) {
	comp := s.loadDesktopCompanions()
	if _, ok := s.inspectCompanionOnDisk(s.localDesktopMSIPath(), comp.MSI, "AuroraPlay-Setup.msi"); ok {
		s.handleDesktopMSIDownload(w, r)
		return
	}
	s.handleDesktopSetupDownload(w, r)
}

type publicClientDownloads struct {
	apkRel         config.AppReleaseInfo
	apkDLURL       string
	apkSizeTxt     string
	desktopRel     config.AppReleaseInfo
	desktopDLURL   string
	desktopSizeTxt string
	desktopMSIRel  config.AppReleaseInfo
	desktopMSIURL  string
	desktopMSISize string
	desktopZIPRel  config.AppReleaseInfo
	desktopZIPURL  string
	desktopZIPSize string
}

func appendVersionQuery(basePath, ver string) string {
	v := strings.TrimSpace(ver)
	if v == "" {
		return basePath
	}
	return basePath + "?v=" + url.QueryEscape(v)
}

func (s *Server) resolvePublicClientDownloads() publicClientDownloads {
	var out publicClientDownloads
	apkRel, hasAPK, _ := s.inspectAPKAvailability()
	out.apkRel = apkRel
	if hasAPK {
		out.apkDLURL = appendVersionQuery("/download/auroraplay.apk", apkRel.Version)
		if apkRel.Size > 0 {
			out.apkSizeTxt = fmt.Sprintf("%.1f MB", float64(apkRel.Size)/(1024*1024))
		}
	}
	dRel, hasDesktop, _ := s.inspectDesktopAvailability()
	out.desktopRel = dRel
	if hasDesktop {
		out.desktopDLURL = appendVersionQuery("/download/auroraplay-setup.exe", dRel.Version)
		if dRel.Size > 0 {
			out.desktopSizeTxt = fmt.Sprintf("%.1f MB", float64(dRel.Size)/(1024*1024))
		}
	}
	comp := s.loadDesktopCompanions()
	if msiRel, hasMSI := s.inspectCompanionOnDisk(s.localDesktopMSIPath(), comp.MSI, "AuroraPlay-Setup.msi"); hasMSI {
		out.desktopMSIRel = msiRel
		out.desktopMSIURL = appendVersionQuery("/download/auroraplay-setup.msi", dRel.Version)
		if msiRel.Size > 0 {
			out.desktopMSISize = fmt.Sprintf("%.1f MB", float64(msiRel.Size)/(1024*1024))
		}
	}
	if zipRel, hasZIP := s.inspectCompanionOnDisk(s.localDesktopZIPPath(), comp.ZIP, "AuroraPlay-win-x64.zip"); hasZIP {
		out.desktopZIPRel = zipRel
		out.desktopZIPURL = appendVersionQuery("/download/auroraplay-win.zip", dRel.Version)
		if zipRel.Size > 0 {
			out.desktopZIPSize = fmt.Sprintf("%.1f MB", float64(zipRel.Size)/(1024*1024))
		}
	}
	return out
}

func (s *Server) handleDownloadsPage(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsWorkerMode() {
		s.writeClientOrHumorError(w, r, "Not found on edge node.", http.StatusNotFound, web.HumorNodeBlocked)
		return
	}
	ready, statusTxt, origin, botUser, tgURL := s.buildPublicBrandingAndBot(r)
	clusterStatus := s.buildPublicClusterStatus(time.Now().UTC())
	statusWithNodes := fmt.Sprintf("%s • %d/%d Nodes", statusTxt, clusterStatus.Summary.Online, max(1, clusterStatus.Summary.Total))
	dl := s.resolvePublicClientDownloads()
	pageHTML := web.RenderDownloadsHTML(web.DownloadsViewData{
		BrandName:             s.cfg.GetBrandName(),
		StatusText:            statusWithNodes,
		IsOnline:              ready,
		MaintenanceMode:       s.cfg.IsMaintenanceMode(),
		ServerOrigin:          origin,
		BotUsername:           botUser,
		TelegramBotURL:        tgURL,
		AppVersion:            dl.apkRel.Version,
		APKDownloadURL:        dl.apkDLURL,
		APKSizeText:           dl.apkSizeTxt,
		APKSHA256:             dl.apkRel.SHA256,
		ReleaseNotes:          dl.apkRel.ReleaseNotes,
		DesktopVersion:        dl.desktopRel.Version,
		DesktopDownloadURL:    dl.desktopDLURL,
		DesktopSizeText:       dl.desktopSizeTxt,
		DesktopSHA256:         dl.desktopRel.SHA256,
		DesktopMSIDownloadURL: dl.desktopMSIURL,
		DesktopMSISizeText:    dl.desktopMSISize,
		DesktopMSISHA256:      dl.desktopMSIRel.SHA256,
		DesktopZIPDownloadURL: dl.desktopZIPURL,
		DesktopZIPSizeText:    dl.desktopZIPSize,
		DesktopReleaseNotes:   dl.desktopRel.ReleaseNotes,
		Year:                  time.Now().UTC().Format("2006"),
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(pageHTML))
}

func (s *Server) serveReleaseBinaryDownload(w http.ResponseWriter, r *http.Request, spec releaseBinaryDownloadSpec) {
	if isPreviewCrawler(r.UserAgent()) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.totalRequests.Add(1)

	if !spec.available {
		writeNoStoreError(w, spec.notPublishedMsg, http.StatusNotFound)
		return
	}
	rel := spec.rel
	dlName := spec.dlName

	// Tier 1: Serve directly from persistent DATA_DIR disk using Range-capable ServeContent.
	if spec.localPath != "" {
		if f, err := os.Open(spec.localPath); err == nil {
			defer f.Close()
			if fi, stErr := f.Stat(); stErr == nil && !fi.IsDir() && fi.Size() > 0 {
				h := w.Header()
				h.Set("Content-Type", spec.mimeType)
				h.Set("Content-Disposition", tgcrypto.ContentDisposition("attachment", dlName))
				h.Set("X-Content-Type-Options", "nosniff")
				h.Set("Cache-Control", "public, max-age=60, must-revalidate")
				http.ServeContent(w, r, dlName, fi.ModTime(), f)
				return
			}
		}
	}

	// Tier 2: Stream from Telegram LOG_CHANNEL using the cluster MTProto Range streamer.
	if rel.MsgID > 0 && s.metaLookup != nil && s.streamer != nil {
		meta, err := s.metaLookup.Get(r.Context(), rel.MsgID)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			s.log.Warn("Failed resolving release artifact in LOG_CHANNEL", zap.Int("msg_id", rel.MsgID), zap.Error(err))
			writeNoStoreError(w, "Failed resolving package from storage.", http.StatusBadGateway)
			return
		}
		if s.maybeRedirectWorker(w, r, meta, false, false) {
			return
		}

		etag := meta.ETag
		if etag == "" {
			etag = fmt.Sprintf(`"tg-rel-%d-%d"`, meta.MsgID, meta.Size)
		}
		h := w.Header()
		h.Set("Accept-Ranges", "bytes")
		h.Set("Content-Type", spec.mimeType)
		h.Set("Content-Disposition", tgcrypto.ContentDisposition("attachment", dlName))
		h.Set("ETag", etag)
		h.Set("Last-Modified", meta.ModTime.UTC().Format(http.TimeFormat))
		h.Set("Cache-Control", "public, no-transform, max-age=60, must-revalidate")
		h.Set("X-Content-Type-Options", "nosniff")

		if MatchesIfNoneMatch(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		rangeHdr := r.Header.Get("Range")
		if rangeHdr != "" && !CheckIfRange(r.Header.Get("If-Range"), etag, meta.ModTime) {
			rangeHdr = ""
		}
		br, hasRange, pErr := ParseRange(rangeHdr, meta.Size)
		if pErr != nil {
			h.Set("Content-Range", fmt.Sprintf("bytes */%d", meta.Size))
			http.Error(w, "Requested range not satisfiable.", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		h.Set("Content-Length", fmt.Sprintf("%d", br.Length()))
		if hasRange {
			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", br.Start, br.End, meta.Size))
		}
		if r.Method == http.MethodHead {
			if hasRange {
				w.WriteHeader(http.StatusPartialContent)
			} else {
				w.WriteHeader(http.StatusOK)
			}
			return
		}

		clientIP := extractClientIP(r)
		releaseSlot, ok := s.acquireStreamSlot(clientIP, "attachment")
		if !ok {
			h.Set("Retry-After", "5")
			http.Error(w, "Too many concurrent streams. Retry shortly.", http.StatusTooManyRequests)
			return
		}
		defer releaseSlot()

		if hasRange {
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		written, sErr := s.streamer.StreamRange(r.Context(), w, meta, br.Start, br.End)
		s.bytesServed.Add(written)
		if sErr != nil && !errors.Is(sErr, context.Canceled) {
			s.log.Warn("Release package stream ended with error", zap.Int("msg_id", meta.MsgID), zap.Error(sErr))
		}
		return
	}

	// Tier 3: Redirect to external release URL (GitHub Releases / CDN).
	if rel.URL != "" {
		http.Redirect(w, r, rel.URL, http.StatusFound)
		return
	}
	writeNoStoreError(w, spec.unavailableMsg, http.StatusNotFound)
}

func (s *Server) handleAdminUploadAppRelease(w http.ResponseWriter, r *http.Request) {
	s.handleAdminUploadReleaseArtifact(w, r, false)
}

func (s *Server) handleAdminUploadDesktopRelease(w http.ResponseWriter, r *http.Request) {
	s.handleAdminUploadReleaseArtifact(w, r, true)
}

func (s *Server) handleAdminUploadReleaseArtifact(w http.ResponseWriter, r *http.Request, isDesktop bool) {
	finalPath := s.localAPKWritePath()
	expectedExt := ".apk"
	magicA, magicB := byte('P'), byte('K')
	defaultName := "AuroraPlay.apk"
	formField := "apk"
	formatNamePrefix := "AuroraPlay-v%s.apk"
	logLabel := "AuroraPlay APK published via Admin UI"
	if isDesktop {
		finalPath = s.localDesktopPath()
		expectedExt = ".exe"
		magicA, magicB = byte('M'), byte('Z')
		defaultName = "AuroraPlay-Setup.exe"
		formField = "setup"
		formatNamePrefix = "AuroraPlay-Setup-v%s.exe"
		logLabel = "AuroraPlay Windows Desktop installer published via Admin UI"
	}

	if finalPath == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "DATA_DIR is not configured"})
		return
	}
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAPKUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Expected multipart/form-data upload"})
		return
	}

	var version, releaseNotes, origName, shaHex string
	var notifyOwners, notifyUsers bool
	var written int64
	var fileUploaded bool
	var msiMeta, zipMeta *desktopCompanionArtifact
	msiPath := s.localDesktopMSIPath()
	zipPath := s.localDesktopZIPPath()
	tmpPath := finalPath + ".tmp"
	msiTmp := ""
	zipTmp := ""
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
		if msiTmp != "" {
			_ = os.Remove(msiTmp)
		}
		if zipTmp != "" {
			_ = os.Remove(zipTmp)
		}
	}()

	writeCompanionPart := func(partName string, partReader io.Reader, dstTmp string, expMagic []byte) (*desktopCompanionArtifact, error) {
		var hdr [4]byte
		nH, hErr := io.ReadFull(partReader, hdr[:])
		if hErr != nil && !errors.Is(hErr, io.ErrUnexpectedEOF) {
			return nil, fmt.Errorf("empty %s file", partName)
		}
		if nH < len(expMagic) || !bytes.Equal(hdr[:len(expMagic)], expMagic) {
			return nil, fmt.Errorf("invalid %s binary signature", partName)
		}
		f, fErr := os.OpenFile(dstTmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if fErr != nil {
			return nil, fErr
		}
		h := sha256.New()
		mw := io.MultiWriter(f, h)
		if _, wErr := mw.Write(hdr[:nH]); wErr != nil {
			_ = f.Close()
			return nil, wErr
		}
		nB, cErr := io.Copy(mw, partReader)
		if closeErr := f.Close(); closeErr != nil || cErr != nil {
			if cErr != nil {
				return nil, cErr
			}
			return nil, closeErr
		}
		return &desktopCompanionArtifact{
			FileName: partName,
			Size:     int64(nH) + nB,
			SHA256:   hex.EncodeToString(h.Sum(nil)),
		}, nil
	}

	for {
		part, pErr := mr.NextPart()
		if errors.Is(pErr, io.EOF) {
			break
		}
		if pErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": pErr.Error()})
			return
		}
		switch part.FormName() {
		case "version":
			raw, _ := io.ReadAll(io.LimitReader(part, 128))
			version = strings.TrimSpace(string(raw))
		case "release_notes":
			raw, _ := io.ReadAll(io.LimitReader(part, 2048))
			releaseNotes = strings.TrimSpace(string(raw))
		case "notify_owners":
			raw, _ := io.ReadAll(io.LimitReader(part, 16))
			notifyOwners = parseTruthyFormFlag(string(raw))
		case "notify_users":
			raw, _ := io.ReadAll(io.LimitReader(part, 16))
			notifyUsers = parseTruthyFormFlag(string(raw))
		case "msi":
			if isDesktop && msiPath != "" {
				msiTmp = msiPath + ".tmp"
				name := tgcrypto.SanitizeFilename(part.FileName())
				meta, mErr := writeCompanionPart(name, part, msiTmp, []byte{0xD0, 0xCF, 0x11, 0xE0})
				if mErr != nil {
					_ = part.Close()
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": mErr.Error()})
					return
				}
				msiMeta = meta
			}
		case "zip":
			if isDesktop && zipPath != "" {
				zipTmp = zipPath + ".tmp"
				name := tgcrypto.SanitizeFilename(part.FileName())
				meta, zErr := writeCompanionPart(name, part, zipTmp, []byte{'P', 'K'})
				if zErr != nil {
					_ = part.Close()
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": zErr.Error()})
					return
				}
				zipMeta = meta
			}
		case "apk", "setup", "file":
			if isDesktop && part.FormName() == "apk" {
				break
			}
			if !isDesktop && part.FormName() == "setup" {
				break
			}
			origName = tgcrypto.SanitizeFilename(part.FileName())
			if !strings.HasSuffix(strings.ToLower(origName), expectedExt) {
				_ = part.Close()
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("Uploaded file must have %s extension", expectedExt)})
				return
			}
			var hdr [4]byte
			nHdr, hdrErr := io.ReadFull(part, hdr[:])
			if hdrErr != nil && !errors.Is(hdrErr, io.ErrUnexpectedEOF) {
				_ = part.Close()
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Uploaded release file is empty or unreadable"})
				return
			}
			if nHdr < 2 || hdr[0] != magicA || hdr[1] != magicB {
				_ = part.Close()
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("Invalid %s binary signature", expectedExt)})
				return
			}
			out, oErr := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if oErr != nil {
				_ = part.Close()
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": oErr.Error()})
				return
			}
			hasher := sha256.New()
			mw := io.MultiWriter(out, hasher)
			if _, wErr := mw.Write(hdr[:nHdr]); wErr != nil {
				_ = out.Close()
				_ = part.Close()
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": wErr.Error()})
				return
			}
			nBody, cErr := io.Copy(mw, part)
			closeErr := out.Close()
			if cErr != nil {
				_ = part.Close()
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Upload interrupted: " + cErr.Error()})
				return
			}
			if closeErr != nil {
				_ = part.Close()
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": closeErr.Error()})
				return
			}
			written = int64(nHdr) + nBody
			shaHex = hex.EncodeToString(hasher.Sum(nil))
			fileUploaded = true
		}
		_ = part.Close()
	}

	if !fileUploaded || written <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("Missing '%s' file in multipart upload", formField)})
		return
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	tmpPath = ""
	if isDesktop {
		compMeta := s.loadDesktopCompanions()
		compMeta.Version = version
		if msiTmp != "" && msiMeta != nil {
			if rErr := os.Rename(msiTmp, msiPath); rErr == nil {
				msiTmp = ""
				compMeta.MSI = msiMeta
			}
		}
		if zipTmp != "" && zipMeta != nil {
			if rErr := os.Rename(zipTmp, zipPath); rErr == nil {
				zipTmp = ""
				compMeta.ZIP = zipMeta
			}
		}
		if metaPath := s.desktopCompanionsMetaPath(); metaPath != "" && (compMeta.MSI != nil || compMeta.ZIP != nil) {
			if rawComp, mErr := json.MarshalIndent(compMeta, "", "  "); mErr == nil {
				_ = os.WriteFile(metaPath, rawComp, 0o644)
			}
		}
	}

	if version == "" {
		if isDesktop {
			version = s.cfg.GetDesktopReleaseInfo().Version
		} else {
			version = s.cfg.GetAppReleaseInfo().Version
		}
	}
	if origName == "" || origName == "file.bin" {
		origName = defaultName
	}

	var msgID int
	if isDesktop {
		msgID = s.cfg.GetDesktopReleaseInfo().MsgID
	} else {
		msgID = s.cfg.GetAppReleaseInfo().MsgID
	}
	if s.apkPubFn != nil {
		dlName := origName
		if version != "" {
			dlName = tgcrypto.SanitizeFilename(fmt.Sprintf(formatNamePrefix, version))
		}
		if isDesktop {
			if desktopPub, ok := s.apkPubFn.(AppDesktopPublisher); ok {
				if syncedID, pubErr := desktopPub.PublishDesktopFromDisk(r.Context(), finalPath, dlName, version, written); pubErr != nil {
					s.log.Warn("Uploaded desktop setup to disk but failed LOG_CHANNEL sync", zap.Error(pubErr))
				} else if syncedID > 0 {
					msgID = syncedID
				}
			}
		} else {
			if syncedID, pubErr := s.apkPubFn.PublishAPKFromDisk(r.Context(), finalPath, dlName, version, written); pubErr != nil {
				s.log.Warn("Uploaded APK to disk but failed LOG_CHANNEL sync", zap.Error(pubErr))
			} else if syncedID > 0 {
				msgID = syncedID
			}
		}
	}

	var patch config.RuntimePatch
	if isDesktop {
		patch = config.RuntimePatch{
			DesktopVersion:      &version,
			DesktopMsgID:        &msgID,
			DesktopFileName:     &origName,
			DesktopSize:         &written,
			DesktopSHA256:       &shaHex,
			DesktopReleaseNotes: &releaseNotes,
		}
	} else {
		patch = config.RuntimePatch{
			AppVersion:      &version,
			AppAPKMsgID:     &msgID,
			AppAPKFileName:  &origName,
			AppAPKSize:      &written,
			AppAPKSHA256:    &shaHex,
			AppReleaseNotes: &releaseNotes,
		}
	}
	if _, pErr := s.cfg.ApplyRuntimePatch(patch); pErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": pErr.Error()})
		return
	}

	var rel config.AppReleaseInfo
	if isDesktop {
		rel = s.cfg.GetDesktopReleaseInfo()
	} else {
		rel = s.cfg.GetAppReleaseInfo()
	}
	var telegramAnnounced bool
	if !isDesktop && (notifyOwners || notifyUsers) && s.apkPubFn != nil {
		if announcer, ok := s.apkPubFn.(AppReleaseAnnouncer); ok {
			telegramAnnounced = true
			go announcer.AnnounceAPKRelease(context.Background(), rel, notifyOwners, notifyUsers)
		}
	}
	s.log.Info(logLabel,
		zap.String("version", rel.Version),
		zap.Int64("size", rel.Size),
		zap.Int("log_msg_id", rel.MsgID),
		zap.Bool("notify_owners", notifyOwners),
		zap.Bool("notify_users", notifyUsers),
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"release":            rel,
		"telegram_announced": telegramAnnounced,
	})
}
