//go:build !unix && !windows

package cloud

func candidate(fileInfo) bool                    { return false }
func attrOffline(fileInfo) (offline, known bool) { return false, false }
