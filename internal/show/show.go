// Package show retrieves a single concept from a bundle for display.
package show

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Mokkori-Tom/toji/internal/bundle"
	"github.com/Mokkori-Tom/toji/internal/concept"
)

// Show returns the concept with the given ID from the bundle, or the
// index.md or log.md with that ID ("notes/index", "log"), so that they can be
// read and added to like pages: in a mokuroku they are what is written most.
// Returns an error if nothing has the ID.
func Show(b *bundle.Bundle, conceptID string) (*concept.Concept, error) {
	c := b.Get(conceptID)
	if c == nil {
		c = b.GetReserved(conceptID)
	}
	if c == nil {
		// An index.md or log.md left unread by TOJI_CLOUD=all is still
		// shown when asked for by name.
		p := filepath.Join(b.Root, filepath.FromSlash(conceptID)+".md")
		if concept.ReservedNames[strings.ToLower(filepath.Base(p))] {
			if rc, err := concept.ParseLenient(p, conceptID+".md"); err == nil {
				return rc, nil
			}
		}
		return nil, fmt.Errorf("concept not found: %s", conceptID)
	}
	if c.Offline {
		// A page held only in the cloud was left unread when the bundle
		// was loaded; asked for by name, it is read (and so downloaded).
		return concept.ParseLenient(c.Path, c.ID+".md")
	}
	return c, nil
}

// File parses the concept document at path directly, without loading the
// bundle. Its ID is the path relative to root when the file lies inside root,
// else the file name without .md. A file without (or with broken)
// frontmatter is returned with FrontmatterErr set, so plain markdown can
// still be read.
func File(path, root string) (*concept.Concept, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	rel := filepath.Base(abs)
	if absRoot, err := filepath.Abs(root); err == nil {
		if r, err := filepath.Rel(absRoot, abs); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			rel = r
		}
	}
	c, err := concept.ParseLenient(abs, rel)
	if err != nil {
		return nil, err
	}
	return c, nil
}
