# Analysis — which table row a push gets its allow from (with #567)

Size **M**, one pull request. Written against `main` at `5fcb7e2`.

## What this is about

The push check finds a clone's policy by looking for the last two parts of its `origin` address in the lines of the area
files. An allow should need more than that: a row that names this very repository, on this server. A refusal can stay
with the wider comparison, because a refusal too many costs a question and a missing one costs a push.

The tables name most repositories as `owner/repo`, without a server. So the change has to say which server that means,
and what to do with clones that reach GitHub through a name from the user's SSH settings, common with two accounts.

## Choices

- **A plain `owner/repo` means github.com.** Another server is named by an address in the same cell. It still holds
  `owner/repo`, so an older cg reads such a row as before.
- **SSH names are listed in a setting,** `pushPolicy.githubSshHosts`. Not taken:
  - `ssh -G <name>`: it can run commands from the SSH settings, and git may use other settings than cg would see.
  - The name in each row: where some clones use the SSH name and others `https`, each repository would need two rows.
- **The setting is read leniently.** Today one value of the wrong type makes the whole `.cg.json` unreadable (#568). A
  mistake in this setting must cost only the allow.

## Related issues

- **#567:** two small leftovers in the same code, solved here.
- **#550** (closed): the options between `git` and `push`. Its rules stay.
- **#354:** limits of the landing check. It stays its own item, as no refusal changes here.
- **#568:** a mistake in `.cg.json` turns off the refusals. It stays its own item.

Searched: the titles of all open issues and of those closed since 29 September in consigliere, cg-extensions,
cg-extensions-registry and claude-marketplace, and the text of the issues in the first two.
