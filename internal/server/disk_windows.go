//go:build windows

package server

func diskSpaceStats(_ string) (totalBytes, freeBytes uint64, usedPct float64, ok bool) {
	return 0, 0, 0, false
}

func freeDiskSpace(_ string) (freeBytes uint64, freePct float64, ok bool) {
	return 0, 0, false
}
