//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const webClientParamsKey = `SYSTEM\CurrentControlSet\Services\WebClient\Parameters`

type webClientStatus struct {
	ServiceRunning   bool   `json:"service_running"`
	FileSizeLimit    uint64 `json:"file_size_limit_bytes"`
	NeedsLimitRaise  bool   `json:"needs_limit_raise"`
	MaxSupportedNote string `json:"note"`
}

func queryWebClientStatus() webClientStatus {
	st := webClientStatus{
		FileSizeLimit:    50000000, // Windows default 50 MB
		MaxSupportedNote: "Windows WebDAV caps single files at ~4 GB (50 MB default). WinFsp v2 removes this cap.",
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, webClientParamsKey, registry.QUERY_VALUE); err == nil {
		if v, _, vErr := k.GetIntegerValue("FileSizeLimitInBytes"); vErr == nil && v > 0 {
			st.FileSizeLimit = v
		}
		k.Close()
	}
	st.NeedsLimitRaise = st.FileSizeLimit < 1024*1024*1024
	if out, err := exec.Command("sc", "query", "WebClient").Output(); err == nil {
		st.ServiceRunning = strings.Contains(strings.ToUpper(string(out)), "RUNNING")
	}
	return st
}

// raiseWebClientFileSizeLimit launches an explicit UAC-elevated PowerShell prompt to raise
// Windows WebClient's FileSizeLimitInBytes to 0xffffffff (~4 GB) and start/restart WebClient.
func raiseWebClientFileSizeLimit() error {
	psScript := `Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Services\WebClient\Parameters' -Name 'FileSizeLimitInBytes' -Type DWord -Value 4294967295; Set-Service -Name 'WebClient' -StartupType Automatic; if ((Get-Service -Name 'WebClient').Status -ne 'Running') { Start-Service -Name 'WebClient' } else { Restart-Service -Name 'WebClient' -Force }`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-Command",
		fmt.Sprintf(`Start-Process powershell -Verb RunAs -ArgumentList '-NoProfile','-Command',"%s"`, psScript))
	return cmd.Start()
}

// setWebDAVExplorerLabel sets the HKCU MountPoints2 display label so Explorer shows
// "AuroraDrive (X:)" instead of the random loopback hex slug (no elevation required).
func setWebDAVExplorerLabel(port int, slug, label string) {
	if port <= 0 || strings.TrimSpace(slug) == "" || strings.TrimSpace(label) == "" {
		return
	}
	keys := []string{
		fmt.Sprintf(`Software\Microsoft\Windows\CurrentVersion\Explorer\MountPoints2\##127.0.0.1@%d#dav#%s`, port, slug),
		fmt.Sprintf(`Software\Microsoft\Windows\CurrentVersion\Explorer\MountPoints2\##127.0.0.1@%d#DavWWWRoot#dav#%s`, port, slug),
	}
	for _, sub := range keys {
		if k, _, err := registry.CreateKey(registry.CURRENT_USER, sub, registry.SET_VALUE); err == nil {
			_ = k.SetStringValue("_LabelFromReg", label)
			k.Close()
		}
	}
}
