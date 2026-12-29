# Analysis — an older cg doesn't rewrite a newer workspace

Size **M**, one pull request, no plan. Written against `main` at `7859ad4`. Part of #216 (design §2, "Downgrade guard").

## The problem

`cg sync` compares hashes only. To an older cg, the untouched content of a newer workspace looks like content it may update, so
it writes its own older text over it and records its own version. This happens on a second machine, or with a Homebrew cg that
lags behind.

Tried with cg built from `v2.10.0` in a workspace that cg 2.15.2 had just made:

| Command of the older cg | What it did |
|---|---|
| `cg sync --apply` | wrote back an older section, two notes and the wrap skill; both recorded versions became 2.10.0 |
| `cg init --force` | wrote back the wrap skill, and recorded 2.10.0 with its own hashes. The newer section and notes stay, but now count as edited by the user, so a later update can skip them |

The issue names only `cg sync`. `cg init --force` is the second way to the same damage, and several messages of cg tell the user
to run it. So "an older binary leaves a newer workspace byte-identical" needs both.

## What counts as older

- Two plain versions (`X.Y.Z`) have an order, and it is right.
- Anything else has none that can be trusted. `dev` says nothing. A build from source is named after the last tag, such as
  `v2.15.2-1-g7859ad4`: semver puts that *before* 2.15.2, although it comes after it. So these are asked about, not compared.

The workspace has two records: `frameworkVersion` in the manifest, which describes the content, and `version` in `.cg.json`. They
can disagree (#122). The manifest decides; `.cg.json` counts too when it is the newer one, so that it is never lowered.

## Choices

1. **For an older cg: refuse, with no way around it (proposed).** Updating cg is the fix, and git has the older content for anyone
   who wants it back. A flag for it would sooner or later be used by an agent that wants the command to work.
2. **`cg init --force` refuses as a whole (proposed)**, instead of leaving out the framework's files. Catch: an older cg can't
   restore a cloned workspace's extensions until it is updated. Leaving files out would need a second kind of init, half old and
   half new.
3. **The report of an older cg shows no list (proposed).** The list would call the newer content "safe to update".

## Is it breaking?

No, a `fix`. The refusal for an older cg stops a command that did damage; nobody could want its result. Refusing without a plain
version does stop something that worked: `cg sync --apply` of a cg built from source, in someone's script for example. That is for
people who build cg themselves, one flag solves it, and the message names it. No install route that the README offers for users is
affected in its normal use: `install.sh` and Homebrew install plain versions, and one that lags behind is refused only where it
would do damage. `go install …@latest`, which it also names, installs cg 1.32.1, from before this change, so it never gets the
guard; that is a separate mistake (#600).

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-30 in this repository, cg-extensions, the extension
registry and the plugin marketplace; the text of all their issues for "downgrade", "older cg", "older binary",
"frameworkVersion", "framework version", "init --force", "dev build" and "prerelease"; and every issue that mentions this one.

- #216: the parent. This is the downgrade row of its §2.
- #219: needs this first. It gets one function that says older, same, newer or unknown; it syncs only on "newer". Its line for the
  session start, "This workspace was set up by a newer cg", stays there.
- #224: documents the automatic update. This change documents only its own rule.
- #196: `removed` items stay on disk today. To an older cg, everything a newer one added is `removed`, so without this guard,
  deleting them would delete new content. The refusal comes before any of that. Stays its own item, and should come after this.
- #306: a `cg init` that stopped can't be resumed. The refusal here comes before anything is written, so it adds no such case.
  Stays its own item.
- #122 (closed): only the one value in `.cg.json` is patched, and a mistake there is a warning. Both stay.
- #212 (closed): an extension that needs a newer cg is refused. The same hint on how to update is used here.

An older cg can also drop settings it doesn't know when an extension command saves `.cg.json`. That isn't framework content and
isn't changed here.
