// Package search filters concepts in a bundle by tag, type, or body text.
package search

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/Mokkori-Tom/toji/internal/bundle"
	"github.com/Mokkori-Tom/toji/internal/cloud"
	"github.com/Mokkori-Tom/toji/internal/concept"
	"github.com/Mokkori-Tom/toji/internal/mokuroku"
	"github.com/Mokkori-Tom/toji/internal/validate"
)

// Filters holds optional filter criteria. Empty fields match everything.
type Filters struct {
	Tag   string   // match if concept has this tag
	Type  string   // match if concept frontmatter type equals this
	Text  string   // match if text appears in title, description, or body (case-insensitive)
	Terms []string // match if every term appears in title, description, or body; split on whitespace
	// Meta limits text matching to the title, description, tags and the
	// index.md entries that link to the concept; the body is not searched.
	Meta bool `json:",omitempty"`
	// Mokuroku reads the bundle as a mokuroku (see package mokuroku).
	Mokuroku bool `json:",omitempty"`
}

// Search returns concepts matching all provided filters.
// Empty filters return all concepts.
//
// With Filters.Mokuroku (see package mokuroku) the index.md line of each item
// is part of what is searched, items that are not pages (a PDF, an image)
// are returned too (concept.File), a term written as a symbol (+name, @name,
// key:value) matches a whole symbol of the line, and --tag and --type also
// match the line's +tag and type:value.
func Search(b *bundle.Bundle, f Filters) []*concept.Concept {
	terms := f.terms()
	cat := readCatalog(b, f.Mokuroku)
	entries := cat.text
	if !cat.on && f.Meta && len(terms) > 0 {
		entries = IndexEntries(b)
	}
	var symbols, plain []string
	for _, t := range terms {
		if cat.on && mokuroku.IsSymbol(t) {
			symbols = append(symbols, t)
		} else {
			plain = append(plain, t)
		}
	}
	var results []*concept.Concept
	for _, c := range append(append([]*concept.Concept{}, b.Concepts...), cat.files...) {
		entry := entries[c.ID]
		if !matchTag(c, f.Tag) && !(cat.on && f.Tag != "" && hasSymbol(entry, "+"+Fold(f.Tag))) {
			continue
		}
		if !matchType(c, f.Type) && !(cat.on && f.Type != "" && hasSymbol(entry, "type:"+Fold(f.Type))) {
			continue
		}
		if !allSymbols(entry, symbols) {
			continue
		}
		if f.Meta || c.File {
			if !containsAll(Fold(metaText(c, entry)), plain) {
				continue
			}
		} else if !matchTerms(c, entry, plain) {
			continue
		}
		results = append(results, c)
	}
	return results
}

// catalog is what the index.md lines of a mokuroku bundle say.
type catalog struct {
	on    bool
	text  map[string]string  // line text by concept ID, or by path for an item that is not a page
	files []*concept.Concept // items that are not pages
}

func readCatalog(b *bundle.Bundle, on bool) catalog {
	cat := catalog{on: on, text: map[string]string{}}
	if !cat.on {
		return cat
	}
	seen := map[string]bool{}
	for _, r := range b.Reserved {
		if !strings.EqualFold(path.Base(r.ID), "index") {
			continue
		}
		for _, e := range mokuroku.Entries(r.ID+".md", r.Body) {
			if strings.HasSuffix(e.Target, "/") || strings.HasPrefix(e.Target, "..") {
				continue
			}
			id := norm.NFC.String(e.Target)
			if strings.EqualFold(path.Ext(id), ".md") {
				id = concept.ConceptID(e.Target)
			} else if !seen[id] {
				abs := filepath.Join(b.Root, filepath.FromSlash(e.Target))
				if _, err := os.Lstat(abs); err != nil {
					continue
				}
				seen[id] = true
				c := &concept.Concept{ID: id, Path: abs, File: true}
				c.Frontmatter.Title = path.Base(id)
				cat.files = append(cat.files, c)
			}
			if cat.text[id] == "" {
				cat.text[id] = e.Text
			}
		}
	}
	sort.Slice(cat.files, func(i, j int) bool { return cat.files[i].ID < cat.files[j].ID })
	return cat
}

// hasSymbol reports whether the line holds the folded symbol as a whole word.
func hasSymbol(entry, folded string) bool {
	for _, w := range mokuroku.Symbols(entry) {
		if Fold(w) == folded {
			return true
		}
	}
	return false
}

func allSymbols(entry string, folded []string) bool {
	for _, s := range folded {
		if !hasSymbol(entry, s) {
			return false
		}
	}
	return true
}

// Line is one body line that contains at least one search term.
type Line struct {
	Number int    `json:"line"` // 1-based line number in the file
	Text   string `json:"text"`
}

// Hit is a search result with the lines that matched.
type Hit struct {
	Concept *concept.Concept
	Lines   []Line
	// Summary is set in Meta mode, and in a mokuroku bundle: the
	// frontmatter description, else the text of the index.md entry that
	// links to the concept (in a mokuroku, the entry first).
	Summary string
	inTitle bool
}

// Find runs Search and, when text terms are given, attaches the matching
// lines and ranks results: concepts whose title holds every term first, then
// by number of matching lines, then by ID. Without terms the ID order of
// Search is kept. In Meta mode no file is read again: each hit carries a
// Summary instead of matching lines.
func Find(b *bundle.Bundle, f Filters) []Hit {
	terms := f.terms()
	results := Search(b, f)
	cat := readCatalog(b, f.Mokuroku)
	entries := cat.text
	if !cat.on && f.Meta {
		entries = IndexEntries(b)
	}
	hits := make([]Hit, 0, len(results))
	for _, c := range results {
		h := Hit{Concept: c}
		if cat.on {
			// The line is where a mokuroku keeps the summary.
			h.Summary = entries[c.ID]
			if h.Summary == "" {
				h.Summary = c.Frontmatter.Description
			}
		}
		if f.Meta || c.File {
			if !cat.on {
				h.Summary = c.Frontmatter.Description
				if h.Summary == "" {
					h.Summary = entries[c.ID]
				}
			}
			if len(terms) > 0 {
				h.inTitle = containsAll(Fold(c.DisplayTitle()), terms)
			}
		} else if len(terms) > 0 {
			if !c.Offline {
				h.Lines = matchLines(c.Path, terms)
			}
			h.inTitle = containsAll(Fold(c.DisplayTitle()), terms)
		}
		hits = append(hits, h)
	}
	if len(terms) > 0 {
		sort.SliceStable(hits, func(i, j int) bool {
			if hits[i].inTitle != hits[j].inTitle {
				return hits[i].inTitle
			}
			return len(hits[i].Lines) > len(hits[j].Lines)
		})
	}
	return hits
}

// terms returns the folded, non-empty text terms used for matching. Text is
// one phrase, as upstream. Each entry of Terms is split on whitespace,
// including the full-width space a Japanese IME types, so "ファン　電力"
// passed as one argument still means two terms.
func (f Filters) terms() []string {
	var out []string
	if t := strings.TrimSpace(Fold(f.Text)); t != "" {
		out = append(out, t)
	}
	for _, t := range f.Terms {
		out = append(out, strings.Fields(Fold(t))...)
	}
	return out
}

// FoldedTerms is the exported form of terms, for callers that highlight hits.
func (f Filters) FoldedTerms() []string { return f.terms() }

func matchTag(c *concept.Concept, tag string) bool {
	if tag == "" {
		return true
	}
	for _, t := range c.Frontmatter.Tags {
		if Fold(t) == Fold(tag) {
			return true
		}
	}
	return false
}

func matchType(c *concept.Concept, typ string) bool {
	if typ == "" {
		return true
	}
	return strings.EqualFold(c.Frontmatter.Type, typ)
}

// matchTerms reports whether every term appears in the title, description,
// body, or the index.md line (entry, in a mokuroku bundle). Terms are
// already folded.
func matchTerms(c *concept.Concept, entry string, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	fm := c.Frontmatter
	return containsAll(Fold(c.DisplayTitle()+"\n"+fm.Description+"\n"+entry+"\n"+c.Body), terms)
}

// metaText is what Meta mode matches against: title, description, tags and
// the concept's index.md entry.
func metaText(c *concept.Concept, entry string) string {
	fm := c.Frontmatter
	return c.DisplayTitle() + "\n" + fm.Description + "\n" + strings.Join(fm.Tags, "\n") + "\n" + entry
}

// IndexEntries maps concept IDs to the text that the bundle's index.md files
// write beside their links, "- [Title](./page.md) - one-line summary"
// giving "one-line summary". Links into folders and to missing pages are
// skipped; when several entries link to one page, the first non-empty wins.
func IndexEntries(b *bundle.Bundle) map[string]string {
	out := make(map[string]string)
	for _, r := range b.Reserved {
		if !strings.EqualFold(path.Base(r.ID), "index") {
			continue
		}
		for _, line := range strings.Split(r.Body, "\n") {
			links := validate.ExtractLinks(line)
			if len(links) != 1 || links[0].Wiki {
				continue
			}
			id := validate.ResolveLink(r.ID, links[0])
			if id == "" || !b.HasConcept(id) || out[id] != "" {
				continue
			}
			out[id] = entryText(line, links[0].Target)
		}
	}
	return out
}

// entryText returns what follows the link to target on an index line, with
// the " - " or ": " separator removed.
func entryText(line, target string) string {
	_, after, ok := strings.Cut(line, "("+target+")")
	if !ok {
		return ""
	}
	// Table rows from toji index: "| [Title](page.md) | Type | Summary |".
	after = strings.Trim(strings.TrimSpace(after), "| ")
	for _, sep := range []string{"-", "–", "—", ":", "："} {
		if rest, ok := strings.CutPrefix(after, sep); ok {
			return strings.TrimSpace(rest)
		}
	}
	return after
}

func containsAll(folded string, terms []string) bool {
	for _, t := range terms {
		if !strings.Contains(folded, t) {
			return false
		}
	}
	return true
}

// matchLines returns the body lines of the file at path that contain any of
// the folded terms, numbered as in the file so an editor can jump to them.
func matchLines(path string, terms []string) []Line {
	raw, err := cloud.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimPrefix(string(raw), "\uFEFF"), "\n")
	start := 0
	if len(lines) > 0 && strings.TrimRight(lines[0], "\r") == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimRight(lines[i], "\r") == "---" {
				start = i + 1
				break
			}
		}
	}
	var out []Line
	for i := start; i < len(lines); i++ {
		text := strings.TrimRight(lines[i], "\r")
		folded := Fold(text)
		for _, t := range terms {
			if strings.Contains(folded, t) {
				out = append(out, Line{Number: i + 1, Text: text})
				break
			}
		}
	}
	return out
}
