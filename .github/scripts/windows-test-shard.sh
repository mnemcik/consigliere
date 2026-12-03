#!/usr/bin/env bash
# Runs one Windows test shard for ci.yml (see the comments on the shard job there).
#
#   windows-test-shard.sh split <dir> <index> <count> <out-dir>
#       Builds <dir>'s test binary once, lists its tests, runs entry j of the sorted list where
#       j mod <count> = <index> - 1, and fails unless exactly that slice ran. Writes full.txt,
#       slice.txt and ran.txt to <out-dir>.
#   windows-test-shard.sh rest <out-dir>
#       Runs `go test` over every package that $SPLIT_PLAN doesn't split. Writes module.txt,
#       plan.txt, all.txt (go list ./...) and rest.txt to <out-dir>.
#
# Environment: SPLIT_PLAN ("<dir>:<count> ..."), RACE ("true"/"false"), COVER ("true"/"false"),
# COVER_OUT (coverage profile path, when COVER is true).
set -euo pipefail
export LC_ALL=C

race=${RACE:-true}
cover=${COVER:-true}
build_flags=()
[ "$race" = true ] && build_flags+=(-race)

die() { echo "::error::$*" >&2; exit 1; }

# A path for a native Windows program (Go, a test binary) in Git Bash; unchanged elsewhere.
native() { if command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else printf '%s\n' "$1"; fi; }

# Two sorted files hold the same lines.
# comm fails on a missing file with empty output, so check its status too.
same() { local d; d=$(comm -3 "$1" "$2") && [ -z "$d" ]; }

split() {
  local dir=$1 index=$2 count=$3 out=$4
  [[ $index =~ ^[0-9]+$ && $count =~ ^[0-9]+$ ]] && ((index >= 1 && index <= count)) || die "bad shard $index/$count"
  mkdir -p "$out"
  out=$(cd "$out" && pwd)
  local tmp bin pattern status
  tmp=$(mktemp -d)
  bin="$tmp/pkg.test$(go env GOEXE)"
  [ "$cover" = true ] && build_flags+=(-cover)

  # Build once, with the run's flags, from the package directory (where `go test` runs a test binary).
  cd "$dir"
  go test -c ${build_flags[@]+"${build_flags[@]}"} -o "$(native "$bin")" .

  # Every test, fuzz target and example: what a plain `go test` runs. Other lines (benchmarks) are
  # dropped and logged. The match is on the prefix alone, so a name with non-ASCII letters is kept;
  # a line a TestMain printed that starts the same way is kept too, and then fails the ran check.
  "$bin" -test.list '.*' | tr -d '\r' >"$tmp/list.raw"
  grep -E '^(Test|Fuzz|Example)[^[:space:]]*$' "$tmp/list.raw" | sort -u >"$out/full.txt" || true
  if grep -vE '^(Test|Fuzz|Example)[^[:space:]]*$' "$tmp/list.raw" >"$tmp/dropped.txt"; then
    echo "Dropped from the test list:"; cat "$tmp/dropped.txt"
  fi
  awk -v i="$index" -v k="$count" '(NR - 1) % k == i - 1' "$out/full.txt" >"$out/slice.txt"
  [ -s "$out/slice.txt" ] || die "empty slice $index/$count of $dir ($(wc -l <"$out/full.txt") tests)"
  echo "Shard $index/$count of $dir: $(wc -l <"$out/slice.txt") of $(wc -l <"$out/full.txt") tests"

  # Names go into the pattern as listed (Go identifiers need no escaping). A listed line that isn't
  # one changes what the pattern selects, and then fails the ran check below; it never runs as code.
  pattern="^($(awk '{printf "%s%s", (NR > 1 ? "|" : ""), $0}' "$out/slice.txt"))\$"
  local args=(-test.run "$pattern" -test.v -test.timeout=10m -test.paniconexit0)
  [ "$cover" = true ] && args+=("-test.coverprofile=$(native "${COVER_OUT:?}")")
  set +e
  "$bin" "${args[@]}" 2>&1 | tee "$tmp/test.log"
  status=${PIPESTATUS[0]}
  set -e
  [ "$status" -eq 0 ] || die "tests failed in shard $index/$count of $dir (exit $status)"

  # What ran: top-level results only (subtests have a / in their name and are indented).
  tr -d '\r' <"$tmp/test.log" | sed -nE 's/^--- (PASS|SKIP): ([^ /]+) .*/\2/p' | sort -u >"$out/ran.txt"
  if ! same "$out/slice.txt" "$out/ran.txt"; then
    echo "Planned but not run:"; comm -23 "$out/slice.txt" "$out/ran.txt" || true
    echo "Run but not planned:"; comm -13 "$out/slice.txt" "$out/ran.txt" || true
    die "shard $index/$count of $dir didn't run exactly its slice"
  fi
  rm -rf "$tmp"
}

rest() {
  local out=$1 entry dir
  mkdir -p "$out"
  go list -m >"$out/module.txt"
  go list ./... | sort >"$out/all.txt"
  : >"$out/plan.txt"
  : >"$out/split.txt"
  for entry in ${SPLIT_PLAN:?}; do
    dir=${entry%%:*}
    [[ $entry == *:* && -n $dir && $dir != . ]] || die "bad SPLIT_PLAN entry: $entry"
    echo "$dir ${entry#*:}" >>"$out/plan.txt"
    go list "./$dir" >>"$out/split.txt"
  done
  sort "$out/split.txt" | comm -23 "$out/all.txt" - >"$out/rest.txt"
  [ -s "$out/rest.txt" ] || die "no packages left for the rest shard"
  local args=(-v)
  [ "$race" = true ] && args+=(-race)
  [ "$cover" = true ] && args+=("-coverprofile=$(native "${COVER_OUT:?}")")
  # shellcheck disable=SC2046 # one package per word
  go test "${args[@]}" $(cat "$out/rest.txt")
}

case ${1:-} in
  split) shift; split "$@" ;;
  rest) shift; rest "$@" ;;
  *) die "usage: $0 split <dir> <index> <count> <out-dir> | rest <out-dir>" ;;
esac
