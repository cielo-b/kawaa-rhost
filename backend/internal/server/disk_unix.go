//go:build unix

package server

import "syscall"

// diskSpace is the size of the filesystem holding path, and how much of it the
// API may still write to.
func diskSpace(path string) (total, free int64, err error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, 0, err
	}
	block := int64(s.Bsize)
	return int64(s.Blocks) * block, int64(s.Bavail) * block, nil
}
