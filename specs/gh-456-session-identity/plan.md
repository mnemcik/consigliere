# Plan — step 1: the trial of the two session identities (#456)

[spec.md](spec.md) says what each part does. Size of this step: **M**, one milestone, one pull request (this folder with
the results, documentation only). The item stays L and open.

| # | Step | Who | Done when |
|---|---|---|---|
| 1 | Read and save the four repos' settings, for AC3 | trial session | saved outside every repository |
| 2 | Create the test repository (A3): content first, then protection, then the rest | trial session | its settings match A3 |
| 3 | Create the author account and its token (A1); register the maintainer App and its key (A2); install both Apps and CodeRabbit on the test repository | owner, from a checklist posted on #456 with links and exact values | the trial session reads back the token's scopes and expiry, and the App's permissions and installation (AC4) |
| 4 | Sandbox: T13 and T18 with stand-ins, then T14 to T17 | trial session | rows filled |
| 5 | Author account: T1 to T5 | trial session; intake for the gate | rows filled |
| 6 | Maintainer App: T6 to T12 | trial session; intake for the gate | rows filled |
| 7 | Clean up (D), and compare the settings with step 1's | trial session; owner in the browser | AC3, AC6 |
| 8 | `trial.md`, own review, the pull request; the table and the question on #456 | trial session | AC1, AC2, AC5; merged |

- **Step 3 is the only wait on the owner before the end.** T13, T16 and T18 need nothing from him, so they run while he
  does it.
- **Stop early** when T1, T2, T3 or T8 fails: the rest of the GitHub checks would test an approach that has to go
  back to the owner first. The sandbox checks go on, because both options need them. Step 7 and 8 follow, with "not
  checked: stopped after T…" in the rows left.
- **The pull requests in the test repository:** one ordinary (T1, T2, T5, T7, T8, T9a), one that lacks the gate and one
  with a failing `test` (T10), one that changes a workflow (T9b), Dependabot's (T9c), one with a planted bug (T12). T3
  uses the first before its approval.
- **Order inside T10:** the owner's account tries only after the App, and only in the test repository.
- **Dependabot or CodeRabbit doesn't react** within an hour: tried once more, then "not checked" with the reason. They are
  outside services, and the table can go to the owner without them.
- **GitHub limits the new account** (a check for robots, a block): stop using it, and put it to the owner. No session
  tries to get around it.
- **The pull request** says `Refs #456`, never a closing word: steps 2 to 4 are still to come. Its title starts `docs:`.
- **Tests.** None in this repository, since no code changes. The trial's scripts live in the test repository; the own
  review covers them for how they handle the credentials, before the first real one is used.
- **Undo.** Part D. Nothing outside the test repository has changed, apart from the new account and App.
