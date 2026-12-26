//go:build !windows

package main

import "errors"

type webClientStatus struct {
	ServiceRunning   bool   `json:"service_running"`
	FileSizeLimit    uint64 `json:"file_size_limit_bytes"`
	NeedsLimitRaise  bool   `json:"needs_limit_raise"`
	MaxSupportedNote string `json:"note"`
}

func queryWebClientStatus() webClientStatus {
	return webClientStatus{MaxSupportedNote: "Windows WebDAV mounting is only available on Windows."}
}

func raiseWebClientFileSizeLimit() error {
	return errors.New("not supported on this platform")
}

func setWebDAVExplorerLabel(int, string, string) {}
