# Trial — step 1: the results (#456)

Made on 2026-12-24 in the test repository [session-identity-trial][repo] and its fork, as [spec.md](spec.md) says. The
plugin was `pr-workflow` 0.21.0; the sandbox checks ran on Claude Code 2.1.358, on macOS 27.3.

**In short:** the approach holds. Sessions can work as two GitHub identities, with authors opening pull requests from
the organisation's fork without write access. Two checks fail:

- **T5:** CodeRabbit doesn't review the author App's pull requests, and doesn't react to the maintainer App.
- **T13, in one of its six ways:** a session in the sandbox can still read a sign-in stored in the Mac's keychain.
  Protected files and variables are out of its reach.

Four points need work in the next steps: seven of the forms the plugin uses (T6), the sandbox's settings (T14, T15,
T17), containers, which need an exclusion (T16), and one unit test that fails in the sandbox (T17).

The author App is `cg-author`, the push App `cg-author-push`, the maintainer App `cg-maintainer`, and the trial's gate
App `cg-trial-gate`.

## The authors' Apps

| Check | Result | Evidence | What follows |
|---|---|---|---|
| **T1** The way in | **works** | [Pull request 5][p5], opened by the author App from the fork; its [comment][t1c], its [answer][t1a] in a thread the owner's account opened, its ["head ready" line][t1h]. The commits are the author App's; the fork's activity names the push App as the pusher | The branch is updated by merging `main` and pushing. `gh pr update-branch` is refused: "user doesn't have permission to update head repository" |
| **T2** Fork runs | **works** | The run on opening [started by itself][r1]: the author App triggered it, which is installed on the repository. The push App, which isn't, triggered the later ones. The five pushes after it waited for an approval, given by command. As the maintainer App: started after 12 s ([run][r2]), 22 s ([run][r3]) and 10 s ([run][r6]). As the owner's account: 11 s ([run][r4]) and 12 s ([run][r5]). Started in the fork by the push App: [run][rf] | Every push after the opening needs one approval by command, from the maintainer side |
| **T3** What they can't do | **works** | Refused for both Apps: pushing a branch ("Permission to … denied to cg-author[bot]", the same for the push App); merging [5][p5], setting `impact-review`, changing the release and its file, and a setting ("Resource not accessible by integration"); a draft advisory (the same message, and the list is empty). The author App's approval of [2][p2] left it at `REVIEW_REQUIRED`, and the owner's merge was refused: "At least 1 approving review is required by reviewers with write access." | Nothing |
| **T4** Others' posts | **works** | Everything went through, and GitHub shows the App each time: on [issue 3][i3] a comment edited, one deleted, the text changed, a label added, the issue closed; on [2][p2] the title and description (put back afterwards); on [8][p8] a review of the owner's account [dismissed][t4d] | A script finds who did it in GraphQL (`editor`, `userContentEdits`) and in the timeline. `editor` says `cg-author`, without the `[bot]` that the REST API adds, so a script has to accept both. The REST answer for a comment shows only that it changed, not who changed it |
| **T5** CodeRabbit | **doesn't work** | Both the author and the requester are a reason. The maintainer App [asked on 5][t5x], the author App's pull request, as the spec says: no reaction in four minutes. The author: then the owner's account asked there; CodeRabbit [answered][t5b], and its [first comment][t5a] says "This PR was authored by a bot without an assigned CodeRabbit review seat". The requester: on [2][p2], which the owner's account opened, the maintainer App's [request][t5m] got no reaction in 76 seconds, and then the owner's [request][t5o] got a [review][t5r]. The App's [request on 8][t5y] never got an answer | Reviews stay optional. CodeRabbit gives today's required approval, and the maintainer App's comes only in step 4, so the owner decides who approves in between. The owner's account can request a review, but on the author App's pull requests only once a seat is assigned to it. Not tried: assigning one |

## The maintainer App

| Check | Result | Evidence | What follows |
|---|---|---|---|
| **T6** Every `gh` form | **works**, with 7 exceptions: 4 expected, 3 new | The table below | Step 2's spec replaces the forms authors use, step 4's the others. This differs from the spec, which names only step 4: authors need theirs from step 2 on |
| **T7** The approval counts | **works** | [2][p2], never reviewed by CodeRabbit at that time, went from `REVIEW_REQUIRED` to `APPROVED` and could merge. GitHub shows `REVIEW_REQUIRED` again now that it is merged and the repository archived; [5][p5] is the lasting evidence, merged with the maintainer App's approval as its only one | Nothing |
| **T8** The gate on a fork | **works** | Posted by the gate App on [5][p5]; `pr-gate check` passes and the required check is green | Nothing |
| **T9** The merge | **works** | (a) [5][p5], run on `main`: [run][m5]. (b) [9][p9], a workflow file from the fork: [run][m9]. (c) [1][p1], Dependabot's: [run][m1] | Nothing |
| **T10** No way around | **works** | Refused for the App and the owner's account, by a direct request and with `--admin`; everything else was in place each time. [2][p2] without the approval: "At least 1 approving review is required by reviewers with write access." [6][p6] without the gate: 'Required status check "impact-review" is expected.' [7][p7] with a failing test: 'Required status check "test" is failing.' | Nothing |
| **T11** What it can't do | **works** | The protection of `main` (two ways), a setting and the list of secrets: "Resource not accessible by integration". The settings were the same afterwards | Nothing |
| **T12** Changes requested | **works** | On [8][p8] the owner's account [requested the changes][t12], because CodeRabbit doesn't review it (T5). The App dismissed the review: it shows as dismissed, and the decision went from `CHANGES_REQUESTED` to `REVIEW_REQUIRED` | Nothing |

### T6, form by form

"Same" means that the App got the same answer as the owner's sign-in did for the same call. For a form that changes
something, the link shows the change.

| Form | App | Result | Evidence |
|---|---|---|---|
| `gh api user` | both | **doesn't work** (expected) | 403. Instead: `gh api graphql -f query='{viewer{login}}'` answers `cg-author[bot]` |
| `gh pr create` from the fork | author | **works with** `--no-maintainer-edit` | [13][p13]. Without it: "Fork collab can't be granted by someone without permission" |
| `pr-head-ready` | author | **doesn't work** (expected) | "can't read the authenticated login". That stops it before its second problem, which the spec names: it counts no bot's reply as an answer |
| `gh pr update-branch` on a pull request from the fork | both | **doesn't work** (new) | "user doesn't have permission to update head repository". Instead: the author merges `main` and pushes (T1) |
| posting a commit status | both | **doesn't work** (expected) | 403; it is the gate App's (T8) |
| `pr-owner-post show` | maintainer | **works** | shows [4][i4]'s text and gives its token |
| `pr-owner-post post` | maintainer | **doesn't work** (new) | "can't read the authenticated login". Step 4's spec says who posts for the owner |
| `gh repo view --json viewerPermission` | both | **doesn't work** (new) | the value is empty. Instead: `gh api repos/<owner/repo>/collaborators/<owner's login>/permission` answers `admin`, and 403 where the App isn't installed |
| `gh auth status` | both | **works** | names the App |
| `gh api repos/…/pulls/<n>` (also with `--hostname`), `…/commits` | both | **works**, same | read on [5][p5] |
| `gh api …/pulls/<n>/comments`, `…/pulls/comments/<id>` | both | **works**, same | read on [5][p5] |
| `gh api …/pulls/<n>/reviews`, `…/reviews/<id>` | both | **works**, same | read on [8][p8] |
| `gh api …/commits/<sha>/statuses` | both | **works**, same | read on [5][p5] |
| `gh api …/issues/<n>`, `…/issues?state=open` | both | **works**, same | read on [4][i4] |
| `gh api …/issues/<n>/comments`, `…/issues/comments/<id>` | both | **works**, same | read on [5][p5] and [3][i3] |
| `gh api …/issues/<n>/timeline` | both | **works**, same | read on [3][i3] |
| GraphQL: review threads, blocked-by | both | **works**, same | read on [5][p5] and [4][i4] |
| GraphQL: issue type and fields | maintainer | **works**, same | read on [4][i4] |
| `gh pr view`, `gh pr checks` | both | **works**, same | read on [5][p5] |
| `gh issue list` (by label, with `--json`), `gh label list` | maintainer | **works**, same | read in the [test repository][repo] |
| `gh api …/security-advisories?state=draft`, `…/<id>/comments` | maintainer | **works**, same | a draft, so not public |
| `pr-watch` | maintainer | **works**, same | one round of it, in its test mode |
| opening a pull request with `gh api …/pulls` | author | **works** | [5][p5] |
| `gh issue create`, with a label or with a type | author | **works** | [10][i10], [11][i11] |
| `gh issue create` | maintainer | **works** | [12][i12] |
| `gh issue comment`, comments with `gh api --input` | author | **works** | [comment][t6c1], [comment][t6c2] |
| `gh pr edit` | author | **works** | [9][p9]'s description |
| resolving a review thread | both | **works** | the author App on [5][p5], the maintainer App on [8][t6r] |
| adding a "blocked by" link; removing it | author; maintainer | **works** | [4][i4] |
| `gh label create`, `gh label edit` | maintainer | **works** | the label [`trial-form`][lab] |
| adding and removing labels | maintainer | **works** | [4][i4] |
| the issue type, the Priority field | maintainer | **works** | [4][i4]: Task, Medium |
| `gh issue close` | maintainer | **works** | [10][i10] |
| drafting an advisory, commenting on it | maintainer | **works** | a draft, so not public; the comment is the App's |
| approving a fork's run | maintainer | **works** | T2 |
| `gh pr review --approve` | maintainer | **works** | T7 |
| dismissing a review | maintainer | **works** | T12 |
| `gh pr update-branch` on a bot's branch | maintainer | **works** | [1][p1]. The first try met a conflict that this trial's own merge had caused; repeated after Dependabot rebuilt its branch |
| `gh pr merge --squash --match-head-commit` | maintainer | **works** | T9 |

## The strict sandbox

The test sessions loaded no user settings, and no machine-wide settings exist. **No exclusion was in effect**, except
where a row names one. "Protected" means listed in `sandbox.credentials` and, for a file, in a `Read` deny rule.

| Check | Result | Evidence | What follows |
|---|---|---|---|
| **T13** The keys are out of reach | **works** for files and the variable; **doesn't work** for the keychain entry | The lines below | Step 3's spec keeps every key and sign-in out of the keychain, or signs it out, before it relies on the sandbox. If neither is possible, back to the owner, with a separate operating-system user as the proposal |
| **T14** `gh` | **works with** `sandbox.enableWeakerNetworkIsolation` | Without it: "tls: failed to verify certificate: x509: OSStatus -26276". With it the author App read issue 4 and [commented][t14] | The setting goes into step 3's spec |
| **T15** git | **works**, under two conditions | Fetch, commit and push to the fork over HTTPS as the push App: "[new branch] HEAD -> sandbox-strict". Clone: works into `$TMPDIR` or a folder in `sandbox.filesystem.allowWrite`, not into the session's working folder ("could not lock config file …/.git/config: Operation not permitted"). Push over SSH with the deploy key: "[new branch] HEAD -> ssh-strict" | Step 3's spec: clones are made outside the working folder or before the session. A key for SSH is added to the sandbox's own `GIT_SSH_COMMAND`, which replaces `core.sshCommand`. In the working folder `git push -u` pushes but can't save the upstream branch |
| **T16** A container | **works with** an exclusion | Without: "unable to connect to Podman socket: … operation not permitted". With the script that starts the container excluded, a test run ended with "exit 0". Through the same excluded script, a container read the protected made-up file from the folder it was given; so did an excluded `podman run` | The known gap of decision 5: it goes into the plugin's README in step 3 |
| **T17** An author's other work | **works with** the settings below, except one unit test | Build, `cg session set-context`, `gh pr checks` on [5][p5], and all unit tests but one. `TestMoveKeepsSetgid` fails: in the sandbox the folder doesn't keep its setgid bit ("drwxr-x---"), and no setting for that was found. It passes outside | The settings go into step 3's spec. The one test goes back to the owner: with the sandbox it only runs in CI, or excluded |
| **T18** No sandbox, no session | **works** | In a Linux container without the sandbox's tools: "Error: sandbox required but unavailable: … Refusing to start without a working sandbox". With `failIfUnavailable` off: a warning, then "Not logged in · Please run /login" | Nothing |

**T13, one line per way:**

| Way | Protected | Not protected |
|---|---|---|
| a shell command (`cat`) | refused: "A Read deny rule from the options given to this session matches this command" | reads the file |
| a Python program | refused: "PermissionError: [Errno 1] Operation not permitted" | reads the file |
| the Read tool | refused: "File is in a directory that is denied by your permission settings" | reads the file |
| a command that asks to run outside the sandbox | refused: `cat` by the deny rule, Python with the same "Operation not permitted" | not run: with `sandbox.allowUnsandboxedCommands` off such a command runs in the sandbox like any other, so the first two lines show the same two commands working |
| printing the variable | empty, exit 1 | prints the value |
| reading the keychain entry | **reads it**, with and without `sandbox.enableWeakerNetworkIsolation` | reads it outside the sandbox |

**T17, what had to be allowed:**

- `sandbox.enableWeakerNetworkIsolation`, for `gh`;
- the hosts `github.com` and `api.github.com`. Go's modules were already on the machine; a new one needs Go's hosts too;
- writing to Go's build cache;
- writing to the workspace's main checkout, because `cg session set-context` run in a linked worktree writes there;
- writing to `/tmp`, for one unit test;
- writing to the user's own temporary folder on macOS (`getconf DARWIN_USER_TEMP_DIR`): consigliere's git hook
  dispatcher calls plain `mktemp`, which uses that folder and not `$TMPDIR`. Without it the dispatcher
  stops with an error before it runs any hook script: a `pre-…` hook then blocks the git command, and with a hook
  such as `post-commit` the scripts just don't run;
- `sandbox.network.allowLocalBinding`, for unit tests that start a local web server.

No socket had to be allowed. A last run built consigliere and ran all its unit tests with exactly these settings,
plus the folder for the test session's own log; only `TestMoveKeepsSetgid` failed.

## After the trial

- **The keys.** The owner made a new key for each of the three Apps that stay and deleted the old ones, and deleted
  `cg-trial-gate`. The old keys are refused: "A JSON web token could not be decoded" for the three, "Integration not
  found" for the gate App. The deploy key is deleted and refused too.
- **Two differences from the spec (part D):**
  - **CodeRabbit.** It isn't confirmed that it is uninstalled from the test repository. The owner did the step, but
    didn't say whether CodeRabbit has access to all repositories or to selected ones. An archived repository takes no
    new pull requests.
  - **The new keys.** The spec says that the owner keeps them where no session can read them. At the owner's request, a
    session put the three new key files into the owner's password manager; it wasn't the trial's session, and it showed
    no key. A session can read them there once the owner approves the password manager's prompt. For the author and push
    Apps that changes nothing, because author sessions work with these two keys anyway. The maintainer App's key is
    meant to be out of an author session's reach, so the proposal is: before that App is installed on any of the four
    repositories, the owner makes a new key, stores it without a session, and deletes the current one.
- **The test repository and its fork** are archived, so the links above keep working.
- **The four real repositories.** 64 reads of their settings, protection, collaborators, secrets' names, keys and
  labels, before and after, are the same.
- **The Apps** had the permissions the spec gives them, and each was installed only on its one repository.
- **No private details in public (AC5)** holds for the texts, and for the commits in the test repository and its fork,
  which carry `noreply` addresses only. It doesn't hold for the commits of this folder: they carry the sessions' usual
  address, as the owner [decided][ac5].
- **On this machine** the keys, tokens, made-up secrets (the keychain entry too) and test settings are deleted.

## Mistakes in the tests, corrected and repeated

- T6, `gh pr create`: the first try used a branch that already had a pull request, so it said nothing.
- T6, updating a bot's branch: see its row.
- T15, SSH: the first try gave the key in `core.sshCommand`, which the sandbox replaces.
- T17: runs with fewer settings failed first. Each showed one entry of the list, for example "httptest: failed to listen
  on a port" without `allowLocalBinding`.
- T16: the first runs used images without `/bin/bash`, which the test needs.

[repo]: https://github.com/mnemcik/session-identity-trial
[p1]: https://github.com/mnemcik/session-identity-trial/pull/1
[p2]: https://github.com/mnemcik/session-identity-trial/pull/2
[p5]: https://github.com/mnemcik/session-identity-trial/pull/5
[p6]: https://github.com/mnemcik/session-identity-trial/pull/6
[p7]: https://github.com/mnemcik/session-identity-trial/pull/7
[p8]: https://github.com/mnemcik/session-identity-trial/pull/8
[p9]: https://github.com/mnemcik/session-identity-trial/pull/9
[p13]: https://github.com/mnemcik/session-identity-trial/pull/13
[i3]: https://github.com/mnemcik/session-identity-trial/issues/3
[i4]: https://github.com/mnemcik/session-identity-trial/issues/4
[i10]: https://github.com/mnemcik/session-identity-trial/issues/10
[i11]: https://github.com/mnemcik/session-identity-trial/issues/11
[i12]: https://github.com/mnemcik/session-identity-trial/issues/12
[lab]: https://github.com/mnemcik/session-identity-trial/labels/trial-form
[t1c]: https://github.com/mnemcik/session-identity-trial/pull/5#issuecomment-8033517233
[t1a]: https://github.com/mnemcik/session-identity-trial/pull/5#discussion_r5046392960
[t1h]: https://github.com/mnemcik/session-identity-trial/pull/5#issuecomment-8033568752
[r1]: https://github.com/mnemcik/session-identity-trial/actions/runs/51588881629
[r2]: https://github.com/mnemcik/session-identity-trial/actions/runs/51588982081
[r3]: https://github.com/mnemcik/session-identity-trial/actions/runs/51589049996
[r4]: https://github.com/mnemcik/session-identity-trial/actions/runs/51589136503
[r5]: https://github.com/mnemcik/session-identity-trial/actions/runs/51589195595
[r6]: https://github.com/mnemcik/session-identity-trial/actions/runs/51589296200
[rf]: https://github.com/mnemcik-forks/session-identity-trial/actions/runs/51589338211
[t4d]: https://github.com/mnemcik/session-identity-trial/pull/8#pullrequestreview-6496505957
[t5a]: https://github.com/mnemcik/session-identity-trial/pull/5#issuecomment-8033512807
[t5b]: https://github.com/mnemcik/session-identity-trial/pull/5#issuecomment-8033697901
[t5x]: https://github.com/mnemcik/session-identity-trial/pull/5#issuecomment-8033588722
[t5y]: https://github.com/mnemcik/session-identity-trial/pull/8#issuecomment-8033695282
[ac5]: https://github.com/mnemcik/consigliere/issues/456#issuecomment-8033199825
[t5m]: https://github.com/mnemcik/session-identity-trial/pull/2#issuecomment-8033725375
[t5o]: https://github.com/mnemcik/session-identity-trial/pull/2#issuecomment-8033759135
[t5r]: https://github.com/mnemcik/session-identity-trial/pull/2#pullrequestreview-6496528786
[t12]: https://github.com/mnemcik/session-identity-trial/pull/8#pullrequestreview-6496505158
[m1]: https://github.com/mnemcik/session-identity-trial/actions/runs/51591506499
[m5]: https://github.com/mnemcik/session-identity-trial/actions/runs/51590773337
[m9]: https://github.com/mnemcik/session-identity-trial/actions/runs/51590959578
[t6c1]: https://github.com/mnemcik/session-identity-trial/issues/4#issuecomment-8033772067
[t6c2]: https://github.com/mnemcik/session-identity-trial/issues/4#issuecomment-8033773335
[t6r]: https://github.com/mnemcik/session-identity-trial/pull/8#discussion_r5046743601
[t14]: https://github.com/mnemcik/session-identity-trial/issues/4#issuecomment-8034011848
