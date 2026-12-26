package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	daemonLockFileName  = "daemon.json"
	driveVaultFileName  = "drive_vault.bin"
	daemonAutostartName = "AuroraDriveDaemon"
	daemonMutexName     = `Local\AuroraPlayDriveDaemon`
)

// driveVaultSecrets stores AuroraDrive credentials encrypted via Windows DPAPI (never plaintext, never on server).
type driveVaultSecrets struct {
	APIID                      int      `json:"api_id"`
	APIHash                    string   `json:"api_hash"`
	DriveChannelID             int64    `json:"drive_channel_id"`
	DriveChannelTitle          string   `json:"drive_channel_title,omitempty"`
	ForbiddenPersonalChannelID int64    `json:"forbidden_personal_channel_id,omitempty"`
	BotTokens                  []string `json:"bot_tokens"`
	PinnedMsgID                int      `json:"pinned_msg_id,omitempty"`
	CacheCapGB                 int      `json:"cache_cap_gb,omitempty"`
	E2EEnabled                 bool     `json:"e2e_enabled,omitempty"`
	// Optional DPAPI-protected auto-unlock passphrase (only set when user explicitly opts in).
	AutoUnlockPassphrase string `json:"auto_unlock_passphrase,omitempty"`
	DriveLetter          string `json:"drive_letter,omitempty"`
	AutoMount            bool   `json:"auto_mount,omitempty"`
	ExposeBranchesRO     bool   `json:"expose_branches_ro,omitempty"`
	SplitForSpeed        bool   `json:"split_for_speed,omitempty"`
	DebounceSec          int    `json:"debounce_sec,omitempty"`
}

// daemonRuntimeInfo is written to an ACL-locked daemon.json so AuroraPlay.exe can attach without spawning a duplicate.
type daemonRuntimeInfo struct {
	Port      int    `json:"port"`
	PID       int    `json:"pid"`
	Token     string `json:"token"`
	Version   string `json:"version"`
	StartedAt int64  `json:"started_at"`
}

func normalizeDriveLetter(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, ":\\")
	s = strings.TrimSuffix(s, "\\")
	s = strings.TrimSuffix(s, ":")
	if len(s) != 1 || s[0] < 'G' || s[0] > 'Z' {
		return "Z"
	}
	return s
}

func clampDriveDebounceSec(sec int) int {
	if sec <= 0 {
		return 7
	}
	if sec < 5 {
		return 5
	}
	if sec > 10 {
		return 10
	}
	return sec
}

func daemonLockPath(driveDir string) string {
	return filepath.Join(driveDir, daemonLockFileName)
}

func driveVaultPath(driveDir string) string {
	return filepath.Join(driveDir, driveVaultFileName)
}

func writeDaemonRuntime(driveDir string, info daemonRuntimeInfo) error {
	if strings.TrimSpace(driveDir) == "" {
		return errors.New("drive directory required")
	}
	if err := os.MkdirAll(driveDir, 0o700); err != nil {
		return err
	}
	if info.StartedAt == 0 {
		info.StartedAt = time.Now().Unix()
	}
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	dst := daemonLockPath(driveDir)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = protectFileToCurrentUser(dst)
	return nil
}

func readDaemonRuntime(driveDir string) (*daemonRuntimeInfo, error) {
	raw, err := os.ReadFile(daemonLockPath(driveDir))
	if err != nil {
		return nil, err
	}
	var info daemonRuntimeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, err
	}
	if info.Port <= 0 || info.Port > 65535 || strings.TrimSpace(info.Token) == "" {
		return nil, errors.New("invalid daemon runtime lockfile")
	}
	return &info, nil
}

func removeDaemonRuntime(driveDir string) {
	if strings.TrimSpace(driveDir) == "" {
		return
	}
	_ = os.Remove(daemonLockPath(driveDir))
}

func saveDriveVault(driveDir string, sec driveVaultSecrets) error {
	if strings.TrimSpace(driveDir) == "" {
		return errors.New("drive directory required")
	}
	if err := os.MkdirAll(driveDir, 0o700); err != nil {
		return err
	}
	sec.DriveLetter = normalizeDriveLetter(sec.DriveLetter)
	sec.DebounceSec = clampDriveDebounceSec(sec.DebounceSec)
	sec.CacheCapGB = clampDriveCacheCapGB(sec.CacheCapGB)
	sec.BotTokens = cleanTokens(sec.BotTokens)
	plain, err := json.Marshal(sec)
	if err != nil {
		return err
	}
	cipher, err := dpapiProtect(plain)
	if err != nil {
		return err
	}
	dst := driveVaultPath(driveDir)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, cipher, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = protectFileToCurrentUser(dst)
	return nil
}

func loadDriveVault(driveDir string) (*driveVaultSecrets, bool, error) {
	if strings.TrimSpace(driveDir) == "" {
		return nil, false, nil
	}
	raw, err := os.ReadFile(driveVaultPath(driveDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	plain, err := dpapiUnprotect(raw)
	if err != nil {
		return nil, true, err
	}
	var sec driveVaultSecrets
	if err := json.Unmarshal(plain, &sec); err != nil {
		return nil, true, err
	}
	sec.DriveLetter = normalizeDriveLetter(sec.DriveLetter)
	sec.DebounceSec = clampDriveDebounceSec(sec.DebounceSec)
	sec.CacheCapGB = clampDriveCacheCapGB(sec.CacheCapGB)
	return &sec, true, nil
}

func clearDriveVault(driveDir string) error {
	if strings.TrimSpace(driveDir) == "" {
		return nil
	}
	err := os.Remove(driveVaultPath(driveDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
