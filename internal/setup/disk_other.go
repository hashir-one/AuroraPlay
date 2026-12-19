//go:build !linux

package setup

func diskStatsMiB(_ string) (availMiB, totalMiB int64) {
	// Dry-run fallback for non-Linux developer machines (macOS/Windows).
	return 32768, 65536
}
