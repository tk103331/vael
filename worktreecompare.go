package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
	"vael/internal/workspace"
)

// worktreeLabel names a worktree in a title: its branch, or its head when
// it is detached.
func worktreeLabel(worktree workspace.Worktree) string {
	if worktree.Branch != "" {
		return worktree.Branch
	}
	if worktree.Detached {
		return "分离 HEAD " + shortHash(worktree.Head)
	}
	return filepath.Base(worktree.Path)
}

// openWorktreeCompare opens a tab that compares the files of a worktree,
// committed and uncommitted, with the working tree of the project that is
// open: the two checkouts side by side, as a branch compare but for folders.
func (a *app) openWorktreeCompare(worktree workspace.Worktree) {
	if a.repo == nil || worktree.Bare || worktree.Prunable || !a.requireProject() {
		return
	}
	if filepath.Clean(worktree.Path) == filepath.Clean(a.root) {
		return
	}
	for i, tab := range a.tabs {
		if d := tab.commitDiff; d != nil && d.worktree == worktree.Path {
			a.focusTab(i)
			return
		}
	}
	ctx, cancel := context.WithCancel(a.projectCtx)
	title := "Worktree " + worktreeLabel(worktree) + " ↔ 当前工作区"
	d := &commitDiff{worktree: worktree.Path, subject: title, loading: true, cancel: cancel}
	tab := &fileTab{path: title, commitDiff: d}
	a.tabs = append(a.tabs, tab)
	a.focusTab(len(a.tabs) - 1)
	backend, root, target := a.backend, a.repo.Root, worktree.Path
	generation := a.generation
	apply := func(fn func()) {
		a.update(func() {
			if generation != a.generation || ctx.Err() != nil {
				return
			}
			for _, open := range a.tabs {
				if open == tab {
					fn()
					return
				}
			}
		})
	}
	go func() {
		paths, err := worktreeDiffPaths(ctx, backend, root, target)
		if err != nil {
			apply(func() {
				d.loading, d.err, d.cancel = false, err.Error(), nil
				cancel()
			})
			return
		}
		apply(func() {
			d.files = make([]commitDiffFile, len(paths))
			for i, path := range paths {
				d.files[i] = commitDiffFile{code: "M", path: path, original: path}
			}
		})
		for i, path := range paths {
			if ctx.Err() != nil {
				return
			}
			left, leftOK := readWorktreeFile(ctx, a, backend, target, path)
			right, rightOK := readWorktreeFile(ctx, a, backend, root, path)
			apply(func() {
				f := &d.files[i]
				switch {
				case !leftOK:
					f.code = "D"
				case !rightOK:
					f.code = "A"
				}
				if strings.ContainsRune(left, '\x00') || strings.ContainsRune(right, '\x00') {
					f.note = "二进制文件"
					return
				}
				before, after := editor.NewBuffer(right), editor.NewBuffer(left)
				before.SetLanguage(a.languageForFile(path))
				after.SetLanguage(a.languageForFile(path))
				f.diff = &editor.DiffState{Old: before, New: after, Layout: editor.DiffSplit, FitContent: true}
			})
		}
		apply(func() {
			d.loading, d.cancel = false, nil
			cancel()
		})
	}()
}

func readWorktreeFile(ctx context.Context, a *app, backend *core.Client, dir, path string) (string, bool) {
	text, err := backend.Read(ctx, a.joinPath(dir, path))
	if err != nil {
		return "", false
	}
	return text, true
}

// worktreeDiffPaths are the files two checkouts differ in: what their heads
// differ in, what each has uncommitted, and the files each has untracked.
func worktreeDiffPaths(ctx context.Context, backend *core.Client, root, target string) ([]string, error) {
	head := func(dir string) (string, error) {
		out, err := backend.Git(ctx, dir, "rev-parse", "HEAD")
		return strings.TrimSpace(out), err
	}
	targetHead, err := head(target)
	if err != nil {
		return nil, err
	}
	rootHead, err := head(root)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var paths []string
	add := func(output string) {
		for _, path := range strings.Split(output, "\x00") {
			if path == "" || !filepath.IsLocal(filepath.FromSlash(path)) || seen[path] {
				continue
			}
			seen[path] = true
			paths = append(paths, path)
		}
	}
	for _, query := range []struct {
		dir  string
		args []string
	}{
		{root, []string{"diff", "--name-only", "-z", targetHead, rootHead}},
		{target, []string{"diff", "--name-only", "-z", "HEAD"}},
		{root, []string{"diff", "--name-only", "-z", "HEAD"}},
		{target, []string{"ls-files", "-z", "--others", "--exclude-standard"}},
		{root, []string{"ls-files", "-z", "--others", "--exclude-standard"}},
	} {
		output, err := backend.Git(ctx, query.dir, query.args...)
		if err != nil {
			return nil, err
		}
		add(output)
	}
	sort.Strings(paths)
	return paths, nil
}

// migrateWorktreeChanges asks before applying the uncommitted changes of a
// worktree to the working tree of the project that is open.
func (a *app) migrateWorktreeChanges(worktree workspace.Worktree) {
	if a.repo == nil || worktree.Bare || worktree.Prunable || a.gitBusy {
		return
	}
	if filepath.Clean(worktree.Path) == filepath.Clean(a.root) {
		return
	}
	target := worktree
	a.confirm = &confirmation{
		title: "迁移未提交改动？",
		message: "把“" + worktreeLabel(target) + "”的未提交更改应用到当前工作区。" +
			"已跟踪文件以补丁应用，未跟踪文件只在当前工作区没有同名文件时复制。",
		action: func() { a.migrateWorktreeChangesNow(target) },
	}
}

func (a *app) migrateWorktreeChangesNow(worktree workspace.Worktree) {
	if a.repo == nil || a.gitBusy {
		return
	}
	a.gitBusy = true
	root, source, backend, ctx := a.repo.Root, worktree.Path, a.backend, a.projectCtx
	generation := a.generation
	go func() {
		defer func() {
			a.update(func() {
				if generation != a.generation {
					return
				}
				a.gitBusy = false
				if a.bottomTab == "git" && a.gitTab == "worktrees" {
					a.worktreesLoading = false
					a.loadWorktrees()
				}
			})
		}()
		tracked, err := backend.Git(ctx, source, "diff", "--name-only", "-z", "HEAD")
		if err != nil {
			a.failWorktreeMigration(err)
			return
		}
		trackedFiles := 0
		for _, path := range strings.Split(tracked, "\x00") {
			if path != "" {
				trackedFiles++
			}
		}
		if trackedFiles > 0 {
			patch := fmt.Sprintf("git -C %s diff --binary HEAD | git -C %s apply --check -",
				core.QuoteShell(source), core.QuoteShell(root))
			result, runErr := backend.Run(ctx, root, patch, time.Minute)
			if runErr != nil || result.Code != 0 {
				detail := strings.TrimSpace(result.Output)
				if detail != "" {
					detail = "：" + tailLine(detail)
				}
				a.failWorktreeMigration(fmt.Errorf("当前工作区的改动与补丁冲突，未应用%s", detail))
				return
			}
			apply := fmt.Sprintf("git -C %s diff --binary HEAD | git -C %s apply -",
				core.QuoteShell(source), core.QuoteShell(root))
			result, runErr = backend.Run(ctx, root, apply, time.Minute)
			if runErr != nil || result.Code != 0 {
				a.failWorktreeMigration(fmt.Errorf("应用补丁失败%s", tailLine(strings.TrimSpace(result.Output))))
				return
			}
		}
		untracked, err := backend.Git(ctx, source, "ls-files", "-z", "--others", "--exclude-standard")
		if err != nil {
			a.failWorktreeMigration(err)
			return
		}
		copied, skipped := 0, 0
		for _, name := range strings.Split(untracked, "\x00") {
			if name == "" || !filepath.IsLocal(filepath.FromSlash(name)) {
				continue
			}
			destination := a.joinPath(root, name)
			if _, statErr := backend.Stat(ctx, destination); statErr == nil {
				skipped++
				continue
			}
			data, _, readErr := backend.ReadBytes(ctx, a.joinPath(source, name))
			if readErr != nil {
				continue
			}
			if writeErr := backend.WriteBytes(ctx, destination, data, 0o644); writeErr != nil {
				a.failWorktreeMigration(writeErr)
				return
			}
			copied++
		}
		a.update(func() {
			if generation != a.generation {
				return
			}
			a.refreshGit()
			message := fmt.Sprintf("已迁移 %d 个已跟踪文件的改动", trackedFiles)
			if copied > 0 || skipped > 0 {
				message += fmt.Sprintf("，复制 %d 个未跟踪文件", copied)
				if skipped > 0 {
					message += fmt.Sprintf("，跳过 %d 个已存在的文件", skipped)
				}
			}
			a.message, a.messageKind = message+"。", "success"
		})
	}()
}

func (a *app) failWorktreeMigration(err error) {
	a.update(func() {
		a.message, a.messageKind = "迁移失败："+err.Error(), "error"
	})
}

func tailLine(text string) string {
	text = strings.TrimSpace(text)
	if index := strings.LastIndexByte(text, '\n'); index >= 0 {
		return strings.TrimSpace(text[index+1:])
	}
	return text
}
