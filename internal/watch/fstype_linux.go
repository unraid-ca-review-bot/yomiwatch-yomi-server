//go:build linux

package watch

import "os"

// pathReportsChanges reports whether changes below path reach the watcher
// (see reportsChanges).
func pathReportsChanges(path string) bool {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	return reportsChanges(fsTypeOf(string(b), path))
}
