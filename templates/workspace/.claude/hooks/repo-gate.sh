#!/usr/bin/env bash
# Consigliere hook wrapper (PreToolUse, Write|Edit|NotebookEdit) — delegates to the cg binary.
# Denies the first write per session to an external repo's primary clone, pointing at a worktree.
# `cg init --force` rewrites this file, so keep any custom logic minimal.
if ! command -v cg >/dev/null 2>&1; then
  exit 0 # cg not installed — don't gate the tool call
fi
exec cg session repo-gate
