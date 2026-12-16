package watch

import "testing"

// A container on Unraid: /media is a bind mount of the user share (shfs),
// /config one of a pool; plus a few network and FUSE mounts.
const mountinfo = `1000 900 0:200 / / rw,relatime - overlay overlay rw,lowerdir=/x
1001 1000 0:51 /user/media /media ro,relatime - fuse.shfs shfs rw,user_id=0
1002 1000 259:1 /appdata/yomi /config rw,noatime - btrfs /dev/nvme0n1p1 rw
1003 1000 0:60 / /mnt/nas rw,relatime - nfs4 nas:/export rw,vers=4.2
1004 1000 0:61 / /mnt/win rw,relatime - cifs //pc/share rw
1005 1000 0:62 / /mnt/cloud rw,relatime - fuse.rclone remote: rw
1006 1001 0:63 /x /media/sub\040dir rw - ext4 /dev/sdb1 rw
`

func TestFSTypeOf(t *testing.T) {
	for path, want := range map[string]string{
		"/media/movies/Dune": "fuse.shfs",
		"/media":             "fuse.shfs",
		"/config/yomi.db":    "btrfs",
		"/mnt/nas/films":     "nfs4",
		"/mnt/win":           "cifs",
		"/mnt/cloud/tv":      "fuse.rclone",
		"/media/sub dir/x":   "ext4", // longest mount point wins; \040 is a space
		"/mediaother/x":      "overlay",
	} {
		if got := fsTypeOf(mountinfo, path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

// Changes are reported on local file systems and Unraid's user shares
// (shfs); not on network storage or other FUSE file systems.
func TestReportsChanges(t *testing.T) {
	for fs, want := range map[string]bool{
		"ext4": true, "xfs": true, "btrfs": true, "zfs": true, "overlay": true, "fuse.shfs": true,
		"nfs": false, "nfs4": false, "cifs": false, "smb3": false, "fuse.rclone": false, "fuse.mergerfs": false,
		"9p": false, "": false,
	} {
		if got := reportsChanges(fs); got != want {
			t.Errorf("%q: %v, want %v", fs, got, want)
		}
	}
}
