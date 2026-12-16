package mokuroku

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Rules of the check, stable like validate's.
const (
	RuleNoIndex    = "mokuroku/no-index"   // a folder with items has no index.md
	RuleUnlisted   = "mokuroku/unlisted"   // an item has no line in its folder's index.md
	RuleMissing    = "mokuroku/missing"    // a line links to nothing
	RulePair       = "mokuroku/pair"       // note: or src: names nothing
	RuleVocabulary = "mokuroku/vocabulary" // a symbol not in the root 語彙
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

// Check compares every folder with its index.md (the 突き合わせ of the
// recipe) and returns what does not match. It reads only index.md and log.md
// files and folder listings, never an item, so nothing in a cloud folder is
// downloaded. Nothing is changed.
func Check(root string) ([]Finding, error) {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	vocab := ReadVocabulary(root)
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
		out = append(out, checkDir(root, p, vocab)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if raw, err := os.ReadFile(filepath.Join(root, "log.md")); err == nil { //nolint:gosec // the bundle's own log
		for i, line := range strings.Split(string(raw), "\n") {
			out = append(out, checkSymbols("log.md", i+1, line, vocab)...)
		}
	}
	return out, nil
}

func checkDir(root, dir string, vocab Vocabulary) []Finding {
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
	raw, err := os.ReadFile(filepath.Join(dir, "index.md")) //nolint:gosec // the bundle's own index
	if err != nil {
		if len(items) == 0 {
			return nil
		}
		return []Finding{{Path: rel + "/", Rule: RuleNoIndex, Message: "folder has items but no index.md"}}
	}

	var out []Finding
	listed := map[string]bool{}
	for _, e := range Entries(indexRel, string(raw)) {
		target := strings.TrimSuffix(e.Target, "/")
		disk := filepath.Join(root, filepath.FromSlash(target))
		if strings.HasPrefix(target, "..") || !exists(disk) {
			out = append(out, Finding{Path: indexRel, Line: e.Line, Rule: RuleMissing, Message: "links to " + e.Target + ", which does not exist"})
		} else if e.Local {
			listed[norm.NFC.String(path.Base(target))] = true
		}
		out = append(out, checkSymbols(indexRel, e.Line, e.Text, vocab)...)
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

// checkSymbols reports the symbols of one line that the vocabulary lacks.
func checkSymbols(file string, line int, text string, vocab Vocabulary) []Finding {
	var out []Finding
	for _, w := range Symbols(text) {
		if isSymbol(w) {
			if !vocab.Symbols[w] {
				out = append(out, Finding{Path: file, Line: line, Rule: RuleVocabulary, Message: w + " is not in the 語彙 of the root index.md"})
			}
			continue
		}
		k, v, _ := KeyValue(w)
		if strings.HasPrefix(v, "//") { // a URL such as https://...
			continue
		}
		switch {
		case !vocab.Keys[k]:
			out = append(out, Finding{Path: file, Line: line, Rule: RuleVocabulary, Message: "key " + k + ": is not in the 語彙 of the root index.md"})
		case vocab.Values[k] != nil && len(vocab.Values[k]) > 0 && !vocab.Values[k][v]:
			out = append(out, Finding{Path: file, Line: line, Rule: RuleVocabulary, Message: w + ": " + v + " is not a value the 語彙 lists for " + k + ":"})
		}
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
