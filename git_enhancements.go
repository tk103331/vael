package main

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type stashEntry struct {
	ref     string
	message string
	age     string
}

type stashCreatePrompt struct {
	message          string
	includeUntracked bool
}

// commitFirstLineLen counts runes on the summary line of a commit message.
func commitFirstLineLen(msg string) int {
	first, _, _ := strings.Cut(msg, "\n")
	return utf8.RuneCountInString(strings.TrimRight(first, "\r"))
}

// parseStashList parses output of `git stash list --format=%gd%x00%gs%x00%cr`.
func parseStashList(output string) []stashEntry {
	var out []stashEntry
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x00", 3)
		if len(parts) < 2 {
			continue
		}
		entry := stashEntry{ref: strings.TrimSpace(parts[0]), message: strings.TrimSpace(parts[1])}
		if len(parts) == 3 {
			entry.age = strings.TrimSpace(parts[2])
		}
		out = append(out, entry)
	}
	return out
}

func (a *app) toggleCommitAmend() {
	a.commitAmend = !a.commitAmend
	if a.commitAmend && strings.TrimSpace(a.commit) == "" && a.repo != nil {
		backend, ctx, root, gen := a.backend, a.projectCtx, a.repo.Root, a.generation
		go func() {
			msg, err := backend.Git(ctx, root, "log", "-1", "--pretty=%B")
			a.update(func() {
				if gen != a.generation || err != nil {
					return
				}
				if a.commitAmend && strings.TrimSpace(a.commit) == "" {
					a.commit = strings.TrimSpace(msg)
				}
			})
		}()
	}
}

func (a *app) performCommit(pushAfter bool) {
	if a.repo == nil || a.gitBusy {
		return
	}
	message := strings.TrimSpace(a.commit)
	if message == "" {
		a.message, a.messageKind = "请先输入提交信息。", "info"
		return
	}
	stagedCount := a.changeCount(true)
	unstagedCount := a.changeCount(false)
	amend := a.commitAmend
	stageAll := !amend && stagedCount == 0 && unstagedCount > 0

	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		if stageAll {
			if _, err := backend.Git(ctx, root, "add", "-A"); err != nil {
				return err
			}
		}
		args := []string{"commit", "-m", message}
		if amend {
			args = []string{"commit", "--amend", "-m", message}
		}
		if _, err := backend.Git(ctx, root, args...); err != nil {
			return err
		}
		if pushAfter {
			if _, err := backend.Git(ctx, root, "push"); err != nil {
				return err
			}
		}
		return nil
	}, func() {
		if strings.TrimSpace(a.commit) == message {
			a.commit = ""
		}
		a.commitAmend = false
		a.invalidateGitHistory()
		if pushAfter {
			a.message, a.messageKind = "已提交并推送。", "success"
		} else if amend {
			a.message, a.messageKind = "已修改上次提交。", "success"
		} else {
			a.message, a.messageKind = "已创建提交。", "success"
		}
	})
}

func (a *app) undoLastCommit() {
	if a.repo == nil || a.gitBusy {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	var lastMsg string
	a.runGitAction(func() error {
		msg, err := backend.Git(ctx, root, "log", "-1", "--pretty=%B")
		if err != nil {
			return err
		}
		lastMsg = strings.TrimSpace(msg)
		_, err = backend.Git(ctx, root, "reset", "--soft", "HEAD~1")
		return err
	}, func() {
		if lastMsg != "" && strings.TrimSpace(a.commit) == "" {
			a.commit = lastMsg
		}
		a.commitAmend = false
		a.invalidateGitHistory()
		a.message, a.messageKind = "已撤销上次提交，更改保留在暂存区。", "success"
	})
}

// openFileHistory filters the Commit panel history to commits affecting path.
func (a *app) openFileHistory(path string, isDir bool) {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	rel, err := a.gitRel(a.repo.Root, path)
	if err != nil || rel == "" || strings.HasPrefix(rel, "..") {
		a.message, a.messageKind = "该路径不在当前 Git 仓库内。", "info"
		return
	}
	a.commitPathFilter = filepath.ToSlash(rel)
	a.commitPathIsDir = isDir
	a.resetCommitHistory()
	a.showLeftPanel("commit")
	a.loadCommits()
}

func (a *app) openActiveFileHistory() {
	f := a.active()
	if f == nil || f.path == "" || f.chat != nil || f.diff != nil || f.commitDiff != nil {
		a.message, a.messageKind = "请先打开一个文件。", "info"
		return
	}
	a.openFileHistory(f.path, false)
}

func (a *app) clearFileHistoryFilter() {
	if a.commitPathFilter == "" {
		return
	}
	a.commitPathFilter = ""
	a.commitPathIsDir = false
	a.resetCommitHistory()
	a.loadCommits()
}

// --- Git Stash ---

func (a *app) openStashPrompt(includeUntracked bool) {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	a.stashPrompt = &stashCreatePrompt{includeUntracked: includeUntracked}
}

func (a *app) createStash(message string, includeUntracked bool) {
	if a.repo == nil {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if msg := strings.TrimSpace(message); msg != "" {
		args = append(args, "-m", msg)
	}
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, args...)
		return err
	}, func() {
		a.message, a.messageKind = "已储藏当前更改。", "success"
		if a.stashOpen {
			a.loadStashes()
		}
	})
}

func (a *app) openStashList() {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	a.stashOpen = true
	a.stashQuery = ""
	a.stashSelected = 0
	a.loadStashes()
}

func (a *app) loadStashes() {
	if a.repo == nil || a.disconnected {
		return
	}
	a.stashLoading = true
	backend, ctx, root, gen := a.backend, a.projectCtx, a.repo.Root, a.generation
	go func() {
		out, err := backend.Git(ctx, root, "stash", "list", "--format=%gd%x00%gs%x00%cr")
		a.update(func() {
			if gen != a.generation {
				return
			}
			a.stashLoading = false
			if err != nil {
				a.report(err)
				return
			}
			a.stashes = parseStashList(out)
		})
	}()
}

func (a *app) applyStash(ref string, pop bool) {
	if a.repo == nil || ref == "" {
		return
	}
	verb := "apply"
	doneMsg := "已应用储藏 " + ref
	if pop {
		verb = "pop"
		doneMsg = "已弹出储藏 " + ref
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, "stash", verb, ref)
		return err
	}, func() {
		a.message, a.messageKind = doneMsg, "success"
		if a.stashOpen {
			a.loadStashes()
		}
	})
}

func (a *app) dropStash(ref string) {
	if a.repo == nil || ref == "" {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, "stash", "drop", ref)
		return err
	}, func() {
		a.message, a.messageKind = "已删除储藏 "+ref, "success"
		if a.stashOpen {
			a.loadStashes()
		}
	})
}

func (a *app) stashViews(c *ui.Context, p palette) {
	if a.stashPrompt != nil {
		open := true
		prompt := a.stashPrompt
		ui.Modal(c, &open, func() {
			ui.Column(c).Width(420).Padding(20).Gap(12).Children(func() {
				ui.Text(c, "储藏更改 (Git Stash)").FontSize(16).FontWeight(650)
				ui.Text(c, "暂存当前工作区修改，稍后可随时应用或弹出。").FontSize(11.5).TextColor(p.muted)
				input := ui.TextInput(c, &prompt.message).FillWidth().Placeholder("储藏说明（可选）…").AutoFocus()
				submitted := input.Submitted()
				ui.Checkbox(c, &prompt.includeUntracked, "包含未跟踪文件 (-u)")
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						open = false
					}
					if ui.PrimaryButton(c, "储藏").Clicked() || submitted {
						msg, untracked := prompt.message, prompt.includeUntracked
						open = false
						a.createStash(msg, untracked)
					}
				})
			})
		})
		if !open {
			a.stashPrompt = nil
		}
	}
	if !a.stashOpen {
		return
	}
	query := strings.ToLower(strings.TrimSpace(a.stashQuery))
	var matches []stashEntry
	for _, entry := range a.stashes {
		if query == "" || strings.Contains(strings.ToLower(entry.message), query) || strings.Contains(strings.ToLower(entry.ref), query) {
			matches = append(matches, entry)
		}
	}
	w, h := c.Size()
	ui.Modal(c, &a.stashOpen, func() {
		ui.Column(c).Width(min(560, w-72)).Padding(16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, "Git 储藏 (Stashes)").FontSize(14).FontWeight(650).Grow(1)
				if quiet(c, "新建储藏…", false, p) {
					a.stashOpen = false
					a.openStashPrompt(false)
				}
				if smallIconButton(c, refreshIcon, "刷新储藏列表", p) {
					a.loadStashes()
				}
			})
			ui.TextInput(c, &a.stashQuery).FillWidth().Placeholder("搜索储藏说明或编号…").AutoFocus()
			if a.stashLoading && len(matches) == 0 {
				ui.Text(c, "正在读取储藏列表…").FontSize(12).TextColor(p.muted)
				return
			}
			if len(matches) == 0 {
				ui.Text(c, "当前没有储藏记录。").FontSize(12).TextColor(p.muted)
				return
			}
			ui.Scroll(c).FillWidth().MaxHeight(min(360, h-200)).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, entry := range matches {
						entry := entry
						ui.Row(c).FillWidth().Padding(6, 8).Gap(6).Radius(5).Background(p.card).
							Border(1, p.edge).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Text(c, entry.ref).Font("monospace").FontSize(10.5).TextColor(p.accent).Shrink(0)
									ui.Text(c, entry.age).FontSize(10).TextColor(p.muted).Shrink(0)
								})
								ui.Text(c, entry.message).FontSize(12).TextColor(p.text).SingleLine().Ellipsis("…").Tooltip(entry.message)
							})
							if quiet(c, "查看", false, p) {
								a.stashOpen = false
								a.openCommitDiff(entry.ref, entry.message)
							}
							if quiet(c, "应用", false, p) {
								a.applyStash(entry.ref, false)
							}
							if quiet(c, "弹出", false, p) {
								a.applyStash(entry.ref, true)
							}
							if smallIconButton(c, trashIcon, "删除 "+entry.ref, p) {
								ref := entry.ref
								a.confirm = &confirmation{"删除储藏？", "确认删除 " + ref + "？此操作无法撤销。", func() {
									a.dropStash(ref)
								}}
							}
						})
					}
				})
			})
		})
	})
}

// --- Compare With Clipboard & Two Files ---

func (a *app) compareWithClipboard() {
	f := a.active()
	if f == nil || f.state == nil || f.diff != nil {
		a.message, a.messageKind = "请先打开一个文本文件。", "info"
		return
	}
	clip := mygo.Clipboard.ReadText()
	targetText := f.state.Buffer.String()
	title := filepath.Base(f.path) + " ↔ 剪贴板"
	if sel := f.state.SelectedText(); sel != "" {
		targetText = sel
		title = filepath.Base(f.path) + " (选区) ↔ 剪贴板"
	}
	lang := f.state.Buffer.Language()
	before := editor.NewBuffer(clip)
	after := editor.NewBuffer(targetText)
	before.SetLanguage(lang)
	after.SetLanguage(lang)
	diff := &editor.DiffState{
		Old: before, New: after, Layout: a.diffLayout,
		ExpandUnchanged: a.diffExpandUnchanged,
		KeepScrollbars:  true, Font: a.editorFont(), LineHeight: a.editorLineHeight(),
	}
	tab := &fileTab{path: title, diff: diff}
	a.attachDiffReviewHooks(tab, f.path, diff)
	a.tabs = append(a.tabs, tab)
	a.focusTab(len(a.tabs) - 1)
}

func (a *app) selectFileForCompare(path string) {
	a.comparePickPath = path
	a.message, a.messageKind = "已选择对比基准："+filepath.Base(path)+"，可在另一个文件上右键「与已选文件比较」。", "info"
}

func (a *app) compareTwoFiles(leftPath, rightPath string) {
	if !a.requireProject() || leftPath == "" || rightPath == "" {
		return
	}
	backend, ctx, gen := a.backend, a.projectCtx, a.generation
	go func() {
		leftText, err1 := backend.Read(ctx, leftPath)
		if err1 != nil {
			a.update(func() {
				if gen == a.generation {
					a.report(err1)
				}
			})
			return
		}
		rightText, err2 := backend.Read(ctx, rightPath)
		if err2 != nil {
			a.update(func() {
				if gen == a.generation {
					a.report(err2)
				}
			})
			return
		}
		a.update(func() {
			if gen != a.generation {
				return
			}
			before := editor.NewBuffer(leftText)
			after := editor.NewBuffer(rightText)
			before.SetLanguage(a.languageForFile(leftPath))
			after.SetLanguage(a.languageForFile(rightPath))
			title := filepath.Base(leftPath) + " ↔ " + filepath.Base(rightPath)
			diff := &editor.DiffState{
				Old: before, New: after, Layout: a.diffLayout,
				ExpandUnchanged: a.diffExpandUnchanged,
				KeepScrollbars:  true, Font: a.editorFont(), LineHeight: a.editorLineHeight(),
			}
			tab := &fileTab{path: title, diff: diff}
			a.attachDiffReviewHooks(tab, rightPath, diff)
			a.tabs = append(a.tabs, tab)
			a.focusTab(len(a.tabs) - 1)
		})
	}()
}

// swapDiffSides reverses Old and New in a standalone diff tab.
func (a *app) swapDiffSides(tab *fileTab) {
	if tab == nil || tab.diff == nil {
		return
	}
	tab.diff.Old, tab.diff.New = tab.diff.New, tab.diff.Old
}

// setCommitDiffFoldAll folds or unfolds every file in a multi-file diff tab.
func (a *app) setCommitDiffFoldAll(d *commitDiff, folded bool) {
	if d == nil {
		return
	}
	for i := range d.files {
		d.files[i].folded = folded
	}
	if d.working && !folded {
		a.loadReviewFiles(d)
	}
}
