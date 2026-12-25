#!/usr/bin/env bash
# Runs the tests in parts for ci.yml: on Windows one part per job (see the comments on the shard
# job there), on macOS all parts side by side in one job.
#
#   test-shard.sh split <dir> <index> <count> <out-dir>
#       Builds <dir>'s test binary once, lists its tests, runs entry j of the sorted list where
#       j mod <count> = <index> - 1, and fails unless exactly that slice ran. Writes full.txt,
#       slice.txt and ran.txt to <out-dir>.
#   test-shard.sh rest <out-dir>
#       Runs `go test` over every package that $SPLIT_PLAN doesn't split. Writes module.txt,
#       plan.txt, all.txt (go list ./...) and rest.txt to <out-dir>.
#   test-shard.sh all <jobs> <out-dir>
#       Runs every part of $SPLIT_PLAN and the rest on this machine, <jobs> at a time, each with
#       its files and log in a folder of its own in <out-dir>. A failed part doesn't stop the others,
#       but nothing runs when the tests don't build.
#       Fails unless every part passed and every package and every test of a split package ran once.
#
# Environment: SPLIT_PLAN ("<dir>:<count> ..."), RACE ("true"/"false"), COVER ("true"/"false"),
# COVER_OUT (when COVER is true: the coverage profile's path; for "all" a folder, one profile per
# part), REST_JOBS (how many packages "rest" builds and tests at once; default: go's own),
# LIVE ("false": "split" prints the tests' output only when they have ended).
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
    # Text that a TestMain printed without a line break hides the name of the test after it.
    if grep -qvE '^Benchmark[^[:space:]]*$' "$tmp/dropped.txt"; then
      die "the test list of $dir holds a line that isn't a test or a benchmark"
    fi
  fi
  awk -v i="$index" -v k="$count" '(NR - 1) % k == i - 1' "$out/full.txt" >"$out/slice.txt"
  [ -s "$out/slice.txt" ] || die "empty slice $index/$count of $dir ($(wc -l <"$out/full.txt") tests)"
  echo "Shard $index/$count of $dir: $(wc -l <"$out/slice.txt") of $(wc -l <"$out/full.txt") tests"

  # Names go into the pattern as listed (Go identifiers need no escaping). A listed line that isn't
  # one changes what the pattern selects, and then fails the ran check below; it never runs as code.
  pattern="^($(awk '{printf "%s%s", (NR > 1 ? "|" : ""), $0}' "$out/slice.txt"))\$"
  local args=(-test.run "$pattern" -test.v -test.timeout=10m -test.paniconexit0)
  [ "$cover" = true ] && args+=("-test.coverprofile=$(native "${COVER_OUT:?}")")
  if [ "${LIVE:-true}" = true ]; then
    set +e
    "$bin" "${args[@]}" 2>&1 | tee "$tmp/test.log"
    status=${PIPESTATUS[0]}
    set -e
  else
    # No pipe: tee would wait for a process that a test left running, past the time limit.
    status=0
    "$bin" "${args[@]}" >"$tmp/test.log" 2>&1 || status=$?
    cat "$tmp/test.log"
  fi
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
  [ -n "${REST_JOBS:-}" ] && args+=(-p "$REST_JOBS")
  # shellcheck disable=SC2046 # one package per word
  go test "${args[@]}" $(cat "$out/rest.txt")
}

# Runs one part for "all", with its output in a log, and records how it ended.
part() {
  local out=$1 key start=$SECONDS status=0
  shift
  key=$(part_key "$@")
  mkdir -p "$out/$key"
  [ "$cover" = true ] && export COVER_OUT="${COVER_OUT:?}/$key.out"
  # The parts already share the processors, so the rest takes one package at a time.
  LIVE=false REST_JOBS=1 bash "$0" "$@" "$out/$key" >"$out/$key/log.txt" 2>&1 || status=$?
  echo "$status" >"$out/$key/exit.txt"
  echo "Part $key: exit $status after $((SECONDS - start)) s"
}

# The folder name of a part: rest, or <dir>-<index> with / as _.
part_key() { if [ "$1" = rest ]; then echo rest; else echo "${2//\//_}-$3"; fi; }

all() {
  local jobs=$1 out=$2 tmp entry dir count i key words bad=0
  [[ $jobs =~ ^[1-9][0-9]*$ ]] || die "bad number of jobs: $jobs"
  mkdir -p "$out"
  out=$(cd "$out" && pwd)
  [ -z "$(ls -A "$out")" ] || die "$out isn't empty"
  tmp=$(mktemp -d)
  if [ "$cover" = true ]; then
    mkdir -p "${COVER_OUT:?}"
    COVER_OUT=$(cd "$COVER_OUT" && pwd)
    export COVER_OUT
    build_flags+=(-cover)
  fi

  for entry in ${SPLIT_PLAN:?}; do
    dir=${entry%%:*} count=${entry#*:}
    [[ $count =~ ^[1-9][0-9]*$ ]] || die "bad SPLIT_PLAN entry: $entry"
    for ((i = 1; i <= count; i++)); do echo "split $dir $i $count"; done
  done >"$tmp/parts"
  echo rest >>"$tmp/parts"
  # Two parts with one name would share a folder, and one result would hide the other.
  while read -r -a words; do part_key "${words[@]}"; done <"$tmp/parts" | sort | uniq -d >"$tmp/twice"
  [ ! -s "$tmp/twice" ] || die "two parts have the same name: $(tr '\n' ' ' <"$tmp/twice")"

  # Compile once, so that the parts don't all compile the same packages at the same time.
  go test -c ${build_flags[@]+"${build_flags[@]}"} -o /dev/null ./... || die "the tests don't build"

  # How a part ended is read from its exit.txt below, not from xargs.
  xargs -P "$jobs" -L 1 bash "$0" part "$out" <"$tmp/parts" || true

  while read -r -a words; do
    key=$(part_key "${words[@]}")
    echo "::group::Output of part $key"
    cat "$out/$key/log.txt" || true
    echo "::endgroup::"
  done <"$tmp/parts"

  while read -r -a words; do
    key=$(part_key "${words[@]}")
    if [ ! -f "$out/$key/exit.txt" ]; then
      echo "::error::part $key didn't run to its end"; bad=1
    elif [ "$(cat "$out/$key/exit.txt")" != 0 ]; then
      echo "::error::part $key failed"; bad=1
      grep -E '^[[:space:]]*--- FAIL|^FAIL|^panic:|^::error::' "$out/$key/log.txt" | sed 's/^::error:://; s/^/  /' || true
    fi
  done <"$tmp/parts"
  [ "$bad" = 0 ] || exit 1

  # Each split package: every test in exactly one part (a test in two parts is there twice).
  for entry in $SPLIT_PLAN; do
    dir=${entry%%:*} key=${entry%%:*}
    key=${key//\//_}
    for ((i = 1; i <= ${entry#*:}; i++)); do
      same "$out/$key-$i/full.txt" "$out/$key-1/full.txt" || die "$dir: part $i listed different tests"
      cat "$out/$key-$i/ran.txt"
    done | sort >"$tmp/ran.txt"
    same "$tmp/ran.txt" "$out/$key-1/full.txt" || {
      comm -3 "$tmp/ran.txt" "$out/$key-1/full.txt" || true
      die "$dir: the tests that ran don't match its test list"
    }
    echo "$dir: $(($(wc -l <"$tmp/ran.txt"))) tests in ${entry#*:} part(s), all ran"
  done
  # And every package: split, or in the rest.
  sort "$out/rest/split.txt" "$out/rest/rest.txt" >"$tmp/packages.txt"
  same "$tmp/packages.txt" "$out/rest/all.txt" || die "the packages don't match go list ./..."
  echo "rest: $(($(wc -l <"$out/rest/rest.txt"))) packages"
  rm -rf "$tmp"
}

case ${1:-} in
  split) shift; split "$@" ;;
  rest) shift; rest "$@" ;;
  all) shift; all "$@" ;;
  part) shift; part "$@" ;; # internal, for all
  *) die "usage: $0 split <dir> <index> <count> <out-dir> | rest <out-dir> | all <jobs> <out-dir>" ;;
esac
