package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"vael/internal/workspace"
)

var discardIcon = lineIcon(`<path d="M3 10h11a6 6 0 0 1 0 12"/><polyline points="8 5 3 10 8 15"/>`)
var openFileIcon = lineIcon(`<path d="M14 3h7v7M21 3 10 14"/><path d="M10 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-5"/>`)

// Porcelain's two columns describe the index and worktree separately.
// Show the status of this section, rather than the raw two-column record.
func gitChangeStatus(change workspace.Change, staged bool) (code, description string) {
	if change.Code == "??" {
		return "?", "未跟踪"
	}
	switch change.Code {
	case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
		return "U", "合并冲突"
	}
	i := 1
	if staged {
		i = 0
	}
	if len(change.Code) <= i {
		return "?", "未知变更"
	}
	code = change.Code[i : i+1]
	description = map[string]string{
		"M": "修改", "A": "新增", "D": "删除", "R": "重命名", "C": "复制", "T": "类型变更",
	}[code]
	if description == "" {
		return "?", "未知变更"
	}
	return code, description
}

func (a *app) gitChangesView(c *ui.Context, p palette) {
	ui.Column(c).Fill().MinHeight(0).Gap(6).Children(func() {
		a.gitOperationView(c, p)
		input := ui.TextInput(c, &a.commit).FillWidth().Height(32).Shrink(0).Padding(3, 8).Radius(5).
			Placeholder("提交信息…").Label("提交信息")
		a.panelInput(c, "commit", input)
		canCommit := !a.gitBusy && strings.TrimSpace(a.commit) != ""
		if ui.PrimaryButton(c, "提交已暂存的更改").FillWidth().Height(30).Shrink(0).Radius(5).
			Disabled(!canCommit).Clicked() || input.Submitted() && canCommit {
			backend, ctx, root, message := a.backend, a.projectCtx, a.repo.Root, a.commit
			a.runGitAction(func() error { _, err := backend.Git(ctx, root, "commit", "-m", message); return err }, func() {
				if a.commit == message {
					a.commit = ""
				}
				a.invalidateGitHistory()
			})
		}
		ui.Scroll(c).Label("变更文件列表").FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(0, 8, 0, 0).Gap(6).Children(func() {
				conflicted := a.conflictedChanges()
				if len(conflicted) > 0 {
					ui.Column(c).FillWidth().Gap(1).Children(func() {
						a.gitSectionCount(c, p, "冲突文件", len(conflicted))
						for _, change := range conflicted {
							change := change
							a.gitConflictRow(c, p, change)
						}
					})
				}
				for _, staged := range []bool{true, false} {
					ui.Column(c).FillWidth().Gap(1).Children(func() {
						title := "工作区更改"
						if staged {
							title = "已暂存的更改"
						}
						count := a.changeCount(staged)
						a.gitSectionCount(c, p, title, count)
						for _, change := range a.repo.Changes {
							if change.Conflicted() {
								continue
							}
							if staged && change.Staged() || !staged && change.Unstaged() {
								a.gitChangeRow(c, p, change, staged)
							}
						}
						if count == 0 {
							ui.Text(c, "没有更改").FontSize(11).TextColor(p.muted).Padding(2)
						}
					})
				}
			})
		})
	})
}

func (a *app) gitOperationView(c *ui.Context, p palette) {
	if a.gitOperation == "" {
		return
	}
	label := map[string]string{"merge": "正在合并", "rebase": "正在变基", "cherry-pick": "正在 Cherry-pick", "revert": "正在 Revert"}[a.gitOperation]
	ui.Column(c).FillWidth().Padding(7).Gap(5).Background(p.card).Radius(6).Children(func() {
		ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, alertIcon).Size(13, 13).TextColor(p.warn)
			ui.Text(c, label).FontSize(11.5).FontWeight(650).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(label)
			if conflicts := len(a.conflictedChanges()); conflicts > 0 {
				ui.Text(c, fmt.Sprintf("%d 个冲突", conflicts)).FontSize(10).TextColor(p.warn).Shrink(0)
			}
		})
		ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
			action := func(name, tip, flag string) {
				b := quietRow(c, name, false, p).Padding(0, 6).Height(24).Label(tip).Tooltip(tip).Disabled(a.gitBusy)
				if b.Clicked() {
					a.runGitOperation(a.gitOperation, flag)
				}
			}
			action("继续", "继续", "--continue")
			if a.gitOperation == "rebase" || a.gitOperation == "cherry-pick" {
				action("跳过", "跳过当前提交", "--skip")
			}
			action("中止", "中止", "--abort")
		})
	})
}

func (a *app) gitChangeRow(c *ui.Context, p palette, change workspace.Change, staged bool) {
	code, description := gitChangeStatus(change, staged)
	color := logCodeColor(code, p)
	ui.Row(c).FillWidth().Height(24).Gap(2).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(24).Padding(0, 4).Gap(6).Radius(4).
			AlignItems(ui.Center).Justify(ui.Start).Label(change.Path)
		if b.Hovered() {
			b.Background(p.edge)
		}
		b.Tooltip(description + " · " + change.Path)
		b.Children(func() {
			ui.Text(c, code).Width(14).Shrink(0).Font("monospace").FontSize(10.5).FontWeight(650).
				TextColor(color).TextAlign(ui.Center).Label(description)
			ui.Text(c, change.Path).Grow(1).MinWidth(0).FontSize(11).TextColor(p.text).SingleLine().Ellipsis("…").TruncateStart()
		})
		if b.Clicked() {
			a.openDiff(change, staged)
		}
		backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
		icon, tip := plusIcon, "暂存 "+change.Path
		if staged {
			icon, tip = minusIcon, "取消暂存 "+change.Path
		}
		if !a.gitBusy && smallIconButton(c, icon, tip, p) {
			a.runGitAction(func() error {
				if staged {
					return backend.Unstage(ctx, root, change)
				}
				return backend.Stage(ctx, root, change)
			}, nil)
		}
		if !staged && !a.gitBusy && smallIconButton(c, discardIcon, "放弃更改 "+change.Path, p) {
			generation := a.generation
			a.confirm = &confirmation{"放弃更改？", "“" + change.Path + "”在工作区中的修改将被丢弃，无法撤销。", func() {
				if generation == a.generation {
					a.discardChange(change)
				}
			}}
		}
		if smallIconButton(c, openFileIcon, "打开文件 "+change.Path, p) {
			a.openFile(a.joinPath(root, change.Path))
		}
	})
}

// conflictedChanges are the files Git reports as unmerged.
func (a *app) conflictedChanges() []workspace.Change {
	if a.repo == nil {
		return nil
	}
	var found []workspace.Change
	for _, change := range a.repo.Changes {
		if change.Conflicted() {
			found = append(found, change)
		}
	}
	return found
}

// gitConflictRow is a file in a merge conflict: a click opens it with the
// conflict toolbar above the editor.
func (a *app) gitConflictRow(c *ui.Context, p palette, change workspace.Change) {
	ui.Row(c).FillWidth().Height(24).Gap(2).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(24).Padding(0, 4).Gap(6).Radius(4).
			AlignItems(ui.Center).Justify(ui.Start).Label("解决冲突 " + change.Path)
		if b.Hovered() {
			b.Background(p.edge)
		}
		b.Tooltip("合并冲突 · " + change.Path + " · 打开后可保留当前或传入的一侧")
		b.Children(func() {
			ui.Icon(c, alertIcon).Size(11, 11).TextColor(p.warn)
			ui.Text(c, change.Path).Grow(1).MinWidth(0).FontSize(11).TextColor(p.text).SingleLine().Ellipsis("…").TruncateStart()
		})
		if b.Clicked() {
			a.openConflict(change)
		}
	})
}

// openConflict opens a conflicted file, whose toolbar puts the first
// conflict in view.
func (a *app) openConflict(change workspace.Change) {
	if a.repo == nil {
		return
	}
	a.openFile(a.joinPath(a.repo.Root, change.Path))
}

func (a *app) gitHistoryView(c *ui.Context, p palette) {
	ui.Column(c).Fill().MinHeight(0).Gap(3).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "提交历史").FontSize(12).FontWeight(650).TextColor(p.text).Grow(1)
			if len(a.commits) > 0 {
				ui.Textf(c, "%d", len(a.commits)).FontSize(10.5).TextColor(p.muted)
			}
			if smallIconButton(c, refreshIcon, "刷新提交历史", p) {
				a.resetCommitHistory()
				a.loadCommits()
			}
		})
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.commitQuery).Grow(1).MinWidth(0).Height(24).Padding(1, 5).
				Placeholder("检索提交说明或哈希…").Label("检索提交历史")
			if a.commitMore && quiet(c, "加载更多", false, p) && !a.commitsLoading {
				a.loadCommits()
			}
		})
		ui.Scroll(c).Key(a.commitQuery).Label("提交历史列表").FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(0, 8, 0, 0).Children(func() {
				if a.commitsLoading {
					ui.Text(c, "正在读取提交…").FontSize(11).TextColor(p.muted).Padding(2)
				}
				shown := 0
				query := strings.ToLower(strings.TrimSpace(a.commitQuery))
				for _, line := range a.commits {
					if query != "" && !strings.Contains(strings.ToLower(line), query) {
						continue
					}
					shown++
					hash, subject := line, ""
					if i := strings.Index(line, " "); i > 0 {
						hash, subject = line[:i], strings.TrimSpace(line[i+1:])
					}
					row := ui.ButtonBase(c).FillWidth().Height(22).Padding(0, 4).Gap(6).Radius(3).
						AlignItems(ui.Center).Label("提交：" + line).Cursor(ui.CursorPointer)
					if row.Hovered() {
						row.Background(p.edge)
					}
					row.Tooltip(subject + " · 双击查看提交 Diff")
					row.Children(func() {
						ui.Text(c, hash).Font("monospace").FontSize(10).TextColor(p.accent).Width(54).Shrink(0).SingleLine().Ellipsis("…")
						ui.Text(c, subject).FontSize(11).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					})
					if row.DoubleClicked() {
						a.openCommitDiff(hash, subject)
					}
				}
				if shown == 0 && !a.commitsLoading {
					message := "没有提交"
					if len(a.commits) > 0 {
						message = "没有匹配的提交"
					}
					ui.Text(c, message).FontSize(11).TextColor(p.muted).Padding(2)
				}
			})
		})
	})
}
