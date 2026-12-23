// Package icon loads receiver artwork and validates untrusted image uploads.
package icon

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/containeroo/echo/icons"
	"github.com/containeroo/echo/pkg/ascii"
)

const (
	// maxIconIDLength defines the max icon i d length.
	maxIconIDLength = 64
)

// Custom identifies a receiver-owned uploaded image rather than a catalog entry.
const Custom = "custom"

// Icon describes one catalog entry.
type Icon struct {
	// ID is the stable filename stem.
	ID string
	// Name is the human-readable label.
	Name string
}

// Catalog holds immutable startup-loaded icon data.
type Catalog struct {
	// images maps identifiers to the exact image bytes.
	images map[string][]byte
	// entries lists selectable catalog icons in alphabetical order.
	entries []Icon
}

// Load loads embedded icons and additional validated SVGs without overriding built-ins.
func Load(directory string) (*Catalog, error) {
	c := &Catalog{images: make(map[string][]byte)}

	if err := c.load(icons.Assets, true); err != nil {
		return nil, err
	}

	if directory != "" {
		if err := c.load(os.DirFS(directory), false); err != nil {
			return nil, fmt.Errorf("load icon directory: %w", err)
		}
	}
	slices.SortFunc(c.entries, func(a, b Icon) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })

	return c, nil
}

// load reads bounded regular SVG files from one source.
func (c *Catalog) load(source fs.FS, trusted bool) error {
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if path.Ext(entry.Name()) != ".svg" {
			continue
		}

		if err := c.loadEntry(source, entry, trusted); err != nil {
			return err
		}
	}
	return nil
}

// loadEntry validates one icon filename and its content before adding it to the catalog.
func (c *Catalog) loadEntry(source fs.FS, entry fs.DirEntry, trusted bool) error {
	id := strings.TrimSuffix(entry.Name(), ".svg")
	if !validID(id) || id == Custom {
		return fmt.Errorf("invalid icon filename %q", entry.Name())
	}

	if _, ok := c.images[id]; ok {
		return fmt.Errorf("duplicate icon %q", id)
	}

	info, err := entry.Info()
	if err != nil {
		return err
	}

	if !info.Mode().IsRegular() || info.Size() > MaxSVGBytes {
		return fmt.Errorf("invalid or oversized icon %q", id)
	}

	data, err := fs.ReadFile(source, entry.Name())
	if err != nil {
		return err
	}

	if !trusted {
		if _, err := ValidateSVG(data); err != nil {
			return fmt.Errorf("icon %q: %w", id, err)
		}
	}
	c.images[id] = data
	c.entries = append(c.entries, Icon{ID: id, Name: displayName(id)})
	return nil
}

// validID allows only bounded lower-case filename stems.
func validID(id string) bool {
	return id != "" &&
		len(id) <= maxIconIDLength &&
		ascii.All(id, ascii.IsLowerAlphanumeric[byte], "-") &&
		!strings.HasPrefix(id, "-") &&
		!strings.HasSuffix(id, "-")
}

// displayName derives a readable label from a filename stem.
func displayName(id string) string {
	words := strings.Split(id, "-")
	for i, word := range words {
		if word != "" {
			// Validated icon IDs are ASCII, so the first byte is a complete character.
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}

	return strings.Join(words, " ")
}

// Icons returns an independent copy of the catalog entries.
func (c *Catalog) Icons() []Icon { return slices.Clone(c.entries) }

// Contains reports whether an icon identifier is installed.
func (c *Catalog) Contains(id string) bool {
	_, ok := c.images[id]
	return ok
}

// Label returns the display name of an installed icon or an empty string.
func (c *Catalog) Label(id string) string {
	if !c.Contains(id) {
		return ""
	}
	return displayName(id)
}

// Image returns a defensive copy of the named catalog artwork.
func (c *Catalog) Image(id string) ([]byte, bool) {
	data, ok := c.images[id]
	return slices.Clone(data), ok
}
