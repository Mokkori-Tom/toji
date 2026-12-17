// Package mokuroku reads a folder kept by the mokuroku (目録) rules: each
// folder's index.md lists everything in the folder, one line per item,
// "- [name](./path) - summary +project @context key:value", and that line,
// not the item's frontmatter, is where its summary and attributes live.
// The +name and @name symbols of a line must be among those that occur
// anywhere in the parent folder's index.md, on a linking line or not; the
// folder it is read from is the root, whose own lines are free.
// See https://github.com/Mokkori-Tom/mokuroku.
package mokuroku

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Entry is one line of a folder's index.md that links to an item.
type Entry struct {
	Index  string // bundle-relative path of the index.md, slash-separated
	Line   int    // 1-based line number in the index.md
	Target string // bundle-relative path the link names, slash-separated; a folder ends in "/"
	Text   string // the line after the link, separator removed: summary and symbols
	Local  bool   // the target is in the index's own folder (not deeper, not elsewhere)
}

var (
	entryLine = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[([^\]]*)\]\(([^)]*)\)(.*)$`)
	keyValue  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):(\S+)$`)
)

// Fields splits on any whitespace, the full-width space included.
func Fields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '　' || r == '\n' || r == '\r'
	})
}

// isSymbol reports whether w is +name or @name. The name must start with a
// letter, so prose such as "+10.0%" or a trailing "+…" is not a symbol.
func isSymbol(w string) bool {
	if len(w) < 2 || (w[0] != '+' && w[0] != '@') {
		return false
	}
	r, _ := utf8.DecodeRuneInString(w[1:])
	return unicode.IsLetter(r)
}

// Symbols returns the +name, @name and key:value words of text, in order.
func Symbols(text string) []string {
	var out []string
	for _, w := range Fields(text) {
		if IsSymbol(w) {
			out = append(out, w)
		}
	}
	return out
}

// Tags returns the +name and @name words of text: the symbols a parent's
// line passes down to the folder it lists.
func Tags(text string) []string {
	var out []string
	for _, w := range Fields(text) {
		if isSymbol(w) {
			out = append(out, w)
		}
	}
	return out
}

// IndexTags returns the +name and @name words of every line of an index.md,
// linking or not, outside fenced code blocks: the symbols it passes down.
func IndexTags(text string) []string {
	var out []string
	fence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
			continue
		}
		if !fence {
			out = append(out, Tags(line)...)
		}
	}
	return out
}

// IsSymbol reports whether a search term is a symbol (+name, @name or
// key:value), which matches a whole word of an entry rather than a substring.
func IsSymbol(term string) bool {
	return isSymbol(term) || isKeyValue(term)
}

// isKeyValue reports whether w is key:value; a URL (https://...) is not.
func isKeyValue(w string) bool {
	return keyValue.MatchString(w) && !strings.Contains(w, "://")
}

// KeyValue splits a key:value word.
func KeyValue(w string) (key, value string, ok bool) {
	m := keyValue.FindStringSubmatch(w)
	if m == nil || strings.Contains(w, "://") {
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
