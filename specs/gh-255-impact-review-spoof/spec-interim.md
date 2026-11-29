# Spec — interim change: the bot-exemption workflow goes (#255, decision 6)

Implements decision 6 of [analysis.md](analysis.md#open-decisions) as the owner decided it on the issue: for the
bot-exemption workflow as proposed (`pull_request_target` is not allowed again; bot PRs get the status only on the
owner's go until this change lands). The owner's amendment to decision 6, fixing the required `Validate PR title`
check separately before 2026-12-02, was done in #325 and is not part of this spec. The rest of #255 (the GitHub App, its key, pinning the required check,
the settings of decisions 1, 3, 7–9) is **not** in this spec; it gets its own spec later, as `spec.md` in this folder
(Q1). Size S (decision 10), so there is no plan.

Written against consigliere `main` at `b247f7f`, cg-extensions `main` at `f9da0eb` and claude-marketplace `main` at
`5770da8`. Line numbers below are at those commits.

**Timing.** Decision 6 has the interim change land right after the cg 2.0.0 rollout, because deleting the workflow is
a `ci:` change that leaves an open release PR behind. The rollout is finished (2.0.0 released, its last step merged),
and no release PR is open, so that condition is met. From 2026-12-02 GitHub no longer runs `pull_request_target`
workflows in public repositories by default, so the workflow stops posting that day whether or not this change has
landed. This change should merge before then if it can; nothing in it depends on the date.

## What changes

Three PRs, one per repository, each referencing #255 (Q2). This folder is the item's folder for all three; the
cg-extensions and marketplace PRs link to it instead of keeping their own.

### consigliere

1. **Workflow deleted:** `.github/workflows/impact-review.yml`. PR title type `ci:` (not released by
   `release-please`; a release PR opened later is unaffected, one open at merge would need a new head and the bot-PR
   check).
2. **CONTRIBUTING.md, "Impact review"**: every sentence that rests on the exemption is rewritten so the maintainer
   sets `impact-review` on bot PRs too, after the check the current line 204 already asks for:
   - line 193 ("PRs opened by the release and dependency bots … are exempt"): bot PRs need no impact review of the
     bot's own change, but they get the status from the maintainer after the bot-PR check;
   - line 195 ("The Impact Review workflow sets it to `success` for the bots and posts nothing for other PRs, so it
     can't replace an approval"): removed; the following sentence says the maintainer sets it after the review, or on
     a bot PR after the bot-PR check;
   - line 203 ("for PRs that aren't exempt, only the maintainer …"): applies to every PR;
   - line 204 ("Bot PRs are exempt by who opened them …"): becomes the bot-PR bullet, below.
3. **`.github/workflows/ci.yml` lines 33–34**, a comment that says a push to a bot PR "gets the bot's impact-review
   exemption": reworded to the new reason not to push there (the maintainer's check then refuses the status). This
   only keeps another file in sync with the change; the PR description lists it.
4. **This spec folder** (`analysis.md`, `spec-interim.md`) is committed with the change, as CONTRIBUTING's "The
   item's folder" asks. `analysis.md` records the owner's decisions (verdict, decision statuses, Q→A log) before it is
   committed, as earlier analyses in `specs/` do.

The bot-PR bullet (replaces line 204; wording may be tightened in implementation, the meaning may not change):

> - **Bot PRs.** PRs opened by the release and dependency bots need no impact review of the bot's own change, but
>   their head needs `impact-review` like any other. The maintainer sets it after checking that the head adds nothing
>   beyond `main` and the bot's own changes. So don't push changes to a bot's branch; open a separate PR: a person's
>   commit there is a change nobody reviewed, and the check refuses it. Updating a bot's branch from `main` by a
>   **clean** merge (GitHub's **Update branch** when it reports no conflicts, or `gh pr update-branch`, which refuses
>   on a conflict) is fine: it brings in only what is already on `main`, which was reviewed when it landed. On a bot
>   PR this check replaces the re-check after an update from `main` (the bullet above). If the update conflicts,
>   don't resolve it on the bot's branch: a conflict resolution is a person's edit; let the bot regenerate its branch,
>   or open a separate PR. Every new head needs the check again; a release PR needs it when a commit `release-please`
>   doesn't release (`docs:`, `ci:`) lands on `main`, because `release-please` then leaves its branch behind.

### cg-extensions

1. **Workflow deleted:** `.github/workflows/impact-review.yml`. PR title type `ci:`.
2. **README.md, "Impact review"**, the sentences that mirror CONTRIBUTING's exemption:
   - line 106 ("PRs opened by Dependabot or Renovate are exempt"): as consigliere line 193;
   - line 119 ("The Impact Review workflow sets it for the bots and posts nothing for other PRs"): removed, as
     consigliere line 195;
   - line 126 ("Bot PRs are exempt by who opened them, so a person's push to a bot's branch gets `success` too"): the
     maintainer sets the status on a bot PR after checking that the head adds nothing beyond `main` and the bot's own
     changes, so don't push changes to a bot's branch; open a separate PR.

   The README's bot sentences stay as short as they are now (it carries no release bot and no clean-update
   paragraph); only their meaning changes.

### claude-marketplace (`pr-workflow` plugin)

1. **`plugins/pr-workflow/skills/pr-intake/SKILL.md`** gets the bot-PR rule:
   - **"Other bot PRs"** (line 76): no agreement or owner decision is needed; the intake sets the gate status itself,
     on each new head, after the **bot-PR check** (below). If the check fails, the intake doesn't set the status: it
     comments, sets `needs-owner` and waits (Q3). A gate status that a workflow posted (creator
     `github-actions[bot]`) doesn't count: the intake runs the check and sets the status itself. Branch protection
     still accepts such a status; the rule holds because only the intake (or the owner) merges; before setting the
     gate, and again before merging, the intake checks that auto-merge is off on the PR (`gh pr view <n> --json
     autoMergeRequest -q .autoMergeRequest` exits 0 and prints only whitespace), and sends it to the owner otherwise. The words "(often by
     the repo's own workflow)" go.
   - **The bot-PR check**, on all of the PR's commits as `gh api --paginate repos/<repo>/pulls/<n>/commits` lists them
     (the list stops at 250 commits: a PR with 250 or more, or whose set of SHAs differs from `git rev-list
     <remote>/<default>..refs/pull/<n>/head` on the just-fetched refs, goes to the owner; the merge-commit tests run in
     git, after fetching `+refs/pull/<n>/head:refs/pull/<n>/head` and the default branch into `<remote>/<default>`,
     whose tip is "the default branch's tip" below; `--remerge-diff` needs git 2.36 or newer):
     every non-merge commit has a GitHub `author.login` equal to the PR's own `user.login` (the bot that opened it,
     itself in `bot_logins`) and a `committer.login` that is that login or is `web-flow` (GitHub's own committer; a person's local rebase shows the person) and a
     signature GitHub reports as verified (a commit pushed from a local clone with forged bot fields isn't), and every
     merge commit has exactly two parents (a merge with more parents fails the check), its second parent is an
     ancestor of the default branch's tip and `git show --remerge-diff --format= <merge>` prints nothing (no
     hand-made conflict resolution). Every command in the check and the auto-merge test must run cleanly: `git
     merge-base --is-ancestor` exits 0 (yes) or 1 (no), every other command exits 0; any other exit code or an error
     (an object not fetched, an API failure, for example) fails the check.
   - **"Release PRs"** (line 75): the owner's "merge it" covers the gate status, which the intake sets after the same
     bot-PR check; "where the repo doesn't set it automatically" goes.
   - **Carve-outs where the skill assumes an agreement:** the flow table (step 8 at line 29, step 12 at line 33), the
     impact analysis (line 52, "ask the owner only when … has no agreed issue"), the gate step (line 55) and the
     readiness rule (line 69, "the agreement covers the current head") each say that a bot PR follows the bot-PR rule
     instead (release PRs: the owner's "merge it").
   - **`plugins/pr-workflow/README.md` line 51:** the `gate_status` row reads "commit status the intake sets on an
     agreed head, or on a bot PR's head after the bot-PR check".
2. **Version and changelog** as the marketplace's `CLAUDE.md` requires: `pr-workflow` `0.3.0 → 0.4.0` (Q4) in
   `plugins/pr-workflow/.claude-plugin/plugin.json`, the `plugins[]` entry of `.claude-plugin/marketplace.json`, and a
   `### 0.4.0 — <date>` entry in `CHANGELOG.md`'s `pr-workflow` section. The top-level marketplace version stays. The
   commit and PR title follow its convention: `pr-workflow 0.4.0 — <summary>`.

## Acceptance criteria

- **AC1.** `.github/workflows/impact-review.yml` doesn't exist on the PR head in consigliere or in cg-extensions, and
  no other workflow in either repo posts an `impact-review` status (`grep -rn impact-review .github/workflows` finds
  nothing but comments).
- **AC2.** No sentence in consigliere `CONTRIBUTING.md`, consigliere `.github/`, or cg-extensions `README.md` /
  `.github/` says that a workflow sets `impact-review`, or that bot PRs are exempt from the gate status (`grep -rni
  'exempt\|impact review workflow' CONTRIBUTING.md README.md .github` finds nothing about the gate).
- **AC3.** consigliere `CONTRIBUTING.md` says that the maintainer sets `impact-review` on a bot PR, on every new head,
  after checking that the head adds nothing beyond `main` and the bot's own changes; that people don't push changes to
  a bot's branch; that a clean update from `main` is fine and a conflicting one isn't resolved on the bot's branch; and
  that a release PR needs the check again when `release-please` leaves its branch behind. cg-extensions `README.md`
  says the first two.
- **AC4.** The `pr-intake` skill says when the intake sets the gate status on a bot PR (each new head, no agreement or
  owner decision needed; on a release PR, on the owner's "merge it"), after which check (the bot-PR check above, with
  its commit list, the author, committer and signature tests, the author being the PR's own bot, the 250-commit / SHA-set rule, the two-parent, ancestry and `--remerge-diff`
  tests for merges, the rule that a command error fails the check, and the auto-merge test before setting the gate and again before merging), what it does when the check fails, and that a workflow-posted status
  doesn't count. No sentence in the skill still says a repo's workflow sets the gate, and none of lines 29, 33, 52,
  55 and 69 still requires an agreement or an owner decision for a bot PR. The plugin README's `gate_status` row
  matches.
- **AC5.** The plugin's version is the same in all three places and the changelog entry describes the rule.
- **AC6. Nothing else changes:** no other workflow, no branch protection or repository setting, no other section of
  the three docs, no plugin file other than the skill, its README row and the version files, no code. The only files changed are the ones named under "What changes".
- **AC7.** Each PR names #255 with `Refs`, not `Fixes`, and its description lists the in-sync doc edits (consigliere
  `ci.yml` comment).
- **AC8.** Nothing private in code, commits or PR text (public repos).

How it is checked: the greps in AC1–AC2 on each head, a read of the rewritten sections against AC3–AC4, `git diff
--stat origin/main` per repo for AC6, and the marketplace's version files compared for AC5. There is no code to test.
The workflows can't be exercised before merge: once merged, the next bot PR shows `impact-review` as expected until
the intake sets it.

## Order of landing

Any order. Until the `pr-intake` change is merged and installed, a bot PR in consigliere gets its status only on the
owner's go (decision 6 as amended). If a workflow deletion merges before 2026-12-02, the exemption only stops a few
days earlier than it would anyway. The release PR is the same in both states: it already waits for the owner's "merge it".
These PRs are gated under this agreement like any other PR; their own `impact-review` is the intake's to set.

## Questions for the owner (each with a proposed answer)

- **Q1. File name.** CONTRIBUTING names the item's spec `spec.md`. This folder will also hold the App part's spec,
  so the interim change uses `spec-interim.md` and leaves `spec.md` to the App part. *Proposed: yes.*
- **Q2. Issue keyword.** `Fixes #255` would close the issue on the consigliere merge while the App part is still
  open. *Proposed: all three PRs use `Refs mnemcik/consigliere#255` (`Refs #255` in consigliere); the issue stays
  open for the App part.*
- **Q3. The bot-PR check's mechanics and a failed check.** The decision says "after the check CONTRIBUTING already
  asks for" without saying how the intake runs it. *Proposed: as written above (GitHub `author.login` of each
  non-merge commit equal to the PR's own bot login, its committer that bot or `web-flow`, its signature verified; merge commits with exactly two parents, whose second parent is on the default branch and whose
  `--remerge-diff` is empty); a workflow-posted status doesn't count; on a failure the intake doesn't set the status
  and asks the owner with `needs-owner`. This matches the bots' commits so far (Dependabot #299, Renovate #199, release
  #312: author the bot, committer `web-flow`, signature verified). The committer and signature tests stop a person's
  local rebase and a locally forged bot commit; a person's edit in the web UI fails the author test. A bot whose
  commits stop matching sends its PRs to the owner, which fails safe. The check doesn't rule out every forgery (for
  example a commit made through the API with a spoofed bot author); closing that stays the App part's job.*
- **Q4. Plugin version.** The marketplace's semver guidance makes added behaviour a minor bump. *Proposed: 0.4.0.
  If another `pr-workflow` change merges first, take the next free version at merge time.*
- **Q5. How the marketplace change ships.** The marketplace has no CONTRIBUTING; its `CLAUDE.md` says changes land
  through PRs on a protected `main`, while the `CHANGELOG.md` preamble still says commits land directly on `main`. It
  is an intake repo but not an author repo, so only the author habits apply there. *Proposed: a PR like the other
  two, with the version bump and changelog entry, opened when done and handed to the intake; the stale preamble
  sentence is left alone (not part of this change).*
