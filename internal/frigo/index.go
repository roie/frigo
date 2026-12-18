package frigo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/roie/frigo/internal/git"
)

var (
	createTemporaryIndex = os.CreateTemp
	closeTemporaryIndex  = func(file *os.File) error { return file.Close() }
	removeTemporaryIndex = os.Remove
)

type historyBase struct {
	OID    string
	Exists bool
}

func (w *Workspace) withTemporaryIndexAt(ctx context.Context, base historyBase, intentPaths []string, fn func(client git.Client) error) (returnErr error) {
	file, err := createTemporaryIndex(w.repo.FrigoDir, "temporary-index-*")
	if err != nil {
		return fmt.Errorf("allocate temporary index: %w", err)
	}
	name := file.Name()
	defer func() {
		if err := removeTemporaryIndex(name); err != nil && !os.IsNotExist(err) {
			returnErr = errors.Join(returnErr, fmt.Errorf("remove temporary index: %w", err))
		}
	}()

	if err := closeTemporaryIndex(file); err != nil {
		return fmt.Errorf("close temporary index: %w", err)
	}
	if err := removeTemporaryIndex(name); err != nil {
		return fmt.Errorf("remove temporary index: %w", err)
	}

	client := w.git.WithEnv("GIT_INDEX_FILE="+name, "GIT_ATTR_NOSYSTEM=1")
	args := []string{"read-tree", "--empty"}
	if base.Exists {
		args = []string{"read-tree", base.OID}
	}
	if _, err := w.privateOutput(ctx, client, args...); err != nil {
		return fmt.Errorf("seed temporary index: %w", err)
	}
	if len(intentPaths) > 0 {
		args := append([]string{"add", "--force", "-N", "--"}, intentPaths...)
		if _, err := w.privateOutput(ctx, client, args...); err != nil {
			return err
		}
	}
	return fn(client)
}

func (w *Workspace) validateCommitIndex(ctx context.Context, client git.Client) error {
	entries, err := w.privateOutputBytes(ctx, client, "ls-files", "--stage", "-z")
	if err != nil {
		return fmt.Errorf("inspect staged frigo paths: %w", err)
	}
	for entry := range bytes.SplitSeq(entries, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		header, path, ok := bytes.Cut(entry, []byte{'\t'})
		if !ok {
			return fmt.Errorf("invalid staged frigo entry %q", entry)
		}
		if err := validatePathText(string(path)); err != nil {
			return err
		}
		if bytes.HasPrefix(header, []byte("160000 ")) {
			return fmt.Errorf("cannot save %q: nested Git repository contents are not stored by frigo", path)
		}
	}
	return nil
}

func (w *Workspace) comparisonOID(ctx context.Context, base historyBase) (string, error) {
	if base.Exists {
		return base.OID, nil
	}
	oid, err := w.privateOutputBytesWithInput(ctx, w.git, nil, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return "", fmt.Errorf("resolve empty frigo history base: %w", err)
	}
	return strings.TrimSpace(string(oid)), nil
}

func (w *Workspace) historicalComparisonOID(ctx context.Context, commitOID string) (string, error) {
	client := w.git.WithEnv("GIT_ATTR_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1")
	output, err := w.privateOutput(ctx, client, "rev-list", "--parents", "--max-count=1", commitOID, "--")
	if err != nil {
		return "", fmt.Errorf("read parents for frigo commit %s: %w", commitOID, err)
	}
	fields := strings.Fields(output)
	if len(fields) == 0 || fields[0] != commitOID {
		return "", fmt.Errorf("invalid parent record for frigo commit %s", commitOID)
	}
	if len(fields) > 1 {
		return fields[1], nil
	}
	return w.comparisonOID(ctx, historyBase{})
}

func (w *Workspace) statusAtOID(ctx context.Context, client git.Client, oid string, args ...string) (string, error) {
	var output string
	err := w.withPinnedStatus(ctx, client, oid, func(commandArgs []string) error {
		var err error
		output, err = w.privateOutput(ctx, client, append(commandArgs, args...)...)
		return err
	})
	if err != nil {
		return "", err
	}
	return output, nil
}

func (w *Workspace) statusAtOIDBytes(ctx context.Context, client git.Client, oid string, args ...string) ([]byte, error) {
	var output []byte
	err := w.withPinnedStatus(ctx, client, oid, func(commandArgs []string) error {
		var err error
		output, err = w.privateOutputBytes(ctx, client, append(commandArgs, args...)...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return output, nil
}

func (w *Workspace) withPinnedStatus(ctx context.Context, client git.Client, oid string, run func(commandArgs []string) error) (returnErr error) {
	gitDir, err := os.MkdirTemp(w.repo.FrigoDir, "temporary-git-dir-*")
	if err != nil {
		return fmt.Errorf("allocate pinned frigo status directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(gitDir); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("remove pinned frigo status directory: %w", err))
		}
	}()

	const unbornRef = "refs/worktree/frigo-status"
	for filename, contents := range map[string]string{
		"commondir": w.repo.HistoryDir + "\n",
		"HEAD":      "ref: " + unbornRef + "\n",
	} {
		if err := os.WriteFile(filepath.Join(gitDir, filename), []byte(contents), 0o600); err != nil {
			return fmt.Errorf("write pinned frigo %s: %w", filename, err)
		}
	}
	if err := os.Mkdir(filepath.Join(gitDir, "reftable"), 0o700); err != nil {
		return fmt.Errorf("create pinned frigo reftable directory: %w", err)
	}
	gitDirArg := "--git-dir=" + gitDir
	pin := []string{"symbolic-ref", "HEAD", unbornRef}
	if oid != "" {
		pin = []string{"update-ref", "--no-deref", "HEAD", oid}
	}
	if _, err := w.privateOutput(ctx, client, append([]string{gitDirArg}, pin...)...); err != nil {
		return fmt.Errorf("pin frigo status HEAD: %w", err)
	}
	return run([]string{gitDirArg})
}

func (w *Workspace) resolveHistoryBase(ctx context.Context) (historyBase, error) {
	oid, err := w.privateOutput(ctx, w.git.WithEnv("GIT_ATTR_NOSYSTEM=1"), "rev-parse", "--verify", "--quiet", "HEAD")
	if err == nil {
		return historyBase{OID: oid, Exists: true}, nil
	}
	if code, ok := git.ExitCode(err); ok && code == 1 {
		return historyBase{}, nil
	}
	return historyBase{}, fmt.Errorf("inspect frigo history: %w", err)
}

func (w *Workspace) hasHead(ctx context.Context) (bool, error) {
	base, err := w.resolveHistoryBase(ctx)
	return base.Exists, err
}
