//go:build !windows

package db

import "golang.org/x/sys/unix"

func DiskSpace(path string) (Space, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return Space{}, err
	}
	return Space{int64(st.Blocks) * int64(st.Bsize), int64(st.Bavail) * int64(st.Bsize)}, nil
}
