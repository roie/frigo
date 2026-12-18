package frigo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gitpkg "github.com/roie/frigo/internal/git"
	"github.com/roie/frigo/internal/metadata"
	"github.com/roie/frigo/internal/registry"
	"github.com/roie/frigo/internal/repository"
	"github.com/roie/frigo/internal/testrepo"
)

func TestLinkedStoreUsesStableCommonHistory(t *testing.T) {
	ws, mainRoot, linkedRoot := newLinkedWorkspace(t)
	testrepo.Write(t, linkedRoot, "PLAN.md", "private\n")

	if _, err := ws.Add(context.Background(), []string{"PLAN.md"}); err != nil {
		t.Fatalf("Add() error = %v", err)
	}

	id, err := metadata.LoadPointer(ws.repo.WorktreeIDPath)
	if err != nil {
		t.Fatalf("LoadPointer() error = %v", err)
	}
	store := filepath.Join(mainRoot, ".git", "frigo", "worktrees", id)
	if got := ws.repo.FrigoDir; got != store {
		t.Fatalf("FrigoDir = %q, want stable store %q", got, store)
	}
	manifest, err := metadata.Load(filepath.Join(store, "manifest.json"))
	if err != nil {
		t.Fatalf("Load(manifest) error = %v", err)
	}
	if manifest.ID != id {
		t.Fatalf("manifest ID = %q, want pointer ID %q", manifest.ID, id)
	}
	if manifest.WorktreePath != linkedRoot {
		t.Fatalf("manifest worktree path = %q, want %q", manifest.WorktreePath, linkedRoot)
	}
	if got := testrepo.Output(t, linkedRoot, "--git-dir="+filepath.Join(store, "history.git"), "rev-parse", "--is-bare-repository"); got != "true" {
		t.Fatalf("history bare state = %q, want true", got)
	}
	if _, err := os.Lstat(filepath.Join(ws.repo.GitDir, "frigo")); !os.IsNotExist(err) {
		t.Fatalf("legacy linked metadata exists: %v", err)
	}
}

func TestLinkedStoreInitializationReusesAssociation(t *testing.T) {
	ws, _, _ := newLinkedWorkspace(t)
	ctx := context.Background()
	if err := ws.withLock(ctx, "test initialize", func() error {
		return ws.ensureLayout(ctx, true)
	}); err != nil {
		t.Fatalf("first ensureLayout() error = %v", err)
	}
	firstID, err := metadata.LoadPointer(ws.repo.WorktreeIDPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := ws.withLock(ctx, "test initialize again", func() error {
		return ws.ensureLayout(ctx, true)
	}); err != nil {
		t.Fatalf("second ensureLayout() error = %v", err)
	}
	secondID, err := metadata.LoadPointer(ws.repo.WorktreeIDPath)
	if err != nil {
		t.Fatal(err)
	}
	if firstID != secondID {
		t.Fatalf("pointer changed from %q to %q", firstID, secondID)
	}
	entries, err := os.ReadDir(ws.repo.LinkedStoresDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != firstID {
		t.Fatalf("linked stores = %v, want only %q", entryNames(entries), firstID)
	}
}

func TestLinkedStoreAllowsMainInitializationAfterLinkedStableStore(t *testing.T) {
	linkedWS, mainRoot, _ := initializedLinkedWorkspace(t)
	id := linkedWorkspaceID(t, linkedWS)
	testrepo.Write(t, mainRoot, "main.local", "main\n")
	mainRepo, err := repository.Discover(context.Background(), gitpkg.Client{Path: "git"}, mainRoot)
	if err != nil {
		t.Fatal(err)
	}
	mainWS := NewWorkspace(mainRepo, gitpkg.Client{Path: "git"}, mainRoot)

	if _, err := mainWS.Add(context.Background(), []string{"main.local"}); err != nil {
		t.Fatalf("main Add() after linked initialization error = %v", err)
	}
	if _, err := registry.Load(mainWS.repo.RegistryPath); err != nil {
		t.Fatalf("main registry missing: %v", err)
	}
	assertValidLinkedStore(t, linkedWS)
	if got, err := metadata.LoadPointer(linkedWS.repo.WorktreeIDPath); err != nil || got != id {
		t.Fatalf("linked pointer = %q, %v; want unchanged %q", got, err, id)
	}
}

func TestLinkedStoreMainRollbackPreservesPreexistingLinkedHistory(t *testing.T) {
	linkedWS, mainRoot, _ := initializedLinkedWorkspace(t)
	id := linkedWorkspaceID(t, linkedWS)
	testrepo.Write(t, mainRoot, "main.local", "main\n")
	mainRepo, err := repository.Discover(context.Background(), gitpkg.Client{Path: "git"}, mainRoot)
	if err != nil {
		t.Fatal(err)
	}
	mainWS := NewWorkspace(mainRepo, gitpkg.Client{Path: "git"}, mainRoot)
	injected := errors.New("main registry save failed")
	oldSave := saveRegistry
	saveRegistry = func(string, registry.Registry) error { return injected }
	t.Cleanup(func() { saveRegistry = oldSave })

	if _, err := mainWS.Add(context.Background(), []string{"main.local"}); !errors.Is(err, injected) {
		t.Fatalf("main Add() error = %v, want injected save failure", err)
	}
	assertValidLinkedStore(t, linkedWS)
	if got, err := metadata.LoadPointer(linkedWS.repo.WorktreeIDPath); err != nil || got != id {
		t.Fatalf("linked pointer = %q, %v; want unchanged %q", got, err, id)
	}
	if _, err := os.Lstat(mainWS.repo.HistoryDir); !os.IsNotExist(err) {
		t.Fatalf("partial main history remains after rollback: %v", err)
	}
}

func TestLinkedStoreMainWorktreeKeepsDirectLayout(t *testing.T) {
	ws, root := newBareWorkspace(t)
	testrepo.Write(t, root, "PLAN.md", "private\n")

	if _, err := ws.Add(context.Background(), []string{"PLAN.md"}); err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if got, want := ws.repo.FrigoDir, filepath.Join(root, ".git", "frigo"); got != want {
		t.Fatalf("FrigoDir = %q, want %q", got, want)
	}
	if _, err := os.Lstat(ws.repo.WorktreeIDPath); !os.IsNotExist(err) {
		t.Fatalf("main worktree pointer exists: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(ws.repo.FrigoDir, "manifest.json")); !os.IsNotExist(err) {
		t.Fatalf("main worktree manifest exists: %v", err)
	}
}

func TestUnsupportedLinkedMetadataIsRejectedWithoutMutation(t *testing.T) {
	ws, _, linkedRoot := newLinkedWorkspace(t)
	testrepo.Write(t, linkedRoot, "PLAN.md", "private\n")
	legacy := filepath.Join(ws.repo.GitDir, "frigo")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(legacy, "keep.txt")
	if err := os.WriteFile(marker, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := ws.Add(context.Background(), []string{"PLAN.md"})
	if err == nil || !strings.Contains(err.Error(), "pre-v0.2") {
		t.Fatalf("Add() error = %v, want actionable pre-v0.2 rejection", err)
	}
	contents, readErr := os.ReadFile(marker)
	if readErr != nil || string(contents) != "untouched\n" {
		t.Fatalf("legacy marker = %q, %v; want untouched", contents, readErr)
	}
	if _, statErr := os.Lstat(ws.repo.WorktreeIDPath); !os.IsNotExist(statErr) {
		t.Fatalf("pointer created for unsupported metadata: %v", statErr)
	}
	if _, statErr := os.Lstat(filepath.Join(ws.repo.CommonFrigoDir, "worktrees")); !os.IsNotExist(statErr) {
		t.Fatalf("stable store root created for unsupported metadata: %v", statErr)
	}
}

func TestLinkedStoreRejectsSymlinkAndForeignManagedEntries(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T, *Workspace, string) string
	}{
		{
			name: "pointer symlink",
			setup: func(t *testing.T, ws *Workspace, target string) string {
				t.Helper()
				if err := os.Symlink(target, ws.repo.WorktreeIDPath); err != nil {
					t.Fatal(err)
				}
				return ws.repo.WorktreeIDPath
			},
		},
		{
			name: "pointer foreign file",
			setup: func(t *testing.T, ws *Workspace, _ string) string {
				t.Helper()
				if err := os.WriteFile(ws.repo.WorktreeIDPath, []byte("foreign\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				return ws.repo.WorktreeIDPath
			},
		},
		{
			name: "common store symlink",
			setup: func(t *testing.T, ws *Workspace, target string) string {
				t.Helper()
				if err := os.Symlink(target, ws.repo.CommonFrigoDir); err != nil {
					t.Fatal(err)
				}
				return ws.repo.CommonFrigoDir
			},
		},
		{
			name: "stores symlink",
			setup: func(t *testing.T, ws *Workspace, target string) string {
				t.Helper()
				if err := os.MkdirAll(ws.repo.CommonFrigoDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(ws.repo.CommonFrigoDir, "worktrees")); err != nil {
					t.Fatal(err)
				}
				return filepath.Join(ws.repo.CommonFrigoDir, "worktrees")
			},
		},
		{
			name: "stores foreign file",
			setup: func(t *testing.T, ws *Workspace, _ string) string {
				t.Helper()
				if err := os.MkdirAll(ws.repo.CommonFrigoDir, 0o700); err != nil {
					t.Fatal(err)
				}
				filename := filepath.Join(ws.repo.CommonFrigoDir, "worktrees")
				if err := os.WriteFile(filename, []byte("foreign\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				return filename
			},
		},
		{
			name: "selected store foreign file",
			setup: func(t *testing.T, ws *Workspace, _ string) string {
				t.Helper()
				id := strings.Repeat("9", 32)
				if err := metadata.SavePointer(ws.repo.WorktreeIDPath, id); err != nil {
					t.Fatal(err)
				}
				stores := filepath.Join(ws.repo.CommonFrigoDir, "worktrees")
				if err := os.MkdirAll(stores, 0o700); err != nil {
					t.Fatal(err)
				}
				store := filepath.Join(stores, id)
				if err := os.WriteFile(store, []byte("foreign\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				return store
			},
		},
		{
			name: "selected store symlink",
			setup: func(t *testing.T, ws *Workspace, target string) string {
				t.Helper()
				id := strings.Repeat("a", 32)
				if err := metadata.SavePointer(ws.repo.WorktreeIDPath, id); err != nil {
					t.Fatal(err)
				}
				stores := filepath.Join(ws.repo.CommonFrigoDir, "worktrees")
				if err := os.MkdirAll(stores, 0o700); err != nil {
					t.Fatal(err)
				}
				store := filepath.Join(stores, id)
				if err := os.Symlink(target, store); err != nil {
					t.Fatal(err)
				}
				return store
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws, _, linkedRoot := newLinkedWorkspace(t)
			testrepo.Write(t, linkedRoot, "PLAN.md", "private\n")
			targetDir := t.TempDir()
			target := filepath.Join(targetDir, "target")
			if err := os.WriteFile(target, []byte("untouched\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			managed := tt.setup(t, ws, target)
			managedBefore := snapshotManagedPath(t, managed)

			_, err := ws.Add(context.Background(), []string{"PLAN.md"})
			if err == nil {
				t.Fatal("Add() error = nil, want managed-entry rejection")
			}
			contents, readErr := os.ReadFile(target)
			if readErr != nil || string(contents) != "untouched\n" {
				t.Fatalf("foreign target = %q, %v; want untouched", contents, readErr)
			}
			assertManagedPathUnchanged(t, managed, managedBefore)
		})
	}
}

func TestLinkedStoreRejectsNonemptyPublicAttributesWithoutMutation(t *testing.T) {
	ws, _, linkedRoot := newLinkedWorkspace(t)
	testrepo.Write(t, linkedRoot, "PLAN.md", "private\n")
	if _, err := ws.Add(context.Background(), []string{"PLAN.md"}); err != nil {
		t.Fatal(err)
	}
	foreign := []byte("foreign attributes\n")
	if err := os.WriteFile(ws.repo.AttributesPath, foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(ws.repo.AttributesPath)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	err = ws.withLock(ctx, "test reject foreign public attributes", func() error {
		return ws.ensureLayout(ctx, true)
	})
	if err == nil || !strings.Contains(err.Error(), "attributes") {
		t.Fatalf("ensureLayout() error = %v, want nonempty attributes rejection", err)
	}
	after, statErr := os.Lstat(ws.repo.AttributesPath)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if after.Mode().Type() != before.Mode().Type() {
		t.Fatalf("attributes type = %v, want unchanged %v", after.Mode().Type(), before.Mode().Type())
	}
	contents, readErr := os.ReadFile(ws.repo.AttributesPath)
	if readErr != nil || !slices.Equal(contents, foreign) {
		t.Fatalf("attributes = %q, %v; want exact foreign bytes %q", contents, readErr, foreign)
	}
}

func TestLinkedStoreRejectsNestedHookWithoutMutation(t *testing.T) {
	ws, _, linkedRoot := newLinkedWorkspace(t)
	testrepo.Write(t, linkedRoot, "PLAN.md", "private\n")
	if _, err := ws.Add(context.Background(), []string{"PLAN.md"}); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(ws.repo.HooksDir, "nested", "foreign-hook")
	if err := os.MkdirAll(filepath.Dir(nested), 0o700); err != nil {
		t.Fatal(err)
	}
	foreign := []byte("#!/bin/sh\nexit 1\n")
	if err := os.WriteFile(nested, foreign, 0o700); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(nested)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	err = ws.withLock(ctx, "test reject nested hook", func() error {
		return ws.ensureLayout(ctx, true)
	})
	if err == nil || !strings.Contains(err.Error(), "hooks") {
		t.Fatalf("ensureLayout() error = %v, want nonempty hooks rejection", err)
	}
	after, statErr := os.Lstat(nested)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if after.Mode().Type() != before.Mode().Type() {
		t.Fatalf("nested hook type = %v, want unchanged %v", after.Mode().Type(), before.Mode().Type())
	}
	contents, readErr := os.ReadFile(nested)
	if readErr != nil || !slices.Equal(contents, foreign) {
		t.Fatalf("nested hook = %q, %v; want exact foreign bytes %q", contents, readErr, foreign)
	}
}

func TestLinkedStoreInitIgnoresConfiguredTemplateSymlink(t *testing.T) {
	ws, _, linkedRoot := newLinkedWorkspace(t)
	testrepo.Write(t, linkedRoot, "PLAN.md", "private\n")
	template := t.TempDir()
	templateHooks := filepath.Join(template, "hooks")
	if err := os.MkdirAll(templateHooks, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "foreign-hook")
	if err := os.WriteFile(target, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(templateHooks, "pre-commit")); err != nil {
		t.Fatal(err)
	}
	ws.git = ws.git.WithEnv("GIT_TEMPLATE_DIR=" + template)

	if _, err := ws.Add(context.Background(), []string{"PLAN.md"}); err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	copied := filepath.Join(ws.repo.HistoryDir, "hooks", "pre-commit")
	if _, err := os.Lstat(copied); !os.IsNotExist(err) {
		t.Fatalf("configured template entry exists at %s: %v", copied, err)
	}
	contents, err := os.ReadFile(target)
	if err != nil || string(contents) != "untouched\n" {
		t.Fatalf("template target = %q, %v; want untouched", contents, err)
	}
}

func TestLinkedStoreValidationRejectsPostInitHistorySymlink(t *testing.T) {
	ws, _, _ := newLinkedWorkspace(t)
	target := filepath.Join(t.TempDir(), "foreign")
	if err := os.WriteFile(target, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var injected string
	ws.linkedStoreHook = func(name string) error {
		if name != "linked-store-history" {
			return nil
		}
		if got := testrepo.Output(t, ws.repo.Root, "--git-dir="+ws.repo.HistoryDir, "rev-parse", "--is-bare-repository"); got != "true" {
			t.Fatalf("history callback ran before durable init: bare = %q", got)
		}
		injected = filepath.Join(ws.repo.HistoryDir, "foreign-link")
		return os.Symlink(target, injected)
	}

	ctx := context.Background()
	err := ws.withLock(ctx, "test post-init history validation", func() error {
		return ws.ensureLayout(ctx, true)
	})
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("ensureLayout() error = %v, want post-init history symlink rejection", err)
	}
	info, statErr := os.Lstat(injected)
	if statErr != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("injected history entry type = %v, %v; want unchanged symlink", info, statErr)
	}
	contents, readErr := os.ReadFile(target)
	if readErr != nil || string(contents) != "untouched\n" {
		t.Fatalf("history symlink target = %q, %v; want untouched", contents, readErr)
	}
}

func TestLinkedStoreValidationRejectsAttributesChangedAfterWrite(t *testing.T) {
	ws, _, _ := newLinkedWorkspace(t)
	foreign := []byte("changed after write\n")
	ws.linkedStoreHook = func(name string) error {
		if name != "linked-store-config-commit.gpgSign" {
			return nil
		}
		if got := testrepo.Output(t, ws.repo.Root, "--git-dir="+ws.repo.HistoryDir, "config", "--get", "commit.gpgSign"); got != "false" {
			t.Fatalf("config callback ran before durable write: commit.gpgSign = %q", got)
		}
		return os.WriteFile(ws.repo.AttributesPath, foreign, 0o600)
	}

	ctx := context.Background()
	err := ws.withLock(ctx, "test post-write attributes validation", func() error {
		return ws.ensureLayout(ctx, true)
	})
	if err == nil || !strings.Contains(err.Error(), "attributes") {
		t.Fatalf("ensureLayout() error = %v, want changed attributes rejection", err)
	}
	contents, readErr := os.ReadFile(ws.repo.AttributesPath)
	if readErr != nil || !slices.Equal(contents, foreign) {
		t.Fatalf("attributes = %q, %v; want exact changed bytes %q", contents, readErr, foreign)
	}
}

func TestLinkedStoreDoesNotReplaceManifestCreatedAtDirectoryBoundary(t *testing.T) {
	ws, _, _ := newLinkedWorkspace(t)
	var manifestPath string
	ws.linkedStoreHook = func(name string) error {
		if name != "linked-store-directory" {
			return nil
		}
		entries, err := os.ReadDir(ws.repo.LinkedStoresDir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if isMetadataID(entry.Name()) {
				manifestPath = filepath.Join(ws.repo.LinkedStoresDir, entry.Name(), manifestName)
				return os.WriteFile(manifestPath, []byte("foreign manifest\n"), 0o600)
			}
		}
		return errors.New("created store not found")
	}

	ctx := context.Background()
	err := ws.withLock(ctx, "test manifest collision", func() error { return ws.ensureLayout(ctx, true) })
	if err == nil {
		t.Fatal("ensureLayout() error = nil, want no-replace manifest collision")
	}
	contents, readErr := os.ReadFile(manifestPath)
	if readErr != nil || string(contents) != "foreign manifest\n" {
		t.Fatalf("manifest collision entry = %q, %v; want untouched", contents, readErr)
	}
	if _, statErr := os.Lstat(ws.repo.WorktreeIDPath); !os.IsNotExist(statErr) {
		t.Fatalf("pointer created after manifest collision: %v", statErr)
	}
}

func TestLinkedStoreRecoveryRejectsAmbiguousMatchingManifests(t *testing.T) {
	ws, _, linkedRoot := newLinkedWorkspace(t)
	ids := []string{strings.Repeat("6", 32), strings.Repeat("7", 32)}
	for _, id := range ids {
		store := filepath.Join(ws.repo.LinkedStoresDir, id)
		if err := metadata.Save(filepath.Join(store, manifestName), metadata.Manifest{
			Version: metadata.CurrentVersion, ID: id, WorktreePath: linkedRoot,
		}); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	err := ws.withLock(ctx, "test ambiguous recovery", func() error { return ws.ensureLayout(ctx, true) })
	if err == nil || !strings.Contains(err.Error(), "multiple") {
		t.Fatalf("ensureLayout() error = %v, want ambiguous recovery rejection", err)
	}
	if _, statErr := os.Lstat(ws.repo.WorktreeIDPath); !os.IsNotExist(statErr) {
		t.Fatalf("pointer created for ambiguous stores: %v", statErr)
	}
	for _, id := range ids {
		manifest, loadErr := metadata.Load(filepath.Join(ws.repo.LinkedStoresDir, id, manifestName))
		if loadErr != nil || manifest.ID != id {
			t.Fatalf("manifest %q changed: %#v, %v", id, manifest, loadErr)
		}
	}
}

func TestLinkedStoreRejectsEstablishedRegistrySymlinkWithoutReplacement(t *testing.T) {
	ws, _, linkedRoot := initializedLinkedWorkspace(t)
	testrepo.Write(t, linkedRoot, "PLAN.md", "private\n")
	target := filepath.Join(t.TempDir(), "registry.json")
	if err := registry.Save(target, registry.New()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, ws.repo.RegistryPath); err != nil {
		t.Fatal(err)
	}

	if _, err := ws.Add(context.Background(), []string{"PLAN.md"}); err == nil {
		t.Fatal("Add() error = nil, want registry symlink rejection")
	}
	info, err := os.Lstat(ws.repo.RegistryPath)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("registry symlink replaced: info=%v err=%v", info, err)
	}
	after, err := os.ReadFile(target)
	if err != nil || string(after) != string(before) {
		t.Fatalf("registry target changed: before=%q after=%q err=%v", before, after, err)
	}
}

func TestLinkedStoreRejectsEstablishedHistorySymlinkWithoutTargetMutation(t *testing.T) {
	ws, _, _ := initializedLinkedWorkspace(t)
	if err := registry.Save(ws.repo.RegistryPath, registry.New()); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "foreign.git")
	testrepo.Run(t, ws.repo.Root, "init", "--bare", "--quiet", target)
	if err := os.RemoveAll(ws.repo.HistoryDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, ws.repo.HistoryDir); err != nil {
		t.Fatal(err)
	}

	if _, err := ws.List(context.Background(), nil); err == nil {
		t.Fatal("List() error = nil, want history symlink rejection")
	}
	info, err := os.Lstat(ws.repo.HistoryDir)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("history symlink replaced: info=%v err=%v", info, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "info", "attributes")); !os.IsNotExist(err) {
		t.Fatalf("foreign history target was mutated: %v", err)
	}
}

func TestLinkedAddRefusesToReinitializeMissingEstablishedHistory(t *testing.T) {
	for _, missing := range []string{"history.git", "HEAD"} {
		t.Run(missing, func(t *testing.T) {
			ws, mainRoot, root := newLinkedWorkspace(t)
			testrepo.Write(t, root, "note", "saved\n")
			if _, err := ws.Add(t.Context(), []string{"note"}); err != nil {
				t.Fatal(err)
			}
			saveForTest(t, ws, "save note")
			path := ws.repo.HistoryDir
			if missing == "HEAD" {
				path = filepath.Join(path, missing)
			}
			if err := os.Rename(path, filepath.Join(mainRoot, "archived-history")); err != nil {
				t.Fatal(err)
			}
			testrepo.Write(t, root, "other", "new\n")

			if _, err := ws.Add(t.Context(), []string{"other"}); err == nil {
				t.Fatal("Add() succeeded with incomplete existing history")
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("missing history path was recreated or could not be inspected: %v", err)
			}
			owned, err := registry.Load(ws.repo.RegistryPath)
			if err != nil || !owned.OwnsExact("note") || owned.Owns("other") {
				t.Fatalf("registry changed: %#v, %v", owned, err)
			}
		})
	}
}

func TestLinkedStoreRequiresExactPointerManifestAgreement(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(metadata.Manifest) metadata.Manifest
	}{
		{name: "id mismatch", mutate: func(m metadata.Manifest) metadata.Manifest {
			m.ID = strings.Repeat("f", 32)
			return m
		}},
		{name: "worktree path mismatch", mutate: func(m metadata.Manifest) metadata.Manifest {
			m.WorktreePath += "-other"
			return m
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws, _, linkedRoot := newLinkedWorkspace(t)
			ctx := context.Background()
			if err := ws.withLock(ctx, "test initialize", func() error { return ws.ensureLayout(ctx, true) }); err != nil {
				t.Fatal(err)
			}
			id, err := metadata.LoadPointer(ws.repo.WorktreeIDPath)
			if err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(ws.repo.LinkedStoresDir, id, "manifest.json")
			manifest, err := metadata.Load(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			if err := metadata.Save(manifestPath, tt.mutate(manifest)); err != nil {
				t.Fatal(err)
			}

			repo, err := repository.Discover(ctx, gitpkg.Client{Path: "git"}, linkedRoot)
			if err != nil {
				t.Fatal(err)
			}
			fresh := NewWorkspace(repo, gitpkg.Client{Path: "git"}, linkedRoot)
			if err := fresh.withLock(ctx, "test reopen", func() error { return fresh.ensureLayout(ctx, false) }); err == nil {
				t.Fatal("ensureLayout() error = nil, want exact-association rejection")
			}
		})
	}
}

func TestLinkedStoreRecoversEveryDurableBoundary(t *testing.T) {
	boundaries := []string{
		"linked-store-directory",
		"linked-store-manifest",
		"linked-store-history",
		"linked-store-hooks",
		"linked-store-attributes",
		"linked-store-private-attributes",
		"linked-store-config-core.autocrlf",
		"linked-store-config-commit.gpgSign",
		"linked-store-history-validation",
		"linked-store-pointer",
	}
	for _, boundary := range boundaries {
		t.Run(boundary, func(t *testing.T) {
			ws, mainRoot, _ := newLinkedWorkspace(t)
			siblingRoot := filepath.Join(filepath.Dir(mainRoot), filepath.Base(mainRoot)+"-sibling")
			testrepo.Run(t, mainRoot, "worktree", "add", "-q", "-b", "sibling-branch", siblingRoot)
			t.Cleanup(func() { _ = os.RemoveAll(siblingRoot) })
			siblingRepo, err := repository.Discover(context.Background(), gitpkg.Client{Path: "git"}, siblingRoot)
			if err != nil {
				t.Fatal(err)
			}
			sibling := NewWorkspace(siblingRepo, gitpkg.Client{Path: "git"}, siblingRoot)
			testrepo.Write(t, siblingRoot, "sibling.local", "sibling\n")
			if _, err := sibling.Add(context.Background(), []string{"sibling.local"}); err != nil {
				t.Fatal(err)
			}
			siblingID := linkedWorkspaceID(t, sibling)
			siblingHistory := sibling.repo.HistoryDir
			siblingBefore := snapshotManagedTree(t, siblingHistory)

			if err := os.MkdirAll(ws.repo.LinkedStoresDir, 0o700); err != nil {
				t.Fatal(err)
			}
			foreign := filepath.Join(ws.repo.LinkedStoresDir, "foreign-entry")
			if err := os.WriteFile(foreign, []byte("untouched\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			foreignBefore := snapshotManagedPath(t, foreign)

			ctx := context.Background()
			interrupted := errors.New("interrupt durable boundary")
			fired := false
			currentStore := ""
			ws.linkedStoreHook = func(got string) error {
				switch got {
				case "linked-store-directory":
					entries, readErr := os.ReadDir(ws.repo.LinkedStoresDir)
					if readErr != nil {
						t.Fatal(readErr)
					}
					for _, entry := range entries {
						if entry.IsDir() && entry.Name() != siblingID && isMetadataID(entry.Name()) {
							currentStore = filepath.Join(ws.repo.LinkedStoresDir, entry.Name())
						}
					}
					if currentStore == "" {
						t.Fatal("directory callback ran before durable linked-store creation")
					}
					entries, readErr = os.ReadDir(currentStore)
					if readErr != nil || len(entries) != 0 {
						t.Fatalf("new store at directory callback = %v, %v; want empty durable directory", entryNames(entries), readErr)
					}
				case "linked-store-manifest":
					manifest, loadErr := metadata.Load(filepath.Join(currentStore, manifestName))
					if loadErr != nil || manifest.ID != filepath.Base(currentStore) || manifest.WorktreePath != ws.repo.Root {
						t.Fatalf("manifest callback ran before durable exact manifest: %#v, %v", manifest, loadErr)
					}
				case "linked-store-history":
					if got := testrepo.Output(t, ws.repo.Root, "--git-dir="+ws.repo.HistoryDir, "rev-parse", "--is-bare-repository"); got != "true" {
						t.Fatalf("history callback ran before durable init: bare = %q", got)
					}
				case "linked-store-hooks":
					entries, readErr := os.ReadDir(ws.repo.HooksDir)
					if readErr != nil || len(entries) != 0 {
						t.Fatalf("hooks callback ran before durable empty directory: %v, %v", entryNames(entries), readErr)
					}
				case "linked-store-attributes":
					contents, readErr := os.ReadFile(ws.repo.AttributesPath)
					if readErr != nil || len(contents) != 0 {
						t.Fatalf("attributes callback ran before durable empty file: %q, %v", contents, readErr)
					}
				case "linked-store-private-attributes":
					contents, readErr := os.ReadFile(ws.repo.PrivateAttributesPath)
					if readErr != nil || string(contents) != privateAttributes {
						t.Fatalf("private attributes callback ran before durable write: %q, %v", contents, readErr)
					}
				case "linked-store-config-core.autocrlf", "linked-store-config-commit.gpgSign":
					key := strings.TrimPrefix(got, "linked-store-config-")
					want := map[string]string{
						"core.autocrlf": "false", "commit.gpgSign": "false",
					}[key]
					if value := testrepo.Output(t, ws.repo.Root, "--git-dir="+ws.repo.HistoryDir, "config", "--get", key); value != want {
						t.Fatalf("config callback %s observed %q, want durable %q", key, value, want)
					}
				case "linked-store-history-validation":
					if validateErr := ws.validateInitializedHistory(ctx); validateErr != nil {
						t.Fatalf("validation callback ran before durable postconditions: %v", validateErr)
					}
				case "linked-store-pointer":
					id, loadErr := metadata.LoadPointer(ws.repo.WorktreeIDPath)
					if loadErr != nil || id != filepath.Base(currentStore) {
						t.Fatalf("pointer callback ran before durable exact pointer: %q, %v", id, loadErr)
					}
				}
				if got == boundary && !fired {
					fired = true
					return interrupted
				}
				return nil
			}
			err = ws.withLock(ctx, "test interrupted initialize", func() error {
				return ws.ensureLayout(ctx, true)
			})
			if !errors.Is(err, interrupted) {
				t.Fatalf("interrupted ensureLayout() error = %v, want injected failure", err)
			}
			if !fired {
				t.Fatalf("boundary %q was not reached", boundary)
			}
			assertManagedPathUnchanged(t, foreign, foreignBefore)
			assertManagedTreeUnchanged(t, siblingHistory, siblingBefore)

			ws.linkedStoreHook = nil
			if err := ws.withLock(ctx, "test recover initialize", func() error {
				return ws.ensureLayout(ctx, true)
			}); err != nil {
				t.Fatalf("recovery ensureLayout() error = %v", err)
			}
			assertValidLinkedStore(t, ws)
			assertManagedPathUnchanged(t, foreign, foreignBefore)
			assertManagedTreeUnchanged(t, siblingHistory, siblingBefore)
		})
	}
}

func TestLinkedStoreRepairsPartialHistory(t *testing.T) {
	ws, _, linkedRoot := newLinkedWorkspace(t)
	id := strings.Repeat("b", 32)
	store := filepath.Join(ws.repo.LinkedStoresDir, id)
	if err := os.MkdirAll(filepath.Join(store, "history.git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := metadata.Save(filepath.Join(store, "manifest.json"), metadata.Manifest{
		Version:      metadata.CurrentVersion,
		ID:           id,
		WorktreePath: linkedRoot,
	}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := ws.withLock(ctx, "test repair partial history", func() error {
		return ws.ensureLayout(ctx, true)
	}); err != nil {
		t.Fatalf("ensureLayout() error = %v", err)
	}
	assertValidLinkedStore(t, ws)
	if got, err := metadata.LoadPointer(ws.repo.WorktreeIDPath); err != nil || got != id {
		t.Fatalf("pointer = %q, %v; want recovered ID %q", got, err, id)
	}
}

func TestLinkedStoreRecoversWithoutAdoptingMalformedOrUnassociatedStores(t *testing.T) {
	ws, _, _ := newLinkedWorkspace(t)
	malformedID := strings.Repeat("c", 32)
	malformed := filepath.Join(ws.repo.LinkedStoresDir, malformedID)
	if err := os.MkdirAll(filepath.Join(malformed, "history.git"), 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(malformed, "history.git", "keep.txt")
	if err := os.WriteFile(marker, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := ws.withLock(ctx, "test skip malformed store", func() error {
		return ws.ensureLayout(ctx, true)
	}); err != nil {
		t.Fatalf("ensureLayout() error = %v", err)
	}
	id, err := metadata.LoadPointer(ws.repo.WorktreeIDPath)
	if err != nil {
		t.Fatal(err)
	}
	if id == malformedID {
		t.Fatalf("adopted malformed store %q", malformedID)
	}
	if got, readErr := os.ReadFile(marker); readErr != nil || string(got) != "untouched\n" {
		t.Fatalf("malformed store marker = %q, %v; want untouched", got, readErr)
	}
	assertValidLinkedStore(t, ws)
}

func assertValidLinkedStore(t *testing.T, ws *Workspace) {
	t.Helper()
	id, err := metadata.LoadPointer(ws.repo.WorktreeIDPath)
	if err != nil {
		t.Fatalf("LoadPointer() error = %v", err)
	}
	store := filepath.Join(ws.repo.LinkedStoresDir, id)
	manifest, err := metadata.Load(filepath.Join(store, "manifest.json"))
	if err != nil {
		t.Fatalf("Load(manifest) error = %v", err)
	}
	if manifest.ID != id || manifest.WorktreePath != ws.repo.Root {
		t.Fatalf("manifest = %#v, want ID %q and path %q", manifest, id, ws.repo.Root)
	}
	if got := testrepo.Output(t, ws.repo.Root, "--git-dir="+filepath.Join(store, "history.git"), "rev-parse", "--is-bare-repository"); got != "true" {
		t.Fatalf("bare state = %q, want true", got)
	}
	configs := map[string]string{
		"core.autocrlf":  "false",
		"commit.gpgSign": "false",
	}
	for key, want := range configs {
		if got := testrepo.Output(t, ws.repo.Root, "--git-dir="+filepath.Join(store, "history.git"), "config", "--get", key); got != want {
			t.Fatalf("config %s = %q, want %q", key, got, want)
		}
	}
	assertNoPersistedHistoryPaths(t, ws)
	history := filepath.Join(store, "history.git")
	if err := rejectSymlinksUnder(history); err != nil {
		t.Fatalf("history validation failed: %v", err)
	}
	hooks := filepath.Join(store, "hooks")
	entries, err := os.ReadDir(hooks)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("hooks entries = %v, want empty", entryNames(entries))
	}
	attributes, err := os.ReadFile(filepath.Join(store, "attributes"))
	if err != nil {
		t.Fatal(err)
	}
	if len(attributes) != 0 {
		t.Fatalf("public attributes = %q, want empty", attributes)
	}
	private, err := os.ReadFile(filepath.Join(history, "info", "attributes"))
	if err != nil {
		t.Fatal(err)
	}
	if string(private) != privateAttributes {
		t.Fatalf("private attributes = %q, want %q", private, privateAttributes)
	}
	for _, filename := range []string{filepath.Join(store, "hooks"), filepath.Join(store, "attributes")} {
		info, err := os.Lstat(filename)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("managed path %s is a symlink", filename)
		}
	}
}

func newLinkedWorkspace(t *testing.T) (*Workspace, string, string) {
	t.Helper()
	mainRoot := testrepo.Init(t)
	testrepo.Write(t, mainRoot, "README.md", "main\n")
	testrepo.CommitAll(t, mainRoot, "initial", "README.md")
	linkedRoot := filepath.Join(filepath.Dir(mainRoot), filepath.Base(mainRoot)+"-linked")
	testrepo.Run(t, mainRoot, "worktree", "add", "-q", "-b", "linked-branch", linkedRoot)
	t.Cleanup(func() { _ = os.RemoveAll(linkedRoot) })

	repo, err := repository.Discover(context.Background(), gitpkg.Client{Path: "git"}, linkedRoot)
	if err != nil {
		t.Fatal(err)
	}
	return NewWorkspace(repo, gitpkg.Client{Path: "git"}, linkedRoot), mainRoot, linkedRoot
}

type managedPathSnapshot struct {
	mode os.FileMode
	data []byte
	link string
}

func snapshotManagedPath(t *testing.T, filename string) managedPathSnapshot {
	t.Helper()
	info, err := os.Lstat(filename)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := managedPathSnapshot{mode: info.Mode()}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		snapshot.link, err = os.Readlink(filename)
	case info.Mode().IsRegular():
		snapshot.data, err = os.ReadFile(filename)
	}
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func assertManagedPathUnchanged(t *testing.T, filename string, want managedPathSnapshot) {
	t.Helper()
	got := snapshotManagedPath(t, filename)
	if got.mode.Type() != want.mode.Type() {
		t.Fatalf("managed path %s type = %v, want unchanged %v", filename, got.mode.Type(), want.mode.Type())
	}
	if !slices.Equal(got.data, want.data) {
		t.Fatalf("managed path %s bytes = %q, want exact %q", filename, got.data, want.data)
	}
	if got.link != want.link {
		t.Fatalf("managed path %s link target = %q, want exact %q", filename, got.link, want.link)
	}
}

func snapshotManagedTree(t *testing.T, root string) map[string]managedPathSnapshot {
	t.Helper()
	snapshot := make(map[string]managedPathSnapshot)
	if err := filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		snapshot[relative] = snapshotManagedPath(t, path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func assertManagedTreeUnchanged(t *testing.T, root string, want map[string]managedPathSnapshot) {
	t.Helper()
	got := snapshotManagedTree(t, root)
	if len(got) != len(want) {
		t.Fatalf("managed tree %s entry count = %d, want %d", root, len(got), len(want))
	}
	for path, wantEntry := range want {
		gotEntry, ok := got[path]
		if !ok {
			t.Fatalf("managed tree %s lost %s", root, path)
		}
		if gotEntry.mode.Type() != wantEntry.mode.Type() || !slices.Equal(gotEntry.data, wantEntry.data) || gotEntry.link != wantEntry.link {
			t.Fatalf("managed tree %s changed at %s", root, path)
		}
	}
}

func entryNames(entries []os.DirEntry) []string {
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}
