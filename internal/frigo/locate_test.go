package frigo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/roie/frigo/internal/testrepo"
)

func TestLocateContractReads(t *testing.T) {
	ws, root := workspaceWithOwnership(t, "docs")
	ctx := context.Background()
	assertUnbornHistory(t, ws)
	testrepo.Write(t, root, "docs/a.md", "first\n")
	testrepo.Write(t, root, "docs/b.bin", "\x00\xff\n")
	saveForTest(t, ws, "first")
	testrepo.Write(t, root, "docs/a.md", "second\n")
	saveForTest(t, ws, "second")

	history, initialized, err := ws.Locate(ctx)
	if err != nil || !initialized {
		t.Fatalf("Locate() = %q, %v, %v", history, initialized, err)
	}
	wantLog, err := ws.LogPorcelain(ctx, LogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantChanges, err := ws.ShowNameStatus(ctx, "HEAD", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantBlobs := map[string][]byte{}
	for _, path := range []string{"docs/a.md", "docs/b.bin"} {
		if wantBlobs[path], err = ws.ShowBlob(ctx, "HEAD", path); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshotManagedTree(t, history)

	other := testrepo.Init(t)
	testrepo.Write(t, other, "other.md", "other\n")
	testrepo.CommitAll(t, other, "other", "other.md")
	otherGit := filepath.Join(other, ".git")
	hostile := append(os.Environ(),
		"GIT_DIR="+otherGit,
		"GIT_COMMON_DIR="+otherGit,
		"GIT_INDEX_FILE="+filepath.Join(otherGit, "index"),
		"GIT_OBJECT_DIRECTORY="+filepath.Join(otherGit, "objects"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(otherGit, "objects"),
		"GIT_NAMESPACE=hostile",
	)
	scrubbed := []string{"GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0", "GIT_ATTR_NOSYSTEM=1"}
	local := strings.Fields(gitRead(t, root, nil, "rev-parse", "--local-env-vars"))
	for _, entry := range hostile {
		name, _, _ := strings.Cut(entry, "=")
		if name != "GIT_NAMESPACE" && !slices.Contains(local, name) {
			scrubbed = append(scrubbed, entry)
		}
	}

	read := func(args ...string) string {
		return gitRead(t, root, scrubbed, append([]string{"--git-dir=" + history}, args...)...)
	}
	head := strings.TrimSuffix(read("rev-parse", "--verify", "HEAD^{commit}"), "\n")
	unscrubbed := exec.Command("git", "--git-dir="+history, "cat-file", "-e", head)
	unscrubbed.Env = hostile
	if unscrubbed.Run() == nil {
		t.Fatal("hostile environment did not redirect the unscrubbed read")
	}

	if got := read("log", "-z", "--no-decorate", "--no-show-signature", "--format="+commitRecordFormat, head); got != string(wantLog) {
		t.Fatalf("log = %q, want frigo log %q", got, wantLog)
	}
	if !bytes.HasPrefix(wantLog, []byte(head+"\x00")) {
		t.Fatalf("pinned HEAD %s does not start frigo log %q", head, wantLog)
	}
	if got := read("rev-list", "--count", head); got != "2\n" {
		t.Fatalf("rev-list --count = %q", got)
	}
	if got := read("diff-tree", "-r", "-z", "--no-commit-id", "--name-status", "--no-renames", "--no-ext-diff", "--no-textconv", head, "--"); got != string(wantChanges) {
		t.Fatalf("diff-tree = %q, want frigo show %q", got, wantChanges)
	}
	for path, wantBlob := range wantBlobs {
		if got := read("cat-file", "blob", head+":"+path); got != string(wantBlob) {
			t.Fatalf("cat-file %s = %q, want %q", path, got, wantBlob)
		}
	}
	if got := read("ls-tree", "-r", "-z", "--name-only", head, "--"); got != "docs/a.md\x00docs/b.bin\x00" {
		t.Fatalf("ls-tree = %q", got)
	}
	if got := read("show", "--no-ext-diff", "--no-textconv", "--no-show-signature", "--no-color", "--format=%H", head, "--"); !strings.HasPrefix(got, head+"\n") || !strings.Contains(got, "+second\n") {
		t.Fatalf("show = %q", got)
	}
	assertManagedTreeUnchanged(t, history, before)
}

func TestLocateInitializesSHA1UnderSHA256Default(t *testing.T) {
	ws, _, root := newLinkedWorkspace(t)
	t.Setenv("GIT_DEFAULT_HASH", "sha256")
	testrepo.Write(t, root, "private.txt", "private\n")
	if _, err := ws.Add(t.Context(), []string{"private.txt"}); err != nil {
		t.Fatal(err)
	}
	history, initialized, err := ws.Locate(t.Context())
	if err != nil || !initialized {
		t.Fatalf("Locate() = %q, %v, %v", history, initialized, err)
	}
	got := gitRead(t, root, nil, "--git-dir="+history, "hash-object", "-t", "blob", "--stdin")
	if len(strings.TrimSpace(got)) != 40 {
		t.Fatalf("history blob ID = %q, want a SHA-1 ID", got)
	}
}

func TestLocateRejectsHistoryWithRepositoryExtensions(t *testing.T) {
	for _, tt := range []struct{ name, option, extension string }{
		{"sha256", "--object-format=sha256", "sha256"},
		{"reftable", "--ref-format=reftable", "reftable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ws, _ := workspaceWithOwnership(t, "docs")
			root := filepath.Dir(ws.repo.HistoryDir)
			history := filepath.Join(root, tt.name+".git")
			cmd := exec.Command("git", "init", "--bare", tt.option, history)
			if out, err := cmd.CombinedOutput(); err != nil {
				if strings.Contains(string(out), "unknown option") {
					t.Skipf("Git does not support %s", tt.option)
				}
				t.Fatalf("initialize %s history: %v: %s", tt.name, err, out)
			}
			if err := os.Rename(ws.repo.HistoryDir, filepath.Join(root, "original.git")); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(history, ws.repo.HistoryDir); err != nil {
				t.Fatal(err)
			}
			if path, initialized, err := ws.Locate(t.Context()); path != "" || initialized || err == nil || !strings.Contains(err.Error(), tt.extension) {
				t.Fatalf("Locate() = %q, %v, %v; want incompatible-format error", path, initialized, err)
			}
		})
	}
}

func assertUnbornHistory(t *testing.T, ws *Workspace) {
	t.Helper()
	history, initialized, err := ws.Locate(context.Background())
	if err != nil || !initialized {
		t.Fatalf("Locate() = %q, %v, %v", history, initialized, err)
	}
	output, err := exec.Command("git", "--git-dir="+history, "rev-parse", "--verify", "--quiet", "HEAD^{commit}").Output()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 1 || len(output) != 0 {
		t.Fatalf("unborn HEAD rev-parse = %q, %v; want exit 1 and no output", output, err)
	}
	log, err := ws.LogPorcelain(context.Background(), LogOptions{})
	if err != nil || len(log) != 0 {
		t.Fatalf("unborn frigo log = %q, %v; want zero bytes", log, err)
	}
}

func gitRead(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, stderr.Bytes())
	}
	return string(output)
}
