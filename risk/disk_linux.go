//go:build linux

package risk

import "syscall"

// diskSpace returns the free (for this program) and total bytes of the disk
// holding path.
func diskSpace(path string) (free, total uint64, ok bool) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, 0, false
	}
	return s.Bavail * uint64(s.Bsize), s.Blocks * uint64(s.Bsize), true
}
