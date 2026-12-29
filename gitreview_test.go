package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
	"vael/internal/workspace"
)

func TestReviewStagesAndUnstagesOnlyClickedHunk(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	const path = "示例 file.txt"
	middle := strings.Repeat("unchanged\n", 12)
	base, next := "first\n"+middle+"last", "one\ntwo\n"+middle+"changed"
	commitDiffWrite(t, root, path, base)
	commitDiffGit(t, root, "add", ".")
	commitDiffGit(t, root, "commit", "-m", "initial")
	commitDiffWrite(t, root, path, next)
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.repo != nil })
	a.section = "commit"
	tt := ui.NewTester(a.view, 1280, 920)
	tt.Frame()
	if err := tt.Click(reviewTitle); err != nil {
		t.Fatal(err)
	}
	d := a.active().commitDiff
	wait := func() {
		t.Helper()
		pumpUntil(t, queue, func() bool { return !a.gitBusy && !a.refreshing && !d.loading })
		tt.Frame()
		tt.Frame()
	}
	wait()
	if len(d.files) != 1 || d.files[0].diff == nil || d.files[0].review.token == "" {
		t.Fatalf("missing patch: %+v", d.files)
	}
	if err := tt.Click("暂存此块 " + path + ":11"); err != nil {
		t.Fatal(err)
	}
	wait()
	if got := commitDiffGit(t, root, "show", ":"+path); got != "first\n"+middle+"changed" {
		t.Fatalf("index %q: %s", got, a.message)
	}
	if len(d.files) != 2 || d.files[0].review.staged || !d.files[1].review.staged || d.files[0].key() == d.files[1].key() {
		t.Fatalf("partially staged: %+v", d.files)
	}
	if err := tt.Click("行内对比"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("取消暂存此块 " + path + ":11"); err != nil {
		t.Fatal(err)
	}
	wait()
	if got := commitDiffGit(t, root, "show", ":"+path); got != base {
		t.Fatalf("index %q: %s", got, a.message)
	}
	if data, err := os.ReadFile(filepath.Join(root, path)); err != nil || string(data) != next {
		t.Fatalf("working file changed: %q %v", data, err)
	}
	a.openReview()
	wait()
	if len(a.tabs) != 1 || a.active().commitDiff != d {
		t.Fatal("review was duplicated")
	}
	if err := tt.Click("暂存文件 " + path); err != nil {
		t.Fatal(err)
	}
	wait()
	if len(d.files) != 1 || !d.files[0].review.staged || commitDiffGit(t, root, "show", ":"+path) != next {
		t.Fatalf("whole file: %+v", d.files)
	}
}

func TestReviewRejectsStalePatchAndPreservesIndex(t *testing.T) {
	a, _ := testDispatchApp(t)
	root := gitRepository(t)
	const path = "[a].txt"
	for _, name := range []string{path, "a.txt"} {
		commitDiffWrite(t, root, name, "base\n")
	}
	commitDiffGit(t, root, "add", ".")
	commitDiffGit(t, root, "commit", "-m", "base")
	commitDiffWrite(t, root, path, "to stage\n")
	commitDiffWrite(t, root, "a.txt", "other\n")
	change := workspace.Change{Code: " M", Path: path}
	patch, err := a.backend.GitPatch(t.Context(), root, change, false)
	if err != nil || patch.Token == "" || strings.Contains(string(patch.Data), "+other") {
		t.Fatalf("literal patch: %s, %v", patch.Data, err)
	}
	commitDiffWrite(t, root, path, "newer\n")
	if err := a.backend.ApplyGitHunk(t.Context(), root, change, false, patch.Token, 1); err == nil || !strings.Contains(err.Error(), "差异已变化") {
		t.Fatalf("stale patch: %v", err)
	}
	if got := commitDiffGit(t, root, "diff", "--cached"); got != "" {
		t.Fatal(got)
	}
	if err := a.backend.Stage(t.Context(), root, change); err != nil {
		t.Fatal(err)
	}
	if got := commitDiffGit(t, root, "show", ":a.txt"); got != "base" {
		t.Fatalf("also staged a pathspec match: %s", got)
	}
}

func TestReviewUntrackedBinaryAndRename(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	commitDiffWrite(t, root, "old.txt", "before\n")
	commitDiffGit(t, root, "add", ".")
	commitDiffGit(t, root, "commit", "-m", "base")
	commitDiffGit(t, root, "mv", "old.txt", "new.txt")
	commitDiffWrite(t, root, "new.txt", "after\n")
	commitDiffWrite(t, root, "binary.dat", "a\x00b")
	commitDiffWrite(t, root, "untracked.txt", "text\n")
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.repo != nil })
	a.openReview()
	d := a.active().commitDiff
	pumpUntil(t, queue, func() bool { return !d.loading })
	if len(d.files) != 4 {
		t.Fatalf("files: %+v", d.files)
	}
	for _, f := range d.files {
		switch f.path {
		case "binary.dat":
			if f.note != "二进制文件" || f.diff != nil {
				t.Fatalf("binary: %+v", f)
			}
		case "untracked.txt":
			if f.diff == nil || f.diff.New.String() != "text" || f.review.token != "" {
				t.Fatalf("untracked: %+v", f)
			}
		case "new.txt":
			if f.review.staged {
				if f.original != "old.txt" || f.note != "没有文本差异" {
					t.Fatalf("rename: %+v", f)
				}
			} else if f.diff == nil || f.diff.Old.String() != "before" || f.review.token == "" {
				t.Fatalf("modified: %+v", f)
			}
		default:
			t.Fatalf("unexpected file: %+v", f)
		}
	}
}

func TestLineCommitUsesUnsavedBufferAndSkipsReviewTab(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	const name = "file.txt"
	commitDiffWrite(t, root, name, "original\nsecond\n")
	commitDiffGit(t, root, "add", ".")
	commitDiffGit(t, root, "commit", "-m", "original author")
	hash := commitDiffGit(t, root, "rev-parse", "HEAD")
	commitDiffWrite(t, root, name, "original\nchanged\n")
	commitDiffGit(t, root, "commit", "-am", "later")
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.repo != nil })
	a.openReview()
	a.openFile(filepath.Join(root, name))
	pumpUntil(t, queue, func() bool { return a.active().state != nil })
	tab := a.active()
	tab.state.Buffer.Edit(editor.Edit{Text: "new\n"})
	tab.state.Select(0, 0)
	a.openLineCommit()
	pumpUntil(t, queue, func() bool { return a.message != "" })
	if a.message != "当前行尚未提交。" || a.active() != tab {
		t.Fatalf("uncommitted: %s", a.message)
	}
	tab.state.Select(4, 4)
	a.openLineCommit()
	pumpUntil(t, queue, func() bool { return a.active() != tab })
	d := a.active().commitDiff
	if d == nil || d.working || d.hash != hash || d.subject != "original author" {
		t.Fatalf("blame: %+v", d)
	}
	pumpUntil(t, queue, func() bool { return !d.loading })
}

func TestReviewDefersFoldedFilesAndKeepsConflictSeparate(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	a.root = root
	a.repo = &workspace.Repository{Root: root, Changes: []workspace.Change{{Code: "UU", Path: "conflict.txt"}}}
	for i := 0; i < 12; i++ {
		name := itoa(i) + ".txt"
		commitDiffWrite(t, root, name, "new\n")
		a.repo.Changes = append(a.repo.Changes, workspace.Change{Code: "??", Path: name})
	}
	d := &commitDiff{working: true}
	a.tabs = []*fileTab{{path: reviewTitle, commitDiff: d}}
	a.selected = 0
	a.refreshReview(d)
	pumpUntil(t, queue, func() bool { return !d.loading })
	if len(d.files) != 13 || d.files[0].review.section() != "冲突" || d.files[0].diff != nil {
		t.Fatalf("conflict should occur once without a diff: %+v", d.files)
	}
	last := &d.files[12]
	if !last.folded || last.diff != nil || last.note != "" {
		t.Fatalf("unexpected automatic read: %+v", last)
	}
	for i := range d.files[:12] {
		d.files[i].folded = true
	}
	tt := ui.NewTester(a.view, 1280, 900)
	tt.Frame()
	if _, ok := tt.Find("暂存文件 conflict.txt"); ok {
		t.Fatal("conflicted file has a stage action")
	}
	if err := tt.Click("折叠差异：11.txt"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool { return !d.loading })
	if last.folded || last.diff == nil {
		t.Fatalf("not loaded on demand: %+v", last)
	}
	a.refreshReview(d)
	if !d.files[1].folded || d.files[12].folded || !d.loading {
		t.Fatal("lost review expansion state")
	}
	// Hold the patch callback until after the tab has closed.
	select {
	case apply := <-queue:
		a.closeTab(0)
		apply()
	case <-time.After(5 * time.Second):
		t.Fatal("missing patch callback")
	}
	if len(a.tabs) != 0 || d.files[12].diff != nil {
		t.Fatal("closed review received stale data")
	}
}
