# frigo internals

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

## Git isolation

Frigo runs private-history commands with its own `--git-dir` and `--work-tree`.
Command-level configuration selects the private hooks and attributes paths and disables filesystem-monitor hooks, automatic line-ending conversion, and commit signing.
These paths are resolved for each command rather than requiring stored absolute paths.

Private attribute rules disable text conversion, filters, ident expansion, and working-tree encoding.
Frigo stores and restores the exact committed bytes without running the main repository's hooks.
This isolation does not encrypt files or prevent deliberate force-adds to main Git.
