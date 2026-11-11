//go:build unix

package api

import "golang.org/x/sys/unix"

// freeDiskBytes reports the space left for this user on the disk holding dir.
func freeDiskBytes(dir string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}
