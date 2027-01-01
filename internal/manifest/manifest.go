// Package manifest tracks the framework-managed artifacts in a Consigliere
// workspace — the CLAUDE.md sections, framework notes and .claude/ files that
// `cg` owns — so `cg sync` can distinguish what `cg` last wrote from what the
// user has since changed.
//
// It records, per managed artifact, a content hash of what `cg` last wrote plus
// the framework version, in `.cg/manifest.json`. This is durable workspace
// state (committed, not gitignored): it must survive a re-clone so `cg sync`
// can reconcile content after the binary self-updates.
//
// Scope: this is the *content* side of upgrades. Replacing the `cg` binary
// itself is a separate concern (`cg update`, the release pipeline). The
// ownership contract and reconcile model are documented in docs/workspace-sync.md.
package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mnemcik/consigliere/internal/jsonx"
)

const (
	// Dir is the workspace-relative directory holding cg-managed state.
	Dir = ".cg"
	// File is the manifest filename within Dir.
	File = "manifest.json"
	// SchemaVersion is the manifest format version; bump on incompatible changes.
	SchemaVersion = 1
)

// Artifact records what `cg` last wrote for one managed artifact.
type Artifact struct {
	// Hash is the SHA-256 (hex) of the artifact's canonical content as `cg`
	// last wrote it. For a CLAUDE.md section this is the inner content between
	// the section's sentinel markers, with surrounding newlines trimmed.
	Hash string `json:"hash"`
}

// Manifest is the set of framework-managed artifacts in a workspace.
type Manifest struct {
	SchemaVersion    int    `json:"schemaVersion"`
	FrameworkVersion string `json:"frameworkVersion"`
	// Sections maps a CLAUDE.md sentinel section id to its artifact record.
	Sections map[string]Artifact `json:"sections"`
	// Notes maps a workspace-relative framework-note path to its artifact
	// record. Empty until the load-on-demand project ships framework notes.
	Notes map[string]Artifact `json:"notes"`
	// Files maps a workspace-relative path under .claude/ (a skill, slash
	// command, hook wrapper or the status line) to its artifact record. The
	// hash covers the whole file, frontmatter included: a skill's `name:` and
	// `description:` are framework content, not workspace decoration. Absent
	// in manifests written before cg tracked these files; `cg sync` then
	// records each one the first time it can prove the file is unedited.
	Files map[string]Artifact `json:"files,omitempty"`
}

// sectionStartRe matches a framework-section start sentinel and captures its id.
// Only `cg:section` blocks are framework-managed; `user:section` blocks are the
// user's and are deliberately never parsed here.
var sectionStartRe = regexp.MustCompile(`(?m)^<!-- cg:section:start=([a-z0-9-]+) -->[ \t]*$`)

// HashContent returns the SHA-256 (hex) of s with CRLF line endings
// normalised to LF. Git for Windows checks text out with CRLF by default, so
// the same file reads differently from one checkout to the next; ignoring the
// line ending keeps an untouched file recognisable as cg's. LF content hashes
// exactly as before, so recorded hashes stay valid.
func HashContent(s string) string {
	sum := sha256.Sum256([]byte(LF(s)))
	return hex.EncodeToString(sum[:])
}

// LF returns s with CRLF line endings replaced by LF.
func LF(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// AllCRLF reports whether every line of s ends in CRLF, as a CRLF checkout
// writes it. A file with only some CRLF lines is not one: rewriting all of it
// would turn a stray line into a whole-file change.
func AllCRLF(s string) bool {
	n := strings.Count(s, "\n")
	return n > 0 && strings.Count(s, "\r\n") == n
}

// CRLF returns s, which has LF line endings, with CRLF ones instead.
func CRLF(s string) string {
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// cutLine splits s at the first newline, returning the line without it and the
// remainder. At EOF the whole of s is the line and rest is empty.
func cutLine(s string) (line, rest string) {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// isFrontmatterDelim reports whether a line is a `---` delimiter, tolerating a
// CRLF line ending.
func isFrontmatterDelim(line string) bool {
	return strings.TrimRight(line, "\r") == "---"
}

// SplitFrontmatter separates a leading YAML frontmatter block from the rest of
// a markdown document. Only a delimiter on the very first line opens
// frontmatter, so a horizontal rule mid-document is never mistaken for one.
// When there is none -- including an unterminated block, or an opening
// delimiter with nothing after it -- fm is empty and body is s unchanged.
//
// It is line-based rather than index arithmetic, and lossless: fm+body == s.
// Both LF and CRLF endings are accepted, and the closing delimiter may sit at
// EOF with no trailing newline.
func SplitFrontmatter(s string) (fm, body string) {
	first, rest := cutLine(s)
	if !isFrontmatterDelim(first) {
		return "", s
	}
	// An opening delimiter with no following line is just a document that
	// happens to start with a horizontal rule.
	if rest == "" && !strings.HasSuffix(s, "\n") {
		return "", s
	}
	for rest != "" {
		line, next := cutLine(rest)
		if isFrontmatterDelim(line) {
			return s[:len(s)-len(next)], next
		}
		rest = next
	}
	return "", s
}

// HashBody returns the SHA-256 (hex) of s with any leading YAML frontmatter
// removed.
//
// Framework notes are tracked by content hash so `cg sync` can tell an
// untouched artifact from a user-edited one. Hashing the frontmatter too would
// make any locally-added property -- a tag, a generated `title:`, anything a
// workspace derives for its editor -- read as drift on every single sync, and
// there is no way for the user to resolve that short of deleting the property.
// The body is what the framework actually owns; frontmatter on a framework note
// belongs to the workspace.
func HashBody(s string) string {
	_, body := SplitFrontmatter(s)
	// Strip only the single blank line that separated the block. Trimming more
	// than that would break backward compatibility: manifests written by older
	// versions hold a full-content hash, and for a note with no frontmatter
	// HashBody must still equal HashContent(s) exactly, or every previously
	// recorded note would read as drifted on the first sync after upgrading.
	// Removing just the separator also makes the with- and without-frontmatter
	// forms of the same note hash identically, which is the point.
	body = strings.TrimPrefix(body, "\r\n")
	body = strings.TrimPrefix(body, "\n")
	return HashContent(body)
}

// ParseSections extracts every framework `cg:section` block from CLAUDE.md
// content, returning a map of section id to its inner content (surrounding
// newlines trimmed). A start marker with no matching end marker is skipped.
// Content with CRLF line endings is read as LF, and the sections come back
// with LF.
func ParseSections(content string) map[string]string {
	content = LF(content)
	out := make(map[string]string)
	for _, m := range sectionStartRe.FindAllStringSubmatchIndex(content, -1) {
		id := content[m[2]:m[3]]
		afterStart := content[m[1]:]
		endMarker := fmt.Sprintf("<!-- cg:section:end=%s -->", id)
		idx := strings.Index(afterStart, endMarker)
		if idx < 0 {
			continue
		}
		out[id] = strings.Trim(afterStart[:idx], "\n")
	}
	return out
}

// ReplaceSection rewrites the inner body of the framework `cg:section` with the
// given id, preserving the sentinel markers and the single newline padding the
// other sections use. It returns the new content and whether the section was
// found. The sentinels themselves are never altered.
func ReplaceSection(content, id, newInner string) (string, bool) {
	startMarker := fmt.Sprintf("<!-- cg:section:start=%s -->", id)
	endMarker := fmt.Sprintf("<!-- cg:section:end=%s -->", id)
	startIdx := strings.Index(content, startMarker)
	if startIdx < 0 {
		return content, false
	}
	afterStart := startIdx + len(startMarker)
	rel := strings.Index(content[afterStart:], endMarker)
	if rel < 0 {
		return content, false
	}
	endIdx := afterStart + rel
	rebuilt := content[:afterStart] + "\n" + newInner + "\n" + content[endIdx:]
	return rebuilt, true
}

// AppendSection appends a new framework `cg:section` block (markers + inner body)
// to the end of content, separated from the preceding text by a blank line and
// terminated with a trailing newline. Use it to insert a section the workspace
// does not yet have.
func AppendSection(content, id, inner string) string {
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	block := fmt.Sprintf("\n<!-- cg:section:start=%s -->\n%s\n<!-- cg:section:end=%s -->\n", id, inner, id)
	return content + block
}

// FromCLAUDE builds a Manifest from CLAUDE.md content at the given framework
// version. Notes are initialized empty; they are registered by the projects
// that ship framework notes.
func FromCLAUDE(claudeMD, frameworkVersion string) *Manifest {
	sections := make(map[string]Artifact)
	for id, inner := range ParseSections(claudeMD) {
		sections[id] = Artifact{Hash: HashContent(inner)}
	}
	return &Manifest{
		SchemaVersion:    SchemaVersion,
		FrameworkVersion: frameworkVersion,
		Sections:         sections,
		Notes:            make(map[string]Artifact),
	}
}

// NotesFromFS walks fsys — a tree of framework notes — and returns a manifest
// note map keyed by workspace-relative path. Each key is destPrefix joined with
// the note's path within fsys (forward-slash separated, matching the manifest's
// portable path convention); the value records a SHA-256 hash of the note's
// content as the framework ships it.
//
// Directories and dotfiles (any path element whose base name begins with ".")
// are skipped, so VCS/editor artifacts like `.gitkeep` — which keep the
// otherwise-empty framework-notes directory present in the embed tree — never
// become managed notes. The result is a non-nil (possibly empty) map.
func NotesFromFS(fsys fs.FS, destPrefix string) (map[string]Artifact, error) {
	out := make(map[string]Artifact)
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			// Prune hidden directories entirely so files nested under them (whose
			// own names aren't dot-prefixed) are not registered. The root "." is
			// a directory too, but must not be skipped.
			if p != "." && strings.HasPrefix(path.Base(p), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(path.Base(p), ".") {
			return nil // dotfile (e.g. .gitkeep)
		}
		data, rerr := fs.ReadFile(fsys, p)
		if rerr != nil {
			return rerr
		}
		out[path.Join(destPrefix, p)] = Artifact{Hash: HashBody(string(data))}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Path returns the manifest path for a workspace directory.
func Path(dir string) string {
	return filepath.Join(dir, Dir, File)
}

// Save writes the manifest to .cg/manifest.json under dir, creating .cg/ if needed.
func (m *Manifest) Save(dir string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling manifest: %w", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Join(dir, Dir), 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", Dir, err)
	}
	if err := os.WriteFile(Path(dir), data, 0o644); err != nil {
		return fmt.Errorf("writing manifest: %w", err)
	}
	return nil
}

// Load reads the manifest from dir. It returns (nil, nil) if none exists.
func Load(dir string) (*Manifest, error) {
	data, err := os.ReadFile(Path(dir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return Parse(data)
}

// Parse reads a manifest from data.
func Parse(data []byte) (*Manifest, error) {
	var m Manifest
	if err := jsonx.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parsing manifest: %w", err)
	}
	// Callers add to these, and a file can lack them.
	if m.Sections == nil {
		m.Sections = map[string]Artifact{}
	}
	if m.Notes == nil {
		m.Notes = map[string]Artifact{}
	}
	return &m, nil
}
