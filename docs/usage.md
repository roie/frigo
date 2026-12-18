# Using frigo

- [Commands](#commands)
- Managing files: [add](#add-files), [status](#check-status), [list](#list-managed-paths), [diff](#review-changes), [commit](#commit-changes), [history](#view-history), [restore](#restore-files), [release](#release-files)
- [Linked worktrees](#linked-worktrees)
- [Doctor and repair](#doctor-and-repair)
- [Recovery](#recovery)
- [Limitations](#limitations)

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

Running `frigo` without arguments prints concise usage. Use `frigo help` or `frigo --help` for detailed help.

The scriptable forms are described in [integration](integration.md#scriptable-output).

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

## Restore files

Discard uncommitted changes to a managed file:

```bash
frigo restore PLAN.md
```

Restore several paths:

```bash
frigo restore PLAN.md docs/local/
```

frigo restore writes back the exact bytes from the latest frigo commit.
Files that were never saved to frigo stay in place, including inside managed directories.
If a file or directory blocks a saved path, frigo stops before restoring anything. Move the blocking path aside and try again.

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

## Linked worktrees

Each linked worktree has its own frigo ownership and history. See [internals](internals.md#how-it-works) for where that history is stored.

### Removing a linked worktree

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

Frigo keeps a linked worktree's paths excluded while Git still records the worktree, even if its directory is missing. If the worktree's Frigo pointer is missing, Frigo refuses to update exclusions instead of dropping its paths. Frigo also refuses when any linked worktree has no pointer and an unclaimed store still has managed paths. A worktree that never used Frigo can trigger this if another worktree left an orphan store. See [Recover an orphan store](#recover-an-orphan-store).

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

## Recovery

Use these procedures when `frigo doctor` reports an issue that `frigo doctor --repair` does not fix.

### Recover an orphan store

An `orphan-store` issue means a stable linked-worktree store has no unique,
exact live checkout/admin/pointer/manifest association. Doctor reports the
exact store path and leaves it unchanged.

If the checkout moved and its Frigo pointer is missing, read `worktreePath` in the reported store's `manifest.json`. If you know that the store belongs to this checkout and the old path is free, use these steps:

1. Move the checkout back to the path in `worktreePath`.
2. From that checkout, run `git worktree repair`.
3. Run `frigo doctor` and make sure that it reports a repairable `association-pointer-missing` issue.
4. Run `frigo doctor --repair` to restore the pointer.
5. Follow the [worktree move procedure](#moving-a-linked-worktree) again.

If you cannot establish which checkout owns the store, do not write a pointer or move the store. Doctor never adopts or deletes an orphan store.

If Doctor says Git still records a missing checkout, make sure that the
checkout is permanently deleted before you unlock it. From a surviving checkout
of the same repository:

1. Run `git worktree unlock <path>` with the missing checkout path from the issue message.
2. Run `git worktree prune --dry-run` to see what Git will remove. Pruning affects the whole repository.
3. If the preview lists only entries you intend to remove, run `git worktree prune`.

If you know that the worktree is permanently gone and Git no longer records it, you can archive the store. Make sure that no Frigo command is running in the repository. Move the entire orphan store reported by `frigo doctor` to a safe location outside the Git repository. Keep its `manifest.json` and `history.git` together. From a surviving checkout, run `frigo doctor --repair` to resync exclusions. You do not need to delete the private history.

### Recover a stale common operation lock

An `operation-lock-unavailable` issue reports the exact lock path, normally
`$GIT_COMMON_DIR/frigo.lock`, and its recorded owner details: operation, PID,
host, and start time.

Verify that no Frigo process is still running for this repository, using the
recorded owner details and the exact repository named by the issue. Only after
that verification, manually delete the exact lock path shown in the issue.
`frigo doctor`, including `frigo doctor --repair`, never removes the common
operation lock.

## Limitations

frigo is convenience tooling, not a security boundary. Deliberate force-adds, direct index changes, or modified ignore rules can bypass it.

Linked worktree removal can also bypass frigo; see [removing a linked worktree](#removing-a-linked-worktree).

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
