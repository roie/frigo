package frigo

import (
	"context"
	"errors"
	"fmt"

	"github.com/roie/frigo/internal/git"
)

var errNotInitialized = errors.New("frigo metadata is not initialized")

// Locate returns the selected history repository without changing metadata.
// It reports false when Frigo is not initialized for this worktree.
func (w *Workspace) Locate(ctx context.Context) (string, bool, error) {
	var path string
	err := w.withLock(ctx, "locate", func() error {
		if err := w.ensureLayout(ctx, false); err != nil {
			return err
		}
		if _, err := w.loadRegistryFile(); err != nil {
			return err
		}
		if err := w.inspectHistory(ctx); err != nil {
			return err
		}
		extensions, err := w.privateOutput(ctx, w.git, "config", "--local", "--get-regexp", `^extensions\.`)
		if err != nil {
			if code, ok := git.ExitCode(err); !ok || code != 1 {
				return fmt.Errorf("read frigo history repository extensions: %w", err)
			}
		} else {
			return fmt.Errorf("frigo locate v1 requires history that Git 2.23 can read; found repository extensions %q", extensions)
		}
		path = w.repo.HistoryDir
		return nil
	})
	if errors.Is(err, errNotInitialized) {
		return "", false, nil
	}
	return path, err == nil, err
}
