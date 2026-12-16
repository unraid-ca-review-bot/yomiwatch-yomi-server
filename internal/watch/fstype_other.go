//go:build !linux

package watch

// pathReportsChanges is false where the file system type is not read: the
// libraries keep the scan every 15 minutes.
func pathReportsChanges(string) bool { return false }
