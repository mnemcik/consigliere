package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/manifest"
	"github.com/mnemcik/consigliere/internal/session"
	syncpkg "github.com/mnemcik/consigliere/internal/sync"
	"github.com/mnemcik/consigliere/internal/wizard"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/templates"
)

// validSlug matches a canonical area slug: lowercase letters/digits separated
// by single dashes. Used as a defense-in-depth check before writing files
// whose path is derived from the slug.
var validSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// embeddedFS is the framework content shipped in the binary (see package templates).
var embeddedFS = templates.FS

// gateTemplateRel is the workspace-relative path of the editable session-gate
// template; the generated .cg.json points session.gateTemplate at it.
const gateTemplateRel = ".claude/cg/session-gate.md"

var (
	forceInit  bool
	wizardInit bool
)

func init() {
	initCmd.Flags().BoolVar(&forceInit, "force", false, "Re-initialize (preserves CLAUDE.md and PROFILE.md)")
	initCmd.Flags().BoolVarP(&wizardInit, "wizard", "i", false, "Run the interactive setup wizard (TTY required)")
	rootCmd.AddCommand(initCmd)
}

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Bootstrap a new Consigliere workspace",
	Long: "Create the folder structure, templates, index files, .cg.json, CLAUDE.md, and PROFILE.md in the current directory.\n\n" +
		"It refuses a folder that a newer cg last wrote, also with --force: update cg first.",
	RunE: runInit,
}

// runInit bootstraps a workspace in the current directory: folders, templates,
// framework notes, CLAUDE.md, the sync manifest and, unless declined, the
// Claude Code integration files.
func runInit(cmd *cobra.Command, args []string) error {
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("cannot determine working directory: %w", err)
	}

	if cmd != nil {
		cmd.SilenceUsage = true // what it refuses is the workspace, not the call
	}
	if _, goOn, err := checkBeforeInit(dir); err != nil || !goOn {
		return err
	}

	var answers wizard.Answers
	answers.InstallSlash = true // default for non-wizard path
	if wizardInit {
		a, werr := wizard.Run()
		if werr != nil {
			if errors.Is(werr, wizard.ErrNotATTY) {
				return fmt.Errorf("--wizard requires a TTY; re-run without the flag for non-interactive init")
			}
			return werr
		}
		answers = a
	}

	// Not before the questions, which can stay open for long. What was read
	// before the lock can have changed.
	release, err := lockWorkspace(cmd, dir)
	if err != nil {
		return err
	}
	defer release()
	cfg, goOn, err := checkBeforeInit(dir)
	if err != nil || !goOn {
		return err
	}

	var created, skipped []string

	// Create directories
	dirs := []string{
		dirProjects,
		dirAreas,
		dirIdeas,
		dirNotes,
		dirInsights,
		"templates",
		filepath.Join("templates", "project"),
	}
	for _, d := range dirs {
		path := filepath.Join(dir, d)
		if dirExists(path) {
			skipped = append(skipped, d+"/")
		} else {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return fmt.Errorf("creating %s: %w", d, err)
			}
			created = append(created, d+"/")
		}
	}

	// Copy content templates
	contentTemplates := map[string]string{
		"idea.md":               filepath.Join("templates", "idea.md"),
		"note.md":               filepath.Join("templates", "note.md"),
		"insight.md":            filepath.Join("templates", "insight.md"),
		"area.md":               filepath.Join("templates", "area.md"),
		"subagent-briefing.md":  filepath.Join("templates", "subagent-briefing.md"),
		"project/README.md":     filepath.Join("templates", "project", "README.md"),
		"project/decisions.md":  filepath.Join("templates", "project", "decisions.md"),
		"project/todo.md":       filepath.Join("templates", "project", "todo.md"),
		"project/log.md":        filepath.Join("templates", "project", "log.md"),
		"project/references.md": filepath.Join("templates", "project", "references.md"),
		"project/resume.md":     filepath.Join("templates", "project", "resume.md"),
	}
	for src, dst := range contentTemplates {
		c, s := copyEmbeddedFile(dir, src, dst, false)
		created = append(created, c...)
		skipped = append(skipped, s...)
	}

	// Create index files
	indexFiles := map[string]string{
		filepath.Join(dirProjects, "TODO.md"):   indexProjectsTODO,
		filepath.Join(dirAreas, "INDEX.md"):     indexAreas,
		filepath.Join(dirIdeas, "BACKLOG.md"):   indexIdeas,
		filepath.Join(dirNotes, "INDEX.md"):     indexNotes,
		filepath.Join(dirInsights, "DRAFTS.md"): indexInsights,
	}
	for dst, content := range indexFiles {
		c, s := writeFileIfNotExists(dir, dst, content)
		created = append(created, c...)
		skipped = append(skipped, s...)
	}

	// Create .cg.json. On re-init (--force) the workspace's own settings are
	// carried over (see initConfig); re-cloned workspaces re-install the
	// recorded extensions below.
	homeDir, _ := os.UserHomeDir()
	cgJSON := initConfig(cfg, homeDir)
	// Written before reinstallMissingExtensions below: re-installed extensions
	// read the configured notes index from the file on disk (notesIndexRel).
	data, _ := cgJSON.MarshalFile()
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(dir, workspace.ConfigFile), data, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", workspace.ConfigFile, err)
	}
	if cfg != nil {
		// Was re-init (--force), overwritten
		created = append(created, workspace.ConfigFile+" (overwritten)")
	} else {
		created = append(created, workspace.ConfigFile)
	}

	// CLAUDE.md
	claudeSrc := claudeEmbedPath
	claudeDst := "CLAUDE.md"
	if forceInit && fileExists(filepath.Join(dir, claudeDst)) {
		// Don't overwrite, save as template reference
		c, _ := copyEmbeddedFile(dir, claudeSrc, "CLAUDE.cg-template.md", true)
		created = append(created, c...)
		skipped = append(skipped, "CLAUDE.md (preserved, template saved to CLAUDE.cg-template.md)")
	} else {
		c, s := copyEmbeddedFile(dir, claudeSrc, claudeDst, false)
		created = append(created, c...)
		skipped = append(skipped, s...)
	}

	// Framework notes live under notesEmbedRoot in the embed tree; the same
	// sub-FS drives both the on-disk copy and the manifest registration so they
	// can never disagree.
	notesSub, notesErr := fs.Sub(embeddedFS, notesEmbedRoot)
	notesCopyOK := false
	if notesErr != nil {
		_, _ = fmt.Fprintf(stderr(), "warning: cannot read embedded notes: %v\n", notesErr)
	} else {
		// Copy notes into the workspace (skip-if-exists, like CLAUDE.md) so every
		// manifest note record has a backing file.
		nc, ns, cerr := copyFrameworkNotes(notesSub, dir, dirNotes)
		if cerr != nil {
			_, _ = fmt.Fprintf(stderr(), "warning: cannot copy framework notes: %v\n", cerr)
		} else {
			notesCopyOK = true
		}
		created = append(created, nc...)
		skipped = append(skipped, ns...)
	}

	// Seed the workspace-sync manifest: record the framework-managed CLAUDE.md
	// sections and the framework notes, each with a content hash at this
	// framework version, so a future `cg sync` can distinguish framework-shipped
	// content from the user's edits. The manifest is derived from the embedded
	// templates (the canonical content for this version), not the on-disk copies,
	// which may be preserved user copies under --force. See docs/workspace-sync.md.
	var mf *manifest.Manifest
	if claudeMD, rerr := embeddedFS.ReadFile(claudeSrc); rerr != nil {
		_, _ = fmt.Fprintf(stderr(), "warning: cannot read embedded CLAUDE.md for manifest: %v\n", rerr)
	} else {
		mf = manifest.FromCLAUDE(string(claudeMD), Version)
		// Only register notes in the manifest if the copy succeeded, so a manifest
		// entry never points at a file that was not written.
		if notesErr == nil && notesCopyOK {
			if notes, nerr := manifest.NotesFromFS(notesSub, dirNotes); nerr != nil {
				_, _ = fmt.Fprintf(stderr(), "warning: cannot hash embedded notes for manifest: %v\n", nerr)
			} else {
				mf.Notes = notes
			}
		}
	}

	// Claude Code integration: slash commands, skills, hook wrappers and the
	// status line. All framework-owned, so --force rewrites them; `cg sync`
	// keeps them current after that (see frameworkClaudeFiles).
	if answers.InstallSlash {
		for _, f := range frameworkClaudeFiles {
			c, s := copyEmbeddedFileMode(dir, f.src, filepath.FromSlash(f.dst), forceInit, f.mode)
			created = append(created, c...)
			skipped = append(skipped, s...)
		}

		// settings.json (hook/statusLine wiring) and the gate template are
		// user-customizable, so they are never clobbered — even on --force.
		userOwned := map[string]string{
			"workspace/.claude/settings.json":      filepath.Join(".claude", "settings.json"),
			"workspace/.claude/cg/session-gate.md": filepath.Join(".claude", "cg", "session-gate.md"),
		}
		for src, dst := range userOwned {
			c, s := copyEmbeddedFile(dir, src, dst, false)
			created = append(created, c...)
			skipped = append(skipped, s...)
		}
	}

	// Saved after the .claude/ files are installed so the manifest can record
	// them (the .claude/ files are only recorded once they are on disk).
	if mf != nil {
		mf.Files = installedClaudeFiles(dir)
		manifestRel := filepath.Join(manifest.Dir, manifest.File)
		if werr := mf.Save(dir); werr != nil {
			_, _ = fmt.Fprintf(stderr(), "warning: cannot write %s: %v\n", manifestRel, werr)
		} else {
			created = append(created, manifestRel)
		}
	}

	// PROFILE.md — wizard answers, if provided, override the default template.
	profilePath := filepath.Join(dir, "PROFILE.md")
	if wizardInit {
		if fileExists(profilePath) && !forceInit {
			skipped = append(skipped, "PROFILE.md")
		} else {
			if err := os.WriteFile(profilePath, []byte(wizard.RenderProfile(&answers)), 0o644); err != nil {
				return fmt.Errorf("writing PROFILE.md: %w", err)
			}
			created = append(created, "PROFILE.md (from wizard)")
		}
	} else {
		c, s := copyEmbeddedFile(dir, "workspace/PROFILE.md", "PROFILE.md", false)
		created = append(created, c...)
		skipped = append(skipped, s...)
	}

	// .gitignore (a link, even a dangling one, isn't written through: see
	// ensureGitignoreEntry)
	if info, lerr := os.Lstat(filepath.Join(dir, ".gitignore")); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		skipped = append(skipped, ".gitignore")
	} else {
		c, s := copyEmbeddedFile(dir, "workspace/.gitignore", ".gitignore", false)
		created = append(created, c...)
		skipped = append(skipped, s...)
	}
	// An existing .gitignore (a clone, or a workspace from before the file
	// existed) gets the machine-local settings file added.
	if changed, err := ensureGitignoreEntry(dir, workspace.LocalConfigFile, localConfigIgnoreComment, true); gitignoreLeftAlone(err) {
		_, _ = fmt.Fprintf(stderr(), "warning: %v: add %s to it by hand\n", err, workspace.LocalConfigFile)
	} else if err != nil {
		return fmt.Errorf("writing .gitignore: %w", err)
	} else if changed {
		created = append(created, ".gitignore entry for "+workspace.LocalConfigFile)
	}

	// .gitattributes: cg's block checks shell scripts out with LF on every OS.
	if changed, err := extension.EnsureGitattributes(dir, true); err != nil {
		return fmt.Errorf("writing .gitattributes: %w", err)
	} else if changed {
		created = append(created, ".gitattributes (shell scripts checked out with LF)")
	}

	// Wizard-only post-bootstrap steps: first area + optional git init.
	if wizardInit && answers.HasFirstArea() {
		if !validSlug.MatchString(answers.AreaSlug) {
			return fmt.Errorf("invalid area slug %q: expected lowercase letters, digits, and single dashes", answers.AreaSlug)
		}
		today := time.Now().Format("2006-01-02")
		areaRel := filepath.Join("areas", answers.AreaSlug+".md")
		areaPath := filepath.Join(dir, areaRel)
		if fileExists(areaPath) {
			skipped = append(skipped, areaRel)
		} else {
			if err := os.WriteFile(areaPath, []byte(wizard.RenderArea(&answers, today)), 0o644); err != nil {
				return fmt.Errorf("writing area file: %w", err)
			}
			created = append(created, areaRel)
		}

		indexPath := filepath.Join(dir, "areas", "INDEX.md")
		existing, err := os.ReadFile(indexPath) //nolint:gosec // indexPath is a fixed name under dir
		if err != nil {
			return fmt.Errorf("reading areas/INDEX.md: %w", err)
		}
		updated := wizard.InsertAreaIndexRow(string(existing), &answers)
		switch {
		case updated == string(existing):
			// Idempotent re-run (row already present) or Areas section
			// missing from the template. Surface as skipped, not created.
			skipped = append(skipped, "areas/INDEX.md (row already present or section missing)")
		default:
			if err := os.WriteFile(indexPath, []byte(updated), 0o644); err != nil { //nolint:gosec // indexPath is a fixed name under dir
				return fmt.Errorf("updating areas/INDEX.md: %w", err)
			}
			created = append(created, "areas/INDEX.md (row added)")
		}
	}

	if wizardInit && answers.RunGitInit {
		gitDir := filepath.Join(dir, ".git")
		_, statErr := os.Stat(gitDir)
		switch {
		case statErr == nil:
			skipped = append(skipped, ".git/ (already a git repo)")
		case errors.Is(statErr, os.ErrNotExist):
			if _, err := gitx.Run(cmd.Context(), dir, "init"); err != nil {
				_, _ = fmt.Fprintf(stderr(), "warning: git init failed: %v\n", err)
			} else {
				created = append(created, ".git/ (git init)")
			}
		default:
			_, _ = fmt.Fprintf(stderr(), "warning: cannot stat .git: %v\n", statErr)
		}
	}

	// Re-install any extensions recorded in .cg.json whose machine-shared clone
	// is missing (the re-cloned-workspace scenario). Present clones are left as-is.
	reinstalled, rerr := reinstallMissingExtensions(cmd, dir, &cgJSON)
	if rerr == nil || len(reinstalled) > 0 {
		// Also when a later extension fails: the git hooks of one that was
		// restored wouldn't run otherwise.
		printGitHookWarnings(commandErr(cmd), ensureGitHooks(commandContext(cmd), dir))
	}
	if rerr != nil {
		return rerr
	}
	created = append(created, reinstalled...)
	printGitBashWarning(commandErr(cmd), dir)

	// Summary
	_, _ = fmt.Fprintln(stdout())
	_, _ = fmt.Fprintln(stdout(), "## Consigliere workspace initialized")
	_, _ = fmt.Fprintln(stdout())
	_, _ = fmt.Fprintf(stdout(), "**Version:** %s\n", Version)
	_, _ = fmt.Fprintln(stdout())

	if len(created) > 0 {
		_, _ = fmt.Fprintln(stdout(), "### Created")
		for _, f := range created {
			_, _ = fmt.Fprintf(stdout(), "- %s\n", session.Neutralise(f))
		}
		_, _ = fmt.Fprintln(stdout())
	}

	if len(skipped) > 0 {
		_, _ = fmt.Fprintln(stdout(), "### Skipped (already existed)")
		for _, f := range skipped {
			_, _ = fmt.Fprintf(stdout(), "- %s\n", session.Neutralise(f))
		}
		_, _ = fmt.Fprintln(stdout())
	}

	_, _ = fmt.Fprintln(stdout(), "### Next steps")
	if wizardInit {
		_, _ = fmt.Fprintln(stdout(), "1. Review `PROFILE.md` and fill any remaining placeholders")
		_, _ = fmt.Fprintln(stdout(), "2. Edit the `Purpose` and `Area Tags` sections in `CLAUDE.md`")
		if answers.HasFirstArea() {
			_, _ = fmt.Fprintf(stdout(), "3. Flesh out `areas/%s.md` with key systems, contacts, and constraints\n", answers.AreaSlug)
		} else {
			_, _ = fmt.Fprintln(stdout(), "3. Define your first area in `areas/` using `templates/area.md`")
		}
		if !answers.RunGitInit {
			_, _ = fmt.Fprintln(stdout(), "4. Run `git init` if this is not yet a git repository")
		}
		_, _ = fmt.Fprintln(stdout(), "5. Commit the initial workspace structure")
	} else {
		_, _ = fmt.Fprintln(stdout(), "1. Edit `PROFILE.md` with your role, responsibilities, and context")
		_, _ = fmt.Fprintln(stdout(), "2. Edit the `Purpose` and `Area Tags` sections in `CLAUDE.md`")
		_, _ = fmt.Fprintln(stdout(), "3. Define your first area in `areas/` using `templates/area.md`")
		_, _ = fmt.Fprintln(stdout(), "4. Run `git init` if this is not yet a git repository")
		_, _ = fmt.Fprintln(stdout(), "5. Commit the initial workspace structure")
		_, _ = fmt.Fprintln(stdout())
		_, _ = fmt.Fprintln(stdout(), "Tip: re-run with `cg init --wizard` for an interactive walkthrough.")
	}

	return nil
}

// checkBeforeInit reads the workspace's config, nil when there is none. goOn is
// false, and that is said, when there is one and --force isn't given. It
// refuses a folder that a newer cg wrote, also one that has only the manifest
// left.
func checkBeforeInit(dir string) (cfg *workspace.Config, goOn bool, err error) {
	cfg, err = workspace.Detect(dir)
	if err != nil {
		return nil, false, fmt.Errorf("error reading %s: %w", workspace.ConfigFile, err)
	}
	if cfg != nil && !forceInit {
		version := shownVersion(cfg.Version)
		if version == cfg.Version {
			version = "version " + version
		}
		_, _ = fmt.Fprintf(stdout(), "This directory is already a Consigliere workspace (%s).\n", version)
		_, _ = fmt.Fprintln(stdout(), "Use `cg init --force` to re-initialize.")
		return nil, false, nil
	}
	mf, err := manifestBeforeInit(dir)
	if err != nil {
		return nil, false, err
	}
	if order, workspaceVer := versionOrder(mf, cfg); order == syncpkg.OrderOlder {
		return nil, false, errOlder(workspaceVer)
	}
	return cfg, true, nil
}

// manifestBeforeInit reads the manifest of a folder that `cg init` is about to
// write to, nil when there is none. One that doesn't parse is for init to repair,
// so it counts as none. What cg can't read as a file (a FIFO, a device, a folder, a
// link that leads elsewhere, a file without the permission) is an error, as it is
// for .cg.json: init couldn't replace it, or can't tell what it says.
func manifestBeforeInit(dir string) (*manifest.Manifest, error) {
	data, err := workspace.ReadSettings(manifest.Path(dir), dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error reading %s/%s: %w", manifest.Dir, manifest.File, err)
	}
	mf, err := manifest.Parse(data)
	if err != nil {
		return nil, nil //nolint:nilerr // init writes a new one
	}
	return mf, nil
}

// initConfig builds the .cg.json that `cg init` writes. prior is the existing
// config on re-init (--force), nil on a fresh init. Type and version are
// always rewritten; every setting the workspace configured is kept, and only
// missing ones get the defaults: index paths per key, the session gate
// template, and the built-in "cg" registry alias.
func initConfig(prior *workspace.Config, homeDir string) workspace.Config {
	var c workspace.Config
	if prior != nil {
		c = *prior
	}
	c.Type = workspace.TypeConsigliere
	c.Version = Version

	indexes := map[string]string{
		dirProjects: indexProjectsPath,
		dirAreas:    "areas/INDEX.md",
		dirIdeas:    "ideas/BACKLOG.md",
		dirNotes:    "notes/INDEX.md",
		dirInsights: "insights/DRAFTS.md",
	}
	for key, path := range c.Indexes {
		if path != "" {
			indexes[key] = path
		}
	}
	c.Indexes = indexes

	// Point the session-start gate at the editable template shipped under
	// .claude/cg/ so customizing the wording needs no binary rebuild.
	// statuslineUpstream is seeded from the user's prior statusLine command
	// so the badge layers on top of their existing status line rather than
	// replacing it with a bare badge.
	var sess workspace.SessionConfig
	if c.Session != nil {
		sess = *c.Session
	}
	if sess.GateTemplate == "" {
		sess.GateTemplate = gateTemplateRel
	}
	sess.StatuslineUpstream = detectStatuslineUpstream(c.Session, homeDir)
	c.Session = &sess

	// Seed the public registry under the built-in "cg" alias so `cg extension
	// install cg/<name>` works out of the box. On re-init preserve any
	// user-configured registries, only adding "cg" if it's missing.
	registries := map[string]gitx.Repo{}
	for alias, src := range c.Registries {
		registries[alias] = src
	}
	if _, ok := registries[extension.BuiltinRegistryAlias]; !ok {
		registries[extension.BuiltinRegistryAlias] = gitx.NewRepo(extension.DefaultRegistryURL)
	}
	c.Registries = registries
	return c
}

// detectStatuslineUpstream returns the statuslineUpstream command to record in a
// freshly written .cg.json. On re-init it preserves any prior value (the user
// may have customized it). Otherwise it reads the user's global
// ~/.claude/settings.json statusLine command so the area/project badge layers on
// top of the user's existing status line instead of replacing it with a bare
// badge. Returns "" when there is nothing to preserve or the prior command would
// recurse into the badge renderer.
func detectStatuslineUpstream(prior *workspace.SessionConfig, homeDir string) string {
	if prior != nil && prior.StatuslineUpstream != "" {
		return prior.StatuslineUpstream
	}
	if homeDir == "" {
		return ""
	}
	cmd := readStatusLineCommand(filepath.Join(homeDir, ".claude", "settings.json"))
	if isRecursiveStatusline(cmd) {
		return ""
	}
	return cmd
}

// readStatusLineCommand returns the statusLine.command string from a Claude Code
// settings.json, or "" on any error (missing file, malformed JSON, no field).
func readStatusLineCommand(path string) string {
	data, err := os.ReadFile(path) //nolint:gosec // path derived from the user's home dir
	if err != nil {
		return ""
	}
	var s struct {
		StatusLine struct {
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if err := jsonx.Unmarshal(data, &s); err != nil {
		return ""
	}
	return s.StatusLine.Command
}

// isRecursiveStatusline reports whether a candidate upstream command would call
// the cg badge renderer, which must never be its own upstream. We match the
// renderer invocation ("cg session statusline") rather than the wrapper's
// basename: the user's real status line typically lives at ~/.claude/statusline.sh
// (e.g. "bash ~/.claude/statusline.sh"), which shares the cg wrapper's basename
// but is exactly what we want to preserve. An empty command is treated as
// recursive (nothing to preserve).
func isRecursiveStatusline(cmd string) bool {
	if cmd == "" {
		return true
	}
	return strings.Contains(cmd, "cg session statusline")
}

// copyEmbeddedFile copies src from the embed tree to dst under dir as a
// regular file, skipping an existing dst unless overwrite is set.
func copyEmbeddedFile(dir, src, dst string, overwrite bool) (created, skipped []string) {
	return copyEmbeddedFileMode(dir, src, dst, overwrite, 0o644)
}

// copyEmbeddedFileMode is copyEmbeddedFile with an explicit file mode. It
// returns dst in created when written, or in skipped when it already existed.
func copyEmbeddedFileMode(dir, src, dst string, overwrite bool, mode os.FileMode) (created, skipped []string) {
	destPath := filepath.Join(dir, dst)
	if !overwrite && fileExists(destPath) {
		return nil, []string{dst}
	}

	data, err := embeddedFS.ReadFile(src)
	if err != nil {
		_, _ = fmt.Fprintf(stderr(), "warning: cannot read embedded %s: %v\n", src, err)
		return nil, nil
	}

	// Ensure parent directory exists
	if parent := filepath.Dir(destPath); parent != dir {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			_, _ = fmt.Fprintf(stderr(), "warning: cannot create directory %s: %v\n", session.Neutralise(parent), err)
			return nil, nil
		}
	}

	if err := os.WriteFile(destPath, data, mode); err != nil {
		_, _ = fmt.Fprintf(stderr(), "warning: cannot write %s: %v\n", dst, err)
		return nil, nil
	}
	// WriteFile only applies mode on create; ensure the bit sticks on overwrite.
	if mode&0o111 != 0 {
		_ = os.Chmod(destPath, mode)
	}

	return []string{dst}, nil
}

// frameworkFile is a framework-owned file that cg installs under .claude/ and
// `cg sync` keeps current. user-owned files (settings.json, the gate template)
// are deliberately not in this list: they are written once and never again.
type frameworkFile struct {
	src  string      // path in the embed tree
	dst  string      // workspace-relative, forward-slash; also the manifest key
	mode os.FileMode // 0o755 for anything Claude Code executes
}

//go:generate go run ../scripts/claudefilehistory -repo .. -o claude_file_history_gen.go

// frameworkClaudeFiles is the single list of framework-owned .claude/ files.
// `cg init` installs it and `cg sync` reconciles it, so the two cannot disagree
// about what cg owns. Skills ship and version with the binary (no per-skill
// version); hook wrappers delegate to the cg binary, so a missing cg degrades
// to a no-op rather than a hook error.
var frameworkClaudeFiles = []frameworkFile{
	{"commands/match-project.md", ".claude/commands/match-project.md", 0o644},
	{"commands/cg-init.md", ".claude/commands/cg-init.md", 0o644},
	{"commands/cg-sync.md", ".claude/commands/cg-sync.md", 0o644},
	{"skills/wrap/SKILL.md", ".claude/skills/wrap/SKILL.md", 0o644},
	{"workspace/.claude/hooks/session-start-gate.sh", ".claude/hooks/session-start-gate.sh", 0o755},
	{"workspace/.claude/hooks/mark-session-dirty.sh", ".claude/hooks/mark-session-dirty.sh", 0o755},
	{"workspace/.claude/hooks/session-end.sh", ".claude/hooks/session-end.sh", 0o755},
	{"workspace/.claude/hooks/pull-latest-main.sh", ".claude/hooks/pull-latest-main.sh", 0o755},
	{"workspace/.claude/hooks/external-repo-push-policy.sh", ".claude/hooks/external-repo-push-policy.sh", 0o755},
	{"workspace/.claude/hooks/repo-gate.sh", ".claude/hooks/repo-gate.sh", 0o755},
	{"workspace/.claude/statusline.sh", ".claude/statusline.sh", 0o755},
}

// knownClaudeFileHash reports whether hash is the content of some version of
// the framework .claude/ file at workspace path id that a cg release shipped
// (or that this binary ships). Such a file is provably cg's bytes, unedited.
func knownClaudeFileHash(id, hash string) bool {
	for _, f := range frameworkClaudeFiles {
		if f.dst != id {
			continue
		}
		for _, h := range claudeFileHistory[f.src] {
			if h == hash {
				return true
			}
		}
	}
	return false
}

// installedClaudeFiles returns a manifest record for each framework .claude/
// file whose on-disk bytes equal what this binary ships. A file that differs
// (a preserved user edit on a non-force re-init) is left unrecorded, so
// `cg sync` reports it as drifted rather than treating it as cg's own.
func installedClaudeFiles(dir string) map[string]manifest.Artifact {
	out := make(map[string]manifest.Artifact)
	for _, f := range frameworkClaudeFiles {
		want, err := embeddedFS.ReadFile(f.src)
		if err != nil {
			continue
		}
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.dst)))
		if err != nil || manifest.LF(string(got)) != string(want) { // a CRLF checkout is still cg's file
			continue
		}
		out[f.dst] = manifest.Artifact{Hash: manifest.HashContent(string(want))}
	}
	return out
}

// copyFrameworkNotes copies every framework note from srcFS into <dir>/<destPrefix>/,
// preserving the tree shape, skipping dotfiles (e.g. .gitkeep), and never
// overwriting an existing file (skip-if-exists, like CLAUDE.md). The set of
// files it copies mirrors exactly what manifest.NotesFromFS(srcFS, destPrefix)
// registers, so every manifest note record has a backing file on disk. Returned
// paths are workspace-relative (forward-slash). It is a no-op while the
// framework ships no notes.
func copyFrameworkNotes(srcFS fs.FS, dir, destPrefix string) (created, skipped []string, err error) {
	walkErr := fs.WalkDir(srcFS, ".", func(p string, d fs.DirEntry, we error) error {
		if we != nil {
			return we
		}
		if d.IsDir() {
			// Prune hidden directories so nested files aren't copied — mirrors
			// manifest.NotesFromFS so copy and registration stay consistent.
			if p != "." && strings.HasPrefix(filepath.Base(p), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(filepath.Base(p), ".") {
			return nil // dotfile (e.g. .gitkeep)
		}
		// p is a forward-slash fs path relative to srcFS root; keep the manifest
		// key portable (forward-slash) to match manifest.NotesFromFS exactly.
		rel := destPrefix + "/" + p // "notes/<rel>"
		destPath := filepath.Join(dir, filepath.FromSlash(rel))
		if fileExists(destPath) {
			skipped = append(skipped, rel)
			return nil
		}
		data, rerr := fs.ReadFile(srcFS, p)
		if rerr != nil {
			return rerr
		}
		if mkErr := os.MkdirAll(filepath.Dir(destPath), 0o755); mkErr != nil {
			return mkErr
		}
		if wErr := os.WriteFile(destPath, data, 0o644); wErr != nil {
			return wErr
		}
		created = append(created, rel)
		return nil
	})
	return created, skipped, walkErr
}

func writeFileIfNotExists(dir, dst, content string) (created, skipped []string) {
	destPath := filepath.Join(dir, dst)
	if fileExists(destPath) {
		return nil, []string{dst}
	}

	if err := os.WriteFile(destPath, []byte(content), 0o644); err != nil {
		_, _ = fmt.Fprintf(stderr(), "warning: cannot write %s: %v\n", dst, err)
		return nil, nil
	}

	return []string{dst}, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Index file contents
const indexProjectsTODO = `# Projects & Todo List

## Active Projects

| Project | Status | Areas | Folder |
|---------|--------|-------|--------|

## Standing Commitments

Recurring duties with no finish line: their README carries ` + "`## Standard to Maintain`" + ` instead of ` + "`## Goals`" + `. They are never chased for an outcome, and having no open task is normal for them. They sit outside Active Projects so they are not offered when picking what to work on next.

| Project | Status | Areas | Folder |
|---------|--------|-------|--------|
`

const indexAreas = `# Areas Index

Areas are domains of knowledge and responsibility. They serve as reference hubs — the single source of truth for a domain's systems, contacts, constraints, and current state.

Each area carries free-form **tags** describing what kind of domain it covers (e.g. ` + "`microservice`" + `, ` + "`practice`" + `, ` + "`compliance`" + `). Tags are multi-valued; taxonomy emerges from use.

## Areas

| Area | Slug | Tags | Description |
|------|------|------|-------------|
`

const indexIdeas = `# Ideas Backlog

Ideas captured here. When an idea reaches **ready**, create a project in ` + "`projects/`" + ` using ` + "`templates/project/`" + `, or make a small change directly.

## Index

| Idea | Status | Areas | Tags | One-liner |
|------|--------|-------|------|-----------|

<!-- Statuses: raw, exploring, ready, promoted, parked, rejected -->
`

const indexNotes = `# Notes Index

Session notes, findings, and reference material organized by category.

## Tool Gotchas

## Workflow

- [CLAUDE.md Hygiene — Extract vs Inline](claude-md-hygiene.md) — before editing CLAUDE.md, decide whether a rule belongs inline (every session) or extracted to a note (trigger-only).
- [Idea → Project — Lifecycle & Status](idea-to-project-workflow.md) — the lifecycle from capturing an idea to turning it into a project (or parking/rejecting it), plus the status vocabulary.

## Architecture

## Process

- [Project Structure — File Conventions & Workflow](project-structure.md) — the standard project files, the rules for working with them, Goals vs Standard to Maintain, the new-project workflow, and the per-session update checklist.
- [Information Propagation — Procedure & Lookup](information-propagation.md) — when new information surfaces, the step-by-step procedure for updating affected areas/projects/ideas/notes, plus the what-to-update lookup table.
- [Session-End Capture — Notes & Insights Procedures](session-end-capture.md) — the step-by-step procedures for capturing notes (category + tags + INDEX) and insight drafts at session end, plus the duplicate-check.
- [After Creating a PR — Review-Resolution Loop](after-pr-checks.md) — after opening a PR, the fetch probes, the per-comment fix/reply/escalate taxonomy, CI-failure handling, and the guardrails for driving review to green.
- [Apply Uncontroversial Review Findings Without Asking](apply-uncontroversial-review-findings.md) — the per-finding validation checklist, when to apply silently vs. push back, and the rule that a target repo's own review config overrides a principled "out of scope" rejection.
- [Sharing Projects Read-Only (cg share)](sharing-projects.md) — what Claude must and must not do when asked to share, export or publish a project: audiences, findings, the owner-run first publish (and any publish that adds files), and republish consent.
- [Debugging — Evidence Contract Before Fixing](debugging-evidence-contract.md) — for a non-trivial bug, state reproduction-or-trace + hypothesis-with-evidence + one-alternative-ruled-out before proposing a fix; the bug-diagnosis subset of Evidence Over Inference.
- [Bulk / Destructive Ops — Pre-flight](bulk-ops-preflight.md) — before a command that touches many entities, or writes credential values to more than one item, state target set + exclusion set + single-sample dry-run + quoting/arity check and wait for approval; back up, verify, then overwrite as separate steps.
- [Continuous Improvement — What to Look For, How to Suggest, Where to Capture](continuous-improvement.md) — the what-to-look-for catalogue for improving the way of working (the workspace's rules, structure and workflows, and the skills, plugins and tools it relies on), plus the in-session vs. session-end sequencing.
- [Capturing Improvement Proposals](capturing-improvement-proposals.md) — how to route an improvement finding to the owner of its surface or persist it as a proposal with a lifecycle + triage surface (meta-framework and surface- tags, idea file + BACKLOG row).
- [Reviewing Insights Workflow](reviewing-insights-workflow.md) — the promote / reject / defer mechanics for draft insights; draft insights are never active rules until promoted.
- [Selecting the Next Project — Procedure + Active-Work Detection](selecting-next-project.md) — the ranked selection procedure (TODO order, skip standing/Done/On-hold/active) and the cg active detector flags/windows.
- [Promoting a Project to an Area](promoting-a-project-to-an-area.md) — when and how to promote a project that outgrew single-project tracking into a persistent area, re-bounding remaining work.
- [Area Rules — Linking, Reference Hubs & External-Repo Lookup](area-rules.md) — the full area rules (multi-area items, creating an area, the freshness check), the project-linking rule, and the external-repo → area lookup.

## Research

## Reference

- [Tooling Preferences — MCPs and Custom Code](tooling-preferences-mcps.md) — the preference order for external-system integration (official MCP → custom code you control → third-party MCP), with the gap-handling rule and reasoning.

## Troubleshooting
`

const indexInsights = `# Insights

Draft observations about user work style, prompting patterns, and collaboration preferences.
Drafts are **pending review** — Claude MUST NOT apply draft insights to its behavior.

**Workflow:** User reviews this table periodically and changes status to ` + "`promoted`" + ` or ` + "`rejected`" + `.
Promoted insights get their suggested rule added to CLAUDE.md.

| Insight | Status | Date | File |
|---|---|---|---|
`
