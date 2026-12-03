#!/usr/bin/env bash
# CI timing for #284 (spec.md, "Measurement"). Reads the GitHub API with gh; changes nothing.
#
#   measure.sh baseline <count> <before-iso8601>   last <count> successful pull_request runs of ci.yml
#                                                  created before the timestamp (M1)
#   measure.sh attempts <run-id>...                every attempt of each run (M2, M3)
#   measure.sh queue <since-iso8601> <until-iso8601> [<exclude-branch>]
#                                                  shard queue times of all ci.yml runs in the window (M4)
#
# Per attempt it prints: run id, attempt, event, wall (attempt start to the end of the last of the
# four required CI checks), each required check's duration, the slowest Windows shard, the shard
# queue max, and which required check ended last. "summary" lines give p50/p90 over the attempts.
set -euo pipefail

repo=${REPO:-mnemcik/consigliere}
required='["Lint","Test (ubuntu-latest)","Test (macos-latest)","Test (windows-latest)"]'

# One TSV line per attempt.
attempt_line() {
  local id=$1 n=$2 started
  started=$(gh api "repos/$repo/actions/runs/$id/attempts/$n" --jq '[.run_started_at, .event, .conclusion] | @tsv')
  gh api --paginate "repos/$repo/actions/runs/$id/attempts/$n/jobs?per_page=100" --jq '.jobs[]' |
    jq -rs --arg id "$id" --arg n "$n" --arg meta "$started" --argjson req "$required" '
      ($meta | split("\t")) as [$start, $event, $concl]
      | def t: fromdateiso8601;
        def dur: if .started_at and .completed_at then ((.completed_at|t) - (.started_at|t)) else null end;
        # A shard that never started (cancelled while queued, or still queued) waited at least
        # until it was cancelled, or until now: a lower bound, so M4 keeps contended attempts.
        def queue: ((.started_at // .completed_at // (now|todate))|t) - (.created_at|t);
      [ .[] | select(.name as $x | $req | index($x)) ] as $reqjobs
      | [ .[] | select(.name | startswith("Windows shard")) ] as $shards
      | ($reqjobs | map(select(.completed_at)) | max_by(.completed_at|t)) as $last
      | [ $id, $n, $event, $concl,
          (if ($reqjobs | map(select(.completed_at)) | length) == 4 then (($last.completed_at|t) - ($start|t)) else "NA" end),
          ($req[] as $r | ($reqjobs | map(select(.name == $r)) | first | if . then (dur // "NA") else "NA" end)),
          # A shard not started or not finished makes the slowest-shard maximum unknown: NA, never 0.
          (if ($shards|length) > 0 and ($shards | all(dur != null)) then ($shards | map(dur) | max) else "NA" end),
          (if ($shards|length) > 0 then ($shards | map(queue) | max) else "NA" end),
          (if ($reqjobs | map(select(.completed_at)) | length) == 4 then $last.name else "NA" end)
        ] | @tsv'
}

header() {
  printf 'run\tattempt\tevent\tconclusion\twall_s\tlint_s\tubuntu_s\tmacos_s\twindows_s\tslowest_shard_s\tshard_queue_max_s\tlast_required\n'
}

# p50/p90 (nearest rank) of column $1 over the TSV on stdin, numeric rows only;
# with a third argument "success", only rows of successful attempts.
summary() {
  local col=$1 name=$2 only=${3:-}
  awk -F'\t' -v c="$col" -v only="$only" '$c ~ /^[0-9.]+$/ && (only != "success" || $4 == "success") {print $c}' | sort -n |
    awk -v name="$name" '{a[NR]=$1} END {
      if (NR == 0) { print "summary\t" name "\tn=0"; exit }
      p50 = a[int((NR*50+99)/100)]; p90 = a[int((NR*90+99)/100)]
      printf "summary\t%s\tn=%d\tp50=%s\tp90=%s\n", name, NR, p50, p90 }'
}

# report [all]: times count successful attempts only (M1, M2, M3). The queue counts
# successful attempts too, or every attempt with "all" (queue mode, M4).
report() {
  local tmp queue_rows=success
  [ "${1:-}" = all ] && queue_rows=all
  tmp=$(mktemp)
  header
  while read -r id n; do attempt_line "$id" "$n"; done | tee "$tmp"
  summary 5 wall_s success <"$tmp"
  summary 9 windows_s success <"$tmp"
  summary 10 slowest_shard_s success <"$tmp"
  summary 11 shard_queue_max_s "$queue_rows" <"$tmp"
  rm -f "$tmp"
}

case ${1:-} in
  baseline)
    count=$2 before=$3
    gh api --paginate "repos/$repo/actions/workflows/ci.yml/runs?event=pull_request&status=success&per_page=100&created=<$before" \
      --jq '.workflow_runs[] | "\(.id) \(.run_attempt)"' | awk -v c="$count" 'NR <= c' | report   # the successful (last) attempt
    ;;
  attempts)
    shift
    for id in "$@"; do
      last=$(gh api "repos/$repo/actions/runs/$id" --jq .run_attempt)
      for n in $(seq 1 "$last"); do echo "$id $n"; done
    done | report
    ;;
  queue)
    since=$2 until=$3 exclude=${4:-}
    gh api --paginate "repos/$repo/actions/workflows/ci.yml/runs?per_page=100&created=$since..$until" \
      --jq ".workflow_runs[] | select(.head_branch != \"$exclude\") | \"\(.id) \(.run_attempt)\"" |
      while read -r id last; do for n in $(seq 1 "$last"); do echo "$id $n"; done; done | report all
    ;;
  *)
    sed -n '2,12p' "$0" >&2
    exit 2
    ;;
esac
