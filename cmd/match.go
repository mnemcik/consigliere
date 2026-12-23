package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(matchCmd)
}

var matchCmd = &cobra.Command{
	Use:   "match [prompt]",
	Short: "Match a prompt to an existing project",
	Long:  "Match a user prompt against the project index to find the best matching project. Returns structured output for programmatic use.",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runMatch,
}

type project struct {
	Name   string
	Status string
	Areas  string
	Folder string
	// Section is the text of the nearest `## ` heading above the row's
	// table (e.g. "Active Projects"), or "" when the table has none.
	Section string
}

func runMatch(cmd *cobra.Command, args []string) error {
	prompt := strings.Join(args, " ")
	promptLower := strings.ToLower(prompt)

	dir, err := os.Getwd()
	if err != nil {
		return err
	}

	// Guard: verify workspace
	cfg, err := workspace.Detect(dir)
	if err != nil {
		_, _ = fmt.Fprintln(stdout(), "NO_MATCH: Error reading .cg.json")
		return nil
	}
	if cfg == nil {
		_, _ = fmt.Fprintln(stdout(), "NO_MATCH: Not a Consigliere workspace. Run `cg init` to set one up.")
		return nil
	}

	// Read project index
	indexPath := indexProjectsPath
	if p, ok := cfg.Indexes[dirProjects]; ok {
		indexPath = p
	}

	projects, err := parseProjectIndex(dir, indexPath)
	if err != nil || len(projects) == 0 {
		_, _ = fmt.Fprintln(stdout(), "NO_MATCH: Project index not found or empty.")
		return nil
	}

	// Score each project
	type scored struct {
		project project
		score   int
	}
	var candidates []scored

	promptWords := tokenize(promptLower)

	for _, p := range projects {
		// A row with no folder names no project folder to work in.
		if p.Folder == "" {
			continue
		}
		score := 0
		nameLower := strings.ToLower(p.Name)
		folderLower := strings.ToLower(p.Folder)
		areasLower := strings.ToLower(p.Areas)

		// Exact name contained in prompt (highest signal); an empty name
		// would be contained in every prompt.
		if nameLower != "" && strings.Contains(promptLower, nameLower) {
			score += 100
		}

		// Folder slug match
		if strings.Contains(promptLower, folderLower) {
			score += 80
		}

		// Area slug match
		areaSlugs := extractAreaSlugs(areasLower)
		for _, slug := range areaSlugs {
			if strings.Contains(promptLower, slug) {
				score += 40
			}
		}

		// Keyword overlap (words from project name found in prompt)
		nameWords := tokenize(nameLower)
		matchedWords := 0
		for _, w := range nameWords {
			if len(w) < 3 {
				continue // skip short words (a, the, for, etc.)
			}
			for _, pw := range promptWords {
				if w == pw {
					matchedWords++
					break
				}
			}
		}
		if len(nameWords) > 0 && matchedWords > 0 {
			// Score based on proportion of name words matched
			score += matchedWords * 20
		}

		if score > 0 {
			candidates = append(candidates, scored{project: p, score: score})
		}
	}

	if len(candidates) == 0 {
		truncated := prompt
		if len(truncated) > 50 {
			truncated = truncated[:50] + "..."
		}
		_, _ = fmt.Fprintf(stdout(), "NO_MATCH: No project matches the prompt \"%s\"\n", session.Neutralise(truncated))
		// Every project row, so the /match-project fallback can match by
		// meaning without reading the index itself.
		for i := range projects {
			if projects[i].Folder == "" {
				continue
			}
			p := printable(&projects[i])
			_, _ = fmt.Fprintf(stdout(), "PROJECT: %s | SLUG: %s | PATH: projects/%s/ | STATUS: %s\n",
				p.Name, p.Folder, p.Folder, p.Status)
		}
		return nil
	}

	// Sort by score descending (simple bubble sort, small list)
	for i := 0; i < len(candidates); i++ {
		for j := i + 1; j < len(candidates); j++ {
			if candidates[j].score > candidates[i].score {
				candidates[i], candidates[j] = candidates[j], candidates[i]
			}
		}
	}

	// Clear winner: top score is significantly higher than second
	if len(candidates) == 1 || candidates[0].score > candidates[1].score*2 {
		p := printable(&candidates[0].project)
		_, _ = fmt.Fprintf(stdout(), "MATCH: %s\n", p.Name)
		_, _ = fmt.Fprintf(stdout(), "SLUG: %s\n", p.Folder)
		_, _ = fmt.Fprintf(stdout(), "PATH: projects/%s/\n", p.Folder)
		_, _ = fmt.Fprintf(stdout(), "STATUS: %s\n", p.Status)
		return nil
	}

	// Ambiguous: show top candidates
	limit := 3
	if len(candidates) < limit {
		limit = len(candidates)
	}
	_, _ = fmt.Fprintf(stdout(), "AMBIGUOUS: %d candidates\n", limit)
	for i := 0; i < limit; i++ {
		p := printable(&candidates[i].project)
		_, _ = fmt.Fprintf(stdout(), "CANDIDATE: %s | SLUG: %s | PATH: projects/%s/ | STATUS: %s\n",
			p.Name, p.Folder, p.Folder, p.Status)
		// The README's first lines, so the /match-project fallback can tell
		// the candidates apart without reading the file itself.
		for _, line := range readmeHead(dir, candidates[i].project.Folder) {
			_, _ = fmt.Fprintf(stdout(), "README: %s\n", line)
		}
	}

	return nil
}

// readmeHeadLines is how many lines of a candidate's README cg match prints,
// and readmeLineRunes how many characters of each.
const (
	readmeHeadLines = 10
	readmeLineRunes = 200
	// readmeLinePrefix is how many bytes of a line are kept before the cut:
	// enough for readmeLineRunes characters of up to four bytes each, so a
	// character split at the end of the prefix falls after the cut.
	readmeLinePrefix = 4*readmeLineRunes + 3
	// readmeReadLimit bounds how much of a README is read in all, so a huge
	// first line can't make cg match read the whole file.
	readmeReadLimit = 1 << 20
)

// readmeHead returns the first readmeHeadLines lines of the README of the project folder
// in the workspace at root, each passed through session.Neutralise and cut at
// readmeLineRunes characters, or none
// when the README can't be read. folder is a single path segment
// (folderSegment). The README and the folders it sits in can come from a
// shared or cloned workspace, so it is read only when it is a regular file
// reached through real directories (nofollow.OpenUnder).
func readmeHead(root, folder string) []string {
	f, err := nofollow.OpenUnder(root, filepath.Join(dirProjects, folder, "README.md"))
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var lines []string
	r := bufio.NewReader(io.LimitReader(f, readmeReadLimit))
	for len(lines) < readmeHeadLines {
		raw, err := readLinePrefix(r, readmeLinePrefix)
		if err != nil && raw == "" {
			break
		}
		// Neutralised first: Neutralise writes one "?" per invalid byte, and
		// its output is valid UTF-8, so the cut below can't turn a byte into
		// U+FFFD or split a character.
		line := []rune(session.Neutralise(strings.TrimRight(raw, "\r")))
		if len(line) > readmeLineRunes {
			line = line[:readmeLineRunes]
		}
		lines = append(lines, string(line))
		if err != nil {
			break
		}
	}
	return lines
}

// readLinePrefix reads the next line from r and returns at most its first limit
// bytes, without the line ending; the rest of a longer line is read and
// dropped, so the next call starts at the next line. err is io.EOF (or the
// read error) once nothing is left after the returned line.
func readLinePrefix(r *bufio.Reader, limit int) (string, error) {
	var b []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if room := limit - len(b); room > 0 {
			b = append(b, chunk[:min(room, len(chunk))]...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return strings.TrimSuffix(string(b), "\n"), err
	}
}

// printable returns p with every index cell passed through session.Neutralise,
// so a crafted index can't move the cursor, change colours, split a line or
// hide text when cg match prints it.
func printable(p *project) project {
	return project{
		Name:    session.Neutralise(p.Name),
		Status:  session.Neutralise(p.Status),
		Areas:   session.Neutralise(p.Areas),
		Folder:  session.Neutralise(p.Folder),
		Section: session.Neutralise(p.Section),
	}
}

// parseProjectIndex reads the project rows from every markdown table in the
// project index file. Each table's own header and separator rows are skipped,
// so an index with several tables (e.g. `## Active Projects` followed by
// `## Standing Commitments`) yields only real project rows, each tagged with
// the `## ` section it sits under.
//
// rel is the index's path relative to the workspace folder root. The index
// and the folders it sits in can come from a shared or cloned workspace, so
// it is read only when it is a regular file reached through real
// directories, never through a link (nofollow.OpenUnder).
func parseProjectIndex(root, rel string) ([]project, error) {
	f, err := nofollow.OpenUnder(root, rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	rows, err := readIndexRows(f)
	var projects []project
	for i := range rows {
		projects = append(projects, rows[i].project)
	}
	return projects, err
}

// indexRow is a project row and the line of the index it is on, from 1.
type indexRow struct {
	project
	Line int
	// How many pipes come before the Folder and the Areas cell in the line.
	FolderCol, AreasCol int
}

// readIndexRows reads the project rows of an index, as parseProjectIndex
// describes, each with its line.
func readIndexRows(f io.Reader) ([]indexRow, error) {
	var projects []indexRow
	scanner := bufio.NewScanner(f)

	// A table is read in one of two modes, chosen from its first line. A
	// named header (one that names Project, Status, Areas and Folder) is read
	// by those names, in any order, ignoring other columns; both
	// | Project | Status | Areas | Folder | (the cg init template) and the
	// older | # | Project | Status | Areas | Folder | are such headers. Any
	// other table is read by position, as if it had the older template's
	// | # | Project | Status | Areas | Folder | columns: rows
	// with fewer than 5 cells are skipped, the first remaining row is the
	// header and cells 1-4 are read. A markdown table cannot
	// contain a non-table line, so any other line ends the current table and
	// the next one starts with its own header.
	inTable := false
	headerFound := false
	separatorFound := false
	named := false
	var cols [4]int
	minCells := 0
	section := ""

	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "|") {
			inTable, headerFound, separatorFound, named = false, false, false, false
			if strings.HasPrefix(line, "## ") {
				section = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			}
			continue
		}

		// Under a named header a row keeps an empty first cell written with
		// no space, such as an empty # (|| Alpha | ...), so its columns stay
		// in place. A table read by position splits as before.
		cells := splitTableCells(line)

		// The table's first line decides its mode.
		if !inTable {
			inTable = true
			if idx, ok := projectColumns(cells); ok {
				named, cols, headerFound = true, idx, true
				minCells = 1 + max(idx[0], idx[1], idx[2], idx[3])
				continue
			}
		}

		if named {
			// Separator row (|---|---|...), whatever its cell count; rows
			// between the header and it are skipped.
			if !separatorFound {
				if strings.Contains(cells[0], "---") {
					separatorFound = true
				}
				continue
			}
			if len(cells) < minCells {
				continue
			}
			projects = append(projects, indexRow{newProject(cells[cols[0]], cells[cols[1]], cells[cols[2]], cells[cols[3]], section), n, cols[3] + 1, cols[2] + 1})
			continue
		}

		// By position.
		cells = splitTableRow(line)
		if len(cells) < 5 {
			continue
		}

		// Detect header row
		if !headerFound {
			headerFound = true
			continue
		}

		// Detect separator row (|---|---|...)
		if !separatorFound {
			if strings.Contains(cells[0], "---") {
				separatorFound = true
			}
			continue
		}

		// Positional data row: | # | Project | Status | Areas | Folder |
		lead := len(line) - len(strings.TrimLeft(line, "|"))
		projects = append(projects, indexRow{newProject(cells[1], cells[2], cells[3], cells[4], section), n, lead + 4, lead + 3})
	}

	return projects, scanner.Err()
}

// projectColumnNames are the header names a named header must carry, in the
// order projectColumns returns their positions.
var projectColumnNames = [4]string{"Project", "Status", "Areas", "Folder"}

// projectColumns returns the positions of the Project, Status, Areas and
// Folder columns in a table's header cells. Names are compared trimmed and
// case-insensitively; the first occurrence of a name wins. ok is true only
// when all four are found.
func projectColumns(cells []string) (idx [4]int, ok bool) {
	found := 0
	seen := [4]bool{}
	for i, c := range cells {
		c = strings.TrimSpace(c)
		for n, name := range projectColumnNames {
			if !seen[n] && strings.EqualFold(c, name) {
				idx[n], seen[n] = i, true
				found++
				break
			}
		}
	}
	return idx, found == len(projectColumnNames)
}

// newProject builds a project from a data row's cells. The folder cell may be
// a markdown link: [name](path/). Folder is always "" or a single path
// segment (extractFolderSlug).
func newProject(name, status, areas, folder, section string) project {
	return project{
		Name:    strings.TrimSpace(name),
		Status:  strings.TrimSpace(status),
		Areas:   strings.TrimSpace(areas),
		Folder:  extractFolderSlug(strings.TrimSpace(folder)),
		Section: section,
	}
}

// splitTableCells splits a table row into its trimmed cells, removing one
// leading pipe, so an empty first cell written as || is kept, and every
// trailing pipe, as splitTableRow does.
func splitTableCells(line string) []string {
	line = strings.TrimRight(strings.TrimPrefix(line, "|"), "|")
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// splitTableRow splits a table row the way a table read by position always
// has: every leading and trailing pipe is removed, so an empty edge cell
// written as || is dropped.
func splitTableRow(line string) []string {
	line = strings.Trim(line, "|")
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

var folderLinkRe = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

// extractFolderSlug returns the project folder a Folder cell names: the last
// segment of a markdown link's target (a trailing markdown file dropped), or
// the cell itself. Anything that isn't a single path segment yields ""
// (folderSegment).
func extractFolderSlug(s string) string {
	// Match [name](path/) or [name](path)
	matches := folderLinkRe.FindStringSubmatch(s)
	if len(matches) >= 3 {
		slug := strings.TrimRight(linkDestination(matches[2]), "/")
		// The Folder column names a folder, but the link may target a file
		// inside it (e.g. "my-project/README.md"). Editors that only resolve
		// links to notes -- Obsidian among them -- cannot follow a bare
		// directory link, so both forms have to yield the same slug. Drop a
		// trailing markdown filename, keeping the folder it lives in; a link
		// with no directory component is left alone.
		if i := strings.LastIndex(slug, "/"); i >= 0 &&
			strings.HasSuffix(strings.ToLower(slug[i+1:]), ".md") {
			slug = slug[:i]
		}
		// Remove any path prefix
		if i := strings.LastIndex(slug, "/"); i >= 0 {
			slug = slug[i+1:]
		}
		return folderSegment(slug)
	}
	return folderSegment(strings.TrimRight(strings.TrimSpace(s), "/"))
}

// folderSegment returns slug when it is a single path segment
// (session.PathSafe: not empty, "." or ".."; no "/" and no control character;
// on Windows also no "\" or ":", not a device name and not only dots and
// spaces) that session.Neutralise leaves unchanged (none of the invisible or
// formatting characters it replaces and no invalid UTF-8, so cg match prints
// the folder as it is), and "" otherwise, so the row is treated as having no folder.
// The project index can come from a cloned or shared workspace, and its
// Folder is joined to the projects folder.
func folderSegment(slug string) string {
	if !session.PathSafe(slug) || session.Neutralise(slug) != slug {
		return ""
	}
	return slug
}

// linkDestination returns the destination of a markdown link's target text:
// spaces around it removed, a destination written in angle brackets
// (<path/>) taken from inside them, otherwise the text before a link title
// in quotes that ends the target, as in [name](path/ "Title") or
// [name](path/ 'Title'). A destination may contain spaces and quotes
// ([My Project](My Project/), [x](Dad 'Bday' 2026/)); a target that is only
// a title has no destination. A title in parentheses isn't recognised:
// folderLinkRe ends the target at its first ")".
func linkDestination(target string) string {
	target = strings.TrimSpace(target)
	if strings.HasPrefix(target, "<") {
		if end := strings.Index(target, ">"); end > 0 {
			return target[1:end]
		}
	}
	if loc := linkTitleRe.FindStringIndex(target); loc != nil {
		return target[:loc[0]]
	}
	return target
}

// linkTitleRe matches a quoted link title that ends a link's target text,
// with the spaces or tabs before it (none when the title is the whole text).
var linkTitleRe = regexp.MustCompile(`(?:^|[ \t]+)(?:"[^"]*"|'[^']*')$`)

func extractAreaSlugs(areas string) []string {
	// Areas are formatted as: `slug1`, `slug2`
	var slugs []string
	for _, part := range strings.Split(areas, ",") {
		slug := strings.TrimSpace(part)
		slug = strings.Trim(slug, "`")
		if slug != "" {
			slugs = append(slugs, slug)
		}
	}
	return slugs
}

func tokenize(s string) []string {
	// Split on non-alphanumeric characters
	re := regexp.MustCompile(`[a-z0-9]+`)
	return re.FindAllString(s, -1)
}
