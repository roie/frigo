package frigo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roie/frigo/internal/testrepo"
)

func TestPrivateHistoryGitDefaults(t *testing.T) {
	help, err := exec.CommandContext(t.Context(), "git", "init", "-h").CombinedOutput()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 129 {
			t.Fatalf("git init -h: %v\n%s", err, help)
		}
	}
	if !strings.Contains(string(help), "--object-format") {
		t.Skip("Git cannot select an object format")
	}
	var refFormatEnv, showRefFormat string
	switch {
	case strings.Contains(string(help), "--ref-storage-format"):
		refFormatEnv, showRefFormat = "GIT_DEFAULT_REF_STORAGE_FORMAT", "--show-ref-storage-format"
	case strings.Contains(string(help), "--ref-format"):
		refFormatEnv, showRefFormat = "GIT_DEFAULT_REF_FORMAT", "--show-ref-format"
	}

	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[safe]\n\tbareRepository = explicit\n[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	for _, tt := range []struct {
		name, hash, refs string
		linked           bool
	}{
		{"sha1 files", "sha1", "files", true},
		{"sha256 files", "sha256", "files", false},
		{"sha256 reftable", "sha256", "reftable", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.refs == "reftable" && refFormatEnv == "" {
				t.Skip("Git does not support reftable")
			}
			otherHash := "sha1"
			if tt.hash == "sha1" {
				otherHash = "sha256"
			}
			t.Setenv("GIT_DEFAULT_HASH", otherHash)
			if refFormatEnv != "" {
				t.Setenv(refFormatEnv, "files")
			}
			var ws *Workspace
			var root string
			if tt.linked {
				ws, _, root = newLinkedWorkspace(t)
			} else {
				ws, root = newBareWorkspace(t)
			}
			t.Setenv("GIT_DEFAULT_HASH", tt.hash)
			if refFormatEnv != "" {
				t.Setenv(refFormatEnv, tt.refs)
			}

			ctx := t.Context()
			const path = "private.txt"
			testrepo.Write(t, root, path, "first\n")
			if _, err := ws.Add(ctx, []string{path}); err != nil {
				t.Fatal(err)
			}
			if got, err := ws.StatusPorcelain(ctx, []string{path}); err != nil || string(got) != " A private.txt\x00" {
				t.Fatalf("unborn status = %q, %v", got, err)
			}
			first, err := ws.Commit(ctx, CommitOptions{Message: "first", Paths: []string{path}})
			if err != nil || !first.Committed {
				t.Fatalf("first commit = %+v, %v", first, err)
			}

			gitDir := "--git-dir=" + ws.repo.HistoryDir
			firstOID := testrepo.Output(t, root, gitDir, "rev-parse", "HEAD")
			t.Setenv("GIT_DEFAULT_HASH", otherHash)
			if refFormatEnv != "" && tt.refs == "files" {
				t.Setenv(refFormatEnv, "reftable")
			} else if refFormatEnv != "" {
				t.Setenv(refFormatEnv, "files")
			}
			testrepo.Write(t, root, "other.txt", "other\n")
			if _, err := ws.Add(ctx, []string{"other.txt"}); err != nil {
				t.Fatal(err)
			}
			testrepo.Write(t, root, path, "second\n")
			if got, err := ws.StatusPorcelain(ctx, []string{path}); err != nil || string(got) != " M private.txt\x00" {
				t.Fatalf("status = %q, %v", got, err)
			}
			if got, err := ws.DiffPatch(ctx, []string{path}); err != nil || !strings.Contains(string(got), "-first\n+second\n") {
				t.Fatalf("diff = %q, %v", got, err)
			}
			second, err := ws.Commit(ctx, CommitOptions{Message: "second", Paths: []string{path}})
			if err != nil || !second.Committed {
				t.Fatalf("second commit = %+v, %v", second, err)
			}

			before := snapshotManagedTree(t, ws.repo.HistoryDir)
			history, initialized, err := ws.Locate(ctx)
			if err != nil || !initialized || history != ws.repo.HistoryDir {
				t.Fatalf("Locate() = %q, %v, %v", history, initialized, err)
			}
			if got := testrepo.Output(t, root, gitDir, "rev-parse", "--show-object-format"); got != tt.hash {
				t.Fatalf("history object format = %q, want %s", got, tt.hash)
			}
			if showRefFormat != "" {
				if got := testrepo.Output(t, root, gitDir, "rev-parse", showRefFormat); got != tt.refs {
					t.Fatalf("history ref format = %q, want %s", got, tt.refs)
				}
			}
			head := testrepo.Output(t, root, gitDir, "rev-parse", "HEAD")
			if parent := testrepo.Output(t, root, gitDir, "rev-parse", head+"^"); parent != firstOID {
				t.Fatalf("history parent = %q, want %s", parent, firstOID)
			}
			if got := gitRead(t, root, nil, gitDir, "cat-file", "blob", head+":"+path); got != "second\n" {
				t.Fatalf("history blob = %q, want second revision", got)
			}
			assertManagedTreeUnchanged(t, history, before)
			if got := testrepo.Output(t, root, "status", "--porcelain"); got != "" {
				t.Fatalf("private history changed project status: %q", got)
			}
		})
	}
}
