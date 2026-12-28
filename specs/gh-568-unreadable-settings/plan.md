# Plan — the hooks keep working when `.cg.json` can't be read

One pull request, in this order. See [spec.md](spec.md).

1. **One reader** in `internal/workspace`: a folder has a workspace's `.cg.json`, one that can't be read (with the
   error), one of another type, or none. `readSession` in `cmd/external.go` uses it and keeps its answers.
2. **One lookup** (R1): `hookWorkspace` returns the folder and, when its file can't be read, the error. All its callers
   take that result, so none reads the file again to find out (A1, A2, A5, A6). A `CG_WORKSPACE` folder that can't be
   looked at comes last.
3. **The message** (R3): one function makes the text. `internal/pushpolicy` says whether a command may hold a push or a
   landing; `cg push-policy gate` adds the text to the output as `systemMessage`. The gate is told that the file can't be
   read, and then gives no answer in the two places where it gives an allow (R2, A1, A9, A10). No other hook gives one.
4. **Session start** (R3, R4): `pull-latest` adds the text to what it reports, and skips the pull.
5. **Docs** (R5), the try in a real session (A7), then the tests on all three platforms in the fork.
