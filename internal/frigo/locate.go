package frigo

import (
	"context"
	"errors"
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
		path = w.repo.HistoryDir
		return nil
	})
	if errors.Is(err, errNotInitialized) {
		return "", false, nil
	}
	return path, err == nil, err
}
