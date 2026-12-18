package frigo

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/roie/frigo/internal/git"
)

func (w *Workspace) Restore(ctx context.Context, rawPaths []string) ([]string, error) {
	var result []string
	err := w.withLock(ctx, "restore", func() error {
		var err error
		result, err = w.restoreLocked(ctx, rawPaths)
		return err
	})
	return result, err
}

func (w *Workspace) restoreLocked(ctx context.Context, rawPaths []string) ([]string, error) {
	owned, err := w.loadSeparatedRegistry(ctx)
	if err != nil {
		return nil, err
	}
	paths, err := w.resolveScopedPaths(rawPaths, owned)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return []string{}, nil
	}

	base, err := w.resolveHistoryBase(ctx)
	if err != nil {
		return nil, err
	}
	if !base.Exists {
		return nil, fmt.Errorf("no saved history")
	}

	for _, candidate := range paths {
		output, err := w.privateOutputBytes(ctx, w.git, "ls-tree", "-r", "-z", "--name-only", base.OID, "--", candidate)
		if err != nil {
			return nil, fmt.Errorf("inspect saved path %s: %w", candidate, err)
		}
		if len(output) == 0 {
			return nil, fmt.Errorf("%s has no saved version", candidate)
		}
		for path := range bytes.SplitSeq(output[:len(output)-1], []byte{0}) {
			if err := checkRestoreDestination(w.repo.Root, string(path)); err != nil {
				return nil, err
			}
		}
	}

	if err := w.withTemporaryIndexAt(ctx, base, nil, func(client git.Client) error {
		args := append([]string{"restore", "--source=" + base.OID, "--worktree", "--"}, paths...)
		if _, err := w.privateOutput(ctx, client, args...); err != nil {
			return fmt.Errorf("restore frigo paths: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return paths, nil
}

func checkRestoreDestination(root, path string) error {
	filename := root
	for {
		component, rest, parent := strings.Cut(path, "/")
		filename = filepath.Join(filename, component)
		info, err := os.Lstat(filename)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect restore destination %q: %w", filename, err)
		}
		if parent != info.IsDir() {
			return fmt.Errorf("cannot restore through a file/directory conflict at %q; move it aside first", filename)
		}
		if !parent {
			return nil
		}
		path = rest
	}
}
