// Package mokuroku reads a bundle kept by the mokuroku (目録) rules: each
// folder's index.md lists everything in the folder, one line per item,
// "- [name](./path) - summary +project @context key:value", and that line,
// not the item's frontmatter, is where its summary and attributes live.
// A bundle declares it by a 語彙 (or Vocabulary) section in its root
// index.md, which lists the symbols the lines may use.
// See https://github.com/Mokkori-Tom/mokuroku.
package mokuroku

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Entry is one line of a folder's index.md that links to an item.
type Entry struct {
	Index  string // bundle-relative path of the index.md, slash-separated
	Line   int    // 1-based line number in the index.md
	Target string // bundle-relative path the link names, slash-separated; a folder ends in "/"
	Text   string // the line after the link, separator removed: summary and symbols
	Local  bool   // the target is in the index's own folder (not deeper, not elsewhere)
}

// Vocabulary is what the root index's 語彙 section allows.
type Vocabulary struct {
	Symbols map[string]bool            // "+name" and "@name"
	Keys    map[string]bool            // keys of key:value
	Values  map[string]map[string]bool // allowed values of a key, when the section lists them
}

var (
	entryLine = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[([^\]]*)\]\(([^)]*)\)(.*)$`)
	heading   = regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*\s*$`)
	keyValue  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):(\S+)$`)
	vocabKey  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):$`)
	// A list marker needs the space after it, so "+name" is not one.
	listMarker = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)
)

// Enabled reports whether the bundle at root follows mokuroku: its root
// index.md has a 語彙 or Vocabulary heading.
func Enabled(root string) bool {
	_, ok := vocabSection(root)
	return ok
}

func vocabSection(root string) ([]string, bool) {
	raw, err := os.ReadFile(filepath.Join(root, "index.md")) //nolint:gosec // the bundle's own index
	if err != nil {
		return nil, false
	}
	var out []string
	in, found, fence := false, false, false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
		}
		if m := heading.FindStringSubmatch(line); m != nil && !fence {
			name := strings.ToLower(m[1])
			in = name == "語彙" || name == "vocabulary"
			found = found || in
			continue
		}
		if in {
			out = append(out, line)
		}
	}
	return out, found
}

// ReadVocabulary parses the root index's 語彙 section: list items holding
// +name and @name symbols, "key: a b" lines naming keys (the key "key" lists
// keys whose values are free, any other key lists its allowed values).
func ReadVocabulary(root string) Vocabulary {
	v := Vocabulary{Symbols: map[string]bool{}, Keys: map[string]bool{}, Values: map[string]map[string]bool{}}
	lines, _ := vocabSection(root)
	for _, line := range lines {
		f := Fields(listMarker.ReplaceAllString(line, ""))
		if len(f) == 0 {
			continue
		}
		if m := vocabKey.FindStringSubmatch(f[0]); m != nil {
			k := m[1]
			if k == "key" {
				for _, name := range f[1:] {
					v.Keys[strings.TrimSuffix(name, ":")] = true
				}
				continue
			}
			v.Keys[k] = true
			if v.Values[k] == nil {
				v.Values[k] = map[string]bool{}
			}
			for _, val := range f[1:] {
				v.Values[k][val] = true
			}
			continue
		}
		for _, w := range f {
			if isSymbol(w) {
				v.Symbols[w] = true
			}
		}
	}
	return v
}

// Fields splits on any whitespace, the full-width space included.
func Fields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '　' || r == '\n' || r == '\r'
	})
}

func isSymbol(w string) bool {
	return len(w) > 1 && (w[0] == '+' || w[0] == '@')
}

// Symbols returns the +name, @name and key:value words of text, in order.
func Symbols(text string) []string {
	var out []string
	for _, w := range Fields(text) {
		if isSymbol(w) || keyValue.MatchString(w) {
			out = append(out, w)
		}
	}
	return out
}

// IsSymbol reports whether a search term is a symbol (+name, @name or
// key:value), which matches a whole word of an entry rather than a substring.
func IsSymbol(term string) bool {
	return isSymbol(term) || keyValue.MatchString(term)
}

// KeyValue splits a key:value word.
func KeyValue(w string) (key, value string, ok bool) {
	m := keyValue.FindStringSubmatch(w)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// Entries returns the linking lines of index.md, whose bundle-relative path
// is indexRel, read from text. Links to URLs are skipped.
func Entries(indexRel, text string) []Entry {
	dir := path.Dir(indexRel)
	var out []Entry
	fence := false
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		m := entryLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		target := linkPath(m[2])
		if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
			continue
		}
		folder := strings.HasSuffix(target, "/") || path.Base(target) == "index.md" && target != "index.md" && target != "./index.md"
		var rel string
		if strings.HasPrefix(target, "/") {
			rel = path.Clean(strings.TrimPrefix(target, "/"))
		} else {
			rel = path.Clean(path.Join(dir, target))
		}
		if folder && path.Base(rel) == "index.md" {
			rel = path.Dir(rel)
		}
		e := Entry{Index: indexRel, Line: i + 1, Text: entryText(m[3])}
		if folder {
			e.Target = rel + "/"
		} else {
			e.Target = rel
		}
		e.Local = path.Dir(strings.TrimSuffix(e.Target, "/")) == dir
		out = append(out, e)
	}
	return out
}

func entryText(after string) string {
	after = strings.TrimSpace(after)
	for _, sep := range []string{"-", "–", "—", ":", "："} {
		if rest, ok := strings.CutPrefix(after, sep); ok {
			return strings.TrimSpace(rest)
		}
	}
	return after
}

// linkPath reduces a link destination to the path it names: <...> removed,
// a "title" dropped, #fragment and ?query cut, %XX decoded.
func linkPath(target string) string {
	target = strings.TrimSpace(target)
	if strings.HasPrefix(target, "<") {
		if end := strings.IndexByte(target, '>'); end != -1 {
			target = target[1:end]
		}
	} else if i := strings.IndexAny(target, " \t"); i != -1 {
		target = target[:i]
	}
	if i := strings.IndexAny(target, "#?"); i != -1 {
		target = target[:i]
	}
	if p, err := url.PathUnescape(target); err == nil {
		target = p
	}
	return target
}
