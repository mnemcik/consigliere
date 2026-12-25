#!/bin/bash
# Checks `test-shard.sh all` (A3, A4 and A6 of spec.md) on a small Go module, one copy per case, in
# a temp folder. On macOS /bin/bash is Bash 3.2, and the script under test runs with the same one.
# shellcheck disable=SC2016 # the edits quote the script's own text
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
export SPLIT_PLAN="big:3 internal/mid:2"

tests() { # <package dir> <number of tests>
  local i
  mkdir -p "$1"
  printf 'package %s\n\nimport "testing"\n\n' "${1##*/}" >"$1/a_test.go"
  for ((i = 1; i <= $2; i++)); do echo "func Test$i(t *testing.T) {}" >>"$1/a_test.go"; done
}
edit() { # <file> <sed expression>: fails when it changes nothing
  sed "$2" "$1" >../edited
  if cmp -s "$1" ../edited; then echo "the edit of $1 changed nothing"; exit 1; fi
  cat ../edited >"$1"
}
fail_test() { edit "$1/a_test.go" "s/^func $2(.*/func $2(t *testing.T) { t.Fatal(\"made to fail\") }/"; }

n=0
check() { # <name> <expected exit> <command that breaks something> <text that must be in the output>...
  n=$((n + 1))
  run "$@" >"$t/result-$n" 2>&1 &
  if ((n % 3 == 0)); then wait; fi
}
run() {
  local name=$1 want=$2 breaking=$3 got=0 text ok=1 c=$t/case-$n
  shift 3
  mkdir -p "$c/m" "$c/bin"
  ln -s /bin/bash "$c/bin/bash"
  export PATH="$c/bin:$PATH" COVER_OUT="$c/cov"
  cd "$c/m"
  printf 'module example.com/m\n\ngo 1.25\n' >go.mod
  tests big 7; tests internal/mid 3; tests small 2; tests other 1
  cp "$root/.github/scripts/test-shard.sh" ../shard.sh
  eval "$breaking"
  bash ../shard.sh all 3 "$c/out" >"$c/log" 2>&1 || got=$?
  [ "$got" = "$want" ] || { ok=0; echo "  exit $got, expected $want"; }
  for text in "$@"; do grep -qF -- "$text" "$c/log" || { ok=0; echo "  not in the output: $text"; }; done
  if [ "$want" = 0 ]; then
    for text in big-1 big-2 big-3 internal_mid-1 internal_mid-2 rest; do
      [ -s "$c/cov/$text.out" ] || { ok=0; echo "  no coverage file for $text"; }
    done
  fi
  [ ! -e "$c/child-ended" ] || { ok=0; echo "  waited for a process that a test left running"; }
  if [ $ok = 1 ]; then echo "ok    $name"; else sed 's/^/    /' "$c/log"; echo "FAIL  $name"; fi
}

echo "bash $BASH_VERSION"
check "all pass" 0 : \
  "big: 7 tests in 3 part(s), all ran" "internal/mid: 3 tests in 2 part(s), all ran" "rest: 2 packages"
export RACE=false # the rest doesn't depend on it, and builds faster without
check "a test of a split package fails" 1 'fail_test big Test2' \
  "::error::part big-2 failed" "made to fail" "  --- FAIL: Test2" "Part big-1: exit 0" "Part big-3: exit 0" \
  "Part internal_mid-1: exit 0" "Part internal_mid-2: exit 0" "Part rest: exit 0"
check "a test of the rest fails" 1 'fail_test small Test1' \
  "::error::part rest failed" "  --- FAIL: Test1" "Part big-1: exit 0" "Part internal_mid-2: exit 0"
# shellcheck disable=SC2034 # used by the edit below
leave_child='func Test3(t *testing.T) { c := exec.Command("sh", "-c", "sleep 120; touch ../../child-ended"); c.Stdout = os.Stdout; c.Start(); t.Fatal("made to fail") }'
check "a failed test leaves a process running" 1 \
  'edit big/a_test.go "s/^import .*/import (\"os\"; \"os\/exec\"; \"testing\")/"; edit big/a_test.go "/^func Test3(/d"; echo "$leave_child" >>big/a_test.go' \
  "::error::part big-3 failed" "made to fail"
check "a package doesn't build" 1 'edit other/a_test.go "s/{}/{ nothing() }/"' "the tests don't build"
check "a part goes missing" 1 \
  'printf "#!/bin/bash\ngrep -v \"split big 2\" | \"%s\" \"\$@\"\n" "$(command -v xargs)" >../bin/xargs; chmod +x ../bin/xargs' \
  "::error::part big-2 didn't run to its end"
check "a test runs in no part" 1 'edit ../shard.sh "s/(NR - 1) % k == i - 1/NR > 1 \&\& &/"' \
  "big: the tests that ran don't match its test list"
check "a test runs in two parts" 1 'edit ../shard.sh "s/(NR - 1) % k == i - 1/NR == 1 || &/"' \
  "big: the tests that ran don't match its test list"
check "a package runs in no part" 1 'edit ../shard.sh "s/all.txt\" - >/all.txt\" - | grep -v small >/"' \
  "the packages don't match go list ./..."
check "two parts have the same name" 1 \
  'tests internal_mid 2; fail_test internal/mid Test1; export SPLIT_PLAN="internal/mid:1 internal_mid:1"' \
  "two parts have the same name: internal_mid-1"
check "a TestMain hides a test in the list" 1 \
  'edit big/a_test.go "s/^import .*/import (\"fmt\"; \"os\"; \"testing\")/"; echo "func TestMain(m *testing.M) { fmt.Print(\"text\"); os.Exit(m.Run()) }" >>big/a_test.go' \
  "the test list of big holds a line that isn't a test or a benchmark"
wait
for ((i = 1; i <= n; i++)); do cat "$t/result-$i"; done | tee "$t/results"
[ "$(grep -c '^ok ' "$t/results")" -eq "$n" ]
