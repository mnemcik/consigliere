---
title: "Analysis — agent sessions act as the owner's admin account (#456)"
created: 2026-12-23
item: "https://github.com/mnemcik/consigliere/issues/456"
depth: full
change_size: L
verdict: needs clarification
---

# Analysis — agent sessions act as the owner's admin account (#456)

## Question

Every agent session that works on consigliere, cg-extensions, cg-extensions-registry and claude-marketplace acts under
the owner's GitHub account, which is the admin of all four. So GitHub can't show who did something, can't hold a
session to its role, and can't stop a session from merging past a required check. #255 accepted two of these risks
(the admin bypass and the readable key of the gate's App) until this question is answered.

Asked here: do sessions get an identity of their own, what may each role do with it, and what happens to the two
accepted risks? It is a **"whether"** item first, then a **"how"** one.

**In short.** Yes. Author sessions work as a GitHub App that can write pull requests and issues in the repos, but not
their code. Their branches live in forks owned by a free GitHub organisation of the owner, and a second small App can
push there and nowhere else. The maintainer side works as a GitHub App of its own. The owner's account is only for the
owner. Then no session is an admin, so the bypass ends, and the keys move out of the author sessions' reach. It ships in
four steps. The first is a trial that can stop it cheaply.

**Updated 2026-12-24.** The first version proposed a second GitHub user for the authors. The owner chose an App instead
([answer](https://github.com/mnemcik/consigliere/issues/456#issuecomment-8012687686)); this version works that out. The
review records at the end say which version they covered.

## Current state (evidence)

Read at consigliere `fbbdf43` and `pr-workflow` 0.21.0 on 2026-12-23; settings read with `gh api` the same day.

**One account for everything.** The owner is the only collaborator (admin) in all four repos. Of the last 100 merged
pull requests in consigliere, all were merged by the owner's account, and the 64 not opened by a bot were opened by it
too. The approval on them came from CodeRabbit in 99 cases, because GitHub doesn't let an account approve its own pull
request. The gate, `impact-review`, is the one step with its own identity (the App from #255).

**What the settings hold back today:**

| Repo | Gate pinned to the App | Approvals required | Applies to admins |
|---|---|---|---|
| consigliere | yes | 1 | no |
| cg-extensions | yes | 1 | no |
| cg-extensions-registry | yes | 0 | no |
| claude-marketplace | no required checks | 0 | yes |

"By default, the restrictions of a branch protection rule don't apply to people with admin permissions" ([about
protected branches][protected]). Even with the setting on, an admin can change the rule itself. So as long as sessions
are admins, no setting closes this.

**The rules lean on the shared account.** `pr-intake` says whatever is posted under the owner's account "counts as the
owner's statement". Since every session posts under it, that sentence is only as true as each session's discipline. The
account is also read in other places: `gh api user` in `pr-head-ready`, `pr-owner-post` and `done-gate`, and rules in
`pr-intake` (the sweep, what counts for triage, standing triage's exception (d), the switch-over, hand-overs, answers)
and `pr-orchestrator` (marked questions, posts for the owner). For example, exception (d) sends every issue opened by
another account to the owner, so issues filed by an author account would all wait for the owner. Two scripts also treat
accounts of type "Bot" as noise: `pr-head-ready` doesn't count a bot's reply as an answer, and `pr-owner-post` doesn't
list a bot's comments.

**The author's steps lean on write access.** Without it these need another form: pushing the claim branch and finding an
ended author's branch (both look at the repo, not at a fork), the reminder hook (it knows a repo by its `origin`),
adding `needs-owner`, closing the original pull request in a take-over, and the check whether the owner maintains a
repo (it reads the signed-in account's rights). An App that can write issues and pull requests keeps the label and the
closing.

**What GitHub offers on a personal account** (docs read 2026-12-23; the pages carry no date):

| | GitHub App | Machine account (a second user) |
|---|---|---|
| How many | as many as needed; one per role | one free one per person ([terms][terms]) |
| Rights | chosen per permission ([list][app-perms]) | as a collaborator: write, with no finer level ([levels][levels]). Not invited: what anyone on GitHub may do in a public repo |
| Admin rights | only with the "Administration" permission | none; only the repository's owner has them |
| Credential | a private key, which makes tokens that expire after 1 hour ([tokens][app-inst]) | a long-lived login or classic token; fine-grained tokens don't work for repos of others ([limits][pat]) |
| Shown as | `<name>[bot]` | an ordinary user |
| Works with `gh` and git | API and git over HTTPS yes; `GET /user` isn't on the [list of endpoints][iat] for App tokens, so `gh api user` can't be relied on | yes, unchanged |

More facts that matter:

- **An App can review and merge.** Both are on the list of App endpoints. A bot's approval satisfies the required
  review: #457's only approval is `coderabbitai[bot]`'s, and GitHub reports `reviewDecision: APPROVED`. That this also
  holds for an App of our own is an **assumption (high)**; the trial checks it.
- **Write access is coarse.** The permission to push a branch ("Contents") also allows merging, and changing or deleting
  releases and their files ([list][app-perms]). So an author with write access is held back only by what `main`'s
  protection covers, and claude-marketplace requires no checks or approvals.
- **A fork needs no write access.** Workflows of a pull request from a fork get no secrets and a read-only token
  ([events][events]). Someone with write access may have to approve each run ([approving runs][runs]); three of the four
  repos require that for every outside contributor. CONTRIBUTING already describes the path from a fork.
- **An App has one set of permissions.** It is chosen for the App, and every installation is asked for all of it; only
  a single token can be made narrower ([permissions][app-choose], [tokens][app-token]). So one App that can write code
  in the forks could write code in the repos too. Keeping the two apart takes two Apps.
- **A private App can be installed only on the account that owns it** ([visibility][app-vis]). So the App for the repos
  belongs to the owner's account, and the App for the forks to the organisation. Neither has to be public.
- **Opening a pull request from a fork needs two rights:** "Contents: write" on the fork for the push, and "Pull
  requests: write" on the repo for the pull request. With different owners these are two tokens
  ([create-pull-request's guide][cpr]; that guide shows it with a workflow's own token, not with an App of one's own,
  and only with `maintainer-can-modify: false`). **GitHub's page speaks against it:** "you must have write access to
  the head or the source branch" ([pull requests][pulls]). So this is the first thing the trial tries.
- **Nobody but the fork's side can push to a fork that an organisation owns:** "You cannot give push permissions to a
  fork owned by an organization" ([forks][forks]). The author updates its own branch, as today.
- **Pull requests and issues are coarse, too.** The permission to comment also covers labels, types, "blocked by"
  links, closing, and **editing or deleting comments by others**; the one for pull requests covers changing any pull
  request's title and description, which become the commit on `main`, and dismissing reviews ([list][app-perms]).
  GitHub's page on protected branches says dismissing takes write access; which one holds for an App is for the trial.
- **`gh pr create` can't open a pull request from an organisation's fork** ("currently not supported", `gh` 2.97.0's own
  help). The same request through `gh api` is documented.
- **A private way to report weaknesses exists** for people without access: private vulnerability reporting is on in all
  four repos.

**CodeRabbit and bots.** Its docs say "A bot needs an assigned seat to be reviewed" ([seats][cr-seat]). Whether that
holds on the free open-source plan is unverified. It does approve a bot's pull request on command (release pull
request #445). So with bot authors, its reviews may stop. Decision 4 makes them optional, so
that is a loss, not a blocker.

**Keeping a credential away from a session.** Sessions run as the same user on the same machine, so file permissions
don't separate them. Claude Code's sandbox can deny Bash commands named files and variables
([`sandbox.credentials`][cc-sandbox]), and a `Read` deny rule covers its Read tool. By default a refused command can be
run again outside the sandbox after approval, and commands run without it where it isn't available; both can be turned
off (strict mode, `failIfUnavailable`). Three things always stay outside it: hooks, local MCP servers, and commands on
an exclusion list. The docs suggest that list for `gh`, which can fail in the sandbox on macOS, and for `docker`
([troubleshooting][cc-trouble]); author sessions need `gh`, and their reviews use containers. A separate
operating-system user is the stronger separation.

**Forgejo** (v15 source and API, read 2026-12-23). There are no Apps, and a commit status can be set by anyone with
write access, with no way to pin its source. But accounts are free to create on a self-hosted instance, tokens have
scopes, and branch protection has allow lists for approvals and merges plus "apply to admins". An instance admin can
still skip the check. Its AGit pull requests need neither a fork nor write access ([docs][agit]).

**Current / expected / unchanged**

- **Current:** all sessions are the owner, with admin rights.
- **Expected:** a post, push, approval or merge shows which role made it; no session can bypass a required check; what
  the owner's account did, the owner did.
- **Unchanged:** the roles and hand-overs of the workflow, the gate's App and its pin, outside contributors' path, the
  release and dependency bots, unattended merges under the owner's standing go.

**Recon checked:** the four repos' settings and collaborators; #255's analysis, spec and plan; `pr-workflow`'s skills,
scripts, hooks and README (its profiles leave the GitHub identity to `GH_CONFIG_DIR` or an account switcher); the
`gh-account-resolver` extension (a `gh` wrapper that sets a token per call: a pattern to reuse, but it picks by
repository owner, not by role); consigliere's Go code (nothing that signs in to GitHub for a session); GitHub's,
CodeRabbit's, Claude Code's and Forgejo's docs.

**Not verified:** that an approval by an App of our own counts; whether that App can dismiss CodeRabbit's "changes
requested" (GitHub's pages disagree: [one][protected] says write access is enough, [the other][reviews] asks for an
administrator); whether it needs the "Workflows" permission to merge a change to a workflow; how `gh` commands behave
with an App's token in every form the plugin uses; how fast fork runs start once approved by a command; whether `gh`,
git and containers work in the strict sandbox. For the authors' Apps: that a token for the repo may open a pull request
whose branch is in a fork only the other App can write to; that its approval doesn't count; whether its fork runs need
an approval; whether CodeRabbit reviews it. All go into the trial.

## Related issues

**Searched again 2026-12-24** for the change to an App: the titles of all open issues and of those closed since
2026-09-25 in the four repos, and a text search for 12 terms (among them "GitHub App", "organization", "fork",
"installation token", "[bot]" and "sandbox"). No new related issue; the rows below say what the change means. Twelve
issues have a comment that still names the second user; each gets a corrected one once the owner has agreed.

**Searched 2026-12-23:** consigliere, cg-extensions, cg-extensions-registry and claude-marketplace. Titles of all open
issues (126, 49, 1, 63) and of those closed since 2026-09-24 (52, 22, 1, 29); a text search over all issues and pull
requests for 15 terms (among them "GitHub App", "machine account", "same account", "branch protection", "private key",
"identity"); links followed from the item and from each candidate. No other tracker was searched.

| Issue | What they have in common | What happens to it |
|---|---|---|
| #255 (closed) | split this question off; accepted the admin bypass (decision 9) and the readable key (decision 8) | its outcome stays; this analysis replaces both acceptances |
| mnemcik/claude-marketplace#6, open: one session in both roles | the same missing enforcement | mostly solved here: an author session can't gate or merge, and its approval should not count (the trial checks it). Stays open for what identity can't see: a maintainer session that writes code |
| mnemcik/cg-extensions#49, open: Forgejo | needs its own trusted source for the gate | own item; decided for it: one account per role, authors without write access (AGit or a fork), and the gate is the maintainer account's approval, enforced by the allow lists and dismissed on a new push |
| mnemcik/cg-extensions#45, open: the workflow as an extension | takes over the plugin's launcher and scripts | own item; it carries over the role identities |
| mnemcik/cg-extensions#46, open: condition-checked CodeRabbit approve | exists because agents share one account and need a third party's approval | own item; with decision 4 its approve command is no longer needed in these repos, its probe and review commands are |
| #295, open: merge queue | needs the repos in an organisation, which would also give finer roles | own item; this doesn't need the move and doesn't block it |
| #297 and mnemcik/claude-marketplace#101, open: auto mode refuses delegated actions | the maintainer side's merge and approval | own items; an identity doesn't change what the permission layer sees |
| mnemcik/claude-marketplace#96, open: the outside-contributor rule | asks to key a rule on the account | own item; it must name the authors' App, not "your own account", and keep it apart from real outside contributors |
| mnemcik/claude-marketplace#102, open: an ordinary session becomes the orchestrator | the role's rights come with how the session was started | own item; such a session would only have the authors' identity, so the wrong start shows at once |
| mnemcik/claude-marketplace#54, open: standing decisions | what counts as the owner's word; plans a throwaway test repository | own item; its rule "never the owner's word" gets a technical basis. The trial uses a repository of its own (spec, Q4) |
| mnemcik/claude-marketplace#111, open: an author finds a weakness in released code | what an author may do with private findings | own item; decided for it, **changed**: the authors' App can't report privately. The permission for it would also show every draft advisory and allow publishing one. The author tells the orchestrator or the owner in the session, never on GitHub, and the maintainer App drafts the advisory |
| mnemcik/claude-marketplace#91 and mnemcik/claude-marketplace#40, open: publishing advisories, and answering questions on them | the maintainer side's rights on advisories; the owner's word on security | own items; decided for them: the maintainer App may draft and comment; the owner publishes and answers from their own account. Not publishing is a rule for the App: the permission to draft also allows it |
| mnemcik/cg-extensions#50, open: the author role starts at the assignment | its claim pushes a lock branch to the repo and sets a label | own item; **changed**: the authors' App can set the label, but still can't push to the repo. The lock branch can live in the shared fork |
| #292, open: issue templates set the type only for people with triage access | the authors' App may set types | own item; **changed**: whether a type arrives with an author's issue depends on how it files it. Triage sets it where it is missing |
| mnemcik/claude-marketplace#67, open: nothing removes a finished item's branches | author branches move to the forks, where GitHub's automatic deletion doesn't reach | own item; its clean-up has to cover the forks |

**Looked at, left out:** cg-extensions#6 (closed; the account switcher's own bug), #334 (closed; Claude accounts, not
GitHub ones), claude-marketplace#74 (closed; profiles, see Current state), #34, #59 and #69 there (`pr-owner-post`
details), #27 there (private data in outgoing text), #296 (the workflow in core).

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes | one admin account authors and merges everything; protection doesn't bind admins |
| Is the expected behaviour right? | Yes | CONTRIBUTING already says the author never gates, approves or merges, "even under the maintainer's account"; nothing enforces it |
| Is it still current? | Yes | #255 closed on 2026-12-23 and left exactly this open; no duplicate found |
| Is it the right problem? | Yes, with a limit | the cause is one shared identity **with admin rights**. A new identity only helps if the owner's credentials are also out of the sessions' reach; otherwise it is a label |

**Verdict:** valid. How bad it is today: no outsider gains anything from it. It takes one of the owner's own sessions
to break a rule, by mistake or because text it read misled it.

## Options

### Recommended — authors as an App without write access to code, a GitHub App for the maintainer side

| Identity | Used by | May | May not |
|---|---|---|---|
| **Authors' App**, on the repos | author sessions, and any other session that works on these repos | open and update pull requests, comment, file issues, set labels and links | push to the repos, merge, approve so that it counts, set statuses, change releases, settings or secrets, see draft advisories |
| **Push App**, on the forks only | the same sessions, for `git push` | push branches to the forks and run their workflows there | anything in the repos |
| **Maintainer App** | intake and orchestrator | review, approve, merge, triage and label, approve fork runs, draft advisories, post the owner's relayed answers | change settings or protection |
| **Gate App** (exists, #255) | `pr-gate`, run by the intake | set `impact-review` | anything else |
| **Owner's account** | the owner, in the browser or a terminal of their own | everything | (not used by sessions) |

The forks belong to a free organisation whose only member is the owner. It holds one fork per repo, shared by all author
sessions, each on its own branch.

Permissions, for the spec to confirm. Authors' App: write on Pull requests and Issues; read on Contents, Actions,
Checks and Commit statuses. Push App: write on Contents, Workflows and Actions. Maintainer App: write on Contents,
Pull requests, Issues, Actions, Workflows and Repository security advisories; read on Checks and Commit statuses. None
has Administration or Secrets.

Four steps:

1. **Trial.** On a throwaway test repository, pull requests go through the whole flow with the new identities, and
   the open facts are answered (criterion 1). The owner creates the organisation and the Apps.
2. **Authors move.** The launcher starts author sessions with tokens of the two author Apps, on a clone of the fork. The
   plugin takes the role accounts from its settings instead of asking who is signed in: they count as the owner's own
   sessions for triage and hand-overs, and never as the owner's word. The author's steps get their fork form. The
   scripts learn that these bots are sessions (today they skip bots). Where GitHub asks for it, the maintainer side
   approves the fork runs, on every new head and before "head ready". *What
   this gives: every author post and push shows as such, and a mistaken merge, gate or settings change is refused. It is
   not proof yet, because the owner's login is still on the machine.*
3. **Keys are separated.** Author sessions run with the sandbox in strict mode and with read rules that deny them the
   owner's sign-in and the maintainer side's keys: the gate App's now, the maintainer App's before it is created.
   *What this gives: protection against mistakes and misled sessions, not a wall (decision 5).*
4. **The maintainer side moves, and the owner's login leaves the sessions.** The intake approves and merges as the App.
   Protection then also applies to admins in the three cg repos (decision 3). *From here the admin bypass is closed and
   a new post by the owner's account is the owner's.* Older posts keep today's reading, from a date the owner sets.

**Per repo:** the authors' App can write code in none. "Applies to admins" is switched on in the three cg repos; it
is already on in claude-marketplace, where nothing else changes.

**If part of the trial fails:** without an App approval that counts, the approval stays CodeRabbit's as today. If the
App can't dismiss a "changes requested", the owner does it, or CodeRabbit is set not to block. If the authors' App
can't work from the fork, the owner's fallback applies: an App with write access. If `gh` or git needs an exclusion
from the sandbox, step 3 is not worth much, and the owner decides again on a separate operating-system user.

- **Trade-off:** two Apps and an organisation to keep instead of one App, though none of them has a password, an
  e-mail address or a login. Tokens end after an hour, so a stolen token is soon worthless; a stolen key isn't, and is
  replaced in the browser. An author session can edit or delete comments, the owner's included, change any pull
  request's title and description, and close or relabel things. Every session can do that today; no finer permission
  exists. So the rules become: a comment of the owner that someone else edited, or a thread where one was deleted,
  needs the owner's confirmation; and the intake checks title and description again right before it merges. Fork runs
  may need an approval per push. CodeRabbit may not review a bot. Commits on `main` show the App as their author.
- **Wrong choice when:** the workflow has to cover a private repo, because a free organisation can't hold a fork of
  one, or the owner wants agent commits under their own name.
- **Rabbit holes:** a general credential broker (keep it to "a token for this role"); an identity per session (the
  session's name in the text is enough); changing old comments; covering repos other people own.

### Alternative — author sessions as one GitHub App with write access (runner-up, the owner's fallback)

- **What:** as above, but authors have one App and push branches to the repos, as today. No organisation, no forks.
- **Trade-off:** simpler: one App, and branches, runs and claims work as now. But the App can also merge what is
  approved and gated, and change published releases. So it needs more: a [ruleset][rulesets] that lets only the
  maintainer App update `main` (whether that works for an App on a personal repo is an assumption, medium), the
  release secrets in an environment limited to `main` and release tags, a rule for version tags, and a decision about
  releases, which no rule covers fully.
- **Wrong choice when:** no write access is the goal.
- **Rabbit holes:** rebuilding with rules what a fork gives for free.
- **Wins instead if:** the trial shows that an App can't work from the fork, or a private repo joins.

### Alternative — author sessions as a second GitHub user (not wanted by the owner)

- **What:** a machine account without any access, working from its own fork. It was this analysis's first proposal.
- **Trade-off:** it has the fewest rights of all, can't touch anyone's comments, and `gh` works unchanged. But it is a
  human-like account with its own e-mail address and two-factor login, its token lives long, and only one is free.
- **Wins instead if:** the owner changes their mind.

### Alternative — smallest thing that works: steps 1 and 2 only

- **What:** only author sessions get an identity. The maintainer side stays on the owner's account.
- **Trade-off:** less than half of the work, and author and maintainer can be told apart. But the owner and the
  maintainer side can't, the maintainer side keeps its admin rights, and the owner's login stays within an author
  session's reach.
- **Wrong choice when:** "the owner's account said it" has to prove something, or the bypass has to end.
- **Rabbit holes:** none beyond the recommended option's.

It is also where the recommended option stands after step 2, so choosing it later costs nothing.

### Do nothing

Credible only because no outsider benefits and no session is known to have used the bypass. But one session did act in
both roles on 2026-11-17 and gated its own pull requests (mnemcik/claude-marketplace#6), and the number of parallel
sessions is growing. Not recommended.

### Considered and rejected

- **One App for the authors, without write access.** Not possible: it couldn't push to the forks either, because an App
  has the same permissions everywhere.
- **Deploy keys for the push instead of the push App.** One key per fork, without an end date, to be kept in four
  places. A push with one also shows no App. It stays a way out if the push App fails.
- **Move the repos to an organisation.** It gives finer roles and "restrict who can push", but changes the Go module
  path and every install address (#295 lists the cost). The recommended option gives the separation without the move.
- **An App acting on the owner's behalf.** Such posts are attributed to the user, with the App's badge on the avatar
  ([docs][app-user]). It shows that an App was involved, but everything keying on the account still reads "the owner".
- **One identity for all sessions.** It separates the owner from agents, but not author from maintainer.
- **Only turning on "apply to admins".** An admin session can turn it off again.

## Acceptance criteria

Proposed; a spec takes them over.

1. WHEN the trial ends, THEN a table on the issue says for each of these whether it works: the authors' App opens and
   updates a pull request from the fork, and its runs start, if need be once a command approves them; every `gh` form
   the plugin uses, with the App's token; the App's approval counts; it dismisses a "changes requested"; it merges a
   pull request that changes a workflow, a bot's included; CodeRabbit reviews the authors' App's pull request on
   request; `gh`, git and a container run work in the strict sandbox, and which of them needs an exclusion.
2. WHEN an author session posts, pushes or opens a pull request, THEN GitHub shows one of the two author Apps; for the
   intake and the orchestrator (from step 4), the maintainer App.
3. WHEN an author App tries, in any of the four repos, to push a branch, merge, set `impact-review`, change a
   release or change a setting, THEN GitHub refuses. WHEN it approves a pull request, THEN the approval doesn't count.
4. WHEN the maintainer App or an admin merges in one of the three cg repos without the gate or with a failing required
   check, THEN GitHub refuses (from step 4). WHEN the App changes protection, in any of the four, THEN GitHub refuses.
5. WHEN any role session looks for the owner's sign-in (after step 4), THEN it finds no token, and, apart from the end
   step's deploy key, no key that works without the owner's confirmation. (Checked by hand per role, with a list the
   spec gives.)
6. WHEN an author session's command or Read tool opens the gate App's or the maintainer App's key, THEN the read is
   refused, also when the command is tried again outside the sandbox. WHEN the sandbox isn't available, THEN the session
   doesn't start. Commands on the exclusion list are listed in the plugin's README as the known gap.
7. WHEN a role's credential is missing or refused, THEN the session stops and says so. It never falls back to the
   owner's account.
8. WHEN the owner's account posts (after step 4's date), THEN the rules take it as the owner's word. WHEN the
   maintainer App relays an answer, THEN it counts only where decision 2 allows. WHEN the authors' App posts, THEN it
   never counts. WHEN someone else edited the owner's comment, or a comment in its thread was deleted, THEN it counts
   only once the owner confirms it. WHEN the intake merges, THEN it has checked the title and description again right
   before.
9. WHEN the authors' App opens an issue or a pull request, THEN triage and review treat it as one of the owner's own
   sessions, not as an outside contributor's.
10. WHEN the plugin has no role accounts configured, THEN it behaves as it does today.
11. WHEN an author ends early and another continues, THEN the new one finds the pushed work in the shared fork and
    goes on from it. WHEN an author without an orchestrator asks the owner something, THEN the item gets
    `needs-owner`.
12. WHEN a role session runs its workspace's end step (an author from step 3, any role from step 4), THEN the step
    succeeds without the owner's sign-in.
13. WHEN an outside contributor or a release or dependency bot opens a pull request, THEN its path is as before.

**Change size:** L: several milestones across the plugin, the settings of four repositories and three repos' docs, with
new behaviour in every role; confirmed (triage said L).

## Hidden constraints

- **Order.** Protection applies to admins only after the maintainer App can approve and merge; otherwise every merge
  stops. An author session that is running at step 2 finishes its pull request on the old identity; new ones start on
  the Apps.
- **Reversibility.** Each step is undone by emptying the plugin's settings and restoring the old protection. The owner
  can always do that in the browser, also when both identities are broken.
- **Failure mid-way.** An App's token ends after an hour. A renewal that fails stops that session, not the others.
- **The end step.** A session starts in a workspace whose end step may push to a private repo of the owner's, and `DONE`
  waits for it. Neither new identity can reach such a repo. So the end step gets a deploy key for that one
  repo ([docs][deploy]), never a token of the owner's account: before step 3 for author sessions, before step 4 for the
  maintainer side. Otherwise no role session could end.
- **Fork runs.** Approving a run lets a pull request's code run on GitHub's machines, without secrets. For the authors'
  App a command can do it after checking who opened the pull request. Real outside contributors keep today's look
  first.
- **The maintainer App is powerful.** It can merge, and change releases. That is its job, and why its key is separated
  before it exists.
- **The organisation.** Its owner is the owner's own account, so a session that has the owner's login can change the
  forks too, until step 4. It holds only public forks, no secrets.
- **Workflows in the forks.** Actions has to be switched on per fork to test a branch before its pull request. Scheduled
  workflows stay off in forks by default, and a fork has no secrets, so a release can't start there.
- **The owner's other sign-ins.** The separation holds only where the owner isn't signed in: a browser profile a session
  can drive, an SSH key usable without confirmation, or a stored token would bring the owner's rights back. Step 4
  includes that check.
- **Who may set up what.** Creating the organisation and the Apps, changing protection and storing keys are the
  owner's steps. No session does them, for the same reason as in #255.
- **Privacy.** The organisation's and the Apps' names are public. Keys, key locations and machine names stay out of the
  repos.
- **Cost.** None at GitHub.
- **Who else is affected.** People who use the plugin without role accounts: nothing changes (criterion 10).
- **What stays open.** The key separation holds against mistakes and misled sessions, not against a hook, a local tool
  or an excluded command that reads the key; a separate operating-system user would close that too (decision 5). The
  maintainer side can still approve, gate and merge something bad: identity proves who acted, not that the review was
  good. And a relayed answer still rests on the orchestrator having quoted the owner correctly.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Which option? | Authors as an App without write access to code, working from forks in an organisation; the maintainer side as a GitHub App; the owner's account only for the owner. Four steps. If the trial shows that the fork doesn't work for the App, the fallback is one App with write access | agreed 2026-12-23, changed by the owner the same day |
| 1a | The authors' side needs two Apps, not one: accept that? | Yes. One for pull requests and issues in the repos, one that only pushes to the forks | open |
| 1b | An App that can comment can also change what others wrote (comments, the title and description of pull requests), the owner included: accept that? | Yes, with the two rules named under the recommended option's trade-off | open |
| 2 | Which of the owner's answers may still be given in a session and posted for them? | All, posted by the maintainer App, except three that must come from the owner's own account on GitHub: the "merge it" for a release, anything about security, and changes to settings or permissions. An author session no longer posts the owner's agreement, also when started by hand: the owner posts it | agreed 2026-12-23 |
| 3 | The admin bypass (#255, decision 9): apply protection to admins too? | Yes, in the three cg repos, at step 4. It also protects the owner from a slip; in an emergency they can switch it off | agreed 2026-12-23 |
| 4 | Who gives the required approval? | The maintainer App, after its own clean review. `@coderabbitai approve` goes; CodeRabbit's reviews stay optional | agreed 2026-12-23 |
| 5 | The readable key (#255, decision 8): how far to separate? | Deny it to author sessions with the strict sandbox and read rules (step 3), and accept that hooks, local tools and excluded commands such as containers could still read it. If the trial shows that `gh` or git must be excluded too, come back to the owner with a separate operating-system user for the maintainer side, which is stronger but splits the sessions over two logins | agreed 2026-12-23 |
| 6 | Which sessions get which identity by default? | The author Apps for every session on these repos; the maintainer App only for an intake or orchestrator the launcher started | agreed 2026-12-23 |

## Left for the spec

Points from the last review round that change no decision:

- **The claim in mnemcik/cg-extensions#50.** The lock branch could also live in the authors' shared fork, which would
  work for authors that nobody assigned. Read its row above as "the claim step has to change"; how is decided there.
- **The intake's sweep** lists only issues without `triaged`, so it has to be extended to find the question of an author
  started by hand.
- **More for the trial:** whether the sandbox's weaker network setting makes `gh` work without an exclusion.
- **Who closes** the original pull request when a stand-in takes over.

## Review

**Review 1** — `specs/gh-456-session-identity/analysis.md` @ content hash `b47f57f` (uncommitted) · 2026-12-23
- Reviewers: doc-reviewer (builder check, claim check, missed option, hidden constraints, governing rules, acceptance
  criteria, related issues)
- Tests: not applicable (analysis)
- Findings: 2 blocker, 9 should-fix, 2 nit → fixed: an author with write access could change releases, had no route for
  workflow changes, and depended on an unproven merge rule (the recommendation changed to authors without write access,
  which removes all three, and the settings per repo are now stated); step 2 claimed more than it gives; the sandbox's
  escape and its order (key separation now comes before the maintainer App); dismissing a "changes requested" (in the
  trial); the account-dependent rules listed; the author's right to post an agreement (decision 2); three related issues
  added. Dropped in validation: none.
- Builder questions: 7 → all answered in the text.
- Verified true: the settings table, pull request numbers and issue counts; App endpoints and permissions; the terms'
  machine-account rule; collaborator rights; token limits; Forgejo's allow lists; #255's decisions 8 and 9; no private
  data.
- Not verified: what the trial answers; Forgejo's status route; the `gh-account-resolver` and Go code recon.

**Review 2** — same path @ content hash `c37aa37` (uncommitted), delta from `b47f57f`, options read as new · 2026-12-23
- Reviewers: doc-reviewer (same lenses)
- Tests: not applicable
- Findings: 1 blocker, 5 should-fix, 1 nit → fixed: commands excluded from the sandbox, `gh` among them, can read the
  keys (limit stated, in the trial, decision 5 has a way back); the workspace's end step needs a credential of its own;
  the author steps that rely on write access listed, with a criterion; the stolen-token claim corrected; reporters do
  get access to their own private report; three related issues added; publishing an advisory is only a rule. Dropped in
  validation: none.
- Builder questions: 4 → answered in the text: the cut-off date, who approves fork runs and when. Minor, for the spec:
  token renewal for a long-running intake; the author token's scopes (`public_repo` and `workflow`).
- Verified true: round 1's findings resolved except the two fixed here; fork runs' secrets and token; who can approve
  runs and reviews; AGit; the settings table.
- Not verified: what the trial answers; CodeRabbit's and GitHub's treatment of the new account.

**Review 3** — same path @ content hash `2eec131` (uncommitted), delta from `c37aa37` · 2026-12-23
- Reviewers: doc-reviewer (delta)
- Tests: not applicable
- Findings: 0 blocker, 3 should-fix, 2 nit → fixed after the round, not reviewed again: the end step's credential is a
  deploy key, never the owner's token, and is due before step 3 for authors (2 should-fix). Listed under "Left for the
  spec", not fixed: the claim step of mnemcik/cg-extensions#50 (should-fix); the two nits. Dropped in validation: none.
  This was the last round (an author's own review is limited to three).
- Builder questions: 2 → one answered (the deploy key), one left to mnemcik/cg-extensions#50.
- Verified true: round 2's findings resolved except the end step, fixed above; what runs outside the sandbox; the new
  related-issue rows for #292 and mnemcik/claude-marketplace#67; no private data.
- Not verified: as in review 2; the scopes a private report needs.

**After the change to an App** (analysis, `spec.md` and `plan.md` together, all uncommitted during the rounds)

**Review 4** — analysis @ `aa23460`, spec @ `3c3b10f`, plan @ `6513df1` · 2026-12-24
- Reviewers: doc-reviewer (builder check, claim check, missed option, hidden constraints, governing rules, consistency)
- Tests: not applicable
- Findings: 0 blocker, 7 should-fix, 5 nit → fixed: opening the pull request could fail for the wrong reason, and
  GitHub's sentence against it is now quoted; the order of the gate check; targets for two sandbox checks; the owner's
  own exclusions; pull request titles and deleted comments; deploy keys when only the push fails; the bot's id.
  Dropped in validation: none.
- Builder questions: 6 → answered in the text.
- Verified true: permissions per endpoint; private Apps; organisation forks; `gh pr create`; `pr-head-ready`; the
  sandbox setting names; no private data.
- Not verified: what the trial answers; live settings of the repos (read by the author the same day).

**Review 5** — analysis @ `2a806fd`, spec @ `4e3dbe5`, plan @ `f790312`, delta · 2026-12-24
- Reviewers: doc-reviewer (delta)
- Tests: not applicable
- Findings: 0 blocker, 3 should-fix, 2 nit → fixed: opening is tested even when the push fails; criterion 8 has the two
  new rules; a target for `gh pr checks` after an early stop; pull request 5 named; the order on pull request 2. Dropped
  in validation: none.
- Builder questions: 1 → answered in the text.
- Verified true: round 4's findings resolved, apart from the one completed here; the new claims about settings and `gh`.
- Not verified: as in review 4.

**Review 6** — analysis @ `ab82e84`, spec @ `461bd9c`, plan @ `10c7001`, delta · 2026-12-24
- Reviewers: doc-reviewer (delta)
- Tests: not applicable
- Findings: none. The round is clean. This record is the only change after it.
- Builder questions: none.
- Verified true: round 5's findings resolved; the order of the checks in the plan; no private data.
- Not verified: what the trial answers. Noted by the reviewer: if a merge in T10 on pull request 2 goes through against
  expectation, T3 and T7 need another pull request; that result goes back to the owner anyway.

## Verdict

**Needs clarification:** the direction is agreed. Open are decisions 1a and 1b, which the change to an App brought up,
and the spec for the trial, which still has to confirm the open facts before anything else is built.

## Q→A log

- **2026-12-23, all six decisions:** "as recommended"
  ([answer](https://github.com/mnemcik/consigliere/issues/456#issuecomment-8011360760)).
- **2026-12-23, decision 1:** "can we somehow do this with some service accounts rather than having to create separate
  human like accounts?", then "as recommended" to an App without write access to code whose branches live in forks of an
  organisation, with an App with write access as the fallback
  ([answer](https://github.com/mnemcik/consigliere/issues/456#issuecomment-8012687686)).

[protected]: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches
[terms]: https://docs.github.com/en/site-policy/github-terms/github-terms-of-service
[app-perms]: https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps
[levels]: https://docs.github.com/en/account-and-profile/reference/permission-levels-for-a-personal-account-repository
[app-inst]: https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/authenticating-as-a-github-app-installation
[app-user]: https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/authenticating-with-a-github-app-on-behalf-of-a-user
[pat]: https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens
[iat]: https://docs.github.com/en/rest/authentication/endpoints-available-for-github-app-installation-access-tokens
[rulesets]: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository
[events]: https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#workflows-in-forked-repositories
[runs]: https://docs.github.com/en/actions/how-tos/manage-workflow-runs/approve-runs-from-forks
[reviews]: https://docs.github.com/en/rest/pulls/reviews#dismiss-a-review-for-a-pull-request
[app-choose]: https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app
[app-token]: https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app
[app-vis]: https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/making-a-github-app-public-or-private
[forks]: https://docs.github.com/en/pull-requests/reference/forks
[pulls]: https://docs.github.com/en/rest/pulls/pulls#create-a-pull-request
[cpr]: https://github.com/peter-evans/create-pull-request/blob/main/docs/concepts-guidelines.md#pushing-to-a-fork-with-fine-grained-permissions
[agit]: https://forgejo.org/docs/latest/user/agit-support/
[cr-seat]: https://docs.coderabbit.ai/management/seat-assignment
[deploy]: https://docs.github.com/en/authentication/connecting-to-github-with-ssh/managing-deploy-keys#deploy-keys
[cc-trouble]: https://code.claude.com/docs/en/sandbox-troubleshooting
[cc-sandbox]: https://code.claude.com/docs/en/sandbox-setup#protect-credentials
