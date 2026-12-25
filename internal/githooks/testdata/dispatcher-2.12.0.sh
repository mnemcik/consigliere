#!/bin/sh
# cg-git-hook-dispatcher
# Installed by cg: runs the approved scripts extensions contribute in
# .cg/git-hooks/<hook>.d/. cg rewrites or removes this file; a hook that was
# here before cg is kept as <hook>.pre-cg and runs first.
hook=$(basename "$0")
input=$(mktemp) || exit 1
trap 'rm -f "$input"' EXIT
cat > "$input"
status=0
if [ -x "$0.pre-cg" ]; then
	"$0.pre-cg" "$@" < "$input" || status=$?
fi
common=$(git rev-parse --path-format=absolute --git-common-dir) || exit $status
allow="$common/cg-hooks.allow"
[ -f "$allow" ] || exit $status
root=$(sed -n 's/^root //p' "$allow")
if [ ! -d "$root" ]; then
	# The main worktree moved since cg last wrote the allow file.
	root=$(git worktree list --porcelain | sed -n '1s/^worktree //p')
fi
if [ ! -d "$root/.cg/git-hooks/$hook.d" ] && grep -q " .cg/git-hooks/$hook.d/" "$allow"; then
	echo "cg: approved $hook scripts not found under $root; run a cg command there (e.g. cg sync --apply) to refresh" >&2
	case "$hook" in pre-*) exit 1 ;; esac
fi
c1=$(printf '\302[\200-\237]') # U+0080 to U+009F in UTF-8
for script in "$root/.cg/git-hooks/$hook.d"/*; do
	[ -f "$script" ] || continue
	name=${script##*/}
	shown=$(printf '%s' "$name" | LC_ALL=C tr '\001-\037\177' '[?*]' | LC_ALL=C sed "s/$c1/?/g")
	if [ "$shown" != "$name" ]; then
		printf '%s\n' "cg: not running .cg/git-hooks/$hook.d/$shown: a script with a control character in its name is never approved" >&2
		continue
	fi
	rel=".cg/git-hooks/$hook.d/$name"
	oid=$(git hash-object --no-filters -- "$script") || continue
	if ! grep -qxF "$oid $rel" "$allow"; then
		printf '%s\n' "cg: not running $rel: it is not an approved extension script (cg extension install or update approves it)" >&2
		continue
	fi
	if [ -x "$script" ]; then
		"$script" "$@" < "$input" || status=$?
	else
		sh "$script" "$@" < "$input" || status=$?
	fi
done
exit $status
