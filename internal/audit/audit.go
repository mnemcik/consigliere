// Package audit implements the read-only workspace scanners promoted from the
// shell helpers: area-tag counting and badge-color duplicate detection. Both
// read item metadata via internal/meta, which accepts YAML frontmatter or a
// `## Meta` block, and are deterministic and network-free.
package audit

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mnemcik/consigliere/internal/meta"
	"github.com/mnemcik/consigliere/internal/nofollow"
)

// TagCount is a tag and the area slugs carrying it.
type TagCount struct {
	Tag   string
	Areas []string
}

// Tags scans areas/*.md (excluding INDEX.md) for the `- **Tags:** a, b` Meta
// line, normalizes each tag to lowercase, and returns counts sorted by
// descending frequency then tag name. Ports area-tags.sh.
//
// An area file is read only when it is a regular file in a real areas
// folder, never through a link (areaFiles).
func Tags(root string) ([]TagCount, error) {
	byTag := map[string][]string{}
	for _, f := range areaFiles(root) {
		slug := strings.TrimSuffix(filepath.Base(f.rel), ".md")
		fields, err := f.read(root)
		if err != nil {
			continue
		}
		// internal/meta already trims and lower-cases each value.
		for _, tag := range fields.Tags {
			byTag[tag] = append(byTag[tag], slug)
		}
	}

	out := make([]TagCount, 0, len(byTag))
	for tag, areas := range byTag {
		sort.Strings(areas)
		out = append(out, TagCount{Tag: tag, Areas: areas})
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Areas) != len(out[j].Areas) {
			return len(out[i].Areas) > len(out[j].Areas)
		}
		return out[i].Tag < out[j].Tag
	})
	return out, nil
}

// ColorEntry is a single color assignment.
type ColorEntry struct {
	Color string
	File  string // workspace-relative path
}

// DupGroup is a color used by more than one item.
type DupGroup struct {
	Color string
	Files []string
}

// ColorReport summarizes badge-color usage across projects and areas.
type ColorReport struct {
	Assigned   []ColorEntry
	Missing    []string
	Duplicates []DupGroup
}

// ColorsCheck scans projects/*/README.md and areas/*.md (excluding INDEX.md)
// for the `**Color:** <name>` Meta field, reporting assignments, items without
// a color, and any color used by 2+ items. Ports colors-check.sh.
//
// A file is read only when it is a regular file reached through real
// directories: the projects and areas folders, the project folders and the
// files can come from a shared or cloned workspace, so a link at any of them
// is not followed (projectReadmes, areaFiles).
func ColorsCheck(root string) (ColorReport, error) {
	files := append(projectReadmes(root), areaFiles(root)...)
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })

	var rep ColorReport
	byColor := map[string][]string{}
	for _, f := range files {
		fields, err := f.read(root)
		if err != nil {
			continue
		}
		color := fields.Color
		if color == "" {
			rep.Missing = append(rep.Missing, f.rel)
			continue
		}
		rep.Assigned = append(rep.Assigned, ColorEntry{Color: color, File: f.rel})
		byColor[color] = append(byColor[color], f.rel)
	}
	sort.Slice(rep.Assigned, func(i, j int) bool {
		if rep.Assigned[i].Color != rep.Assigned[j].Color {
			return rep.Assigned[i].Color < rep.Assigned[j].Color
		}
		return rep.Assigned[i].File < rep.Assigned[j].File
	})

	colors := make([]string, 0, len(byColor))
	for c := range byColor {
		colors = append(colors, c)
	}
	sort.Strings(colors)
	for _, c := range colors {
		if len(byColor[c]) > 1 {
			rep.Duplicates = append(rep.Duplicates, DupGroup{Color: c, Files: byColor[c]})
		}
	}
	return rep, nil
}

// item is a file the scanners read: its path and its workspace-relative
// path.
type item struct {
	path string
	rel  string
}

// read returns the item's metadata. The file is opened under root with
// nofollow.OpenUnder, so a link at a folder on the way or at the file is
// refused rather than followed, and a FIFO doesn't block.
func (it item) read(root string) (meta.Fields, error) {
	f, err := nofollow.OpenUnder(root, it.rel)
	if err != nil {
		return meta.Fields{}, err
	}
	defer func() { _ = f.Close() }()
	return meta.Parse(f)
}

// projectReadmes lists the README.md entries of the folders in root's
// projects folder, as projects/*/README.md would, but only in a projects
// folder and project folders that are real directories, never links. A
// README that is a link or another non-regular entry is listed and then
// refused when read (item.read), as an unreadable file always was.
func projectReadmes(root string) []item {
	dir := filepath.Join(root, "projects")
	if !nofollow.IsDir(dir) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []item
	for _, e := range entries {
		if !nofollow.IsDir(filepath.Join(dir, e.Name())) {
			continue
		}
		path := filepath.Join(dir, e.Name(), "README.md")
		if _, err := os.Lstat(path); err != nil {
			continue
		}
		out = append(out, item{
			path: path,
			rel:  filepath.Join("projects", e.Name(), "README.md"),
		})
	}
	return out
}

// areaFiles lists the *.md entries of root's areas folder other than
// INDEX.md, as areas/*.md would, but only in an areas folder that is a real
// directory, never a link. An entry that is a link or another non-regular
// entry is listed and then refused when read (item.read), as an unreadable
// file always was.
func areaFiles(root string) []item {
	dir := filepath.Join(root, "areas")
	if !nofollow.IsDir(dir) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []item
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".md" || e.Name() == "INDEX.md" {
			continue
		}
		out = append(out, item{
			path: filepath.Join(dir, e.Name()),
			rel:  filepath.Join("areas", e.Name()),
		})
	}
	return out
}
