#!/usr/bin/env bash
# B5 (spec.md): runs the `Check the shards` step of ci.yml's `Test (windows-latest)` job, read
# from the workflow itself, against fixture folders of docs-only markers. Needs yq (mikefarah, v4).
# Kept as history like measure.sh; CI doesn't run it.
set -uo pipefail
export LC_ALL=C

root=$(git rev-parse --show-toplevel)
script=$(yq -r '.jobs.test-windows.steps[] | select(.name == "Check the shards") | .run' "$root/.github/workflows/ci.yml")
[ -n "$script" ] || { echo "no Check the shards step in ci.yml" >&2; exit 2; }
plan=$(yq -r '.jobs.test-windows-shard.env.SPLIT_PLAN' "$root/.github/workflows/ci.yml")

# The artifact names the plan gives, as the shards name them.
names() {
  local entry dir i
  echo windows-shard-rest
  for entry in $plan; do
    dir=${entry%%:*}
    for i in $(seq 1 "${entry#*:}"); do echo "windows-shard-${dir//\//_}-$i"; done
  done
}

# A folder with one docs-only marker per name, as the shards upload them.
markers() { # <dir>
  local a
  for a in $(names); do
    mkdir -p "$1/shards/$a"
    printf 'README.md\ndocs/guide.md\n' >"$1/shards/$a/docs-only.txt"
  done
  for entry in $plan; do echo "${entry%%:*} ${entry#*:}"; done >"$1/shards/windows-shard-rest/plan.txt"
}

failed=0
run() { # <want: pass|fail> <case> <setup command> [<shards result>]
  local d out status
  d=$(mktemp -d)
  markers "$d"
  (cd "$d" && eval "$3")
  out=$(cd "$d" && SHARDS_RESULT=${4:-success} bash -c "$script" 2>&1)
  status=$?
  if { [ "$1" = pass ] && [ "$status" -eq 0 ]; } || { [ "$1" = fail ] && [ "$status" -ne 0 ]; }; then
    echo "ok    $1  $2"
  else
    echo "FAIL  want $1, exit $status: $2"
    failed=1
  fi
  sed 's/^/        /' <<<"$out"
  rm -rf "$d"
}

echo "artifacts: $(names | tr '\n' ' ')"
run pass "the plan's full set of markers, one diff" ":"
run fail "a marker missing (cmd 3)" "rm -r shards/windows-shard-cmd-3"
run fail "an extra marker (cmd 6)" "cp -r shards/windows-shard-cmd-1 shards/windows-shard-cmd-6"
run fail "a mixed set: one shard with test lists" "rm shards/windows-shard-internal_share-1/docs-only.txt; touch shards/windows-shard-internal_share-1/full.txt"
run fail "a mixed set: the rest shard with test lists" "rm shards/windows-shard-rest/docs-only.txt; touch shards/windows-shard-rest/rest.txt"
run fail "markers with different diffs" "echo cmd/root.go >>shards/windows-shard-cmd-2/docs-only.txt"
run fail "no rest shard" "rm -r shards/windows-shard-rest"
run fail "a shard failed" ":" failure
run fail "the run was cancelled" ":" cancelled
# Test mode: lists, no marker; the list checks (C4) still pass on good lists and fail on bad ones.
lists='find shards -name docs-only.txt -delete; r=shards/windows-shard-rest; echo example.com/m >$r/module.txt
  printf "example.com/m/x\n" >$r/rest.txt; printf "example.com/m/cmd\nexample.com/m/internal/share\nexample.com/m/internal/worktree\nexample.com/m/x\n" >$r/all.txt
  for i in 1 2 3 4 5; do d=shards/windows-shard-cmd-$i; printf "TestA\nTestB\nTestC\nTestD\nTestE\n" >$d/full.txt; sed -n "${i}p" $d/full.txt >$d/slice.txt; cp $d/slice.txt $d/ran.txt; done
  for k in internal_share internal_worktree; do d=shards/windows-shard-$k-1; echo TestA >$d/full.txt; cp $d/full.txt $d/slice.txt; cp $d/full.txt $d/ran.txt; done'
run pass "test lists, no markers: the list checks pass" "$lists"
run fail "test lists, one test didn't run" "$lists; : >shards/windows-shard-cmd-4/ran.txt"
run fail "no markers: the list checks run" "find shards -name docs-only.txt -delete; echo example.com/m >shards/windows-shard-rest/module.txt; touch shards/windows-shard-rest/rest.txt shards/windows-shard-rest/all.txt"
[ "$failed" -eq 0 ] && echo "all cases as expected" || { echo "some cases failed"; exit 1; }
