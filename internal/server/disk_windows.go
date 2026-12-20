//go:build windows

package server

func freeDiskSpace(_ string) (freeBytes uint64, freePct float64, ok bool) {
	return 0, 0, false
}
