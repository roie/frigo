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

func TestGit3Defaults(t *testing.T) {
	help, err := exec.CommandContext(t.Context(), "git", "init", "-h").CombinedOutput()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 129 {
			t.Fatalf("git init -h: %v\n%s", err, help)
		}
	}
	var refFormatEnv, showRefFormat string
	switch {
	case strings.Contains(string(help), "--ref-storage-format"):
		refFormatEnv, showRefFormat = "GIT_DEFAULT_REF_STORAGE_FORMAT", "--show-ref-storage-format"
	case strings.Contains(string(help), "--ref-format"):
		refFormatEnv, showRefFormat = "GIT_DEFAULT_REF_FORMAT", "--show-ref-format"
	default:
		t.Skip("Git does not support reftable")
	}

	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[safe]\n\tbareRepository = explicit\n[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_DEFAULT_HASH", "sha256")
	t.Setenv(refFormatEnv, "reftable")

	for _, name := range []string{"main", "linked", "existing files history"} {
		t.Run(name, func(t *testing.T) {
			var ws *Workspace
			var root string
			if name == "linked" {
				ws, _, root = newLinkedWorkspace(t)
			} else {
				ws, root = newBareWorkspace(t)
			}
			if got := testrepo.Output(t, root, "rev-parse", "--show-object-format", showRefFormat); got != "sha256\nreftable" {
				t.Fatalf("project formats = %q, want SHA-256 and reftable", got)
			}

			ctx := t.Context()
			const path = "private.txt"
			legacy := name == "existing files history"
			if legacy {
				t.Setenv(refFormatEnv, "files")
			}
			testrepo.Write(t, root, path, "first\n")
			if _, err := ws.Add(ctx, []string{path}); err != nil {
				t.Fatal(err)
			}
			first, err := ws.Commit(ctx, CommitOptions{Message: "first", Paths: []string{path}})
			if err != nil || !first.Committed {
				t.Fatalf("first commit = %+v, %v", first, err)
			}
			if legacy {
				t.Setenv(refFormatEnv, "reftable")
			}

			testrepo.Write(t, root, path, "second\n")
			if got, err := ws.StatusPorcelain(ctx, nil); err != nil || string(got) != " M private.txt\x00" {
				t.Fatalf("status = %q, %v", got, err)
			}
			if got, err := ws.DiffPatch(ctx, nil); err != nil || !strings.Contains(string(got), "-first\n+second\n") {
				t.Fatalf("diff = %q, %v", got, err)
			}
			second, err := ws.Commit(ctx, CommitOptions{Message: "second", Paths: []string{path}})
			if err != nil || !second.Committed {
				t.Fatalf("second commit = %+v, %v", second, err)
			}

			history, initialized, err := ws.Locate(ctx)
			if err != nil || !initialized {
				t.Fatalf("Locate() = %q, %v, %v", history, initialized, err)
			}
			gitDir := "--git-dir=" + history
			if got := testrepo.Output(t, root, gitDir, "rev-parse", "--show-object-format"); got != "sha1" {
				t.Fatalf("history object format = %q, want SHA-1", got)
			}
			if got := testrepo.Output(t, root, gitDir, "rev-parse", showRefFormat); got != "files" {
				t.Fatalf("history ref format = %q, want files", got)
			}
			if got := testrepo.Output(t, root, gitDir, "log", "--format=%s"); got != "second\nfirst" {
				t.Fatalf("history = %q, want both commits", got)
			}
			if got := testrepo.Output(t, root, "status", "--porcelain"); got != "" {
				t.Fatalf("private history changed project status: %q", got)
			}
		})
	}
}
