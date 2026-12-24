# Plan — step 1: the trial of the two session identities (#456)

[spec.md](spec.md) says what each part does. Size of this step: **M**, one milestone, one pull request (this folder with
the results, documentation only). The item stays L and open.

| # | Step | Who | Done when |
|---|---|---|---|
| 1 | Read and save the four repos' settings, for AC3 | trial session | saved outside every repository |
| 2 | Create the test repository (A3): content first, then protection without the gate, then the rest. Post the owner's checklist on #456, with links and exact values | trial session | its settings match A3, except the gate and the fork |
| 3a | The organisation (A1) | owner | it exists |
| 3b | The fork in it, with Actions switched on | trial session | a workflow can be started there |
| 3c | The four Apps with their keys (A2); install them and CodeRabbit | owner | the trial session reads back the Apps' permissions and installations (AC4) |
| 4 | Pin `impact-review` to the trial's gate App | trial session | protection matches A3 |
| 5 | Sandbox: T13 to T18, with `gh pr checks` (T17) once a pull request exists | trial session | rows filled |
| 6 | Authors' Apps: T1, T2; then T8, because the next checks need the gate; T5; T4 except dismissing; T10 on pull request 2 (gated, no approval), then T3 | trial session | rows filled |
| 7 | Maintainer App: T7, the rest of T10, T11, T12, the rest of T4, then T6, and the merges (T9) last. Before T9a, the authors' Apps' merge attempts on pull request 1, if T3 needs them | trial session | rows filled |
| 8 | `trial.md`, then the own review of it, while a doubtful row can still be run again | trial session | AC1, AC5; the review is clean |
| 9 | Clean up (D), and compare the settings with step 1's | trial session; owner in the browser | AC3, AC6, added to `trial.md` |
| 10 | The pull request; the table and the question on #456 | trial session; the maintainer side reviews and merges | AC2; merged |

- **Step 3 is the only wait on the owner before the clean-up.** It takes two visits, because the push App can be
  installed only once the fork exists. T13, T16 and T18 need nothing from the owner, so they run meanwhile.
- **If Actions can't be switched on in the fork by command,** that click is the owner's, in the second visit.
- **The comments on related issues** that still name the second user are corrected right after the agreement, before
  step 1, by the author who starts from it.
- **Stop early** when T1, T2, T3 or T8 fails: the rest of the GitHub checks would test an approach that has to go
  back to the owner first. The sandbox checks go on, because both options need them. Steps 8 to 10 follow, with "not
  checked: stopped after T…" in the rows left.
- **The pull requests in the test repository**, all from the fork unless named otherwise:

  | | Opened for | Used by |
  |---|---|---|
  | 1 | an ordinary change, its branch started behind `main` | T1, T2, T5, T8, T3 (second merge attempt, if needed), T9a |
  | 2 | an ordinary change, from a branch in the test repository, opened by the owner's account, never reviewed by CodeRabbit | T4 (title and description, put back afterwards), T10 (no approval), T3 (approval), T7, in this order |
  | 3 | an ordinary change; approved, no gate | T10 |
  | 4 | a failing `test`; approved and gated | T10 |
  | 5 | a planted bug | T12; T4 (dismissing, on a new review by the owner's account); T6 |
  | 6 | a change to the workflow file | T9b |
  | 7 | Dependabot's | T6 (updating a bot's branch), T9c |

- **Merges come last,** because each one leaves the other pull requests behind `main`. Between the merges of T9, each
  next one is updated, its runs approved, and gated and approved again as needed.
- **Order inside T10:** the owner's account tries after the App. A merge that goes through is the result; it isn't
  undone.
- **Dependabot or CodeRabbit doesn't react** within an hour: tried once more, then "not checked" with the reason. They
  are outside services, and the table can go to the owner without them.
- **GitHub limits an App or the organisation:** stop using it, and put it to the owner. No session tries to get around
  it.
- **The pull request** says `Refs #456`, never a closing word: steps 2 to 4 are still to come. Its title starts `docs:`.
- **Tests.** None in this repository, since no code changes. The trial's scripts live in the test repository; the own
  review covers them for how they handle the credentials, before the first real one is used.
- **Undo.** Part D. Nothing outside the test repository has changed, apart from the new organisation and Apps.
