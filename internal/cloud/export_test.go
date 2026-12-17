package cloud

import "errors"

// Stub stands in for Windows: off lists the root-relative paths that are
// cloud-only, or fail makes asking fail. It forgets every Set and returns
// a function that undoes both.
func Stub(off []string, fail bool) (restore func()) {
	old := listOffline
	listOffline = func(string) (map[string]bool, error) {
		if fail {
			return nil, errors.New("stub failure")
		}
		m := map[string]bool{}
		for _, p := range off {
			m[key(p)] = true
		}
		return m, nil
	}
	forget()
	return func() { listOffline = old; forget() }
}

func forget() {
	setsMu.Lock()
	sets = map[string]*Set{}
	setsMu.Unlock()
}
