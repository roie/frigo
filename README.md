# frigo

**Keep local project files without adding them to your main Git history.**

Some files belong inside a project but not in its main Git history:

- `PLAN.md`
- working notes
- research
- local documentation
- AI context files
- machine-specific configuration

frigo keeps those files in their normal project paths and gives them a separate, local Git-backed history.

```bash
frigo add PLAN.md
frigo commit -m "Add implementation plan" PLAN.md
```

Your file stays where it is. Main Git leaves it alone. frigo tracks its changes.

## Why frigo?

`frigo` is French for "fridge".

Think of it as a local compartment inside your project: the files stay where you use them, while their history stays separate from the main repository.

The `go` ending is also a small nod to Go, the language frigo is built with.

## Install

Install from npm:

```bash
npm install -g frigo
```

Or run without a global install:

```bash
npx frigo --help
```

Requirements:

- An existing Git repository
- Git 2.23 or newer on `PATH`
- Node.js 24.11.0 (LTS) or newer for the native ESM npm package and launcher

Supported platforms:

- Linux, macOS, and Windows
- amd64 and arm64

### Download proxies

The npm launcher downloads and verifies the native binary on first use, then
reuses its verified cache. The package has no runtime dependencies or install
hooks. Downloads use Node's native HTTP/HTTPS proxy agents without requiring
`NODE_USE_ENV_PROXY` or Node flags.

Set `HTTP_PROXY` for HTTP targets or `HTTPS_PROXY` for HTTPS targets; `ALL_PROXY`
is the fallback for either. Nonempty lowercase variants take precedence over
uppercase, and protocol-specific settings take precedence over `ALL_PROXY`.
Proxy URLs support HTTP/HTTPS and URL-encoded credentials. A URL without a scheme
uses the target's protocol. Windows environment names are case-insensitive.
`npm_config_*` proxy variables are not used.

`NO_PROXY` (or nonempty `no_proxy`) is matched by the installed Node version:
comma-separated exact hosts, host:port, `*`, `.example.com`, `*.example.com`, and
IP ranges such as `192.168.1.1-192.168.1.100`. Unlike the previous proxy library,
spaces do not separate entries, bare `*suffix` and suffix:port patterns are not
supported, and `.example.com` includes the apex `example.com`. Native behavior
has a version boundary: Node 24.11–24.15, 25.x, and 26.0 match leading-dot
suffixes without a dot boundary (so `.example.com` also bypasses
`notexample.com`); Node 24.16+ and 26.1+ require the domain boundary. Prefer exact
hosts or `*.example.com` for consistent behavior across these versions. TLS
certificate verification remains enabled for both proxy and target.

## Quick start

Add a file to frigo:

```bash
frigo add PLAN.md
```

This assigns `PLAN.md` to frigo. The file remains in the project, but ordinary operations in the main Git repository will leave it out.

Review its current state:

```bash
frigo status
frigo diff
```

Commit it to frigo history:

```bash
frigo commit -m "Add implementation plan" PLAN.md
```

Continue editing the file normally:

```bash
$EDITOR PLAN.md
```

Review and commit another revision:

```bash
frigo diff PLAN.md
frigo commit -m "Update implementation plan" PLAN.md
```

No separate initialization or staging step is required.

## Example

Given this project:

```text
my-project/
├── .git/
├── src/
├── README.md
├── PLAN.md
└── docs/
    └── research.md
```

Assign local planning files to frigo:

```bash
frigo add PLAN.md docs/research.md
```

The project now has two separate histories over the same directory:

```text
Main Git history
├── src/
└── README.md

frigo history
├── PLAN.md
└── docs/research.md
```

There is still only one physical copy of each file.

```bash
git status
```

shows changes for the main repository.

```bash
frigo status
```

shows changes for frigo-managed files.

## Commands

```text
frigo
frigo add [--] <path>...
frigo release [--force] [--] <path>...
frigo release [--force] --all
frigo status
frigo list
frigo ls
frigo diff [--] [<path>...]
frigo commit -m <message> [--] <path>...
frigo commit -a -m <message>
frigo commit -am <message>
frigo log
frigo show [<revision>] [-- <path>...]
frigo restore [--] <path>...
frigo locate
frigo doctor
frigo doctor --repair
frigo help
frigo --help
frigo --version
```

Explicit scriptable forms are also available:

```text
frigo status --porcelain=v1 -z [--] [<path>...]
frigo list -z
frigo ls -z
frigo diff --patch [--] [<path>...]
frigo log --porcelain=v1 -z [--max-count=<n>] [--skip=<n>] [<revision>]
frigo show --name-status -z <revision> [-- <path>...]
frigo show --patch <revision> [-- <path>...]
frigo show <revision>:<path>
frigo locate --porcelain=v1 -z
```

Running `frigo` without arguments prints concise usage. Use `frigo help` or `frigo --help` for detailed help.

## Scriptable output

The explicit forms above provide stable byte-oriented output. Human command output without these options remains intended for people and may change presentation.

- `status --porcelain=v1 -z` emits `XY`, one space, the worktree-root-relative path, and NUL for each changed Frigo file.
- `list -z` and `ls -z` emit each exact ownership root followed by NUL.
- `diff --patch` and `show --patch` emit only Git unified patch bytes. Clean or unmatched output is zero bytes.
- `log --porcelain=v1 -z` emits ten NUL-terminated fields per commit, in this order: full object ID, space-separated parents, subject, body, author name, author email, author time, committer name, committer email, and committer time.
- `show --name-status -z` emits pairs of one-byte status and path fields, with each field followed by NUL.
- `show <revision>:<path>` emits the exact stored blob bytes, including empty, binary, and non-newline-terminated content.
- `locate --porcelain=v1 -z` emits the absolute path of the current worktree's history repository followed by NUL, or zero bytes when Frigo is not initialized. Programs may read that repository with Git only under the [read-only integration contract](https://github.com/roie/frigo/blob/main/docs/integration.md).

Machine-output paths are valid UTF-8, slash-separated, relative to the Git worktree root, and sorted by unsigned UTF-8 bytes where the format defines sorting. NUL is a delimiter, so shell command substitution is not suitable for these forms.

Machine revisions are required where shown. Frigo resolves one nonempty commit-ish, such as `HEAD`, `HEAD~2`, or an unambiguous object ID, to exactly one commit in Frigo history. Ranges and commit sets are rejected. Historical path arguments remain valid after ownership is released.

A successful empty result exits `0` and writes zero bytes. Usage errors exit `2`; repository or operational failures exit `1`. Frigo collects and validates a complete machine response before writing stdout, so a detected read failure writes no partial records. This guarantee intentionally buffers the complete response in memory in v1, including large histories, patches, and blobs.

## Add files

```bash
frigo add PLAN.md
frigo add PLAN.md NOTES.md
frigo add docs/local/
```

`add` assigns existing files or directories to frigo.

It:

1. keeps the paths in their current location;
2. registers them as frigo-managed paths;
3. locally excludes them from the main Git repository;
4. includes them in frigo's separate history.

It does not modify the repository's shared `.gitignore`.

It also does not create a commit. Use `frigo commit` when you are ready to record the files.

When you add a directory, frigo manages it as a container. Files created inside that directory later automatically belong to frigo too.

## Check status

```bash
frigo status
```

frigo reports changes to its managed files, including:

- files that have never been committed;
- modified files;
- deleted files;
- changes inside managed directories;
- problems with the main Git ignore boundary.

## List managed paths

```bash
frigo list
```

The shorter alias is:

```bash
frigo ls
```

This lists the exact files and directories currently assigned to frigo.

## Review changes

Show all uncommitted frigo changes:

```bash
frigo diff
```

Limit the diff to selected paths:

```bash
frigo diff PLAN.md
frigo diff docs/local/
```

The comparison is against the latest frigo commit.

frigo does not expose a persistent staging area, so there is no staged diff.

## Commit changes

Commit selected managed paths:

```bash
frigo commit -m "Update implementation plan" PLAN.md
```

Commit several selected paths:

```bash
frigo commit -m "Update local documentation" PLAN.md docs/local/
```

Commit every changed path currently managed by frigo:

```bash
frigo commit -a -m "Checkpoint local project files"
```

frigo commits only the paths you select, or all managed changes when `-a` is used. Unrelated files from the main repository are not included.

A commit requires either one or more paths or `-a`. Running `frigo commit -m "message"` without either is rejected.

## View history

List commits from frigo's separate history:

```bash
frigo log
```

Show the latest commit metadata and complete patch:

```bash
frigo show
```

Select another commit using Git revision syntax, optionally filtering the historical patch to exact paths:

```bash
frigo show HEAD~1
frigo show HEAD~1 -- PLAN.md
```

Historical path filters also work for files that were later released from frigo ownership.

## Doctor and repair

Run a read-only repository-wide diagnosis:

```bash
frigo doctor
```

`frigo doctor` reports deterministic `issue` lines and does not change Frigo
metadata. It checks the current store, agreed active linked-worktree
administration, stable stores, pointers, lifecycle locks, exclusions,
attributes, and history.

To request bounded repairs:

```bash
frigo doctor --repair
```

`frigo doctor --repair` prints the complete plan before the first change,
applies only unambiguous safe repairs, and diagnoses the repository again
afterward. It does not delete history, adopt unsupported pre-v0.2 state,
rewrite suspect paths, remove orphan stores, or clear foreign locks.

Exit status:

- `0`: diagnosis is healthy, or repair completed with no remaining issues;
- `1`: one or more issues remain, or diagnosis/repair failed;
- `2`: command-line usage is invalid.

### Recover an orphan store

An `orphan-store` issue means a stable linked-worktree store has no unique,
exact live checkout/admin/pointer/manifest association. Doctor reports the
exact store path and leaves it unchanged.

If the original checkout still exists, first use Git to restore its reciprocal
worktree administration, then run `frigo doctor` from that checkout. Review
`frigo doctor --repair` only if it offers an unambiguous pointer repair. If the
checkout or administration is gone, preserve the reported store, inspect its
`manifest.json` and `history.git`, and recover any needed history to a safe
location before considering manual cleanup. Doctor never adopts or deletes an
orphan store.

If Doctor says Git still records a missing checkout, make sure that the
checkout is permanently deleted before you unlock it. From a surviving checkout
of the same repository:

1. Run `git worktree unlock <path>` with the missing checkout path from the issue message.
2. Run `git worktree prune --dry-run` to see what Git will remove. Pruning affects the whole repository.
3. If the preview lists only entries you intend to remove, run `git worktree prune`.
4. Run `frigo doctor --repair` to resync exclusions.

The `orphan-store` issue remains until you handle the store manually.

### Recover a stale common operation lock

An `operation-lock-unavailable` issue reports the exact lock path, normally
`$GIT_COMMON_DIR/frigo.lock`, and its recorded owner details: operation, PID,
host, and start time.

Verify that no Frigo process is still running for this repository, using the
recorded owner details and the exact repository named by the issue. Only after
that verification, manually delete the exact lock path shown in the issue.
`frigo doctor`, including `frigo doctor --repair`, never removes the common
operation lock.

## Restore files

Discard uncommitted changes to a managed file:

```bash
frigo restore PLAN.md
```

Restore several paths:

```bash
frigo restore PLAN.md docs/local/
```

The files are restored from the latest frigo commit.
frigo restore writes back the exact bytes from the latest frigo commit.
Files that were never saved to frigo stay in place, including inside managed directories.

Be careful: current uncommitted changes to those paths will be lost.

## Release files

Stop managing a path with frigo:

```bash
frigo release PLAN.md
```

Releasing a path:

- keeps the physical file in place;
- removes only Frigo ownership and Frigo-managed exclusion for it;
- other Git ignore rules may still hide it from the main Git repository;
- preserves its existing frigo history.

`frigo release --all` releases every path owned by the current worktree.
frigo refuses to release a path with uncommitted frigo changes.

Re-adding a previously released path resumes its existing frigo history; earlier commits are not removed.

To release a path despite uncommitted frigo changes:

```bash
frigo release --force PLAN.md
```

`release` does not delete the file.

To delete a file, delete it normally and commit that deletion to frigo:

```bash
rm PLAN.md
frigo commit -m "Remove implementation plan" PLAN.md
```

## How it works

frigo uses Git internally, but it is not a replacement Git interface.

It manages two concepts:

1. which project paths belong to frigo rather than the main repository;
2. a separate Git history for those paths.

Under the hood, frigo maintains another Git repository connected to the same project directory.

```text
                    project directory
                           │
             ┌─────────────┴─────────────┐
             │                           │
        main Git                     frigo
     main history                 local history
```

frigo also manages repository-local ignore rules so ordinary commands such as:

```bash
git add -A
git commit
```

leave frigo-managed files out of the main repository.

Specifically, frigo writes managed paths to `.git/info/exclude`, or to the equivalent `$GIT_COMMON_DIR/info/exclude` when Git uses shared metadata, such as with linked worktrees. Git provides this for repository-specific files that should remain local instead of being shared through `.gitignore`.

Linked worktrees keep their frigo history under `$GIT_COMMON_DIR/frigo/worktrees/<frigo-id>/`, so the history stays with the shared Git metadata even if the linked worktree directory is removed. The main worktree keeps its existing `.git/frigo` history. If frigo finds pre-v0.2 linked metadata, it reports it as unsupported and leaves it untouched.

No Git hooks are installed. No daemon runs in the background. No shared configuration file is added to the project.

## Why not `.gitignore`?

A shared `.gitignore` is appropriate when a file should be ignored by everyone using the repository.

frigo is for files that belong only to the current clone or developer workflow.

For example, your personal `PLAN.md` may belong inside the project without becoming a repository-wide convention.

frigo manages that locally, without creating a `.gitignore` change for the rest of the project.

Unlike an ordinary ignored file, a frigo-managed file can still have:

- status;
- diffs;
- commits;
- history;
- restoration.

## frigo and coding agents

frigo-managed files remain ordinary files in the project directory.

Coding agents can read and edit them directly when given their paths:

```text
Read PLAN.md and continue from the current plan.
```

frigo also helps prevent normal agent-driven Git operations from committing those files to the main repository.

Automatic file discovery varies by editor and agent. Some tools omit Git-ignored files from search results, repository maps, or file pickers even though the files remain accessible by path.

frigo does not install agent-specific instructions or modify files such as `AGENTS.md`, `CLAUDE.md`, or editor settings.

### Suggested agent instruction

Add this to `AGENTS.md`, `CLAUDE.md`, or your agent's equivalent instruction file:

```text
Use `frigo` for local project files that should stay out of the main Git
history. Before committing, check `frigo status` and commit plans, notes,
research, or AI working files with `frigo`, not `git`.
```

## Limitations

frigo is convenience tooling, not a security boundary. Deliberate force-adds, direct index changes, or modified ignore rules can bypass it.

### Linked worktree removal can bypass frigo

Frigo-owned lifecycle locks are a practical boundary, not a security boundary.

- ordinary `git worktree remove` is blocked when Git considers the worktree unsafe to remove;
- `git worktree remove --force` still respects Frigo's owned lifecycle lock;
- `git worktree remove --force --force` can remove a locked worktree, so the shared history remains the recovery point.
- `git worktree unlock` removes the protection. Git treats frigo-managed files as ignored, so a later plain `git worktree remove` deletes them, including uncommitted changes. `frigo doctor` reports the missing lock, and `frigo doctor --repair` restores it.

### Moving a linked worktree

Frigo's lifecycle lock also blocks `git worktree move`. To move a linked worktree, move its directory, then reconnect it.

```bash
mv ../feature ../feature-moved
cd ../feature-moved
git worktree repair
frigo doctor --repair
```

`frigo doctor --repair` records the new location only when Git's worktree administration and Frigo's pointer agree on it. Until Frigo records the new location, ordinary Frigo commands in the moved worktree fail.

Exclusion updates keep a linked worktree's managed paths excluded while Git still records the worktree, even when its recorded directory is missing. If that worktree's Frigo pointer is also missing, exclusion updates fail instead of dropping its paths.

### frigo history is local

frigo history belongs to the current repository clone.

It is not pushed with the main repository and is not automatically available from another clone or computer.

### Git metadata contains the history

frigo stores its history alongside the current clone's Git metadata.

Removing or rebuilding `.git` also removes the frigo history for that clone.

frigo is not a backup service.

### Main Git protection is practical, not absolute

frigo protects files from ordinary main-repository staging and commit workflows.

Repository ignore rules can conflict with frigo's local rules. frigo validates managed paths during its commands and reports detected conflicts, but later changes outside frigo can still alter the effective Git behavior. frigo only manages its own exclusion boundary.

Review the main repository's staged diff before committing sensitive files.

### Git cleanup commands can remove frigo files

frigo hides managed files from the main repository with local ignore rules, so Git treats them as ignored files.

Commands that act on ignored files act on frigo files too:

- `git clean -x` or `git clean -X` deletes them;
- `git stash --all` moves them into the stash.

frigo history is stored in Git metadata, so these commands do not remove it. After `git clean`, run `frigo restore` to recover the committed version. Uncommitted changes deleted by `git clean` are lost.

After `git stash --all`, use `git stash apply` to recover stashed files, including uncommitted changes. Apply the stash before `frigo restore` to avoid conflicts with restored files.

Commit to frigo before you run these commands.

### UTF-8 and U+FFFD

frigo rejects invalid UTF-8 path bytes before metadata changes. It also rejects raw registry bytes that are not valid UTF-8 before decoding JSON.

If a path appears as U+FFFD, frigo reports that it may be a real filename or a historical replacement artifact and does not guess the original bytes or rewrite it automatically.

### frigo is not secret storage

frigo-managed files remain normal readable files on disk.

frigo does not encrypt them, restrict filesystem access, or make them safe for credentials and secrets.

Use an appropriate secret manager for passwords, tokens, private keys, and other sensitive values.

### Editor integration is separate

frigo-managed files remain visible and editable in the filesystem, but their frigo history does not automatically appear as a second source-control provider in editors such as VS Code.

Use the frigo CLI to inspect status, diffs, and history.

## Building from source

Source builds require Go 1.26 or newer:

```bash
go install github.com/roie/frigo/cmd/frigo@latest
```

For local development:

```bash
go build -trimpath -o frigo ./cmd/frigo
```

## Uninstall

```bash
npm uninstall -g frigo
```

This removes only the command. Existing frigo history and local ignore entries remain unchanged, so it is a safe uninstall.

Do not delete frigo's project metadata directly. Managed paths may remain excluded from the main repository.

## License

Apache-2.0
