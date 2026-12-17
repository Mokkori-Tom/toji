// Package cloud tells which files of a bundle are held only in the cloud
// (OneDrive "online-only" placeholders), so toji can leave them unread:
// reading such a file makes OneDrive download it.
//
// A placeholder has a size but no allocated data. On WSL (/mnt/c, drvfs)
// that shows as st_blocks == 0 with st_size > 0, which is also true of a
// tiny local file kept resident in the NTFS MFT. So such a file is only a
// candidate; the first candidate met asks Windows once, through
// powershell.exe, for every Offline file under the root (listing attributes
// downloads nothing). On Windows the attribute is read directly.
//
// TOJI_CLOUD chooses what is left unread:
//
//	pages (default)  cloud-only pages; index.md and log.md are still read
//	all              every cloud-only file, index.md and log.md included
//	read             nothing: every file is read, as before
package cloud

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"
)

// Mode is what TOJI_CLOUD asks to leave unread.
type Mode int

const (
	Pages Mode = iota // cloud-only pages
	All               // every cloud-only file
	Read              // nothing
)

// CurrentMode reads TOJI_CLOUD. An unknown value means Pages.
func CurrentMode() Mode {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TOJI_CLOUD"))) {
	case "all":
		return All
	case "read", "off", "none":
		return Read
	}
	return Pages
}

// Set answers for the files under one root. The zero value is not usable;
// get one with For.
type Set struct {
	root string // absolute, symlinks resolved when possible
	alt  string // root as given (absolute), when it differs

	once    sync.Once
	offline map[string]bool // NFC root-relative slash paths
	failed  bool            // Windows could not be asked: every candidate counts
	noWin   bool            // not on Windows/WSL: nothing is a placeholder

	mu      sync.Mutex
	skipped map[string]bool
}

var (
	setsMu sync.Mutex
	sets   = map[string]*Set{}
)

// For returns the shared Set of root, so one run asks Windows at most once.
func For(root string) *Set {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	real := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		real = r
	}
	setsMu.Lock()
	defer setsMu.Unlock()
	if s, ok := sets[real]; ok {
		return s
	}
	s := &Set{root: real}
	if abs != real {
		s.alt = abs
	}
	sets[real] = s
	return s
}

// SkipPage reports whether the page (not index.md or log.md) at path is to
// be left unread, and counts it.
func (s *Set) SkipPage(path string) bool {
	if CurrentMode() == Read {
		return false
	}
	return s.count(path, s.Offline(path))
}

// SkipReserved reports whether index.md or log.md at path is to be left
// unread (only with TOJI_CLOUD=all), and counts it.
func (s *Set) SkipReserved(path string) bool {
	if CurrentMode() != All {
		return false
	}
	return s.count(path, s.Offline(path))
}

func (s *Set) count(path string, skip bool) bool {
	if skip {
		s.mu.Lock()
		if s.skipped == nil {
			s.skipped = map[string]bool{}
		}
		s.skipped[path] = true
		s.mu.Unlock()
	}
	return skip
}

// Skipped is how many files SkipPage and SkipReserved left unread.
func (s *Set) Skipped() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.skipped)
}

// Find returns the Set of a root already in use that holds path, else the
// Set of path's folder. It lets code that knows only a file's path share
// the answer Windows gave for the whole bundle.
func Find(path string) *Set {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	setsMu.Lock()
	var best *Set
	for _, s := range sets {
		if _, ok := s.rel(abs); ok && (best == nil || len(s.root) < len(best.root)) {
			best = s
		}
	}
	setsMu.Unlock()
	if best != nil {
		return best
	}
	return For(filepath.Dir(abs))
}

// Offline reports whether the file at path is held only in the cloud. It
// never reads the file.
func (s *Set) Offline(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if off, known := attrOffline(info); known {
		return off
	}
	if !candidate(info) {
		return false
	}
	s.once.Do(s.ask)
	if s.noWin {
		return false
	}
	if s.failed {
		return true
	}
	rel, ok := s.rel(path)
	if !ok {
		return true // outside the root: cannot tell, so do not read
	}
	return s.offline[rel]
}

func (s *Set) rel(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	for _, root := range []string{s.root, s.alt} {
		if root == "" {
			continue
		}
		r, err := filepath.Rel(root, abs)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			continue
		}
		return key(filepath.ToSlash(r)), true
	}
	return "", false
}

func key(rel string) string {
	return strings.ToLower(norm.NFC.String(strings.TrimPrefix(rel, "./")))
}

// errNoWindows is returned by listOffline when there is no Windows to ask.
var errNoWindows = errors.New("no powershell.exe")

// listOffline returns the root-relative paths (as key gives them) of every
// Offline file under root. A variable so tests can stand in for Windows.
var listOffline = askPowerShell

func (s *Set) ask() {
	off, err := listOffline(s.root)
	switch {
	case errors.Is(err, errNoWindows):
		s.noWin = true
	case err != nil:
		s.fail(err)
	default:
		s.offline = off
	}
}

// askPowerShell lists every Offline file under root through powershell.exe.
func askPowerShell(root string) (map[string]bool, error) {
	ps, err := exec.LookPath("powershell.exe")
	if err != nil {
		return nil, errNoWindows
	}
	win, err := winPath(root)
	if err != nil {
		return nil, err
	}
	script := "[Console]::OutputEncoding=[Text.Encoding]::UTF8; " +
		"Get-ChildItem -LiteralPath '" + strings.ReplaceAll(win, "'", "''") + "' -Recurse -File -Force -Attributes Offline -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName }"
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", script) //nolint:gosec // fixed command; the path is quoted
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(errb.String()))
	}
	prefix := strings.ToLower(strings.TrimRight(win, `\`)) + `\`
	off := map[string]bool{}
	for _, line := range strings.Split(out.String(), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
		if line == "" || !strings.HasPrefix(strings.ToLower(line), prefix) {
			continue
		}
		off[key(strings.ReplaceAll(line[len(prefix):], `\`, "/"))] = true
	}
	return off, nil
}

func (s *Set) fail(err error) {
	s.failed = true
	fmt.Fprintf(os.Stderr, "warning: could not ask Windows which files are cloud-only (%v); files that may be cloud-only are left unread\n", err)
}

// winPath turns a WSL path into a Windows one.
func winPath(p string) (string, error) {
	if filepath.Separator == '\\' {
		return p, nil
	}
	out, err := exec.Command("wslpath", "-w", p).Output() //nolint:gosec // the bundle root
	if err != nil {
		return "", fmt.Errorf("wslpath -w %s: %w", p, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// ReadFile is os.ReadFile, except that an empty file is not opened: an
// empty cloud-only file has no blocks to tell it by, and opening it makes
// OneDrive download it, though there is nothing in it to read.
func ReadFile(path string) ([]byte, error) {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == 0 {
		return nil, nil
	}
	return os.ReadFile(path) //nolint:gosec // a file of the bundle
}

// fileInfo is fs.FileInfo, named so the platform files share it.
type fileInfo = fs.FileInfo
