package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
)

const sidecarVersion = "1.0.0"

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

func main() {
	log, _ := zap.NewProduction()
	defer func() { _ = log.Sync() }()

	// Read single-line JSON handshake from stdin (never CLI flags so tokens never leak in process list).
	var hs handshakeMsg
	if info, err := os.Stdin.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) == 0 {
		sc := bufio.NewScanner(os.Stdin)
		if sc.Scan() {
			_ = json.Unmarshal(sc.Bytes(), &hs)
		}
	}
	if hs.Token == "" {
		hs.Token = generateToken()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Exit cleanly when parent AuroraPlay.exe closes stdin pipe (prevents orphan processes).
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
	defer sc.close()

	httpSrv := &http.Server{
		Handler:           sc.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Emit single-line readiness JSON on stdout for parent Desktop process.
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
