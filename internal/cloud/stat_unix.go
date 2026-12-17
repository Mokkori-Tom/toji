//go:build unix

package cloud

import "syscall"

// candidate reports whether the file may be a cloud-only placeholder: it
// has a size but no allocated blocks.
func candidate(info fileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && info.Size() > 0 && st.Blocks == 0
}

// attrOffline is not known from a Unix stat.
func attrOffline(fileInfo) (offline, known bool) { return false, false }
