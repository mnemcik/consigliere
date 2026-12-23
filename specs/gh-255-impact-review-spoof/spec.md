# Spec — a GitHub App is the only source of `impact-review` (#255, App part)

Implements decisions 1, 3, 5 and 7–9 of [analysis.md](analysis.md#open-decisions), as decided on the issue. The
interim change (decision 6) is done and has its own [spec-interim.md](spec-interim.md). The owner agreed that this
spec comes before the App exists ([issue
comment](https://github.com/mnemcik/consigliere/issues/255#issuecomment-7970109139)). Size M (decision 10);
[plan.md](plan.md) has the order of work and the pull requests.

Written against consigliere `f8ff9b1`, cg-extensions `32d42e2`, cg-extensions-registry `6a05028` and claude-marketplace
`ae2c327` (`pr-workflow` 0.20.0). Line numbers are at those commits; settings were read with `gh api` on 2026-12-23.

**In short.** Today anything that can post a status or run a job named `impact-review` can turn the gate green. After
this change only one GitHub App can. The App can do nothing but post commit statuses, and its key is not on GitHub.
The maintainer side posts through it with one new command, `pr-gate`.

## Terms

- **The three repos:** consigliere, cg-extensions, cg-extensions-registry. **The gate:** their required check
  `impact-review`.
- **The App:** the new GitHub App. **The intake:** the maintainer-side session (`pr-workflow:pr-intake`).
- **To pin:** to set the App's ID as the gate's `app_id` in branch protection. GitHub then accepts the check only from
  that App ("If the status is set by any other person or integration, merging won't be allowed", [about protected
  branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches)).

## A. The App (the owner creates it, once)

Registered at `https://github.com/settings/apps/new`, under the account that owns the repos:

| Field | Value |
|---|---|
| Name | `cg-impact-review` (Q1; at most 34 characters, unique on GitHub) |
| Homepage URL | `https://github.com/mnemcik/consigliere` |
| Callback URL, user authorization, device flow, setup URL | empty / off |
| Webhook → Active | off |
| Repository permissions | **Commit statuses: Read and write**, nothing else (if GitHub adds Metadata: Read-only by itself, that stays) |
| Organization and account permissions | none |
| Where can this app be installed | Only on this account |

Then, on the App's page:

1. Note the **App ID** (a number, for the pin) and the **Client ID** (for the plugin setting). Neither is a secret.
2. **Private keys → Generate a private key.** The browser downloads a `.pem` file.
3. Put the key where Q2 says, then delete the download.
4. **Install App → Only select repositories:** the three repos, plus claude-marketplace (Q3).

The App gets no workload federation policy, and its key never goes into an Actions secret, an environment or a
repository: anything a workflow can reach would reopen path 1. `consigliere-release-bot` can't be reused, because its
key is an Actions secret.

## B. `pr-gate` (`pr-workflow` plugin, claude-marketplace)

**B1. Settings.** Two new plugin options, both strings, empty by default:

- `gate_app_client_id`: the App's client ID.
- `gate_app_key_file`: absolute path of the App's private key on the machine the intake runs on.

A profile file may hold both or neither (optional keys, like `end_check`). `pr-session` always passes both, empty when
the profile lacks them, so a profiled run never picks up the App of the user settings. Two empty strings count as
neither. It refuses one without the other, control characters, a `'`, and a key path that isn't absolute. They are the
user's settings, never changed by an agent, like the others.

**B2. Commands.** A Bash script in the plugin's `bin/`, like its siblings (Bash 3.2, `jq`, `openssl`, `curl`, `gh`):

```text
pr-gate post  OWNER/REPO NUMBER --head SHA --context NAME [--client-id ID --key-file PATH]
pr-gate check OWNER/REPO NUMBER --context NAME [--client-id ID --key-file PATH]
pr-gate app   --client-id ID --key-file PATH
```

An empty value for both options counts as not given, so the skill can always pass its settings.

- **`post`** sets `NAME` to `success` on the PR's head, with the description `Impact reviewed`. `--head` is the full
  40-character SHA the caller reviewed.
  - With the App: it signs a JWT (RS256, issuer the client ID, issued 60 seconds in the past, valid for at
    most 10 minutes), finds the repo's installation, mints a token limited to that one repo and to `statuses: write`,
    posts, and revokes the token. The revocation is tried on every way out once a token exists; if it fails, that is
    a warning and changes no exit code (the token ends by itself after an hour).
  - Without the App options: it posts as the account `gh` is signed in as, which is today's behaviour. Users without
    an App lose nothing.
- **`check`** reads the newest status named `NAME` on the PR's current head. It passes only if the state is `success`
  and, with the App options, the status's creator is the App's bot account (`<slug>[bot]`, the slug from `GET /app`).
  Without them any creator passes except `github-actions[bot]`, as the skill says today.
- **`app`** prints the App's ID, slug, permissions and the repositories it is installed on (read with a
  token for all of them, revoked like `post`'s), for the setup checks.

**B3. It refuses and posts nothing** when:

- the PR isn't open, or its head isn't `--head`;
- only one of the two App options is given, or the App isn't installed on the repo (it never falls back to the
  signed-in account);
- the key file is missing, isn't owned by the user, or can be read or written by group or others;
- any GitHub call before the post fails or answers in an unexpected shape, or GitHub rejects the post (a 4xx answer).

Any other failure of the post, in both modes, leaves open whether the status exists: it exits 3 and says so. The same
holds when the App's post succeeds but the created status's creator isn't the App's bot.

**B4. Secrets.** The key, the JWT and the token never appear in a command's arguments, in the output (errors
included) or in a file `pr-gate` writes. The token is treated as an opaque string: since 2026-10-02 it is about 520
characters long
([changelog](https://github.blog/changelog/2026-10-02-stateless-github-app-installation-tokens-rolled-out/)).

**B5. Exit codes.** 0: posted, or the check passed. 1: wrong usage, a refusal of B3 or a failed call; nothing was
posted. 2 (`check` only): the gate isn't set on the head, or isn't from the App. 3 (`post` only): the outcome of the
post is unclear, so run `check`.

**B6. The `pr-intake` skill.**

- The gate step sets the gate only with `pr-gate post`, passing the head it reviewed and the settings.
- "The gate status is on that head" (ready, and before every merge) means `pr-gate check` exits 0.
- The bot-PR rule's sentences about a status a workflow posted now say: with the App configured only the App's status
  counts; without it a status from `github-actions[bot]` doesn't.
- **One rule for every problem.** The gate is set when `pr-gate check` exits 0, and at no other time. Except right after
  a `post`, a `check` that exits 2 sends the intake to the gate step, as for any head without a gate. When a `post`
  isn't followed by a passing `check`, or a `check` exits 1, whatever the cause, the intake tries once more on its next
  wake. If that doesn't work either, it comments with the reason, sets `needs-owner` and waits. It never posts the
  status another way. A moved head or a closed PR is not a problem: the intake judges the new head as usual, or stops.
- The approval step's "once the gate status is set" means the same `check`. The Settings section names the two new
  options among those an agent never changes.
- When to set the gate, and on what conditions, doesn't change.

**B7. The plugin README** gets the two options (also in its profile and "agents never change" paragraphs), an updated
`gate_status` row, a `pr-gate` section (setup as in A, key rotation as in E, limits as in
F), and `pr-gate post` among the actions auto mode may refuse, with the allow rule the owner can add.

## C. Repository settings (admin; the owner runs these, Q4)

**C1. Pin the gate**, one repo at a time, registry first. `APP_ID` is the App ID from A:

```bash
pin() {  # pin <repo> <app id>
  gh api "repos/mnemcik/$1/branches/main/protection/required_status_checks" |
    jq --argjson app "$2" '{strict, checks: [.checks[] |
      if .context == "impact-review" then .app_id = $app else .app_id //= -1 end]}' |
    gh api -X PATCH "repos/mnemcik/$1/branches/main/protection/required_status_checks" --input - |
    jq -c '.checks'
}
pin cg-extensions-registry "$APP_ID"
```

The command sends the whole list of checks back, because GitHub doesn't say whether a `PATCH` merges it. The printed
list must be the old one with only `impact-review` changed.

**C2. Outside contributors' workflows** (decision 3) need approval in cg-extensions and the registry, as in
consigliere. Not done yet: both still say `first_time_contributors`.

```bash
for r in cg-extensions cg-extensions-registry; do
  gh api -X PUT "repos/mnemcik/$r/actions/permissions/fork-pr-contributor-approval" \
    -f approval_policy=all_external_contributors
done
```

**C3. Nothing else changes.** `enforce_admins` stays off (decision 9). claude-marketplace has no required checks and
gets none.

**Undo**, when the App can't be used: `pin <repo> -1` in each repo accepts any source again. Then empty both settings of
B1 and restart the intake, or it goes on refusing to gate without the App. **Back:** restore the settings, restart, let
the intake gate the open PRs through the App, and pin again.

## D. Documentation

- **consigliere `CONTRIBUTING.md`**
  - 201–206: the maintainer sets the check through a dedicated GitHub App; the `gh api` command goes, because a status
    posted that way no longer counts.
  - 209 ("Any account or app with write access to statuses technically can"): only the App's status counts, branch
    protection accepts no other source, and the key is the maintainer's.
  - 183: a job named like a required check is still rejected. The reason changes: for a check pinned to GitHub Actions
    its result would satisfy the check; for `impact-review` it can't, but it would mislead.
- **cg-extensions `README.md`:** 119 as line 183 above; 127–132 as lines 201–206 above.
- **cg-extensions-registry `README.md`:** 50–53 say the status counts only from the maintainer's App. Lines 65–66 and
  84–85 stay true and stay.
- **This folder** is committed with the consigliere change.

## E. Running it

- **Rotate the key:** generate a second key on the App's page, replace both copies (Q2), run `pr-gate app`, delete the
  old key on GitHub. Nothing is blocked meanwhile, because both keys work.
- **Key leaked:** its holder can set any commit status in the installed repos, the gate included, but can't merge. The
  owner pauses merges and replaces the key as above, at once. Tokens already minted may work for up to an hour, so an
  hour later the intake reviews and gates every open PR again, whatever its status says: a forged status looks like a
  real one. A PR that fails that review needs a new head before it can merge, since a `success` can't be taken back with
  `pr-gate`. PRs merged since the leak are checked too.
- **The App can't post** (key lost, GitHub trouble): PRs wait. If it lasts, the owner undoes the pin (C).

## F. What this doesn't close

- **Sessions under the owner's account.** They can still merge past the gate as admin, change branch protection, or
  read the key file (decisions 8 and 9). That belongs to the agent-identity question. Decision 4 made it its own
  issue, to be filed when this lands ([plan.md](plan.md), step 7).
- **Whether the review was any good.** The gate proves who set it, not what was checked.

## Acceptance criteria

- **AC1.** `pr-gate app` shows exactly one granted permission besides Metadata, `statuses: write`, and the
  repositories of A.
- **AC2.** In each of the three repos the gate's `app_id` is the App's ID, and every other field of the required
  checks is as before.
- **AC3.** On the throwaway PR of the plan's step 4, in the registry and after the pin, each of these leaves the PR
  blocked: (a) a `success` status posted by the owner's account; (b) a green workflow job named `impact-review`. Then
  (c) `pr-gate post` unblocks it. (In the registry the gate is the only required check, so GitHub's merge state shows
  the gate alone.)
- **AC4.** `pr-gate`'s tests cover every refusal of B3, both posting modes, each exit code, a head that moved,
  the revocation on every way out, a failure after the post, and B4
  (with stubbed `curl` and `gh` that record their arguments, and output searched for the key, the JWT and the token).
- **AC5.** `pr-intake` names no other way to set or read the gate, and a plugin without the App settings behaves as
  before.
- **AC6.** `pr-session` accepts a profile with both options, neither, or both empty, and refuses one alone and each
  bad value of B1. A profile without them starts a session with both empty, even when the user settings have them.
- **AC7.** Both fork-approval policies read `all_external_contributors`.
- **AC8.** No sentence in the three repos' docs says an account can set the gate, or shows the old command.
- **AC9.** Every PR open at the pin gets its gate from the App before it merges.
- **AC10.** No key, App ID, path of the owner's machine or other private detail is in a public repo, issue or PR.

## Related issues

Searched on 2026-12-23: the titles of all open issues and of those closed in the last 90 days in the three repos and
claude-marketplace, a text search over all their issues, and the links between them. No other tracker was searched.

| Issue | In common | What happens to it |
|---|---|---|
| mnemcik/cg-extensions#45 (the workflow as an extension) | takes over the plugin's gate step | own item; it carries over `pr-gate` and its two settings |
| mnemcik/cg-extensions#46 (condition-checked approve) | its condition 5 reads the gate | own item; "the gate is set" there means what `pr-gate check` passes |
| mnemcik/cg-extensions#49 (Forgejo) | the same gate on another forge | own item; a GitHub App doesn't exist there, so it needs its own trusted source |
| mnemcik/cg-extensions#44 (parent) | lists #255 | stays the index |
| #295 (merge queue) | the gate would be needed on the queue's commits | own item; only the App could post it there, and no workflow may hold its key |
| mnemcik/claude-marketplace#6 (one session in both roles) | who may set the gate | own item; the App doesn't stop a session that reads the key |
| #297 and mnemcik/claude-marketplace#101 (auto mode refuses delegated actions) | `pr-gate` can be refused the same way | own items; B6 and B7 say what happens until then |
| mnemcik/claude-marketplace#83 (an author lacks a second repo's checkout) | this delivery spans four repos | own item; the plan names the checkouts at the start |

## Questions for the owner

- **Q1. The App's name.** *Proposed: `cg-impact-review`. It shows as the author of every gate status. If the name is
  taken, any free one; nothing depends on it.*
- **Q2. Where the key lives.** Decision 8 wants it readable without a prompt, and a password manager's command line can
  ask for approval. *Proposed: the master copy in the password manager, and a working copy in a file only your user
  can read (mode 600), outside every repository, on the machine the intake runs on. The accepted risk is that of
  decision 8: any session on that machine can read it. The alternative is the password manager alone, where gating
  stops whenever nobody is there to approve.*
- **Q3. claude-marketplace.** Decision 5 covers the three repos. The intake uses the same gate name in
  claude-marketplace, where it isn't required, and with the App configured `pr-gate` needs the App installed there
  too. *Proposed: install the App on it as well, change none of its settings. Otherwise the intake needs a different
  rule for that repo.*
- **Q4. Who runs the settings commands (C).** *Proposed: you, in your own terminal. The author tells you when
  each is due and checks the result. An agent session changing the protection it is held by is what the gate is meant to
  prevent.*
