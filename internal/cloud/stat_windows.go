//go:build windows

package cloud

import "syscall"

const (
	attrOfflineBit   = 0x1000   // FILE_ATTRIBUTE_OFFLINE
	attrRecallOnData = 0x400000 // FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
	attrRecallOnOpen = 0x40000  // FILE_ATTRIBUTE_RECALL_ON_OPEN
)

func candidate(fileInfo) bool { return false }

// attrOffline reads the file attributes Windows keeps in the stat.
func attrOffline(info fileInfo) (offline, known bool) {
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return false, false
	}
	return d.FileAttributes&(attrOfflineBit|attrRecallOnData|attrRecallOnOpen) != 0, true
}
