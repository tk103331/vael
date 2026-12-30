package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

func TestEditableDiffHunkNavAndSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.go")
	orig := "package main\n\nfunc a() {}\n\n\n\n\n\n\n\nfunc b() {}\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer a.shutdown()
	a.root = dir

	oldBuf := editor.NewBuffer(orig)
	newBuf := editor.NewBuffer("package main\n\nfunc a() { println(1) }\n\n\n\n\n\n\n\nfunc b() { println(2) }\n")
	diff := &editor.DiffState{Old: oldBuf, New: newBuf, Editable: true, HunkActions: true}
	tab := &fileTab{path: "sample.go · 工作区", diff: diff, diffSavePath: path, diffOriginal: orig}
	a.tabs = []*fileTab{tab}
	a.selected = 0

	if len(diff.Hunks()) < 1 {
		t.Fatalf("expected at least 1 hunk")
	}
	a.stepDiffHunk(1)
	a.stepDiffHunk(-1)

	// Mark buffer modified via Edit and verify saveDiffTab kicks off save.
	newBuf.Edit(editor.Edit{Start: 0, End: 0, Text: "// edited\n"})
	if !newBuf.Modified() {
		t.Fatalf("expected buffer modified")
	}
	a.save()
	if !tab.diffSaving {
		t.Fatalf("expected editable diff tab to begin saving")
	}
}

func TestFormatInlineBlameAndBlameLineMetadata(t *testing.T) {
	now := time.Unix(1700000000, 0)
	if got := formatInlineBlame(workspace.LineCommit{}, now); got != "尚未提交" {
		t.Fatalf("got %q, want 尚未提交", got)
	}
	got := formatInlineBlame(workspace.LineCommit{
		Hash:    "abcdef1234567890abcdef1234567890abcdef12",
		Author:  "Alice",
		Time:    now.Add(-3 * time.Hour).Unix(),
		Subject: "fix parser",
	}, now)
	if !strings.Contains(got, "Alice") || !strings.Contains(got, "3 小时前") || !strings.Contains(got, "fix parser") {
		t.Fatalf("unexpected inline blame text: %q", got)
	}

	// Verify workspace.BlameLine extracts Author and Time on a real git repo.
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Bob",
			"GIT_AUTHOR_EMAIL=bob@example.com",
			"GIT_COMMITTER_NAME=Bob",
			"GIT_COMMITTER_EMAIL=bob@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.txt")
	runGit("commit", "-m", "initial commit")

	commit, err := workspace.BlameLine(context.Background(), dir, "a.txt", "hello world\n", 1)
	if err != nil {
		t.Fatal(err)
	}
	if commit.Author != "Bob" || commit.Time <= 0 || commit.Subject != "initial commit" {
		t.Fatalf("unexpected LineCommit: %+v", commit)
	}
}

func TestAutoMergeSimpleConflicts(t *testing.T) {
	// Identical sides
	if out, ok := autoMergeConflict(conflictBlock{ours: "x\n", theirs: "x\n"}); !ok || out != "x\n" {
		t.Fatalf("identical sides failed: (%q, %v)", out, ok)
	}
	// Only theirs changed relative to base
	if out, ok := autoMergeConflict(conflictBlock{base: "a\n", ours: "a\n", theirs: "b\n"}); !ok || out != "b\n" {
		t.Fatalf("single-side change failed: (%q, %v)", out, ok)
	}
	// Non-overlapping edits against diff3 base
	base := "line1\nline2\nline3\nline4\n"
	ours := "LINE1\nline2\nline3\nline4\n"
	theirs := "line1\nline2\nline3\nLINE4\n"
	out, ok := autoMergeConflict(conflictBlock{base: base, ours: ours, theirs: theirs})
	if !ok || out != "LINE1\nline2\nline3\nLINE4\n" {
		t.Fatalf("disjoint 3-way merge failed: (%q, %v)", out, ok)
	}
	// Overlapping edit must NOT auto-merge
	if _, ok := autoMergeConflict(conflictBlock{base: "a\n", ours: "b\n", theirs: "c\n"}); ok {
		t.Fatalf("overlapping conflict should not auto-merge")
	}

	// End-to-end on a buffer with one simple and one real conflict.
	doc := strings.Join([]string{
		"head",
		"<<<<<<< ours",
		"LINE1",
		"line2",
		"||||||| base",
		"line1",
		"line2",
		"=======",
		"line1",
		"LINE2",
		">>>>>>> theirs",
		"mid",
		"<<<<<<< ours",
		"alpha",
		"||||||| base",
		"orig",
		"=======",
		"beta",
		">>>>>>> theirs",
		"tail",
		"",
	}, "\n")
	a := newApp()
	defer a.shutdown()
	buf := editor.NewBuffer(doc)
	tab := &fileTab{path: "/tmp/c.txt", state: &editor.State{Buffer: buf}}
	solved := a.resolveSimpleConflicts(tab)
	if solved != 1 {
		t.Fatalf("expected 1 auto-resolved conflict, got %d", solved)
	}
	got := buf.String()
	if !strings.Contains(got, "LINE1\nLINE2\n") {
		t.Fatalf("missing merged block in:\n%s", got)
	}
	if len(a.conflictOf(tab)) != 1 {
		t.Fatalf("expected 1 remaining real conflict, got %d", len(a.conflictOf(tab)))
	}
}

func TestParseGitTagsAndRemotes(t *testing.T) {
	tags := parseGitTags("v1.0.0\x00Release 1.0\x002 days ago\nv0.9.9\x00\x001 week ago\n")
	if len(tags) != 2 || tags[0].name != "v1.0.0" || tags[0].subject != "Release 1.0" || tags[1].age != "1 week ago" {
		t.Fatalf("unexpected tags: %+v", tags)
	}
	remotes := parseGitRemotes("origin\thttps://github.com/a/b.git (fetch)\norigin\tgit@github.com:a/b.git (push)\nupstream\thttps://github.com/c/b.git (fetch)\n")
	if len(remotes) != 2 || remotes[0].name != "origin" || remotes[0].fetchURL != "https://github.com/a/b.git" || remotes[0].pushURL != "git@github.com:a/b.git" {
		t.Fatalf("unexpected remotes: %+v", remotes)
	}
}

func TestCLIDiffAndWaitOptions(t *testing.T) {
	dir := t.TempDir()
	opts, err := parseLaunchOptions([]string{"-w", "-d", "a.go", "b.go"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !opts.wait || !opts.another || !opts.explicit {
		t.Fatalf("expected wait/another/explicit set: %+v", opts)
	}
	if len(opts.diffs) != 1 || opts.diffs[0][0] != filepath.Join(dir, "a.go") || opts.diffs[0][1] != filepath.Join(dir, "b.go") {
		t.Fatalf("unexpected diffs: %+v", opts.diffs)
	}
	mac := shellCommandText("/Applications/Vael.app/Contents/MacOS/Vael", "darwin", "/Applications/Vael.app")
	if !strings.Contains(mac, "open -W -n") {
		t.Fatalf("mac launcher missing -W wait support:\n%s", mac)
	}
	win := shellCommandText(`C:\Vael\Vael.exe`, "windows", "")
	if !strings.Contains(win, `start "" /wait`) {
		t.Fatalf("windows launcher missing /wait support:\n%s", win)
	}
}

func TestTier1SettingsAndModalsRender(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	dir := t.TempDir()
	a.root = dir
	a.repo = &workspace.Repository{Root: dir, Branch: "main"}
	a.diffEditMode = true
	a.inlineBlame = false
	a.startupWelcome = true
	a.confirmBeforeQuit = true

	snap := a.snapshot()
	if !snap.DiffEditMode || !snap.NoInlineBlame || !snap.StartupWelcome || !snap.ConfirmBeforeQuit {
		t.Fatalf("unexpected snapshot flags: %+v", snap)
	}
	b := newApp()
	defer b.shutdown()
	b.applyLayout(snap)
	if !b.diffEditMode || b.inlineBlame || !b.startupWelcome || !b.confirmBeforeQuit {
		t.Fatalf("settings did not round-trip")
	}

	// Render the new Tags, Remotes, and File-Compare modals with MyGo Tester.
	buf := editor.NewBuffer("package main\n")
	a.tabs = []*fileTab{{path: filepath.Join(dir, "main.go"), state: &editor.State{Buffer: buf}}}
	a.selected = 0
	a.branches = []string{"main", "dev"}
	a.gitTags = []gitTagInfo{{name: "v1.0.0", subject: "release", age: "1 day ago"}}
	a.gitRemotes = []gitRemoteInfo{{name: "origin", fetchURL: "https://example.com/repo.git"}}

	tt := ui.NewTester(a.view, 1280, 840)
	a.fileCompareOpen = true
	tt.Frame()
	a.fileCompareOpen = false
	a.tagsOpen = true
	tt.Frame()
	a.tagsOpen = false
	a.remotesOpen = true
	tt.Frame()
}
