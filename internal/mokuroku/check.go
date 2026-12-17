package mokuroku

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/Mokkori-Tom/toji/internal/cloud"
)

// Rules of the check, stable like validate's.
const (
	RuleNoIndex  = "mokuroku/no-index" // a folder with items has no index.md
	RuleUnlisted = "mokuroku/unlisted" // an item has no line in its folder's index.md
	RuleMissing  = "mokuroku/missing"  // a line links to nothing
	RulePair     = "mokuroku/pair"     // note: or src: names nothing
	RuleSymbol   = "mokuroku/symbol"   // a +name or @name the parent index.md does not have
)

// Finding is one thing the check reports. Path is bundle-relative; Line is
// set for findings on a line of an index.md or log.md.
type Finding struct {
	Path    string
	Line    int
	Rule    string
	Message string
}

// skipped reports whether a name is not an item: index.md and log.md, which
// make the folder a mokuroku, and hidden files.
func skipped(name string) bool {
	l := strings.ToLower(name)
	return l == "index.md" || l == "log.md" || strings.HasPrefix(name, ".")
}

// Check compares every folder under root with its index.md (the 突き合わせ
// of the recipe) and returns what does not match. root is wherever the
// folder is read from: its index.md may use any symbol, and below that an
// index.md may only use the +name and @name symbols that occur somewhere in
// the parent folder's index.md. log.md at root may use the symbols of
// root's index.md. It reads only index.md and log.md files and
// folder listings, never an item, so nothing in a cloud folder is
// downloaded. Nothing is changed.
func Check(root string) ([]Finding, error) {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	// allowed holds, by folder, the tags its index.md may use: those of
	// the parent's index.md. root is not in it, so its index is free.
	allowed := map[string]map[string]bool{}
	var out []Finding
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if p != root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		out = append(out, checkDir(root, p, allowed)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if cloud.For(root).SkipReserved(filepath.Join(root, "log.md")) {
		return out, nil
	}
	if raw, err := cloud.ReadFile(filepath.Join(root, "log.md")); err == nil { //nolint:gosec // the folder's own log
		top := map[string]bool{}
		if idx, err := cloud.ReadFile(filepath.Join(root, "index.md")); err == nil { //nolint:gosec // the folder's own index
			for _, e := range Entries("index.md", string(idx)) {
				for _, t := range Tags(e.Text) {
					top[t] = true
				}
			}
		}
		for i, line := range strings.Split(string(raw), "\n") {
			for _, t := range Tags(line) {
				if !top[t] {
					out = append(out, Finding{Path: "log.md", Line: i + 1, Rule: RuleSymbol, Message: t + " is not in index.md"})
				}
			}
		}
	}
	return out, nil
}

func checkDir(root, dir string, allowed map[string]map[string]bool) []Finding {
	rel, _ := filepath.Rel(root, dir)
	rel = filepath.ToSlash(rel)
	children, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var items []fs.DirEntry
	for _, c := range children {
		if !skipped(c.Name()) {
			items = append(items, c)
		}
	}
	indexRel := path.Join(rel, "index.md")
	if cloud.For(root).SkipReserved(filepath.Join(dir, "index.md")) {
		return nil // held only in the cloud: this folder is not checked
	}
	raw, err := cloud.ReadFile(filepath.Join(dir, "index.md")) //nolint:gosec // the folder's own index
	if err != nil {
		if len(items) == 0 {
			return nil
		}
		return []Finding{{Path: rel + "/", Rule: RuleNoIndex, Message: "folder has items but no index.md"}}
	}
	mine, limited := allowed[rel]
	// What this index passes down to its folders: every tag it has.
	pass := map[string]bool{}
	for _, e := range Entries(indexRel, string(raw)) {
		for _, t := range Tags(e.Text) {
			pass[t] = true
		}
	}

	var out []Finding
	listed := map[string]bool{}
	for _, e := range Entries(indexRel, string(raw)) {
		target := strings.TrimSuffix(e.Target, "/")
		disk := filepath.Join(root, filepath.FromSlash(target))
		isDir := false
		if strings.HasPrefix(target, "..") || !exists(disk) {
			out = append(out, Finding{Path: indexRel, Line: e.Line, Rule: RuleMissing, Message: "links to " + e.Target + ", which does not exist"})
		} else if e.Local {
			listed[norm.NFC.String(path.Base(target))] = true
			if info, err := os.Stat(disk); err == nil && info.IsDir() {
				isDir = true
			}
		}
		if limited {
			for _, t := range Tags(e.Text) {
				if !mine[t] {
					out = append(out, Finding{Path: indexRel, Line: e.Line, Rule: RuleSymbol, Message: t + " is not in the parent index.md (" + path.Join(path.Dir(rel), "index.md") + ")"})
				}
			}
		}
		if isDir && e.Local {
			allowed[norm.NFC.String(target)] = pass
		}
		for _, w := range Fields(e.Text) {
			k, v, ok := KeyValue(w)
			if !ok || (k != "note" && k != "src") || strings.Contains(v, "://") {
				continue
			}
			var p string
			if strings.HasPrefix(v, "/") {
				p = path.Clean(strings.TrimPrefix(v, "/"))
			} else {
				p = path.Clean(path.Join(rel, v))
			}
			if !exists(filepath.Join(root, filepath.FromSlash(p))) {
				out = append(out, Finding{Path: indexRel, Line: e.Line, Rule: RulePair, Message: k + ":" + v + " names " + p + ", which does not exist"})
			}
		}
	}
	var unlisted []string
	for _, c := range items {
		if !listed[norm.NFC.String(c.Name())] {
			n := path.Join(rel, c.Name())
			if c.IsDir() {
				n += "/"
			}
			unlisted = append(unlisted, n)
		}
	}
	sort.Strings(unlisted)
	for _, n := range unlisted {
		out = append(out, Finding{Path: n, Rule: RuleUnlisted, Message: "has no line in " + indexRel})
	}
	return out
}

func exists(p string) bool {
	if _, err := os.Lstat(p); err == nil {
		return true
	}
	// A name saved decomposed (NFD, on a Mac) still matches its composed link.
	entries, err := os.ReadDir(filepath.Dir(p))
	if err != nil {
		return false
	}
	want := norm.NFC.String(filepath.Base(p))
	for _, e := range entries {
		if norm.NFC.String(e.Name()) == want {
			return true
		}
	}
	return false
}
