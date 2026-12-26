package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"go.uber.org/zap"
)

const sidecarVersion = "1.1.0"

type handshakeMsg struct {
	Token      string `json:"token"`
	ParentPID  int    `json:"parent_pid"`
	SessionDir string `json:"session_dir"`
}

func generateToken() string {
	var buf [32]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func watchParentStdin(cancel context.CancelFunc) {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		// Keep alive while parent keeps stdin open.
	}
	cancel()
}

// bootstrapDaemonVault loads drive_vault.bin (if configured) and retries connecting with exponential backoff
// so booting offline or resuming from Windows sleep recovers cleanly.
func bootstrapDaemonVault(ctx context.Context, driveDir string, d *driveService, log *zap.Logger) {
	sec, exists, err := loadDriveVault(driveDir)
	if !exists || sec == nil {
		if err != nil {
			log.Warn("failed loading drive vault", zap.Error(err))
		}
		return
	}
	if err != nil {
		log.Warn("failed decrypting drive vault", zap.Error(err))
		return
	}

	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		if cErr := d.configureFromVault(ctx, *sec); cErr == nil {
			log.Info("AuroraDrive daemon connected from DPAPI vault", zap.Int64("channel_id", sec.DriveChannelID))
			if d.index.isDirty() {
				go d.pushPinnedIndexAsync()
			}
			return
		} else {
			log.Warn("AuroraDrive vault connect retry scheduled", zap.Duration("backoff", backoff), zap.Error(cErr))
		}
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		backoff *= 2
		if backoff > 60*time.Second {
			backoff = 60 * time.Second
		}
	}
}

func main() {
	daemonMode := flag.Bool("daemon", false, "Run persistently in background with Win32 tray icon and daemon.json lockfile")
	dataDirFlag := flag.String("data-dir", "", "Optional override for AuroraDrive state/vault/cache directory")
	flag.Parse()

	log, _ := zap.NewProduction()
	defer func() { _ = log.Sync() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var hs handshakeMsg
	if *daemonMode {
		releaseMutex, alreadyRunning, mErr := acquireDaemonMutex()
		if mErr != nil {
			log.Warn("daemon mutex warning", zap.Error(mErr))
		} else if alreadyRunning {
			// Another instance already owns Local\AuroraPlayDriveDaemon — exit quietly.
			return
		} else {
			defer releaseMutex()
		}
		hs.Token = generateToken()
		driveDir := strings.TrimSpace(*dataDirFlag)
		if driveDir == "" {
			driveDir = defaultDriveDataDir("")
		}
		hs.SessionDir = filepath.Join(filepath.Dir(driveDir), "personal_sessions")
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
			os.Exit(1)
		}
		port := ln.Addr().(*net.TCPAddr).Port

		sc := newSidecarServer(hs.Token, hs.SessionDir, log)
		sc.daemonMode = true
		sc.shutdownFn = stop
		sc.drive.listenPort.Store(int32(port))
		sc.drive.setDataDir(driveDir, defaultDriveCacheCapGB)
		sc.drive.mu.Lock()
		sc.drive.daemonMode = true
		sc.drive.mu.Unlock()
		defer sc.close()

		if err := writeDaemonRuntime(driveDir, daemonRuntimeInfo{
			Port:    port,
			PID:     os.Getpid(),
			Token:   hs.Token,
			Version: sidecarVersion,
		}); err != nil {
			log.Warn("failed writing daemon.json", zap.Error(err))
		}
		defer removeDaemonRuntime(driveDir)

		tray := startTrayController(trayCallbacks{
			DriveLetter:   sc.drive.getDriveLetter,
			PendingDrafts: func() int { return sc.drive.index.pendingDraftCount() },
			IsSyncPaused:  func() bool { return sc.drive.syncPaused.Load() },
			ToggleSyncPaused: func() {
				next := !sc.drive.syncPaused.Load()
				sc.drive.syncPaused.Store(next)
				if !next && sc.drive.index.isDirty() {
					go sc.drive.pushPinnedIndexAsync()
				}
			},
			IsAutostart: isDaemonAutostartEnabled,
			ToggleAutostart: func() {
				if exe, e := os.Executable(); e == nil {
					_ = setDaemonAutostart(exe, !isDaemonAutostartEnabled())
				}
			},
			Quit: stop,
		})
		sc.drive.setNotifyCallback(tray.Notify)
		defer tray.Stop()

		go func() {
			bootstrapDaemonVault(ctx, driveDir, sc.drive, log)
			if sec, ex, err := loadDriveVault(driveDir); err == nil && ex && sec != nil && sec.AutoMount {
				if mp, mErr := sc.drive.fs.Mount(sec.DriveLetter); mErr == nil {
					log.Info("AuroraDrive auto-mounted", zap.String("path", mp))
				} else {
					log.Warn("AuroraDrive auto-mount failed", zap.Error(mErr))
				}
			}
		}()

		httpSrv := &http.Server{
			Handler:           sc.handler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		errCh := make(chan error, 1)
		go func() {
			if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
			close(errCh)
		}()

		select {
		case <-ctx.Done():
		case err := <-errCh:
			if err != nil {
				log.Warn("daemon server exited", zap.Error(err))
			}
		}

		// Flush dirty pinned index before tearing down pools.
		if sc.drive.index.isDirty() && !sc.drive.syncPaused.Load() {
			sc.drive.pushPinnedIndexAsync()
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
		return
	}

	// Default stdin-pipe sidecar mode (100% unchanged for AuroraPlay.exe attach when daemon isn't running).
	if info, err := os.Stdin.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) == 0 {
		sc := bufio.NewScanner(os.Stdin)
		if sc.Scan() {
			_ = json.Unmarshal(sc.Bytes(), &hs)
		}
	}
	if hs.Token == "" {
		hs.Token = generateToken()
	}

	if info, err := os.Stdin.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) == 0 {
		go watchParentStdin(stop)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
		os.Exit(1)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	sc := newSidecarServer(hs.Token, hs.SessionDir, log)
	sc.shutdownFn = stop
	sc.drive.listenPort.Store(int32(port))
	defer sc.close()

	httpSrv := &http.Server{
		Handler:           sc.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	readyJSON, _ := json.Marshal(map[string]any{
		"port":    port,
		"pid":     os.Getpid(),
		"version": sidecarVersion,
	})
	fmt.Println(string(readyJSON))
	_ = os.Stdout.Sync()

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if err != nil {
			log.Warn("sidecar server exited", zap.Error(err))
		}
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
}
