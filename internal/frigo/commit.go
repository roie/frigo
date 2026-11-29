package frigo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/roie/frigo/internal/git"
	"github.com/roie/frigo/internal/registry"
)

type CommitOptions struct {
	Message string
	All     bool
	Paths   []string
}

type CommitResult struct {
	Committed bool
	Commit    string
}

func (w *Workspace) Commit(ctx context.Context, options CommitOptions) (CommitResult, error) {
	var result CommitResult
	err := w.withLock(ctx, "commit", func() error {
		var err error
		result, err = w.commitLocked(ctx, options)
		return err
	})
	return result, err
}

func (w *Workspace) commitLocked(ctx context.Context, options CommitOptions) (CommitResult, error) {
	if strings.TrimSpace(options.Message) == "" {
		return CommitResult{}, errors.New("commit message cannot be empty")
	}
	if options.All && len(options.Paths) > 0 {
		return CommitResult{}, errors.New("cannot combine -a with commit paths")
	}
	if !options.All && len(options.Paths) == 0 {
		return CommitResult{}, errors.New("no paths specified; use -a to commit all owned changes")
	}

	owned, err := w.loadSeparatedRegistry(ctx)
	if err != nil {
		return CommitResult{}, err
	}
	paths, err := w.commitPaths(options, owned)
	if err != nil {
		return CommitResult{}, err
	}

	intentPaths, err := w.intentPaths(paths)
	if err != nil {
		return CommitResult{}, err
	}
	base, err := w.resolveHistoryBase(ctx)
	if err != nil {
		return CommitResult{}, err
	}

	var result CommitResult
	var commit string
	if err := w.withTemporaryIndexAt(ctx, base, intentPaths, func(client git.Client) error {
		stagePaths, err := w.commitStagePaths(ctx, client, base, paths, intentPaths)
		if err != nil {
			return err
		}
		if len(stagePaths) > 0 {
			args := append([]string{"add", "--force", "--all", "--"}, stagePaths...)
			if _, err := w.privateOutput(ctx, client, args...); err != nil {
				return fmt.Errorf("stage frigo files: %w", err)
			}
		}

		if err := w.validateCommitIndex(ctx, client); err != nil {
			return err
		}

		_, diffErr := w.privateOutput(ctx, client, "diff", "--cached", "--quiet", "--exit-code")
		if diffErr == nil {
			return nil
		}
		if code, ok := git.ExitCode(diffErr); !ok || code != 1 {
			return fmt.Errorf("inspect staged frigo changes: %w", diffErr)
		}

		tree, err := w.privateOutput(ctx, client, "write-tree")
		if err != nil {
			return fmt.Errorf("write frigo tree: %w", err)
		}
		commitArgs := []string{"commit-tree", tree, "-m", options.Message}
		if base.Exists {
			commitArgs = []string{"commit-tree", tree, "-p", base.OID, "-m", options.Message}
		}
		commitClient, err := w.commitClient(ctx, client)
		if err != nil {
			return err
		}
		commit, err = w.privateOutput(ctx, commitClient, commitArgs...)
		if err != nil {
			return fmt.Errorf("create frigo commit: %w", err)
		}
		shortCommit, err := w.privateOutput(ctx, client, "rev-parse", "--short", commit)
		if err != nil {
			return fmt.Errorf("read frigo commit: %w", err)
		}
		result = CommitResult{Committed: true, Commit: shortCommit}
		return nil
	}); err != nil {
		return CommitResult{}, err
	}
	if result.Committed {
		if _, err := w.privateOutput(ctx, w.git, "update-ref", "HEAD", commit, base.OID); err != nil {
			current, inspectErr := w.resolveHistoryBase(ctx)
			if inspectErr == nil && current != base {
				return CommitResult{}, fmt.Errorf("frigo history changed concurrently; retry the commit: %w", err)
			}
			return CommitResult{}, fmt.Errorf("update frigo HEAD: %w", err)
		}
	}
	return result, nil
}

func (w *Workspace) commitStagePaths(ctx context.Context, client git.Client, base historyBase, paths, intentPaths []string) ([]string, error) {
	if !base.Exists || len(paths) == len(intentPaths) {
		return intentPaths, nil
	}
	present := make(map[string]bool, len(intentPaths))
	for _, path := range intentPaths {
		present[path] = true
	}
	missing := make(map[string]bool, len(paths)-len(intentPaths))
	args := []string{"ls-files", "--cached", "-z", "--"}
	for _, path := range paths {
		if !present[path] {
			missing[path] = true
			args = append(args, path)
		}
	}
	tracked, err := w.privateOutputBytes(ctx, client, args...)
	if err != nil {
		return nil, fmt.Errorf("inspect tracked frigo paths: %w", err)
	}
	for entry := range bytes.SplitSeq(tracked, []byte{0}) {
		for path := string(entry); path != ""; {
			if missing[path] {
				intentPaths = append(intentPaths, path)
				delete(missing, path)
			}
			i := strings.LastIndexByte(path, '/')
			if i < 0 {
				break
			}
			path = path[:i]
		}
	}
	return intentPaths, nil
}

func (w *Workspace) commitPaths(options CommitOptions, owned registry.Registry) ([]string, error) {
	if options.All {
		return append([]string(nil), owned.Paths...), nil
	}
	return w.resolveScopedPaths(options.Paths, owned)
}

type gitIdentity struct {
	Name  string
	Email string
}

func (w *Workspace) commitClient(ctx context.Context, client git.Client) (git.Client, error) {
	author, err := w.mainIdentity(ctx, "GIT_AUTHOR_IDENT")
	if err != nil {
		return git.Client{}, fmt.Errorf("read main Git author identity: %w", err)
	}
	committer, err := w.mainIdentity(ctx, "GIT_COMMITTER_IDENT")
	if err != nil {
		return git.Client{}, fmt.Errorf("read main Git committer identity: %w", err)
	}
	return client.WithEnv(
		"GIT_AUTHOR_NAME="+author.Name,
		"GIT_AUTHOR_EMAIL="+author.Email,
		"GIT_COMMITTER_NAME="+committer.Name,
		"GIT_COMMITTER_EMAIL="+committer.Email,
	), nil
}

func (w *Workspace) mainIdentity(ctx context.Context, key string) (gitIdentity, error) {
	value, err := w.git.Output(ctx, "", "-C", w.repo.Root, "var", key)
	if err != nil {
		return gitIdentity{}, err
	}
	name, email, err := parseGitIdent(value)
	if err != nil {
		return gitIdentity{}, fmt.Errorf("parse %s: %w", key, err)
	}
	return gitIdentity{Name: name, Email: email}, nil
}

func parseGitIdent(value string) (name, email string, err error) {
	value = strings.TrimSpace(value)
	start := strings.LastIndex(value, " <")
	end := strings.LastIndex(value, ">")
	if start < 0 || end <= start+2 {
		return "", "", fmt.Errorf("invalid ident %q", value)
	}
	name = strings.TrimSpace(value[:start])
	email = value[start+2 : end]
	if name == "" || email == "" {
		return "", "", fmt.Errorf("invalid ident %q", value)
	}
	return name, email, nil
}
