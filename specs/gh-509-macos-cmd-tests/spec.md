# Spec — the macOS CI job runs the tests in parts (#509)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `527cffb`.

**A part** is what a Windows shard runs today: a share of one package's tests, or all packages that the plan doesn't
split.

## The change

- **R1** `.github/scripts/windows-test-shard.sh` becomes `.github/scripts/test-shard.sh`, because it no longer serves
  Windows alone. The Windows jobs run the same parts as before.
- **R2** The script gets a mode that runs every part of a plan on one machine, a given number at a time. Each part keeps
  its own time limit of 10 minutes per package.
- **R3** `Test (macos-latest)` uses that mode, three parts at a time, with `cmd` in four parts and `internal/worktree` in
  two. It stays one job with the same name. The race detector and coverage stay on.
- **R4** WHEN a part fails, THEN the other parts still run to their end, the job fails, and the end of the log names the
  part that failed. The log holds the full output of every part.
- **R5** The job also fails unless every part ran, and every test of a split package ran in exactly one part.
- **R6** The coverage artifact of the macOS job holds one file per part instead of a single file. Nothing in the
  repository reads it.

Not changed: the Linux job, the Windows plan, the required checks, the tests themselves, `make test`, and what happens
to a job that gets no runner.

## Acceptance criteria

- **A1** `Test (macos-latest)` passes on the branch, and its longest part takes less than 5 minutes.
- **A2** The tests that ran in that job are the same as in an unsplit run of the same commit, compared by package and
  name.
- **A3** With one test made to fail, the mode exits with an error, names the part, and has run the others.
- **A4** With one part made to go missing, and with one test made to run in no part, the mode exits with an error.
- **A5** All Windows jobs and `Test (windows-latest)` pass, with the same plan as before.
- **A6** The script works with Bash 3.2, which macOS ships.
