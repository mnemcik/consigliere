# Plan — a GitHub App is the only source of `impact-review` (#255, App part)

Size **M**, one milestone, four pull requests. [spec.md](spec.md) says what each part does. The author needs checkouts
of all four repos from the start: claude-marketplace, consigliere, cg-extensions and cg-extensions-registry.

The order keeps merges going: the App is proven on one repo first, PRs already gated get the App's status before each
pin, and the docs change once they are true.

| # | Step | Who | Done when |
|---|---|---|---|
| 1 | **PR 1, claude-marketplace:** `pr-gate`, the two settings, the skill and README changes (spec B). Next free minor version of `pr-workflow`; `Refs` #255 | author | merged; AC4–AC6 |
| 2 | **Create and install the App**, store the key (spec A) | owner | `pr-gate app` shows AC1 |
| 3 | **Switch the intake over**, between runs: update the plugin and restart every orchestrator, then set the two settings (in the profile if the intake runs with one, else in the user settings), then restart the intake | owner | the intake has gated one PR through the App (`pr-gate check` passes on it) |
| 4 | **Test on the registry** with a throwaway PR (below): the App posts, the owner pins the registry (spec C1), the three cases of AC3 | author, intake, owner | AC3 |
| 5 | **Pin cg-extensions and consigliere** (C1), and set the fork approvals (C2). Before each pin the intake sets the gate again, through the App, on that repo's open PRs that have it from another source | intake, then owner | AC2, AC7, AC9 |
| 6 | **PRs 2–4, the docs** (spec D): cg-extensions, the registry, then consigliere, which closes the issue | author | merged; AC8 |
| 7 | **File the agent-identity issue** (decision 4) and link it from #255 | author | the issue exists |

- **Step 2 can happen any time after the agreement.** It is before step 3 only because step 3 needs it.
- **Step 3's order matters with profiles:** every session start reads all profiles, and an older `pr-session` refuses
  the new keys, so no session could start.
- **Step 4 fails** (GitHub accepts another source, or refuses the App's status): the owner undoes the registry's pin,
  steps 5 and 6 don't start, and the finding goes to the issue.
- **The throwaway PR** (step 4). The author opens it; its title says it is a test and must never be merged. It adds one
  workflow with a job named `impact-review` that only succeeds. Then:
  1. The intake posts the gate on it with `pr-gate post`, so the App has posted in the registry. It does the same
     on any other open PR there that already has the gate. Then the owner pins.
  2. The author pushes an empty commit. The job turns green on the new head: the PR must stay blocked (b).
  3. The intake posts the status under the owner's account, the old way: still blocked (a).
  4. The intake posts with `pr-gate post`: unblocked (c). The author closes the PR at once and deletes the branch.

  The author never sets the gate, so the intake posts all three statuses. Agreeing this plan authorises them, on this
  PR only, without an impact review; nothing authorises merging it.
- **Pinning a repo where the App hasn't posted yet** (step 5) should work, since the command names the App's ID, but
  GitHub doesn't say so. If GitHub refuses it, nothing has changed there, and the owner pins that repo after the App's
  first post in it. If no open PR there can be gated, its docs PR of step 6 goes ahead and supplies that post.
- **Closing words.** Only PR 4 (consigliere) says `Fixes #255`. The others say `Refs mnemcik/consigliere#255`: a
  closing keyword in an earlier PR would close the issue on its merge.
- **An open release PR** is left behind by PR 4's `docs:` commit and needs its bot-PR check again, as CONTRIBUTING says.

**Tests.** `plugins/pr-workflow/tests/test-pr-gate.sh`, in the style of its siblings: stubbed `curl` and `gh`, a key
generated during the test, Linux container and macOS (both OpenSSL and the LibreSSL that macOS ships). Additions to
`test-pr-session.sh` for the profile keys and to `test-skill-text.sh` for AC5. No real GitHub call in any test.

**Review.** The author's independent review of PR 1 with the security lens, since it handles a key; the docs PRs
without it.

**Checked only by running it** (not stated in GitHub's docs): that a pinned check ignores a same-named job and another
account's status (AC3), and that the App can post on the head of a PR from a fork. The second can't be tested without
an outside contributor's PR; if it fails there, the intake asks the owner (spec B6).
