# Spec — one rule for share repo URLs, used by the check and the redaction (#412)

Implements the recommendation of [analysis.md](analysis.md). Each scenario is one behaviour and maps to at least one
test. Written against `main` at `7e989a5`. Plan: none (size S).

Amendments A1 and A2 (proposed; found by the author's own review of `bc5d903`): A1 refuses a URL value with an empty
authority (V1, P1); A2 makes the Authority term match R1 (whitespace that ends an authority is ASCII whitespace) and
keeps the refusal of any Unicode whitespace in V1.

## Terms

- **Scheme:** a string matching `[A-Za-z][A-Za-z0-9+.-]*`.
- **Authority:** the text after a `://` up to the first `/`, `?`, `#` or ASCII whitespace character (tab, line
  feed, form feed, carriage return, space: the set the redaction uses today, R1), or to the end (A2). Its
  **userinfo** is the part before its last `@`, when it has one.
- **URL value:** a share `repo` that contains `://`.

The scheme and authority are defined once, in one function or pattern set; the check (V) and the redaction (R) are
built from that definition and state no other (U1).

## One definition (U)

- **U1** The check in `ShareConfig.Validate` and `share.RedactURL` take the scheme and the authority's end from the
  same definition. Neither keeps its own character set or end condition.

## The check (V)

- **V1** `ShareConfig.Validate` refuses an audience whose `repo` is a URL value and:
  - the text before its first `://` is not a whole scheme (empty; not starting with a letter; holding a character
    outside the scheme set, including whitespace and invisible characters such as U+200B), or
  - the text from that `://` to the next `/`, or to the end when there is none, holds whitespace (any Unicode
    whitespace, `unicode.IsSpace`, A2), `?` or `#`, or
  - that text is empty and the scheme is not `file` (compared case-insensitively) (A1): `https:///user:tok@host/r`,
    which git and curl read as userinfo before the host, and `https://`.

  Error: `share: audience %q: a repo URL needs a scheme (a letter, then letters, digits, '+', '.' or '-') directly
  before "://", a host after it (only file:// may have none), and no whitespace, '?' or '#' before its path`.
- **V2** A `repo` holding a control character anywhere is refused as today (#406 S1), with today's message.
- **V3** Accepted as today: local paths and `file://` URLs with spaces (`/Users/me/My Drive/share.git`,
  `C:\Users\Jane Doe\share`, `file:///Volumes/My Drive/s.git`), scp-like values (`git@github.com:org/r.git`,
  `github-work:Org/Repo`), `https://user:token@example.com/r.git`, a password containing `@`
  (`https://user:p@ss@host/x`), `ssh://git@host:22/r.git`, and a query or fragment after the path
  (`https://host/r.git?x=1`).

## The redaction (R)

- **R1** `RedactURL` hides the userinfo of every authority it finds in a text, as today: `scheme://user:secret@host`
  becomes `scheme://***@host`, a password with `@` is hidden whole, and text without a URL is unchanged. Its existing
  tests pass unchanged.
- **R2** `gitErrText` and every caller of `RedactURL` behave as today.

## The property (P)

- **P1** For each value of one table, covering at least every form in the analysis's probe table, the V1 refusals
  (the empty-authority form of A1 included) and the V3 acceptances: either `Validate` refuses it, or `RedactURL` of
  it contains no character sequence of its userinfo (the secret part used in the table). The test fails if a future
  change lets a value through that the redaction misses.

## Documentation (D)

- **D1** `docs/share.md`'s paragraph on redaction and refused repos says which repo values are refused (a URL whose
  scheme isn't well-formed, with no host other than in a `file://` URL (A1), or with whitespace, `?` or `#` before its
  path) in place of today's whitespace-only wording.

## Not changed

- Which values the redaction hides in free text (R1), and the `***` form.
- Validation of anything else in the share block; `NormalizeRepo`.
- No template, note or workspace file changes.
