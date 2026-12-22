//go:build !windows

package server

import "syscall"

func diskSpaceStats(path string) (totalBytes, freeBytes uint64, usedPct float64, ok bool) {
	if path == "" {
		path = "/"
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 || st.Bsize <= 0 {
		return 0, 0, 0, false
	}
	bsize := uint64(st.Bsize)
	freeBytes = st.Bavail * bsize
	totalBytes = st.Blocks * bsize
	if totalBytes == 0 {
		return 0, 0, 0, false
	}
	usedPct = (float64(totalBytes-freeBytes) / float64(totalBytes)) * 100.0
	return totalBytes, freeBytes, usedPct, true
}

func freeDiskSpace(path string) (freeBytes uint64, freePct float64, ok bool) {
	totalBytes, freeBytes, _, ok := diskSpaceStats(path)
	if !ok || totalBytes == 0 {
		return 0, 0, false
	}
	freePct = (float64(freeBytes) / float64(totalBytes)) * 100.0
	return freeBytes, freePct, true
}
