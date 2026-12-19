//go:build linux

package setup

import "syscall"

func diskStatsMiB(path string) (availMiB, totalMiB int64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	bsize := int64(st.Bsize)
	availMiB = (int64(st.Bavail) * bsize) / (1024 * 1024)
	totalMiB = (int64(st.Blocks) * bsize) / (1024 * 1024)
	return availMiB, totalMiB
}
