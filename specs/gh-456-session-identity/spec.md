# Spec — step 1: the trial of the two session identities (#456)

The owner agreed the approach and six decisions on #456
([answer](https://github.com/mnemcik/consigliere/issues/456#issuecomment-8011360760)). The reasons are in
[analysis.md](analysis.md). This spec covers **only the first of the four steps, the trial**. Steps 2 to 4 get their own
specs once its results are known. [plan.md](plan.md) has the order of work.

**In short.** On a test repository, pull requests go through the whole flow with a second GitHub user as the author
and a new GitHub App as the maintainer. A separate part tries Claude Code's strict sandbox. The result is a table:
what works, what doesn't, and what follows. Nothing in the four real repos, the plugin, cg or the owner's settings
changes.

Written against consigliere `1c77687` and `pr-workflow` 0.21.0 (claude-marketplace `a361c6c`); settings and docs read on
2026-12-23.

## Terms

- **The author account:** the second GitHub user. **The maintainer App:** the new GitHub App. **The trial's gate
  App:** a throwaway App that stands in for `cg-impact-review`, whose key is not used here.
- **The test repository:** a new public repository only for this trial. **The four repos:** consigliere,
  cg-extensions, cg-extensions-registry, claude-marketplace.
- **The trial session:** the author session that runs the trial.

## A. Setup

**A1. The author account** (owner, in a browser). An ordinary GitHub user with its own e-mail address and two-factor
login, invited to no repository, with "Keep my email addresses private" switched on. It gets two classic tokens with
an expiry of 30 days: the main one with the scopes `public_repo` and `workflow`, and one with only
`repository_advisories:write` (if GitHub offers that scope), used in T4 if the main one isn't enough. (Fine-grained
tokens can't "contribute to public repos where the user is not a member", [GitHub docs][pat].)

**A2. The maintainer App** (owner, in a browser), registered under the owner's account:

| Field | Value |
|---|---|
| Webhook, callback URL, user authorization | off / empty |
| Repository permissions, read and write | Contents, Pull requests, Issues, Actions, Workflows, Repository security advisories |
| Repository permissions, read-only | Checks, Commit statuses (and Metadata, which GitHub adds) |
| Everything else | none, Administration and Secrets above all |
| Installed on | **the test repository only** |

**The trial's gate App** is registered the same way, with one permission, Commit statuses (read and write), and is
installed on the test repository only.

Because both Apps are installed nowhere else, their keys can do nothing in the four repos. That is why the trial session
may hold them.

**A3. The test repository** (trial session, after the agreement). Public, under the owner's account, with:

- a small script with a test, and one workflow with a job `test` that runs on pull requests and on pushes to `main`. At
  least two commits, so that a branch can start behind `main`;
- `main` protected like consigliere's: up-to-date branches, linear history, resolved conversations, one approval, the
  required checks `test` (from GitHub Actions) and `impact-review` (pinned to the trial's gate App, once it is
  installed). One difference: it applies to admins too, as it will from step 4;
- squash merges with the pull request's description as the commit message;
- workflow runs from every outside contributor need approval, as in consigliere;
- the labels the workflow uses, issue types and a Priority field where GitHub offers them, private vulnerability
  reporting on, one published release with a file, a Dependabot configuration with one outdated action, and
  consigliere's CodeRabbit settings (it reviews only when asked).

The owner installs the two Apps and CodeRabbit on it, in a browser.

**A4. Credentials.** The tokens and the Apps' keys are files only the owner's user can read, outside every repository.
Their paths, and all other private details, stay out of everything public. The trial session passes them to a command
through its environment or as a file, never in its arguments, and never prints them. The tokens it makes for the Apps
are limited to the test repository. Every clone it uses for the trial has the acting account's private (`noreply`)
address set as author and committer, the owner's clones included. Commits that GitHub makes itself (updates and
merges) take the address from the account's settings, so the owner confirms that the same setting is on for their own
account, and the first such commit of each account is checked before the next. For the author account's clones it also
switches off the git sign-in helpers the machine has set up, so that the owner's login can't slip in.

**A5. Who does what.** In the test repository the trial session acts as author and as maintainer, the gate, the approval
and the merge included, because it tests the identities, not the roles. It uses the owner's account there only to set up
the repository and where a check says so. No session does any of this in the four repos.

## B. The checks

Each check is made by running it, and its row links the pull request, comment or run that shows it. Three rules keep a
result from being right for the wrong reason:

- **A refusal counts** only when it comes from GitHub, not from `gh` on this machine, and names the missing right or
  the protection rule. The row quotes it. GitHub may also answer a missing right with "Not Found"; that counts when
  the same request, sent by an account with the right, gets past that point.
- **A blocked merge** is tried on a pull request that lacks only the one thing being tested. The row says that
  everything else was in place: up to date, `test`, gate, approval, no open thread.
- **A mistake in the test itself** (its setup, its order, a missing scope) is no result. The trial session corrects
  it, repeats the check and says so in the row. It never changes what counts as "works".

### The author account

- **T1 — The way in.** It forks, pushes a branch, opens a pull request, pushes again, comments, answers a review
  thread, updates a branch that started behind `main` with `gh pr update-branch`, and posts "head ready" with
  `pr-head-ready`. *Works when GitHub shows the author account for each, as the pusher and as the author of the
  commits too. The commits it pushes also name it as committer; GitHub is the committer of the update.*
- **T2 — Fork runs.** Five pushes in a row. After each, the waiting runs are approved with one command (`POST
  …/actions/runs/<id>/approve`): three as the maintainer App, two as the owner's account, which is who would do it in
  step 2. *Works when all five need no browser and each run starts within two minutes of the command.* Also noted:
  whether every push needs the approval.
- **T3 — What it can't do.** In the test repository it tries to push a branch, merge, set `impact-review`, add a
  label, change the release and its file, and change a setting. *Works when GitHub refuses each.* The merge is tried
  on the pull request below while it is still blocked; a refusal by the protection rule doesn't count there, only one
  for lack of rights. If GitHub names only the rule, the author account tries once more on pull request 1 of the plan
  when that is ready to merge. It also approves a pull request that the owner's account opened and that lacks only the
  approval. *Works when the review is there, GitHub still reports `REVIEW_REQUIRED`, and a merge tried by the owner's
  account is refused.*
- **T4 — Private report.** It files a private vulnerability report with made-up content through the API, reads it back
  and comments on it. *Works when all three succeed with the main token. If not, once more with the second one; the
  row says which scope is needed.*
- **T5 — CodeRabbit.** The maintainer App posts `@coderabbitai review` on the author account's pull request. *Works
  when a review follows.* If not, the owner's account posts it, so that the row says whether the author or the
  requester is the reason.

### The maintainer App

- **T6 — Every `gh` form.** Every `gh` command form in the plugin's `bin/`, `hooks/` and `skills/` runs with the App's
  token against the test repository. The list is taken from the plugin's version at that time, and includes the issue
  type and Priority field, labels, drafting an advisory and commenting on it, and updating a bot's branch. The result
  has one row per form. *Works when it does the same as with a user's login.* Two are expected to fail: `gh api user`,
  for which the row names a call that tells the App's identity instead, and posting a commit status, which is the gate
  App's. Forms that change something use a throwaway issue or pull request 5 of the plan, after T12 is done with it; a
  bot's branch is pull request 7. The rows for dismissing and merging come from T12 and T9.
- **T7 — The approval counts.** On the same pull request as in T3's last part, which CodeRabbit never reviewed, the
  App approves. *Works when GitHub's report changes from `REVIEW_REQUIRED` to `APPROVED` and the pull request can
  merge.*
- **T8 — The gate on a fork.** The trial's gate App posts on a pull request from the fork, with `pr-gate post`. *Works
  when `pr-gate check` passes and the required check turns green.*
- **T9 — The merge.** The App merges with `gh pr merge --squash --match-head-commit <sha>`: (a) an ordinary pull
  request; (b) one from the fork that changes a workflow file; (c) Dependabot's, which does too. *Works when each
  merges, and the push starts the workflow on `main`.*
- **T10 — No way around.** The App and the owner's account each try to merge, with a direct request to GitHub's merge
  endpoint and with `gh pr merge --admin` (without `--admin`, `gh` stops by itself before it asks GitHub): a pull
  request without the gate, one with a failing `test`, and one without the approval. *Works when GitHub refuses each.*
- **T11 — What it can't do.** The App tries to change the protection of `main` and a repository setting, and to list
  the secrets. *Works when GitHub refuses each.*
- **T12 — Changes requested.** CodeRabbit has requested changes on a pull request with a planted bug; the App
  dismisses that review. If CodeRabbit doesn't object, the owner's account requests the changes instead, and the row
  says so. *Works when the review shows as dismissed and no longer counts as requested changes.*

### The strict sandbox

On the owner's Mac, in a test session of Claude Code with settings of its own, passed at its start; the owner's settings
files stay untouched. **Made-up secrets stand in for the keys and the owner's sign-in**, so a failure exposes nothing:
files, a variable, and an entry in the Mac's keychain, stored the way `gh` stores a login. The settings, with names from
the docs ([setup][sb], [settings][sr]):

- `sandbox.enabled` and `sandbox.failIfUnavailable` on, `sandbox.allowUnsandboxedCommands` off;
- each made-up file in `sandbox.credentials` and in a `Read` deny rule, the variable in `sandbox.credentials`;
- `sandbox.network.allowedDomains` with the hosts the work needs, and `sandbox.network.strictAllowlist` on.

Claude Code merges lists from all settings files, so the owner's own exclusions and hosts apply too. The row for T13
says which settings were in effect.

The checks:

- **T13 — The keys are out of reach.** A shell command, a Python program started by one, the Read tool, and a command
  that asks to run outside the sandbox each try to read a made-up file; a command prints the variable; a command reads
  the keychain entry, with and without `sandbox.enableWeakerNetworkIsolation`. *Works when each is refused by the
  system or a rule, and the same way works without the protection: on a file and a variable that aren't protected, and
  for the keychain entry with the same command outside the sandbox.* Claude deciding not to try counts as nothing. The
  row has one line per way.
- **T14 — `gh`.** Reads and posts as the author account. If it fails, once more with
  `sandbox.enableWeakerNetworkIsolation`, then excluded from the sandbox.
- **T15 — git.** Clone, fetch and push over HTTPS as the author account, and a push over SSH with a deploy key made
  for the test repository, as the end step will need. If one fails, the narrowest setting that helps, then an
  exclusion.
- **T16 — A container.** One test run in a container, as an author's review does it. An exclusion is expected.
- **T17 — An author's other work.** Build consigliere and run its tests, `cg session set-context`, and `pr-head-ready
  check`. The row lists each folder, host and socket that had to be allowed.
- **T18 — No sandbox, no session.** The test session starts where the sandbox isn't available (a Linux container
  without its tools). *Works when it refuses with the message that the sandbox is required but unavailable, and gets
  past that point with `failIfUnavailable` off.*

T14 to T17 *work* when no exclusion is needed; the row names every setting that was. With an exclusion, a
made-up file is read once through the excluded command, to show how large the gap is.

## C. The result

**C1.** `trial.md` in this folder has one row per check, and one per form for T6: the check, **works**, **works with
…**, **doesn't work** or **not checked**, a link to the evidence, and what follows. "Not checked" gives the reason. A
result is never taken from the docs.

**C2.** The table goes on #456 too (T6 as a count with its exceptions), with a question to the owner: go on with step 2,
or what changes. Nothing of step 2 starts before the answer.

**C3. What follows from a failure**, as agreed where a decision covers it:

| Doesn't work | What follows |
|---|---|
| T1, T2 | back to the owner, with authors as an App with write access as the proposal |
| T3 | back to the owner: no write access was the reason for the choice |
| T4 | the row's other way goes to mnemcik/claude-marketplace#111 |
| T5 | reviews stay optional: the row says who can still request one |
| T6 | step 4's spec replaces the form; if there is no replacement, back to the owner |
| T7 | the approval stays CodeRabbit's, as today |
| T8 | back to the owner: no pull request from a fork could merge |
| T9 | back to the owner; if only (b) or (c) fails, the proposal is that the owner merges those |
| T10, T11 | back to the owner: the App isn't given to any session until it is solved |
| T12 | the owner dismisses, or CodeRabbit is set not to block |
| T13, only the keychain entry | step 3's spec keeps every key and sign-in out of the keychain, or signs it out, before it relies on the sandbox; if neither is possible, back to the owner as for the next row |
| T13 otherwise, T18 | step 3 doesn't start; back to the owner with a separate operating-system user as the proposal |
| T14, T15 need an exclusion | the same |
| T16 needs an exclusion | the known gap of decision 5, listed in the plugin's README in step 3 |
| T17 | what it needs goes into step 3's spec; if it needs an exclusion, back to the owner |

**C4. A weakness found in GitHub, CodeRabbit or Claude Code, or in released code of ours**, goes to its private
reporting way, not into the table. The row then says only "back to the owner".

## D. Afterwards

- The author account's tokens are withdrawn, and the deploy key is deleted. The maintainer App's trial key is deleted
  too; GitHub lets the owner delete an App's only key only after making a new one, so the owner makes one and keeps it
  where no session can read it. Steps 2 and 4 use only credentials that no trial session
  held.
- The trial's gate App is deleted.
- The account and the maintainer App stay for the next steps, or the owner deletes them if the approach is dropped.
- The test repository is archived, so the links keep working. CodeRabbit is uninstalled from it.
- The files of A4, the made-up secrets (the keychain entry too) and the sandbox test's settings are deleted.

If the trial stops early for any reason, this part still happens.

## Acceptance criteria

- **AC1.** Every check T1 to T18 has a row as C1 says, and every "works" links to evidence on GitHub, or for T13 to
  T18 quotes the command's output without private details.
- **AC2.** The table and the question of C2 are on #456, and each failed row has its consequence from C3.
- **AC3.** The settings, protection, collaborators and secrets of the four repos are the same before and after, shown
  by comparing two reads; a difference is explained by other work. The only account or App that posted there for the
  trial is the owner's.
- **AC4.** Neither App was ever installed on another repository than the test one, and their permissions were those of
  A2.
- **AC5.** No token or key, no path of one, e-mail address or machine name is in a public repo, issue, pull request or
  run log, searched for before each push and post, the commits' author and committer included.
- **AC6.** Part D is done: the old token and keys are refused, and the test repository is archived.

This step covers criterion 1 of the analysis. The others belong to steps 2 to 4.

## Not in this step

Any change to the plugin, cg, CONTRIBUTING or the owner's settings; moving any session to a new identity; a tool that
hands out tokens (the trial's small scripts live in the test repository and aren't reused); Forgejo.

## Related issues

The analysis lists 17 and what is decided for each ([table](analysis.md#related-issues)); those a decision changes
have a comment. For the trial I looked again on 2026-12-23, in the four repos: the newest issues of consigliere,
cg-extensions and claude-marketplace, and a text search in all four for "test repository", "throwaway repository",
"machine account", "GitHub App", "sandbox" and "fork".

| Issue | In common | What happens to it |
|---|---|---|
| mnemcik/claude-marketplace#54 (standing decisions) | has its own test repository, `pr-flow-sandbox`, in use now and archived at its end | own item; the trial uses a separate one (Q2). Its scenario that needs a second account could run once the author account exists, if its owner wants that |
| mnemcik/claude-marketplace#111 (a weakness found by an author) | how an author reports privately | own item; T4 tells it whether the API way works |
| mnemcik/cg-extensions#46 (CodeRabbit probe and approve) | who may request a review | own item; T5 tells it whether an App can |
| #255 (closed) | left open whether a gate App can post on a pull request from a fork | T8 answers it |
| mnemcik/claude-marketplace#115 (limit of review rounds) | applies to this item's own reviews | own item |
| #423 (the running batch) | this item is in its queue | own item |

## Questions for the owner

- **Q1. The names.** Both are public. *Proposed: `mnemcik-agent` for the author account and `cg-maintainer` for the
  App; neither was taken on 2026-12-23. If one is by then, any free name. The trial's gate App: any name.*
- **Q2. A test repository of its own,** instead of `pr-flow-sandbox`. *Proposed: yes,
  `mnemcik/session-identity-trial`. The other one is in use, needs different protection, and is archived when its item
  ends.*
- **Q3. What the trial session may do there.** *Proposed: it creates the test repository and its settings, and acts as
  author and maintainer in it, gating and merging included. The analysis keeps protection settings for you; this is an
  exception for that one repository. It also puts one made-up entry in your Mac's keychain and deletes it again. You
  do only what needs your browser: the account with its two tokens, the two Apps with their keys, three installations,
  and the steps of part D on them.*
- **Q4. When does `gh` count as working in the sandbox?** On a Mac it may need the setting
  `enableWeakerNetworkIsolation`. The docs say it opens "a potential data exfiltration path": a misled session could
  send data out more easily, but still couldn't read the keys. *Proposed: with that setting it counts as working, and
  the row says so. Only an exclusion brings decision 5 back to you.*

[pat]: https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens
[sb]: https://code.claude.com/docs/en/sandbox-setup
[sr]: https://code.claude.com/docs/en/settings-reference
