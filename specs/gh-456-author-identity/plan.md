# Plan — step 2: author sessions get their own identity (#456)

[spec.md](spec.md) says what each part does. Size: **L** (new behaviour in every role, two repos' documentation). #456
stays open for steps 3 and 4.

| # | Step | Who | Done when |
|---|---|---|---|
| 1 | **Check the approval first** (AC1, Q4): open the test repository and its fork again, one pull request by the author App, the owner's account approves and merges it, archive both. The owner approves the password manager's prompt for the two keys | first author session, on today's identity | the result is on #456. If GitHub doesn't count the approval: stop, back to the owner |
| 2 | claude-marketplace, pull request A: the settings, `pr-identity`, the launcher (spec A) | same session | merged; nothing changes, because the settings are empty |
| 3 | claude-marketplace, pull request B: the rules and the other scripts (B, C), the README (D3) | same session | merged; still off |
| 4 | Make the forks (D1, Q2), then post the owner's checklist (E) | same session | the forks exist; the checklist is on #456 |
| 5 | The checklist | owner | `pr-identity check` passes |
| 6 | **First real item:** consigliere, pull request C: CONTRIBUTING and this folder, moved to the fork | second author session, on the new identity | merged; AC2, AC5, AC10 and AC12 shown on it |
| 7 | cg-extensions, pull request D: its README. The author ends on purpose after its first push, and another goes on (AC11) | third and fourth author session | merged |
| 8 | The result on #456: one line per criterion with its evidence. From here every new author uses the Apps | fourth author session | posted |

- **Why two pull requests in claude-marketplace.** A is the part that handles keys and gets the security review by
  itself. B changes what the roles do.
- **While steps 6 and 7 run,** the orchestrator starts no other author, so that a problem touches one item only.
- **Sessions running at step 5** finish on the old identity (C7).
- **If step 6 or 7 fails,** the owner empties the seven settings, and the next author starts as today. A branch in a
  fork can be fetched from there by anyone.
- **Undo, at any time:** empty the settings. To cut the Apps off at once, suspend or uninstall them in the browser.
- **Pull requests C and D** say `Refs #456`, never a closing word, and start with `docs:`.
- **Tests:** the plugin's own test scripts, run in a container and on macOS, with a fake GitHub. New ones for
  `pr-identity` and `pr-fork-runs`; more cases for `pr-session`, `pr-head-ready`, `pr-owner-post` and the skills' text.
  What only a real GitHub can show is in steps 1, 6 and 7.
- **Riskiest part:** the helper that renews tokens (A3). Tested with a token lifetime of seconds, a killed window, a
  session that crashes, a refused or cut-off renewal and a simulated sleep, each time with another sign-in in reach that
  must not be used.
