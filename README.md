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

See [installation](https://github.com/roie/frigo/blob/main/docs/installation.md) for requirements, supported platforms, download proxies, building from source, and uninstalling.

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

## Before you rely on frigo

- frigo history stays in the current clone. It is not pushed and is not available from another clone or computer.
- frigo is not a backup service. Removing or rebuilding `.git` also removes the frigo history for that clone.
- `git clean -x`, `git clean -X`, and `git stash --all` act on frigo files. Commit to frigo before you run them.

See [limitations](https://github.com/roie/frigo/blob/main/docs/usage.md#limitations) for details and recovery.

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
Use `frigo` for local project files that stay out of the main Git history,
such as plans, notes, research, and AI working files. `frigo list` shows the
owned paths; new files inside an owned directory already belong to frigo.
Run `frigo add` only for a local file outside those paths. A Git ignore rule
alone does not make a file frigo-owned.

`git status` does not show frigo changes. Before finishing, run
`frigo status` and commit those changes with `frigo commit`, not `git`.
```

## Documentation

- [Installation](https://github.com/roie/frigo/blob/main/docs/installation.md): requirements, platforms, download proxies, source builds, and uninstalling.
- [Usage](https://github.com/roie/frigo/blob/main/docs/usage.md): commands, linked worktrees, doctor, recovery, and limitations.
- [Internals](https://github.com/roie/frigo/blob/main/docs/internals.md): how frigo stores history and isolates it from main Git.
- [Integration](https://github.com/roie/frigo/blob/main/docs/integration.md): scriptable output and read-only Git access for programs.

## License

Apache-2.0
