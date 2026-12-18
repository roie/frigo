# Integrating with frigo

Programs integrate with frigo through two stable interfaces: [scriptable output](#scriptable-output) from the CLI, and [read-only Git access](#reading-history-with-git) to frigo history.

## Scriptable output

The [usage guide](usage.md#commands) lists the commands for people. Explicit scriptable forms are also available:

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

The explicit forms above provide stable byte-oriented output. Human command output without these options remains intended for people and may change presentation.

- `status --porcelain=v1 -z` emits `XY`, one space, the worktree-root-relative path, and NUL for each changed Frigo file.
- `list -z` and `ls -z` emit each exact ownership root followed by NUL.
- `diff --patch` and `show --patch` emit only Git unified patch bytes. Clean or unmatched output is zero bytes.
- `log --porcelain=v1 -z` emits ten NUL-terminated fields per commit, in this order: full object ID, space-separated parents, subject, body, author name, author email, author time, committer name, committer email, and committer time.
- `show --name-status -z` emits pairs of one-byte status and path fields, with each field followed by NUL.
- `show <revision>:<path>` emits the exact stored blob bytes, including empty, binary, and non-newline-terminated content.
- `locate --porcelain=v1 -z` emits the absolute, platform-native path of the current worktree's history repository followed by NUL, or zero bytes when Frigo is not initialized. Programs may read that repository with Git only under the [read-only contract](#read-only-contract).

Machine-output paths are valid UTF-8, slash-separated, relative to the Git worktree root, and sorted by unsigned UTF-8 bytes where the format defines sorting. NUL is a delimiter, so shell command substitution is not suitable for these forms. The path from `locate` is the exception to these path rules; see [discovery](#discovery).

Machine revisions are required where shown. Frigo resolves one nonempty commit-ish, such as `HEAD`, `HEAD~2`, or an unambiguous object ID, to exactly one commit in Frigo history. Ranges and commit sets are rejected. Historical path arguments remain valid after ownership is released.

A successful empty result exits `0` and writes zero bytes. Usage errors exit `2`; repository or operational failures exit `1`. Frigo collects and validates a complete machine response before writing stdout, so a detected read failure writes no partial records. This guarantee intentionally buffers the complete response in memory in v1, including large histories, patches, and blobs.

## Reading history with Git

Programs that need more than the [scriptable output](#scriptable-output) can read Frigo history directly with Git, under the contract below. Every change still goes through the `frigo` CLI.

### Discovery

```text
frigo locate --porcelain=v1 -z
```

| Case | Exit | Standard output |
| --- | --- | --- |
| History initialized for this worktree | `0` | Absolute path of the history repository, then NUL |
| Frigo not initialized for this worktree | `0` | Empty |
| Metadata incomplete, store selection invalid, or Frigo cannot validate the history repository | `1` | Empty; standard error explains |
| Not inside a non-bare Git worktree | `1` | Empty |
| Unsupported form | `2` | Empty |

Unlike other machine-output paths, the path is absolute and platform-native: it uses the operating system's separators (`\` on Windows), is not relative to the worktree, and is reported exactly as the operating system names it, without normalization or a UTF-8 guarantee. Pass it to Git unchanged as `--git-dir=<path>`.

`locate` never changes Frigo metadata. Run it once per session and again after any read fails because the repository is missing. Never derive or cache the path elsewhere: its location is not part of the contract, and `frigo doctor --repair`, `git worktree repair`, or a Frigo upgrade can change it. Frigo versions without `locate` exit `2`.

### Read-only contract

1. **Invocation.** Run `git --git-dir=<path> <command> <argument>...` with an argument array, without a shell, from the worktree directory. `--git-dir=<path>` is the only global option: no `-c`, `-C`, `--work-tree`, `--namespace`, `--exec-path`, or `--bare`. Never point Git at the user's worktree or index for this repository.
2. **Environment.** Before running `frigo locate` or any read, remove every variable that `git rev-parse --local-env-vars` prints (in Git 2.23 and later: `GIT_DIR`, `GIT_WORK_TREE`, `GIT_IMPLICIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES`, `GIT_GRAFT_FILE`, `GIT_SHALLOW_FILE`, `GIT_REPLACE_REF_BASE`, `GIT_NO_REPLACE_OBJECTS`, `GIT_PREFIX`, `GIT_CONFIG`, `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT`), and `GIT_NAMESPACE`, so inherited variables cannot redirect reads to another repository, object store, or index. Then set `GIT_NO_REPLACE_OBJECTS=1`, `GIT_OPTIONAL_LOCKS=0`, and `GIT_ATTR_NOSYSTEM=1` for reads.
3. **Commands.** Only `log`, `rev-list` (including `--count`), `rev-parse`, `diff-tree`, `show`, `cat-file`, and `ls-tree`.
4. **Arguments.** The contract covers arguments as well as commands. An allowed command is still forbidden with any option that writes a file (`--output`), runs an external program or filter (`--ext-diff`, `--textconv`, `--filters`, `--show-signature`), or reads or writes outside the history repository. Pass `--no-ext-diff --no-textconv` to anything that produces a diff and `--no-show-signature` to `log` and `show`. Revision operands are object IDs or `HEAD`-based expressions that never begin with `-`, and paths follow `--`.
5. **Concurrency.** Frigo writes objects before it moves `HEAD`, so readers need no lock. Resolve `HEAD` to an object ID once (see rule 6) and pin every later read (pages, counts, changed paths, blobs) to that ID, because `HEAD` can move between calls. Count commits with `rev-list --count <pinned-oid>`.
6. **Empty history.** An initialized repository has no commits until the first `frigo commit`, so its `HEAD` is unborn. Resolve `HEAD` with `rev-parse --verify --quiet HEAD^{commit}`: exit `1` with no output means the history is empty, so show no commits and a count of `0`. This matches `frigo log --porcelain=v1 -z`, which writes zero bytes. Do not run other reads against an unborn `HEAD`, because they fail. Treat any other failure as an error.
7. **No writes.** Never create or update refs, objects, reflogs, the index, or config, and never run `gc`, `repack`, `prune`, `fetch`, `commit`, `update-ref`, `reflog`, `notes`, or `replace`.
8. **Shape.** Commits normally have one parent and the root commit has none. Accept any parent list and do not assume branches or tags exist.
9. **Paths.** Historical paths follow the scriptable-output path contract. Validate them before using them anywhere outside Git output.

Only the history repository's objects and refs are exposed. Registry, manifest, attributes, hooks, pointer, and lock files remain private.

### Compatibility

Frigo requires Git 2.23 or newer to run. That minimum does not guarantee that Git 2.23 can read every history. For direct reads, use the same Git installation as Frigo or another Git version that supports the history's storage formats.

New histories use Git's defaults, not the main repository's formats. Frigo does not convert existing histories. The v1 interface returns a path to a Git repository with history reachable from `HEAD` once the first commit exists. It does not guarantee a particular storage format. Treat object IDs as opaque strings and do not assume a fixed length or hash algorithm.
