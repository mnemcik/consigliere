---
description: >-
  Bootstrap a new Consigliere workspace in the current directory. Creates the folder structure,
  templates, index files, .cg.json, CLAUDE.md, and PROFILE.md. Use when the user wants
  to set up a new personal workspace or knowledge base.
allowed-tools: Bash
argument-hint: "[--force]"
---

# /cg-init — Workspace Bootstrapper

This skill invokes the `cg` CLI tool to bootstrap a Consigliere workspace.

## Instructions

Run the following command:

```bash
cg init $ARGUMENTS
```

If `cg` is not found in PATH, inform the user they need to install Consigliere so that `cg` is on PATH. Never run a `cg` binary from inside the workspace instead: a shared or cloned workspace can carry one that someone else wrote.

- Install with Homebrew or the install script: see the Installation section of https://github.com/mnemcik/consigliere
- Download from: https://github.com/mnemcik/consigliere/releases
- Or build from source: `go install github.com/mnemcik/consigliere@latest`, which names the binary `consigliere`; rename it to `cg`

Report the output of the command to the user.
