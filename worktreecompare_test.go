package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"vael/internal/core"
	"vael/internal/workspace"
)

// worktreeFixture makes a repository with a linked worktree, the project
// open in the main one, and unsaved work in the worktree.
func worktreeFixture(t *testing.T) (*app, chan func(), string, string) {
	t.Helper()
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	worktree := filepath.Join(t.TempDir(), "feature-worktree")
	if out, err := exec.Command("git", "-C", root, "worktree", "add", "-b", "feature", worktree).CombinedOutput(); err != nil {
		t.Fatalf("worktree add: %s", out)
	}
	if err := os.WriteFile(filepath.Join(worktree, "a.txt"), []byte("two"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "new.txt"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.root == root })
	a.repo = &workspace.Repository{Root: root, Branch: "main"}
	return a, queue, root, worktree
}

// TestComparingAWorktreeWithTheProject covers the diff of two checkouts:
// the files they differ in, read from both folders.
func TestComparingAWorktreeWithTheProject(t *testing.T) {
	a, queue, _, worktree := worktreeFixture(t)
	a.openWorktreeCompare(workspace.Worktree{Path: worktree, Branch: "feature"})
	pumpUntil(t, queue, func() bool {
		for _, tab := range a.tabs {
			if d := tab.commitDiff; d != nil && d.worktree == worktree && !d.loading && len(d.files) > 0 {
				return true
			}
		}
		return false
	})
	var d *commitDiff
	for _, tab := range a.tabs {
		if tab.commitDiff != nil && tab.commitDiff.worktree == worktree {
			d = tab.commitDiff
		}
	}
	if d == nil {
		t.Fatal("the compare tab is missing")
	}
	var changed, added *commitDiffFile
	for i := range d.files {
		switch d.files[i].path {
		case "a.txt":
			changed = &d.files[i]
		case "new.txt":
			added = &d.files[i]
		}
	}
	if changed == nil || changed.diff == nil {
		t.Fatalf("the changed file is missing: %+v", d.files)
	}
	if got := changed.diff.Old.String(); got != "one" {
		t.Fatalf("the project side is %q", got)
	}
	if got := changed.diff.New.String(); got != "two" {
		t.Fatalf("the worktree side is %q", got)
	}
	if added == nil || added.code != "A" {
		t.Fatalf("the untracked file is not added: %+v", added)
	}
}

// TestMigratingWorktreeChangesToTheProject covers applying the worktree's
// uncommitted changes to the project that is open, untracked files too.
func TestMigratingWorktreeChangesToTheProject(t *testing.T) {
	a, queue, root, worktree := worktreeFixture(t)
	a.migrateWorktreeChanges(workspace.Worktree{Path: worktree, Branch: "feature"})
	if a.confirm == nil {
		t.Fatal("the migration was not confirmed")
	}
	a.confirm.action()
	// Applying the tracked patch finishes before the untracked files are copied.
	pumpUntil(t, queue, func() bool { return !a.gitBusy })
	tracked, err := os.ReadFile(filepath.Join(root, "a.txt"))
	if err != nil || string(tracked) != "two" {
		t.Fatalf("the tracked patch was not applied: %q %v", tracked, err)
	}
	untracked, err := os.ReadFile(filepath.Join(root, "new.txt"))
	if err != nil || string(untracked) != "new" {
		t.Fatalf("the untracked file was not copied: %q %v", untracked, err)
	}
	if !strings.Contains(a.message, "迁移") {
		t.Fatalf("the migration said nothing: %q", a.message)
	}
}

// TestMigratingWorktreeChangesStopsOnAConflict covers the other side: a
// project with overlapping changes is left alone rather than half patched.
func TestMigratingWorktreeChangesStopsOnAConflict(t *testing.T) {
	a, queue, root, worktree := worktreeFixture(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("project edit"), 0644); err != nil {
		t.Fatal(err)
	}
	a.migrateWorktreeChanges(workspace.Worktree{Path: worktree, Branch: "feature"})
	if a.confirm == nil {
		t.Fatal("the migration was not confirmed")
	}
	a.confirm.action()
	pumpUntil(t, queue, func() bool { return strings.Contains(a.message, "迁移失败") })
	data, err := os.ReadFile(filepath.Join(root, "a.txt"))
	if err != nil || string(data) != "project edit" {
		t.Fatalf("the project was changed by a failed migration: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); err == nil {
		t.Fatal("an untracked file was copied after the patch failed")
	}
}
