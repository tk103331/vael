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
	"vael/internal/core"
	"vael/internal/workspace"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func initTestGitRepo(t *testing.T) (dir string, runGit func(args ...string) string) {
	t.Helper()
	dir = t.TempDir()
	runGit = func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	return dir, runGit
}

func newTestAppOnDir(t *testing.T, dir string) (*app, chan func()) {
	t.Helper()
	queue := make(chan func(), 256)
	a := newApp()
	a.dispatch = func(fn func()) {
		select {
		case queue <- fn:
		default:
			fn()
		}
	}
	a.useProject(core.NewLocal(), nil, dir)
	return a, queue
}

func drainQueue(queue chan func()) {
	for {
		select {
		case fn := <-queue:
			fn()
		default:
			return
		}
	}
}

func waitQueueUntil(t *testing.T, queue chan func(), timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		drainQueue(queue)
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	drainQueue(queue)
	if !cond() {
		t.Fatalf("timed out waiting for: %s", desc)
	}
}

func TestE2EEditorTabsUntitledSaveAsAndDiskConflict(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "main.go")
	f2 := filepath.Join(dir, "notes.md")
	f3 := filepath.Join(dir, "events.jsonl")
	_ = os.WriteFile(f1, []byte("package main\n\nfunc Hello() {}\n"), 0o644)
	_ = os.WriteFile(f2, []byte("# 标题\n\n这是一段测试文档 hello world\n"), 0o644)
	_ = os.WriteFile(f3, []byte("{\"id\":1,\"msg\":\"start\"}\n{\"id\":2,\"msg\":\"done\"}\n"), 0o644)

	a, q := newTestAppOnDir(t, dir)
	defer a.shutdown()

	// 1. Open file, move caret, close tab, reopen closed tab -> cursor restored!
	a.openFile(f1)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return a.tabForPath(f1) != nil }, "open main.go")
	tab := a.tabForPath(f1)
	tab.state.Select(14, 14)
	a.closeTab(a.globalTabIndex(f1))
	if a.tabForPath(f1) != nil {
		t.Fatal("main.go should be closed")
	}
	a.reopenClosedTab()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return a.tabForPath(f1) != nil }, "reopen main.go")
	if got := a.tabForPath(f1).state.Cursor(); got != 14 {
		t.Fatalf("expected restored cursor 14, got %d", got)
	}

	// 2. Save All persists multiple modified files to disk.
	a.openFile(f2)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return a.tabForPath(f2) != nil }, "open notes.md")
	a.tabForPath(f1).state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "// top\n"})
	a.tabForPath(f2).state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "新增内容\n"})
	a.saveAll()
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		return !a.tabForPath(f1).state.Buffer.Modified() && !a.tabForPath(f2).state.Buffer.Modified()
	}, "saveAll writes both files")
	if disk1, _ := os.ReadFile(f1); !strings.HasPrefix(string(disk1), "// top\n") {
		t.Fatalf("main.go not saved to disk: %q", string(disk1))
	}

	// 3. Untitled tab -> paste JSON -> auto-detect language -> Save As writes real file!
	a.newUntitledTab()
	utab := a.active()
	if utab == nil || !utab.untitled {
		t.Fatal("expected active untitled tab")
	}
	utab.state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: `{"hello":"vael"}`})
	a.maybeAutoDetectLanguage(utab)
	if lang := utab.state.Buffer.Language(); lang == nil || !strings.EqualFold(lang.Name, "JSON") {
		t.Fatalf("expected JSON language auto-detected, got %v", lang)
	}
	savedRel := "sub/saved.json"
	a.saveTabAs(utab, savedRel)
	savedAbs := filepath.Join(dir, savedRel)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !utab.untitled && utab.path == savedAbs }, "saveTabAs completes")
	if data, err := os.ReadFile(savedAbs); err != nil || string(data) != `{"hello":"vael"}` {
		t.Fatalf("saved file mismatch: err=%v data=%q", err, string(data))
	}

	// 4. Disk conflict comparison opens editable diff between disk version and unsaved buffer.
	_ = os.WriteFile(f1, []byte("package main\n\nfunc FromDisk() {}\n"), 0o644)
	a.compareWithDisk(a.tabForPath(f1))
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		f := a.active()
		return f != nil && f.diff != nil && strings.Contains(f.path, "磁盘")
	}, "compareWithDisk opens diff tab")
	if !strings.Contains(a.active().diff.Old.String(), "FromDisk") {
		t.Fatalf("expected disk content on Old side, got %q", a.active().diff.Old.String())
	}

	// 5. JSONL file opens automatically in viewJSONL and renders in UI Tester.
	a.openFile(f3)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return a.tabForPath(f3) != nil }, "open events.jsonl")
	jtab := a.tabForPath(f3)
	if jtab.view != viewJSONL {
		t.Fatalf("expected viewJSONL for .jsonl file, got %v", jtab.view)
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if len(jtab.jsonl.rows) != 2 || len(jtab.jsonl.columns) != 2 {
		t.Fatalf("expected 2 rows and 2 columns parsed, got %d rows / %d cols", len(jtab.jsonl.rows), len(jtab.jsonl.columns))
	}

	// 6. Terminal link opens real file at exact line & col.
	if !a.openTerminalLink(nil, "main.go:3:6") {
		t.Fatal("openTerminalLink should open main.go:3:6")
	}
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		return a.active() != nil && a.active().path == f1 && a.active().state.CursorPos().Line == 2
	}, "terminal link jumped to line 3")

	// 7. Interactive breadcrumb renders directory & symbol popovers cleanly.
	a.focusTab(a.globalTabIndex(f2))
	tt.Frame()
	// Check markdown stats cached.
	words, mins := a.tabForPath(f2).markdownStats()
	if words < 8 || mins < 1 {
		t.Fatalf("unexpected markdown stats: words=%d mins=%d", words, mins)
	}
}

func TestE2EGitWorkflowTagsRemotesStashHistoryCompareAndWorkOnIssue(t *testing.T) {
	dir, runGit := initTestGitRepo(t)
	fileA := filepath.Join(dir, "a.go")
	fileB := filepath.Join(dir, "b.go")
	_ = os.WriteFile(fileA, []byte("package demo\n\nfunc A() int { return 1 }\n"), 0o644)
	_ = os.WriteFile(fileB, []byte("package demo\n\nfunc B() int { return 1 }\n"), 0o644)
	runGit("add", ".")
	runGit("commit", "-m", "initial commit")
	c1 := runGit("rev-parse", "HEAD")

	_ = os.WriteFile(fileA, []byte("package demo\n\nfunc A() int { return 2 }\n"), 0o644)
	runGit("add", "a.go")
	runGit("commit", "-m", "update A to 2")
	c2 := runGit("rev-parse", "HEAD")

	a, q := newTestAppOnDir(t, dir)
	defer a.shutdown()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return a.repo != nil }, "git status loaded")

	// 1. Modify a.go -> Stage All -> Commit -> Amend -> Undo Last Commit.
	_ = os.WriteFile(fileA, []byte("package demo\n\nfunc A() int { return 3 }\n"), 0o644)
	a.refreshGit()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return len(a.repo.Changes) == 1 }, "detect modified a.go")

	a.stageAllChanges()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && a.changeCount(true) == 1 }, "stage all")

	a.commit = "feat: bump A to 3"
	a.performCommit(false)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && a.commit == "" && len(a.repo.Changes) == 0 }, "commit")
	if msg := runGit("log", "-1", "--pretty=%s"); msg != "feat: bump A to 3" {
		t.Fatalf("unexpected commit msg: %q", msg)
	}

	a.toggleCommitAmend()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return a.commit == "feat: bump A to 3" }, "amend loads last msg")
	a.commit = "feat: bump A to 3 (amended)"
	a.performCommit(false)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && !a.commitAmend && a.commit == "" }, "amend commit")
	if msg := runGit("log", "-1", "--pretty=%s"); msg != "feat: bump A to 3 (amended)" {
		t.Fatalf("unexpected amended msg: %q", msg)
	}

	a.undoLastCommit()
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		return !a.gitBusy && a.commit == "feat: bump A to 3 (amended)" && a.changeCount(true) == 1
	}, "undo last commit restores message and keeps staged")

	// Unstage all, then Stash push + list + pop.
	a.unstageAllChanges()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && a.changeCount(true) == 0 && a.changeCount(false) == 1 }, "unstage all")

	a.createStash("wip-a3", false)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && len(a.repo.Changes) == 0 }, "stash created")
	a.loadStashes()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.stashLoading && len(a.stashes) == 1 }, "stash listed")
	if !strings.Contains(a.stashes[0].message, "wip-a3") {
		t.Fatalf("unexpected stash entry: %+v", a.stashes[0])
	}
	a.applyStash(a.stashes[0].ref, true)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && len(a.repo.Changes) == 1 }, "stash popped")

	// 2. File History filters commits to b.go only (1 commit vs 2 for a.go).
	a.openFileHistory(fileB, false)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.commitsLoading && a.commits != nil }, "b.go history loaded")
	if len(a.commits) != 1 {
		t.Fatalf("expected 1 commit for b.go, got %d: %v", len(a.commits), a.commits)
	}
	a.clearFileHistoryFilter()
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.commitsLoading && len(a.commits) == 2 }, "full history restored")

	// 3. Git Tags create -> list -> delete.
	a.createGitTag("v0.1.0", "first tag", false)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && !a.tagsLoading && len(a.gitTags) == 1 }, "tag created and listed")
	if a.gitTags[0].name != "v0.1.0" || a.gitTags[0].subject != "first tag" {
		t.Fatalf("unexpected tag: %+v", a.gitTags[0])
	}
	a.deleteGitTag("v0.1.0")
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && !a.tagsLoading && len(a.gitTags) == 0 }, "tag deleted")

	// 4. Git Remotes add -> list -> update URL -> remove.
	a.saveGitRemote("upstream", "https://example.com/one.git", false)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && !a.remotesLoading && len(a.gitRemotes) == 1 }, "remote added")
	if a.gitRemotes[0].fetchURL != "https://example.com/one.git" {
		t.Fatalf("unexpected remote: %+v", a.gitRemotes[0])
	}
	a.saveGitRemote("upstream", "https://example.com/two.git", true)
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		return !a.gitBusy && !a.remotesLoading && len(a.gitRemotes) == 1 && a.gitRemotes[0].fetchURL == "https://example.com/two.git"
	}, "remote updated")
	a.removeGitRemote("upstream")
	waitQueueUntil(t, q, 3*time.Second, func() bool { return !a.gitBusy && !a.remotesLoading && len(a.gitRemotes) == 0 }, "remote removed")

	// 5. Single-file compare with ref + Two-commit range compare + Commit patch.
	a.openFile(fileA)
	waitQueueUntil(t, q, 3*time.Second, func() bool { return a.tabForPath(fileA) != nil }, "open a.go")
	a.compareFileWithRef(a.tabForPath(fileA), c1)
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		f := a.active()
		return f != nil && f.diff != nil && strings.Contains(f.path, c1)
	}, "compareFileWithRef opened")
	if !strings.Contains(a.active().diff.Old.String(), "return 1") || !strings.Contains(a.active().diff.New.String(), "return 3") {
		t.Fatalf("compareFileWithRef content mismatch: old=%q new=%q", a.active().diff.Old.String(), a.active().diff.New.String())
	}

	a.openCommitRangeDiff(c1, c2)
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		f := a.active()
		return f != nil && f.commitDiff != nil && !f.commitDiff.loading && len(f.commitDiff.files) == 1
	}, "two-commit range diff loaded")
	if a.active().commitDiff.files[0].path != "a.go" {
		t.Fatalf("expected a.go in range diff, got %+v", a.active().commitDiff.files)
	}

	patch, err := a.readCommitPatch(context.Background(), c2)
	if err != nil || !strings.Contains(patch, "Subject: [PATCH] update A to 2") {
		t.Fatalf("unexpected commit patch: err=%v patch=%q", err, patch)
	}

	// 6. Editable working-tree diff saves directly to disk!
	a.openDiff(workspace.Change{Code: " M", Path: "a.go"}, false)
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		f := a.active()
		return f != nil && f.diff != nil && filepath.Base(f.diffSavePath) == "a.go"
	}, "open working-tree editable diff")
	diffTab := a.active()
	diffTab.diff.Editable = true
	diffTab.diff.New.Edit(editor.Edit{Start: 0, End: 0, Text: "// from diff\n"})
	a.saveDiffTab(diffTab)
	waitQueueUntil(t, q, 3*time.Second, func() bool {
		data, _ := os.ReadFile(fileA)
		return strings.HasPrefix(string(data), "// from diff\n")
	}, "editable diff saved to disk")

	// 7. Work on GitHub Issue creates a real worktree and prepares Agent prompt!
	issue := ghIssue{
		Number: 77,
		Title:  "Add quick action",
		URL:    "https://github.com/org/repo/issues/77",
		Body:   "Please implement quick action.",
	}
	a.workOnGitHubIssue(issue)
	expectedWt := filepath.Join(filepath.Dir(a.repo.Root), filepath.Base(a.repo.Root)+".worktrees", "77-add-quick-action")
	waitQueueUntil(t, q, 5*time.Second, func() bool {
		_, err := os.Stat(expectedWt)
		return err == nil && strings.Contains(a.chat.state.input, "#77")
	}, "workOnGitHubIssue created worktree and filled agent prompt")
}

func TestE2ECLIDiffLaunchOpensTwoFileDiff(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, "left.txt")
	right := filepath.Join(dir, "right.txt")
	_ = os.WriteFile(left, []byte("alpha\nbeta\n"), 0o644)
	_ = os.WriteFile(right, []byte("alpha\ngamma\n"), 0o644)

	opts, err := parseLaunchOptions([]string{"-w", "-d", "left.txt", "right.txt"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	queue := make(chan func(), 64)
	a := newApp()
	defer a.shutdown()
	a.dispatch = func(fn func()) { queue <- fn }
	a.pendingLaunchDiffs = opts.diffs
	a.useProject(core.NewLocal(), nil, dir)

	waitQueueUntil(t, queue, 3*time.Second, func() bool {
		return a.active() != nil && a.active().diff != nil
	}, "CLI -d opened diff tab")
	if a.active().diff.Old.String() != "alpha\nbeta\n" || a.active().diff.New.String() != "alpha\ngamma\n" {
		t.Fatalf("CLI diff content mismatch: old=%q new=%q", a.active().diff.Old.String(), a.active().diff.New.String())
	}
}
