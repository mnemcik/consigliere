<h1 align="center">Consigliere</h1>

<p align="center">
  <strong>Your trusted advisor for managing knowledge, projects, and ideas — powered by AI.</strong>
</p>

<p align="center">
  <a href="https://github.com/mnemcik/consigliere/releases"><img src="https://img.shields.io/github/v/release/mnemcik/consigliere?style=flat-square&color=e2b714" alt="Release"></a>
  <a href="https://github.com/mnemcik/consigliere/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/mnemcik/consigliere/ci.yml?style=flat-square&label=CI" alt="CI"></a>
  <a href="https://goreportcard.com/report/github.com/mnemcik/consigliere"><img src="https://goreportcard.com/badge/github.com/mnemcik/consigliere?style=flat-square" alt="Go Report Card"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="License"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/built%20with-Go-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go"></a>
</p>

---

> 🇮🇹 *In Italian, a **consigliere** (kon-seel-YEH-reh) is a trusted counselor — the person you turn to before making a decision. Consigliere plays that role for your AI-assisted workflow: it organizes your thinking, tracks your projects, remembers what you've learned, and makes sure nothing falls through the cracks.*

---

## 🤔 Why Consigliere?

Most developers accumulate knowledge across dozens of tools — Notion pages, Slack threads, scattered markdown files, browser bookmarks, mental notes. When you sit down with an AI coding assistant, **all that context is invisible to it**.

Consigliere solves this by giving your AI assistant a **structured knowledge base** it can actually read:

- 🧠 **Start a session** and your AI already knows your active projects, open decisions, and areas of responsibility
- 💡 **Capture ideas** on the fly — they flow through a lifecycle from raw thought to active project
- 📝 **Never lose context** — session notes, technical findings, and gotchas are preserved and indexed
- 🗂️ **Stay organized** without overhead — the framework does the filing, you do the thinking

## 📦 Installation

cg runs on Linux, macOS and Windows. On a Mac it needs macOS 12 or later, and macOS 13 or later from the first release that is built with Go 1.27.

### Homebrew (macOS / Linux)

```bash
brew install mnemcik/tap/cg
```

Upgrades follow the standard `brew upgrade` flow.

### One-liner (Linux / macOS)

```bash
curl -fsSL https://raw.githubusercontent.com/mnemcik/consigliere/main/install.sh | bash
```

Downloads the latest release, verifies its SHA-256 against `checksums.txt`, checks that it starts on your computer, and installs `cg` to `~/.local/bin`. Pin a specific version with `| bash -s -- --tag v1.2.3`, install elsewhere with `CG_INSTALL_DIR=/usr/local/bin`, or see `install.sh --help` for all flags.

### Manual download

Grab the archive for your platform from [Releases](https://github.com/mnemcik/consigliere/releases) and extract the `cg` binary anywhere on your `$PATH`. It's a **single executable, no runtime needed** — Windows builds ship as `.zip`, everything else as `.tar.gz`.

### Windows

cg itself needs nothing else, but the hooks and status line it sets up for Claude Code are bash scripts. On Windows, Claude Code runs them in Git Bash, so install [Git for Windows](https://git-scm.com/downloads/win); without it, Claude Code runs them in PowerShell, where they don't run. `cg init` and `cg sync` warn when they can't find Git Bash. If it is installed somewhere cg and Claude Code don't look, set `CLAUDE_CODE_GIT_BASH_PATH` to its `bash.exe` in the `env` block of `.claude/settings.json`, which cg reads too, or as an environment variable ([Claude Code on Windows](https://code.claude.com/docs/en/setup#install-on-native-windows)).

### Build from source

```bash
go install github.com/mnemcik/consigliere@latest
```

### Claude Code slash commands

`cg init` installs `/cg-init` and `/match-project` into the workspace's `.claude/commands/` directory. No separate plugin install step.

## 🚀 Quick Start

```bash
mkdir my-workspace && cd my-workspace
cg init
git init && git add -A && git commit -m "Initialize workspace"
```

That's it. You now have a complete workspace:

```
my-workspace/
├── 🔧 .cg.json              # Workspace identity
├── 📜 CLAUDE.md              # AI governance rules
├── 👤 PROFILE.md             # Your role and context
├── 🏛️ areas/                 # Domains of knowledge
├── 📁 projects/              # Active work
├── 💡 ideas/                 # Idea backlog
├── 📝 notes/                 # Findings & reference
├── 🔍 insights/              # Work style observations
└── 📋 templates/             # Templates for all items
```

**Next steps:**

1. ✏️ Edit `PROFILE.md` — tell your AI assistant who you are
2. 🏛️ Define your first **area** (a domain you're responsible for)
3. 💡 Create your first **project** or capture an **idea**
4. 🤖 Run `cg` in the workspace to start your AI session there (`claude` by default; set `session.agent` in `.cg.json` for another tool)

## ⚙️ How It Works

### The workspace is your AI's memory

When you open Claude Code in a Consigliere workspace, it reads `CLAUDE.md` and immediately understands the workspace structure, conventions, and how to keep things organized. No setup, no prompting — it just works.

### Everything flows through a lifecycle

```
  💡 Idea                              📁 Project
 ┌─────────────────────┐    ┌──────────────────────────────┐
 │ raw → exploring → ready ──→ defining → in-progress → done │
 └─────────────────────┘    └──────────┬───────────────────┘
                                       │
                            ┌──────────┴───────────┐
                            │  📝 Notes & Decisions  │
                            │  🏛️ Areas (ref hubs)   │
                            └──────────────────────┘
```

**Ideas** are lightweight captures. When they mature, they become **projects** with structured folders. **Areas** are the connective tissue — domains of knowledge that everything links to.

### Your AI keeps things current

The CLAUDE.md rules instruct AI assistants to:
- ✅ Update project files after every session
- 🔄 Propagate information to related areas and projects
- 📝 Capture technical findings as searchable notes
- 🔍 Draft work style observations (you review before they become rules)

## 🛠️ CLI Commands

| Command | Description |
|---|---|
| `cg init` | 🏗️ Bootstrap a new workspace |
| `cg init --force` | 🔄 Re-initialize (preserves CLAUDE.md and PROFILE.md) |
| `cg` / `cg start [args…]` | 🤖 Start the workspace's AI session (`session.agent`, default `claude`); bare `cg` does this only inside a workspace from a terminal, otherwise prints help. An uncommitted `.cg.local.json` can choose the session's Claude config folder ([details](docs/cg-subcommands.md#machine-local-settings-cglocaljson)) |
| `cg match <prompt>` | 🔍 Find a project matching your description |
| `cg status` | 📊 Workspace overview |
| `cg hold <session\|person\|sleep> [note]` | ⏳ Mark an open session as waiting for another session or a person, or as set aside; typed as a prompt in the session, it normally costs no model turn ([details](docs/cg-subcommands.md#a-session-on-hold-cg-hold)) |
| `cg migrate [--apply]` | 🗂️ Convert items from `## Meta` blocks to YAML frontmatter; dry run unless `--apply`, and refreshes unedited item templates |
| `cg migrate names [--apply [--name <ID>=<new name>]]` | 🏷️ List project folders and area files whose names the next major version refuses, with a proposed name and where each is used; with `--apply`, rename them and everything that refers to them. Mostly cg does this by itself when a session starts ([how it works](docs/renaming-projects-and-areas.md)) |
| `cg version` | ℹ️ Print installed version |
| `cg update check` | 🔎 Check whether a newer `cg` release is available |
| `cg update upgrade` | ⬆️ Download, verify, and install the latest release in place |
| `cg share export <slug> --out <dir>` | 📤 Render a project into a read-only copy that can leave the workspace, after a confidentiality scan ([docs](docs/share.md)) |
| `cg share status [<audience>]` | 🔭 Compare each shared project with what its audience's share repo holds ([docs](docs/share.md)) |
| `cg share publish [<audience>]` | 🚀 Publish each audience's projects to its private share repo, with a terminal review for a first publish or added files ([docs](docs/share.md)) |

### Examples

```bash
$ cg match "authentication strategy"
MATCH: Authentication Strategy
SLUG: auth-strategy
PATH: projects/auth-strategy/
STATUS: In Progress
```

```bash
$ cg status
Consigliere workspace (v1.0.0)

Projects: 11 total, 9 active, 2 standing
Areas:    10
Ideas:    4
Notes:    12
```

## 🔄 Staying up to date

`cg` keeps itself current. Run `cg update check` any time, or `cg update upgrade`
to install the latest release in place (the binary is downloaded from GitHub and
SHA-256-verified before it replaces itself). Installs done via `install.sh` also
**auto-update in the background** — a detached, debounced check that installs new
minor/patch releases and says `✅ cg updated to vX` on your next run and at the start
of your next Claude Code session. Major
(breaking) releases are never auto-installed; you get a heads-up and choose when.

Homebrew installs aren't self-replaced — `cg` points you at `brew upgrade --cask cg`.

A workspace's rules, notes, skills and hooks follow at its next session start, as one commit
([the automatic update](docs/workspace-sync.md#the-automatic-update), off with `CONSIGLIERE_NO_AUTO_SYNC=1`).

Opt out of updates of `cg` itself with `--no-auto-update` (one run), `CONSIGLIERE_AUTO_UPDATE=0` (disable the
background check), or `CONSIGLIERE_NO_UPDATE_NOTICE=1` (silence notices). Full
design + state-file reference: **[docs/auto-update.md](docs/auto-update.md)**.

## 📚 Core Concepts

### 🏛️ Areas

**Reference hubs** — the single source of truth for a domain's systems, contacts, constraints, and current state. Think: *"Identity & Auth"*, *"API Management"*, *"DevOps & Release"*. Every project, idea, and note links to an area instead of duplicating context.

### 📁 Projects

Each project is a folder with a standard structure:

| File | Purpose |
|---|---|
| `README.md` | 🎯 Current state, goals, scope — the source of truth |
| `decisions.md` | ⚖️ Append-only log with status tracking |
| `todo.md` | ✅ What's next |
| `log.md` | 📓 What happened — session summaries, newest first |

A project's README carries `## Goals` when it terminates, or `## Standard to Maintain` when it is a recurring duty with no finish line. Standing projects sit in their own `## Standing Commitments` table in `projects/TODO.md`, are never offered as the next thing to work on, and `cg status` counts them apart from the active ones.

### 💡 Ideas

Lightweight captures: `raw` → `exploring` → `ready` → `promoted` once acted on, as a project or a direct change (or `parked` / `rejected`). Low friction to capture, structured enough to act on.

### 📝 Notes

Session findings organized by category: tool gotchas, workflow patterns, architecture decisions, research, troubleshooting.

### 🔍 Insights

Draft observations about how you work with AI. Created automatically at session end, but **never applied as rules** until you explicitly promote them. You stay in control.

## 🔧 CLAUDE.md: Framework + Your Rules

The generated `CLAUDE.md` cleanly separates what Consigliere manages from what you customize:

```
<!-- cg:section:start=X -->     ← 🔒 Framework sections (updated by Consigliere)
<!-- user:section:start=X -->   ← ✏️ Your sections (never touched)
```

## 🏗️ Building from Source

```bash
git clone https://github.com/mnemcik/consigliere.git
cd consigliere
make build    # → ./cg binary
make test     # 🧪 Run tests
make lint     # 🔍 Run linters
make check    # ✅ Everything
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for development details.

## 📊 Status

**Beta — small user base.** The CLI surface (`init`, `match`, `status`, `version`, `update`) is stable and covered by tests. Framework conventions (sentinel-delimited sections, `.cg.json`, template set) are in active evolution and may change between minor releases; migrations will be documented in `CHANGELOG.md`.

## 📖 Project docs

- [Auto-update](docs/auto-update.md) — `cg update`, the background worker, the major-version gate, and every state file
- [Renaming projects and areas](docs/renaming-projects-and-areas.md) — the name rule, and how to change a name that breaks it
- [Workspace sync](docs/workspace-sync.md) — how a workspace's content follows the framework, by itself at session start or with `cg sync`
- [Extensions (design)](docs/extensions.md) — the `cg-extension.json` manifest, registry, `cg extension`, and contribution points
- [Authoring an extension](EXTENSIONS.md) — tutorial for writing a `cg` extension
- [Contributing](CONTRIBUTING.md) — setup, common tasks, release process, commit conventions
- [Security policy](SECURITY.md) — how to report vulnerabilities privately
- [Code of conduct](CODE_OF_CONDUCT.md) — Contributor Covenant 2.1
- [Changelog](CHANGELOG.md) — Keep a Changelog format, semver

## 📄 License

MIT
