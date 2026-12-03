#!/usr/bin/env bash
# Decides whether a pull_request run of ci.yml may skip its lint, test and build steps (#284).
#
#   docs-only.sh                         reads a path list on stdin, prints docs-only or code
#   docs-only.sh decide <head-sha> <out> in a pull_request checkout (fetch-depth: 2): prints
#                                        docs-only when HEAD is a merge whose second parent is
#                                        <head-sha> and whose diff to its first parent is docs-only,
#                                        else code; writes the diff it read to <out> and logs it
#   docs-only.sh --self-test             checks both against fixed cases
#
# Docs-only: at least one path, every path ends in .md, and none is code. Code is everything
# under templates/ (embedded in cg), and every Markdown file a test reads: docs/templates/ and
# EXTENSIONS.md (internal/extension/skills_template_test.go) and anything under a testdata/
# directory. A new test that reads another Markdown file adds it here; the push run on main,
# which always runs everything, is the backstop.
#
# Every failure decides code: a command that fails, a HEAD that isn't such a merge, an empty
# diff. The script reads no event field; the caller passes the PR's head SHA.
set -uo pipefail
export LC_ALL=C

# The .md check is case-sensitive (README.MD decides code); the code paths are matched without
# case, since macOS and Windows checkouts put Templates/x.md into templates/.
classify() {
  local p lower n=0
  while IFS= read -r p || [ -n "$p" ]; do
    n=$((n + 1))
    case $p in *.md) ;; *) echo code; return ;; esac
    lower=$(printf '%s' "$p" | tr '[:upper:]' '[:lower:]') && [ -n "$lower" ] || { echo code; return; }
    case $lower in templates/* | docs/templates/* | extensions.md) echo code; return ;; esac
    case /$lower in */testdata/*) echo code; return ;; esac
  done
  if [ "$n" -gt 0 ]; then echo docs-only; else echo code; fi
}

# The diff is read with git's default path quoting: a path git quotes (non-ASCII, a newline)
# ends in a quote, not in .md, so it decides code.
decide() {
  local head=${1:-} out=${2:-} parents
  [ -n "$out" ] && : >"$out" || { echo code; return; }
  [[ $head =~ ^[0-9a-f]{40}$ ]] || { echo "not a commit SHA: $head" >&2; echo code; return; }
  parents=$(git rev-list --parents -n 1 HEAD) || { echo code; return; }
  read -r -a parents <<<"$parents"
  if [ "${#parents[@]}" -ne 3 ] || [ "${parents[2]}" != "$head" ]; then
    echo "HEAD is not a merge of the PR's head $head" >&2
    echo code
    return
  fi
  git diff --name-only --no-renames HEAD^1 HEAD >"$out" || { echo code; return; }
  # Path names come from the PR: the runner reads no workflow command in them.
  local token
  token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
  [[ $token =~ ^[0-9a-f]{32}$ ]] || { echo code; return; }
  { echo "Changed paths:"; echo "::stop-commands::$token"; sed 's/^/  /' "$out"; echo "::$token::"; } >&2
  classify <"$out"
}

self_test() {
  local failed=0 t got want
  check() { # <want> <got> <case>
    if [ "$2" = "$1" ]; then echo "ok    $1  $3"; else echo "FAIL  want $1, got $2: $3"; failed=1; fi
  }
  cls() { printf '%s' "$1" | classify; }
  nl=$'\n'

  # B1: classification.
  check docs-only "$(cls "README.md$nl")" "root Markdown"
  check docs-only "$(cls "docs/guide.md$nl")" "docs/ Markdown"
  check docs-only "$(cls ".github/pull_request_template.md$nl")" ".github/ Markdown"
  check docs-only "$(cls "CONTRIBUTING.md${nl}docs/a/b.md${nl}specs/x/spec.md")" "several, no trailing newline"
  check code "$(cls "templates/workspace/CLAUDE.md$nl")" "templates/"
  check code "$(cls "docs/templates/extension-skill/SKILL.md$nl")" "docs/templates/ (read by a test)"
  check code "$(cls "EXTENSIONS.md$nl")" "EXTENSIONS.md (read by a test)"
  check code "$(cls "internal/migrate/testdata/shipped/note.md$nl")" "testdata/ Markdown"
  check code "$(cls "cmd/root.go$nl")" "non-Markdown"
  check code "$(cls ".github/workflows/ci.yml$nl")" "workflow"
  check code "$(cls "README.MD$nl")" "upper-case extension"
  check code "$(cls "Templates/workspace/x.md$nl")" "Templates/ (same directory on macOS and Windows)"
  check code "$(cls "docs/Templates/x.md$nl")" "docs/Templates/"
  check code "$(cls "a/TestData/x.md$nl")" "TestData/"
  check code "$(cls "extensions.md$nl")" "extensions.md"
  check code "$(cls "README.md${nl}cmd/root.go$nl")" "mixed list"
  check code "$(cls "")" "empty list"
  check code "$(cls "$nl")" "an empty line"
  check code "$(cls "\"docs/\\303\\244.md\"$nl")" "a quoted path"

  # B3: decide on real merges.
  t=$(mktemp -d)
  g() { git -C "$t/r" -c user.name=t -c user.email=t@example.invalid -c commit.gpgsign=false "$@" >/dev/null 2>&1; }
  git init -q -b main "$t/r"
  mkdir -p "$t/r/templates" "$t/r/docs"
  echo a >"$t/r/README.md"; echo a >"$t/r/main.go"; echo a >"$t/r/templates/t.md"
  g add -A; g commit -m base
  pr() { # <branch> <command>: a branch off main with one commit, merged into main without fast-forward
    g checkout -q -b "$1" main
    (cd "$t/r" && eval "$2") || { echo "FAIL  setting up the $1 case"; failed=1; }
    g add -A; g commit --allow-empty -m "$1"
    g checkout -q --detach main; g merge --no-ff -m "merge $1" "$1"
  }
  dec() { (cd "$t/r" && "$self" decide "$1" "$t/out" 2>/dev/null) || echo "exit $?"; }
  sha() { git -C "$t/r" rev-parse "$1"; }

  pr docs 'echo b >>README.md; echo b >docs/x.md'
  check docs-only "$(dec "$(sha docs)")" "merge of the PR's head, docs only"
  check "README.md${nl}docs/x.md" "$(cat "$t/out")" "writes the diff it read"
  check code "$(dec "$(sha HEAD^1)")" "HEAD^2 is not the given head"
  check code "$(dec "$(sha docs | tr 0-9a-f a-f0-9)")" "an unknown head SHA"
  check code "$(dec "not-a-sha")" "a head that isn't a SHA"
  check code "$( (cd "$t/r" && "$self" decide "$(sha docs)" "" 2>/dev/null) )" "no output file"
  pr code 'echo b >>main.go; echo c >>README.md'
  check code "$(dec "$(sha code)")" "merge with a code change"
  pr move 'mkdir -p docs && git mv templates/t.md docs/t.md'
  check code "$(dec "$(sha move)")" "a file moved out of templates/ (--no-renames)"
  pr empty ':'
  check code "$(dec "$(sha empty)")" "an empty diff"
  g checkout -q --detach docs
  check code "$(dec "$(sha docs)")" "HEAD is the PR's head, not a merge"
  check code "$( (cd "$t" && "$self" decide "$(sha docs)" "$t/out" 2>/dev/null) )" "not a git repository (git fails)"
  rm -rf "$t"

  [ "$failed" -eq 0 ] && echo "self-test passed" || { echo "::error::docs-only.sh self-test failed"; return 1; }
}

self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
case ${1:-} in
  "") classify ;;
  decide) shift; decide "$@" ;;
  --self-test) self_test ;;
  *) echo "usage: $0 [decide <head-sha> <out> | --self-test] (a path list on stdin)" >&2; exit 2 ;;
esac
