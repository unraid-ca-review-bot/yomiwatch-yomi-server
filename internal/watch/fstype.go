package watch

import (
	"path/filepath"
	"strconv"
	"strings"
)

// fsTypeOf returns the file system type of path from the text of
// /proc/self/mountinfo: the mount whose mount point is the longest prefix
// of path (the last one when mounts are stacked); "" when none.
func fsTypeOf(mountinfo, path string) string {
	path = filepath.Clean(path)
	best, bestLen := "", -1
	for _, line := range strings.Split(mountinfo, "\n") {
		pre, post, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		f := strings.Fields(pre)
		g := strings.Fields(post)
		if len(f) < 5 || len(g) < 1 {
			continue
		}
		mp := unescapeMount(f[4])
		if !(mp == "/" || path == mp || strings.HasPrefix(path, mp+"/")) {
			continue
		}
		if len(mp) >= bestLen {
			best, bestLen = g[0], len(mp)
		}
	}
	return best
}

// unescapeMount undoes mountinfo's octal escapes (\040 for a space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// reportsChanges reports whether file system type fs tells the watcher
// about changes: local file systems do, and so do Unraid's user shares
// (fuse.shfs) for changes made through them, which is how other containers
// and SMB clients write. Network file systems (NFS, SMB) and other FUSE
// file systems (rclone, sshfs, mergerfs) may not: they keep the scan every
// 15 minutes.
func reportsChanges(fs string) bool {
	switch fs {
	case "ext2", "ext3", "ext4", "xfs", "btrfs", "zfs", "f2fs", "jfs", "reiserfs", "bcachefs",
		"overlay", "tmpfs", "vfat", "exfat", "ntfs", "ntfs3", "fuse.shfs":
		return true
	}
	return false
}
