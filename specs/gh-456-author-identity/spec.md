# Spec — step 2: author sessions get their own identity (#456)

Step 2 of the four agreed on #456. The reasons are in the [analysis](../gh-456-session-identity/analysis.md), the facts
in the [trial's results](../gh-456-session-identity/trial.md) (T1 to T18), and the owner's four answers for this step in
[his comment](https://github.com/mnemcik/consigliere/issues/456#issuecomment-8046501570). [plan.md](plan.md) has the
order of work. Written against consigliere `7a50b05` and `pr-workflow` 0.22.0 (claude-marketplace `6403e81`); settings
read on 2026-12-24.

**In short.** An author session that the launcher starts is signed in to GitHub as `cg-author`, and pushes as
`cg-author-push` to a fork in `mnemcik-forks`. It holds only tokens that end after an hour, never a key. The maintainer
side stays on the owner's account, learns that `cg-author` is one of the owner's own sessions, and approves its pull
requests itself. Everything is off until the owner fills in the settings, and off again when he empties them.

**What this step doesn't prove.** The owner's sign-ins are still on the machine, so an author session could go round its
own identity on purpose. Steps 3 and 4 close that. Step 2 stops mistakes, and shows who did what.

## Terms

- **The author App:** `cg-author`, on the four repos. **The push App:** `cg-author-push`, on the forks only.
- **The four repos:** consigliere, cg-extensions, cg-extensions-registry, claude-marketplace. **The forks:** one of each
  in `mnemcik-forks`, shared by all author sessions.
- **The launcher:** `pr-session`. **The maintainer side:** the intake and the orchestrator.
- **Configured:** the settings of A1 are filled in.

## A. The identity (`pr-workflow` plugin)

**A1. Settings.** Seven new options, all strings, empty by default, all or none:

| Option | Meaning |
|---|---|
| `author_login` | the author App's login, `cg-author[bot]` |
| `author_app_client_id`, `author_app_key_file` | the author App |
| `push_app_client_id`, `push_app_key_file` | the push App |
| `fork_owner` | the organisation that holds the forks |
| `owner_login` | the owner's own login, so that no script has to guess it from the account `gh` is signed in as |

They follow the gate App's rules: allowed characters, absolute key paths, optional in a profile, always passed for a
profiled run (empty when the profile has none), never changed by an agent. `author_login` must not be in `bot_logins`.
The launcher and `pr-identity` read them themselves, from the profile or else from the `pr-workflow@…` entries of the
user settings; nobody passes them. No settings file, or no such entry, means not configured, wherever the plugin runs
from. A settings file that can't be read, or two entries that differ in one of the seven options, refuse the start of an
author; other roles start as today. Settings managed for the whole machine aren't read, as today; B1 catches that case.
With all seven empty, every session behaves as today.

**A2. One new command, `pr-identity`**, in the plugin's `bin/` (Bash 3.2, `jq`, `openssl`, `curl`, `gh`, `git`):

| Subcommand | Does |
|---|---|
| `check` | verifies the setup: both keys work, `author_login` is the author App's, each App is installed where it should be, every repo in `author_repos` or `intake_repos` (today the four) has its fork, `owner_login` is an admin of each of those repos, and **neither App has more rights than the trial's [table](../gh-456-session-identity/spec.md#a-setup)**, or is installed on the other's repos |
| `checkout OWNER/REPO DIR [--branch NAME]` | makes an author's clone (A5) |
| `run -- COMMAND…` | starts a command with the identity (A3). The launcher uses it; the owner uses it to start an author by hand |
| `whoami --expect LOGIN` | says which account `gh` works as here, and the owner's login (`owner_login`). Fails unless the account is LOGIN and each of the repos, read by name (`gh api repos/<owner/repo>`), answers without a right to push. A failed read fails it too. The second part catches a `gh` wrapper that switches accounts per repo; the message then names the wrapper |
| `fork -- gh …` | runs one `gh` command as the push App, for the fork's workflows |

**A3. How a session gets its tokens.** `run` starts a small helper process next to the session. The helper reads the
keys, makes one token per App, and writes them to a folder of this session's own that only the user can read. It renews
each token well before its hour ends, also after the machine slept. `run` then becomes the
command it starts (`exec`), so the session is still its window's own process and `DONE` closes the window as today. The
helper ends with the session, also when the window is closed, and revokes both tokens. The session's environment points
`gh` and git at that folder:

- **`gh`** gets a config folder of its own (`GH_CONFIG_DIR`) with the author App's token. Inherited token variables
  (`GH_TOKEN`, `GITHUB_TOKEN`) are removed, because they would win.
- **git over HTTPS to github.com** gets one credential helper, and the machine's others are switched off for that host.
  It gives the push App's token for `fork_owner`'s repositories, and stops git for any other.
- **git over SSH** is unchanged, because the workspace's end step pushes that way. That is one of the ways round.

Why a helper outside the session: the session never needs the keys, so step 3 can deny them without changing this.

**A4. It never falls back to the owner's account.** The author token is limited to the four repos, the push token to
the forks. When a token is expired or refused, `gh` and git fail. Tried on 2026-12-24 with `gh` 2.97.0 and git 2.54.0,
with the owner's sign-in in the Mac's keychain:

| The session's `gh` folder | `gh` |
|---|---|
| has a bad token | fails: "Bad credentials" |
| is missing or empty | fails: asks for a sign-in |
| **names the account but has no token** | **works as the owner**, from the keychain |

So the third state must never exist. The helper replaces the file in one step, keeps the old token when a renewal fails,
and leaves the revoked one there at the end. A later `run` deletes folders whose session ended more than a day ago,
whole. git's credential helper stopped git for another owner's repository. The launcher runs `check` before it opens a
window and refuses the start if it fails.

**A5. The author's clone** is separate from the owner's, because linked worktrees share their settings.

- `origin` is the repo over HTTPS, for fetching; pushing to it is switched off. So everything that reads `origin`, the
  reminder hook included, still sees the repo. `fork` is the fork, and the default for pushes.
- Commits carry the author App's name and `noreply` address, unsigned. The settings are in this clone only, so commits
  in the owner's workspace stay the owner's.
- The command fails if git would really push to the fork any other way than over HTTPS, for example because a global
  setting rewrites the address to SSH.
- `--branch` takes an existing branch from the fork, or else from the repo.

The workspace's own steps for a new clone still apply, such as installing a check before pushes.

**A6. Secrets.** As for `pr-gate`: no key, signed request or token in an argument, in output or in an error. Unlike
there, the two tokens are in files while the session runs, readable by the user only, in A3's folder.

## B. The author's rules (`pr-author`)

These apply only when configured; otherwise today's text stands.

- **B1. Identity check.** At its start and after a compaction, before any other GitHub call, an author runs `pr-identity
  whoami --expect <author_login>`. If it fails, the author stops, says so in its window and to the orchestrator, and
  posts nothing. When a call is refused later for its sign-in, it waits a minute, tries once more, then stops the same
  way.
- **B2. The claim** is the comment naming the branch, with that branch pushed to the fork.
- **B3. CI before the pull request,** where the repo's workflow can be started by hand, runs in the fork:
  `pr-identity fork -- gh workflow run <file> -R <fork> --ref <branch>`.
- **B4. Opening:** `gh pr create --no-maintainer-edit --head <fork_owner>:<branch>` (T6).
- **B5. Updating from `main`:** merge it and push. `gh pr update-branch` is refused on a fork (T1).
- **B6. After a push, CI waits** until the maintainer side starts it (C2). The author waits for that and asks nobody.
- **B7. Others' text.** An author never edits or deletes a comment or description it didn't write, and never deletes a
  comment at all. The App could (T4).
- **B8. The owner's answers.** An author never posts one, also when the owner started it by hand: he posts it himself,
  or through the orchestrator (decision 2 of the analysis). `pr-owner-post post` refuses under this identity.
- **B9. Whether the owner maintains a repo** is read with
  `gh api repos/<owner/repo>/collaborators/<owner's login>/permission`. A refusal means no.
- **B10. A weakness in released code** goes to the orchestrator, or to the owner in the session, never on GitHub. The
  App can't report it privately. The full rule stays mnemcik/claude-marketplace#111.
- **B11. After the merge** the author deletes its branch in the fork. GitHub's automatic deletion doesn't reach there.
- **B12. Who the owner is.** `gh api user` fails for an App (T6). The owner's login is `owner_login` (A1), and `whoami`
  prints it. Wherever the author's rules say "the owner's account" they mean that login, the shared text on standing
  decisions included. There, records by `author_login` count as the author's, and it isn't an outside contributor.
- **B13. The maintainer side's approval has a text,** so the next "head ready" line has to name it with `--ack`, like
  any review.

## C. The maintainer side's rules (`pr-intake`, `pr-orchestrator`)

These too apply only when configured.

**C1. Whose posts count.** One table, in both skills, replaces the scattered "the owner's account" for these cases:

| Posted by | Counts as |
|---|---|
| the owner's account | as today, plus C4 |
| `author_login` | **an author session's**: its claim, `Author status`, question for the owner, "head ready" line, `Accepted`, objection, `Overturned:` reply and decision record; its issues are triaged, and its pull requests reviewed, as one of the owner's own sessions'. **Never the owner's word:** no agreement, amendment, answer, overturn, triage override or release go. Never the maintainer side's: no triage comment, hand-over, tracker link, hold evidence or intake decision. Never a bot's pull request. Anything else is data |
| anyone else | as today |

An author's posts from before the switch, under the owner's account, keep counting.

**C2. Starting the fork's CI.** A new command, `pr-fork-runs approve OWNER/REPO NUMBER`, starts the runs that wait on a
pull request's current head. It refuses unless `author_login` opened the pull request from `fork_owner`'s fork, so an
outside contributor's still gets a look first. The intake runs it on every new head, at once, also before the "head
ready" line.

- **Right after a push there may be no run yet.** In a repo with workflows for pull requests, `approve` waits up to two
  minutes for one, and fails if none appears. Runs that already started by themselves count as success.
- **For these pull requests only, "CI is green" also requires `pr-fork-runs check` to pass:** no run on that head waits
  or is still going, and one exists where the repo has such workflows. `pr-watch` can show `ci=SUCCESS` meanwhile
  (mnemcik/claude-marketplace#116).
- **Until `check` passes,** the intake runs `approve` again on every wake and every sweep of its watch. GitHub starts no
  run while a pull request has a conflict with `main`: then `approve` says so, and the intake tells the author on the
  pull request to merge `main`. When `approve` fails twice on one head for any other reason, the intake asks the owner
  there, as for `pr-gate`.

Where no intake runs, the owner runs the command.

**C3. The approval.** For a pull request opened by `author_login`, the intake approves with
`gh pr review --approve`, under the conditions that hold today for `@coderabbitai approve`. The review says that the
maintainer side's session approves, not the owner. It requests no CodeRabbit review there, because the App has no
seat. For every other pull request nothing changes until step 4.

**C4. The two rules agreed with the trial.**

- **An owner's comment that was tampered with doesn't count.** `pr-owner-post trusted OWNER/REPO NUMBER ID` fails when
  the comment was last edited by another account, or when another account deleted a comment on that item after it was
  written. It takes comments, reviews and review comments. Whether GitHub records a deleted review comment isn't clear
  from its docs; if it doesn't, the README lists that as a limit. The maintainer side runs it before it acts on an
  agreement, amendment, answer, overturn or release go. An author runs it on its contract. If it fails, the owner is
  asked once to confirm, and his new comment counts instead.
- **The title and description are read again right before the merge.** If they differ from what was reviewed, the change
  is judged first.

**C5. The scripts.** `pr-head-ready` and `pr-owner-post` get `--author LOGIN`, which the skills fill from the setting:

- `pr-head-ready` finds its own account in a way that works for an App. A reply by `author_login` counts as an answer,
  and a line or mark by it counts like the owner's account's.
- `pr-owner-post show` prints comments by `author_login`, and `post` checks for them. Today both skip bots, so the owner
  could answer without seeing the author's newest comment.
- GraphQL calls the App `cg-author`, without `[bot]`. That spelling counts only where GitHub also says the account is a
  bot, because a person could register the name.

**C6. The orchestrator** makes an author's checkout with `pr-identity checkout`, looks for an ended author's branch in
the fork, and shows questions by `author_login` like any other.

**C7. Work begun before the switch.** A running author finishes as it started. An item whose branch is in the repo goes
on from a copy in the fork, with a new pull request that links the old one; the author closes the old one. Today that
concerns #367, which is on hold.

## D. The repositories

- **D1. The forks:** the default branch only, Actions on, and only the test workflows enabled. A release workflow has no
  secrets there and would only fail. Nobody updates a fork's `main`: author branches carry what they need.
- **D2. The four repos' settings don't change:** no protection rule, required check, collaborator or secret.
- **D3. Documentation.** consigliere's CONTRIBUTING, sections "How a PR gets to merge" and "From issue to pull request":
  the maintainer's sessions author through an App of their own from a fork, and the maintainer approves those directly.
  cg-extensions' README: the same, in its approval step. The registry's README links to that one and needs nothing. The
  plugin's README: the settings, a setup guide, key rotation, how to switch off, and the limits.

## E. What only the owner does

Nothing here is due before the agreement. The implementing session posts it as a checklist with links and exact values
when it is time.

1. Install `cg-author` on the four repos.
2. Install `cg-author-push` on the four forks, once they exist.
3. Put a working copy of the two author keys where the launcher can read them, as files only he can read.
4. Update the plugin, restart the orchestrator and the intake, and only then fill in the seven settings.
5. Change what his workspace tells author sessions about pushing, where it names SSH. 
6. Allow the two new commands of the maintainer side (C2, C3) in the workspace where the intake runs, if Claude Code's
   automatic check refuses them.

The maintainer App isn't installed anywhere in this step. Its key is replaced before step 4, as decided.

## Acceptance criteria

- **AC1.** WHEN the owner's account approves a pull request that `cg-author` opened, THEN GitHub reports `APPROVED` and
  the merge goes through. **Checked before anything is built** (plan, step 1). If not, the work stops and the owner
  decides who approves until step 4.
- **AC2.** WHEN an author session posts, opens a pull request or pushes, THEN GitHub shows `cg-author` for the post and
  the commits, and `cg-author-push` for the push.
- **AC3.** WHEN an author session's `gh`, or git over HTTPS, tries to push to one of the four repos, merge, set
  `impact-review` or change a release or a setting, THEN it is refused.
- **AC4.** WHEN a token is expired or refused, a renewal fails or is cut off, the session's folder is gone, a token
  variable of the owner's is set at the start, or a `gh` wrapper switches accounts, THEN no `gh` command works as the
  owner unnoticed: it fails, or B1's check does, and the author stops. Tested with a sign-in in the keychain.
- **AC5.** WHEN a session runs longer than an hour, THEN its commands go on working. WHEN it ends, or its window is
  closed, THEN its tokens are refused, and `DONE` still closes the window.
- **AC6.** WHEN `check` finds an App with more rights than agreed, on the wrong repositories, or a login that doesn't
  match, THEN the launcher starts no author.
- **AC7.** WHEN the settings are empty, THEN every script and skill behaves as in 0.22.0, also from a
  folder outside the plugin cache; the existing tests pass unchanged.
- **AC8.** WHEN `cg-author` posts text in the form of an agreement, answer, overturn, override or release go, THEN no
  rule or script takes it as the owner's. WHEN it opens an issue or a pull request, THEN neither is handled as an
  outsider's or a bot's.
- **AC9.** WHEN another account edits an owner's comment, or deletes a comment on the item after it, THEN
  `pr-owner-post trusted` fails and names the reason.
- **AC10.** WHEN a new head waits for approval of its runs, THEN `pr-fork-runs approve` starts them; for a pull request
  by anyone else it refuses.
- **AC11.** WHEN an author ends early, THEN the next one goes on from the branch in the fork.
- **AC12.** WHEN an author session runs its workspace's end step, THEN it works as today, and the commits there are the
  owner's.
- **AC13.** WHEN an outside contributor or a release or dependency bot opens a pull request, THEN its path is as before.
- **AC14.** No key, token, key location or App ID is in a public repo, issue, pull request or run log.

AC3, AC4, AC8, AC9 and AC10 get tests with a fake GitHub, like the plugin's others; AC2, AC5, AC11 and AC12 are shown on
the first real items. This step covers criteria 2, 3, 7, 9, 10, 11 and 13 of the analysis for authors, and the parts of
8 about the author App, edited or deleted comments, and the title and description.

## Not in this step

A `gh` wrapper that picks the account per repo, such as cg-extensions' `gh-account-resolver` with these repos in its
map: it isn't supported together with the author Apps. An author there stops at B1, and the plugin's README says so. The
owner's workspace doesn't use one. Also: the sandbox and denying keys (step 3); moving the maintainer side, protection
for admins and removing the owner's login (step 4); a CodeRabbit seat; Forgejo; private repos (a free organisation can't
hold their forks); renaming the mnemcik/cg-extensions#50 claim.

## Related issues

Searched on 2026-12-24 in the four repos, no other tracker: the titles of all open issues and of those closed since
2026-09-25, and a text search for 17 terms (among them "GitHub App", "fork", "same account", "pr-session", "outside
contributor", "credential" and "bot"). The analysis's [table](../gh-456-session-identity/analysis.md#related-issues)
still holds. For this step:

| Issue | In common | What happens to it |
|---|---|---|
| mnemcik/claude-marketplace#116, open: `ci=SUCCESS` while a fork's runs wait | happens on every author push from now on | own item. C2 keeps a wrong merge out; the watcher's line stays wrong until it is fixed. It should get a higher priority than Low |
| mnemcik/claude-marketplace#96, open: the outside-contributor rule | keyed on the account | **its first point is solved here** (C1). Its second, `post --head`, stays |
| mnemcik/claude-marketplace#67, open: finished branches stay | the forks | own item. B11 covers a merged pull request's branch; branches without one stay with it |
| mnemcik/claude-marketplace#83, open: an author has no checkout for a second repo | who makes checkouts | own item; `pr-identity checkout` gives it the command. The plan avoids the case |
| mnemcik/claude-marketplace#6, open: one session in both roles | an author can't gate, merge or approve | stays open, as the analysis says |
| mnemcik/claude-marketplace#111, open: a weakness an author finds | where it reports | own item; B10 is the short form of what is decided |
| mnemcik/claude-marketplace#54, open: standing decisions | whose records count | own item; C1 lets the author App's records count |
| mnemcik/claude-marketplace#120, open: triage of security issues | the same exceptions list in `pr-intake` | own item; whichever lands second takes the other's text into account |
| mnemcik/claude-marketplace#27, open: private data in posted text | the text now goes out as the App | own item; its hook sees the same commands |
| mnemcik/claude-marketplace#99, open: a running session isn't told of a plugin update | the switch needs restarts | own item; E4 has the restarts |
| mnemcik/cg-extensions#50, open: the claim | the lock branch | own item; the fork is where an author can push one |
| mnemcik/cg-extensions#45, open: the workflow as an extension | takes over the plugin's scripts | own item; it also takes over `pr-identity` and `pr-fork-runs` |
| #500, open: git hook scripts don't run in the sandbox | needs the sandbox | own item, for step 3; this step has no sandbox |

## Questions for the owner

- **Q1. Sessions that aren't authors.** Decision 6 says every session on these repos uses the author Apps by default.
  This step does that for authors, started by the launcher or by hand with `pr-identity run`. Any other session, such as
  one that only files an issue, would still post as you. *Proposed: leave those until step 4, when your login leaves the
  sessions anyway. Doing it now means changing how every Claude Code session on your Mac signs in.*
- **Q2. Who makes the four forks?** The analysis keeps the organisation's setup for you. *Proposed: the implementing
  session makes them with a command and sets them up as D1 says; they are public copies without secrets. You only
  install the push App on them.*
- **Q3. A deleted comment.** GitHub shows that one was deleted, not what it said. *Proposed: C4 as written, so that any
  comment another account deletes after yours makes your earlier ones on that item need a confirmation. CodeRabbit
  deleting one of its own would trigger it too; that costs you one "yes". The milder form ignores accounts deleting
  their own comments, but then an author could delete the question you answered.*
- **Q4. The check that comes first** (AC1) needs the trial's archived test repository and its fork for about an hour.
  *Proposed: the implementing session opens both again, removes the required check of the deleted gate App there, tests,
  and archives both. Nothing in the four repos is touched. It needs the two author keys for that hour, so you approve
  the password manager's prompt once; its copies are deleted afterwards.*
