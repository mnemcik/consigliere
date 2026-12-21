# Analysis — one rule for share repo URLs, used by the check and the redaction (#412)

Issue: https://github.com/mnemcik/consigliere/issues/412 (Bug, Medium, S; triage agreed in
https://github.com/mnemcik/consigliere/issues/412#issuecomment-7693859310). Split out of #406.

Written against `main` at `7e989a5` (v2.5.13). Code references are to that commit.

## Problem (validated)

A share audience's `repo` is checked by `ShareConfig.Validate` (`internal/workspace/share.go:115`), through
`safeRepoText` (`share.go:200`). Separately, `share.RedactURL` (`internal/share/manifest.go:92`) hides credentials
in repo URLs before cg prints them: in `cg share status` and `cg share publish` lines (`cmd/share.go:442`,
`cmd/share_publish.go:164`) and in the errors of reading, cloning and pushing a share repo, including git's own
error text (`gitErrText`, `manifest.go:101`).

The two recognise a URL differently:

| | `safeRepoText` (check) | `userinfoRe` (redaction) |
|---|---|---|
| Scheme | whatever comes before the first `://`, any characters except whitespace | `[A-Za-z][A-Za-z0-9+.-]*` directly before `://`, matched anywhere in the text |
| Where the userinfo can be | from `://` to the next `/` | from `://` to the last `@` before a `/`, `?`, `#` or whitespace |

So a value the check accepts can hold credentials the redaction doesn't find. Probed on `7e989a5` (accepted by
`Validate`, then passed through `userinfoRe`):

| `repo` | Accepted | Printed as |
|---|---|---|
| `://user:tok@host/r` | yes | unchanged |
| `1://user:tok@host/r` | yes | unchanged |
| `é://user:tok@host/r` | yes | unchanged |
| `http\u200b://user:tok@host/r` (a zero-width space, not whitespace for `unicode.IsSpace`) | yes | unchanged |
| `https://host?user:tok@x/r` | yes | unchanged |
| `https://host#user:tok@x/r` | yes | unchanged |
| `https://user?x:tok@host/r` | yes | unchanged |
| `1http://user:tok@host/r` | yes | `1http://***@host/r` (the redaction matches inside the scheme) |

These are the forms the owner listed for this item
(https://github.com/mnemcik/consigliere/issues/412#issuecomment-7693220274): a scheme that isn't well-formed
(empty, not starting with a letter, other characters around `://`), and `?` or `#` before the credentials.
Whitespace in the scheme or before the path is already refused (#406 S1).

Each of these values reaches cg's output in clear: in the status and publish lines, and in cg's errors, which name
the repo. None of them is a repo git can use. Tried with git 2.54: `://user:tok@host/r` fails with `protocol '' is
not supported`; `1://user:tok@host/r` makes git look for a remote helper `git-remote-1`; for
`https://host?user:tok@x/r` git connects to host `host` (it and curl end the authority at `?`), while its own error
shows the URL as `https://x/r/`, so git itself doesn't read these forms one way.

The cause is structural: the check states its own idea of where a URL's userinfo is, and the redaction another.
Each new form found needs another special case in the check (#406 S1 was the first), as the issue's Impact says.

## Recommendation

One definition of a URL's scheme and authority, in one place, from which both the check and the redaction are
built:

- **Scheme:** `[A-Za-z][A-Za-z0-9+.-]*` (RFC 3986 section 3.1).
- **Authority:** from `://` to the first `/`, `?`, `#` or whitespace (RFC 3986 section 3.2; where git and curl
  end the host they connect to); its userinfo is everything before its last `@`.

The **redaction** keeps its behaviour (it already implements this definition), now built from the shared one.

The **check** refuses any `repo` holding `://` that this definition doesn't read the way the redaction does:

1. the text before the first `://` must be a whole well-formed scheme (nothing before it, nothing else in it);
2. the part after that `://` up to the next `/` (or the end) must be an authority as defined: no whitespace, `?`
   or `#` in it.

Together: every `scheme://` value the check accepts has its whole userinfo where the redaction looks for it. Control
characters stay refused anywhere (#406 S1). Local paths, `file://` URLs with spaces and scp-like values
(`git@host:org/r.git`) are unaffected.

Where the definition lives is an implementation call: a small URL helper in `internal/gitx` (a leaf package both
`internal/workspace` and `internal/share` can import), with `share.RedactURL` kept as its caller-facing name.

A test asserts the property directly: for each value in a table of URL forms (the forms above, the accepted forms
of today's tests, and well-formed URLs with userinfo), either `Validate` refuses it or the redacted value holds no
part of its userinfo.

### Alternatives considered

- **Widen the redaction instead:** hide anything from any `://` to the last `@` before the next `/`, whatever the
  scheme. Keeps every value accepted, but the check and the redaction still describe a URL separately (the issue's
  root cause), the wider pattern also rewrites ordinary text in git's errors, and the values it would keep are not
  URLs git can use anyway. Not recommended.
- **Both refuse and widen:** the extra redaction would cover nothing the check lets through. Not needed.
- **Refuse any `?` or `#` in a URL:** too broad; a query or fragment after the path holds no userinfo for anyone.

## Impact on workspaces

Only `cg share` commands run `ShareConfig.Validate` (`cmd/share.go:147`). A share block whose `repo` has one of the
forms above now fails those commands with an error naming the audience, instead of printing its credentials. No such
value is a repo git can use (see the problem above). A value with `://` after something that isn't a scheme and no
credentials (`/srv/a://b`) is refused as well; git refuses it too (`protocol '/srv/a' is not supported`), so no
working share block changes. No template, note or workspace file changes.

## Acceptance criteria

See [spec.md](spec.md): U1 (one definition), V1–V3 (the check), R1–R2 (the redaction), P1 (the property test), D1
(docs).

## Size

S, as triaged: one shared definition, the check and the redaction built on it, a table-driven test, one paragraph of
`docs/share.md`. No plan needed.

## Open decisions for the owner

1. Agree refusing these values (recommended) rather than widening the redaction.
