# Reading Frigo history with Git

Programs that need more than the [scriptable output](../README.md#scriptable-output) can read Frigo history directly with Git, under the contract below. Every change still goes through the `frigo` CLI.

## Discovery

```text
frigo locate --porcelain=v1 -z
```

| Case | Exit | Standard output |
| --- | --- | --- |
| History initialized for this worktree | `0` | Absolute path of the history repository, then NUL |
| Frigo not initialized for this worktree | `0` | Empty |
| Metadata incomplete or store selection invalid | `1` | Empty; standard error explains |
| Not inside a non-bare Git worktree | `1` | Empty |
| Unsupported form | `2` | Empty |

`locate` never changes Frigo metadata. Run it once per session and again after any read fails because the repository is missing. Never derive or cache the path elsewhere: its location is not part of the contract, and `frigo doctor --repair`, `git worktree repair`, or a Frigo upgrade can change it. Frigo versions without `locate` exit `2`.

## Read-only contract

1. **Invocation.** Run `git --git-dir=<path> <command> <argument>...` with an argument array, without a shell, from the worktree directory. `--git-dir=<path>` is the only global option: no `-c`, `-C`, `--work-tree`, `--namespace`, `--exec-path`, or `--bare`. Never point Git at the user's worktree or index for this repository.
2. **Environment.** Before running `frigo locate` or any read, remove every variable that `git rev-parse --local-env-vars` prints (in Git 2.23 and later: `GIT_DIR`, `GIT_WORK_TREE`, `GIT_IMPLICIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES`, `GIT_GRAFT_FILE`, `GIT_SHALLOW_FILE`, `GIT_REPLACE_REF_BASE`, `GIT_NO_REPLACE_OBJECTS`, `GIT_PREFIX`, `GIT_CONFIG`, `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT`), and `GIT_NAMESPACE`, so inherited variables cannot redirect reads to another repository, object store, or index. Then set `GIT_NO_REPLACE_OBJECTS=1`, `GIT_OPTIONAL_LOCKS=0`, and `GIT_ATTR_NOSYSTEM=1` for reads.
3. **Commands.** Only `log`, `rev-list` (including `--count`), `rev-parse`, `diff-tree`, `show`, `cat-file`, and `ls-tree`.
4. **Arguments.** The contract covers arguments as well as commands. An allowed command is still forbidden with any option that writes a file (`--output`), runs an external program or filter (`--ext-diff`, `--textconv`, `--filters`, `--show-signature`), or reads or writes outside the history repository. Pass `--no-ext-diff --no-textconv` to anything that produces a diff and `--no-show-signature` to `log` and `show`. Revision operands are object IDs or `HEAD`-based expressions that never begin with `-`, and paths follow `--`.
5. **Concurrency.** Frigo writes objects before it moves `HEAD`, so readers need no lock. Resolve `HEAD` to an object ID once and pin every later read (pages, counts, changed paths, blobs) to that ID, because `HEAD` can move between calls. Count commits with `rev-list --count <pinned-oid>`.
6. **No writes.** Never create or update refs, objects, reflogs, the index, or config, and never run `gc`, `repack`, `prune`, `fetch`, `commit`, `update-ref`, `reflog`, `notes`, or `replace`.
7. **Shape.** Commits normally have one parent and the root commit has none. Accept any parent list and do not assume branches or tags exist.
8. **Paths.** Historical paths follow the scriptable-output path contract. Validate them before using them anywhere outside Git output.

Only the history repository's objects and refs are exposed. Registry, manifest, attributes, hooks, pointer, and lock files remain private.

## Compatibility

The history repository stays readable by the minimum supported Git version, with history reachable from `HEAD`. Changing that, or its object format, requires a new `locate` format version. Moving the repository is not a breaking change while `locate` reports the new path.
