package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/roie/frigo/internal/metadata"
	"github.com/roie/frigo/internal/testrepo"
)

func TestLocateReportsSelectedHistory(t *testing.T) {
	parent := t.TempDir()
	mainRoot := filepath.Join(parent, "main repo é 日本")
	testrepo.Run(t, parent, "init", "--quiet", mainRoot)
	testrepo.Run(t, mainRoot, "config", "user.name", "Frigo Test")
	testrepo.Run(t, mainRoot, "config", "user.email", "frigo@example.invalid")
	testrepo.Write(t, mainRoot, "README.md", "main\n")
	testrepo.CommitAll(t, mainRoot, "initial", "README.md")
	linkedRoot := filepath.Join(parent, "linked tree é")
	testrepo.Run(t, mainRoot, "worktree", "add", "-q", "-b", "locate-test", linkedRoot)
	commonDir := filepath.Join(filepath.Clean(testrepo.Output(t, mainRoot, "rev-parse", "--show-toplevel")), ".git")

	for _, root := range []string{linkedRoot, mainRoot} {
		assertLocate(t, root, commonDir, "", "not initialized\n")
		testrepo.Write(t, root, "notes.md", "notes\n")
		if got := invoke(t, root, "add", "notes.md"); got.code != 0 {
			t.Fatalf("add: %+v", got)
		}
		if got := invoke(t, root, "commit", "-a", "-m", "notes"); got.code != 0 {
			t.Fatalf("commit: %+v", got)
		}
	}
	mainHistory := filepath.Join(commonDir, "frigo", "history.git")
	assertLocate(t, mainRoot, commonDir, mainHistory+"\x00", mainHistory+"\n")

	gitDir := testrepo.Output(t, linkedRoot, "rev-parse", "--absolute-git-dir")
	id, err := metadata.LoadPointer(filepath.Join(gitDir, "frigo-id"))
	if err != nil {
		t.Fatal(err)
	}
	linkedHistory := filepath.Join(commonDir, "frigo", "worktrees", id, "history.git")
	assertLocate(t, linkedRoot, commonDir, linkedHistory+"\x00", linkedHistory+"\n")

	for _, history := range []string{mainHistory, linkedHistory} {
		if !filepath.IsAbs(history) || (runtime.GOOS == "windows" && strings.Contains(history, "/")) {
			t.Fatalf("history path %q is not an absolute platform path", history)
		}
		if bare := testrepo.Output(t, parent, "--git-dir="+history, "rev-parse", "--is-bare-repository"); bare != "true" {
			t.Fatalf("%s is not a bare repository: %q", history, bare)
		}
	}
}

func TestLocateRejectsInvalidSelection(t *testing.T) {
	t.Run("incomplete", func(t *testing.T) {
		root := testrepo.Init(t)
		testrepo.Write(t, root, "notes.md", "notes\n")
		if got := invoke(t, root, "add", "notes.md"); got.code != 0 {
			t.Fatalf("add: %+v", got)
		}
		if err := os.Remove(filepath.Join(root, ".git", "frigo", "registry.json")); err != nil {
			t.Fatal(err)
		}
		assertLocateFails(t, root, filepath.Join(root, ".git"), "incomplete")
	})

	mainRoot := testrepo.Init(t)
	testrepo.Write(t, mainRoot, "README.md", "main\n")
	testrepo.CommitAll(t, mainRoot, "initial", "README.md")
	commonDir := filepath.Join(mainRoot, ".git")
	linked := func(name string) (string, string) {
		root := filepath.Join(t.TempDir(), name)
		testrepo.Run(t, mainRoot, "worktree", "add", "-q", "-b", name, root)
		testrepo.Write(t, root, "notes.md", "notes\n")
		if got := invoke(t, root, "add", "notes.md"); got.code != 0 {
			t.Fatalf("add: %+v", got)
		}
		return root, filepath.Join(testrepo.Output(t, root, "rev-parse", "--absolute-git-dir"), "frigo-id")
	}

	t.Run("dangling pointer", func(t *testing.T) {
		root, pointer := linked("dangling")
		id, err := metadata.GenerateID()
		if err != nil {
			t.Fatal(err)
		}
		replacePointer(t, pointer, id)
		assertLocateFails(t, root, commonDir, "linked frigo store")
	})
	t.Run("conflicting pointer", func(t *testing.T) {
		root, pointer := linked("conflicting")
		_, sibling := linked("sibling")
		id, err := metadata.LoadPointer(sibling)
		if err != nil {
			t.Fatal(err)
		}
		replacePointer(t, pointer, id)
		assertLocateFails(t, root, commonDir, "disagrees")
	})
	t.Run("moved worktree", func(t *testing.T) {
		root, _ := linked("moved")
		moved := root + "-moved"
		if err := os.Rename(root, moved); err != nil {
			t.Fatal(err)
		}
		testrepo.Run(t, mainRoot, "worktree", "repair", moved)
		assertLocateFails(t, moved, commonDir, "frigo doctor --repair")
	})
	t.Run("outside worktree", func(t *testing.T) {
		dir := t.TempDir()
		assertLocateFails(t, dir, dir, "not inside a Git worktree")
	})
	t.Run("bare repository", func(t *testing.T) {
		dir := t.TempDir()
		testrepo.Run(t, dir, "init", "--bare", "--quiet")
		assertLocateFails(t, dir, dir, "not inside a Git worktree")
	})
}

func TestLocateRejectsUnsupportedForms(t *testing.T) {
	root := testrepo.Init(t)
	for _, args := range [][]string{
		{"locate", "--porcelain=v2", "-z"},
		{"locate", "--porcelain=v1"},
		{"locate", "-z"},
		{"locate", "--porcelain=v1", "-z", "extra"},
		{"locate", "extra"},
	} {
		got := invoke(t, root, args...)
		if got.code != 2 || got.stdout != "" || !strings.Contains(got.stderr, "Usage: frigo locate") {
			t.Fatalf("%q: %+v", args, got)
		}
	}
}

func assertLocate(t *testing.T, root, gitDir, machine, human string) {
	t.Helper()
	before := snapshotTree(t, gitDir)
	assertMachineBytes(t, root, []byte(machine), "locate", "--porcelain=v1", "-z")
	if got := invoke(t, root, "locate"); got.code != 0 || got.stderr != "" || got.stdout != human {
		t.Fatalf("human locate: %+v, want %q", got, human)
	}
	assertTreeUnchanged(t, gitDir, before)
}

func assertLocateFails(t *testing.T, root, gitDir, message string) {
	t.Helper()
	before := snapshotTree(t, gitDir)
	got := invoke(t, root, "locate", "--porcelain=v1", "-z")
	if got.code != 1 || got.stdout != "" || !strings.Contains(got.stderr, message) {
		t.Fatalf("locate: %+v, want stderr containing %q", got, message)
	}
	assertTreeUnchanged(t, gitDir, before)
}

func replacePointer(t *testing.T, pointer, id string) {
	t.Helper()
	original, err := metadata.LoadPointer(pointer)
	if err != nil {
		t.Fatal(err)
	}
	if err := metadata.SavePointer(pointer, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := metadata.SavePointer(pointer, original); err != nil {
			t.Error(err)
		}
	})
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		state := info.Mode().String()
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			state += " -> " + target
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			state += " " + string(data)
		}
		snapshot[path] = state
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func assertTreeUnchanged(t *testing.T, root string, want map[string]string) {
	t.Helper()
	got := snapshotTree(t, root)
	for path, state := range want {
		if got[path] != state {
			t.Errorf("%s changed: %q, want %q", path, got[path], state)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("%s was created", path)
		}
	}
}
