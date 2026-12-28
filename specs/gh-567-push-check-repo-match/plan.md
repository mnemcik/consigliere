# Plan — which table row a push gets its allow from (with #567)

One pull request, in this order. See [spec.md](spec.md).

1. **One reader for addresses** (R3, R4): a new file in `internal/pushpolicy` that turns an origin or a table cell into
   host, port and path, or into "names nothing". Table tests and the fuzz test (A2, A3, A6).
2. **The setting** (R5 to R7): `pushPolicy.githubSshHosts` in `internal/workspace`, kept as raw JSON and read leniently,
   so that a bad value neither breaks `.cg.json` nor gets lost on a save. `cg push-policy gate` passes the names on from
   the workspace it already found.
3. **The allow** (R1, R2, R8): next to today's `Lookup`, which stays as it is, a second question: does a row name this
   origin with that policy? `pushGate` gives no allow without it. The landing check isn't touched.
4. **#567** (R10, R11).
5. **Docs** (R9), then a run of the tests on all three platforms in the fork, once the branch may be pushed.

The tests whose clones have a local origin declare that path as an address, so they still compare cg with a real git.
