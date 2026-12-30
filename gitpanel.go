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
		ui.Row(c).FillWidth().Height(32).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			input := ui.TextInput(c, &a.commit).Grow(1).MinWidth(0).Height(32).Padding(3, 8).Radius(5).
				Placeholder("提交信息…").Label("提交信息")
			a.panelInput(c, "commit", input)
			if input.Submitted() && !a.gitBusy && strings.TrimSpace(a.commit) != "" {
				a.performCommit(false)
			}
			aiTip := "使用已配置的 ACP Agent 生成提交信息"
			if a.aiCommitBusy {
				aiTip = "正在生成提交信息（点击停止）"
			}
			if iconButton(c, agentIcon, aiTip, a.aiCommitBusy, p) {
				a.generateAICommitMessage()
			}
		})
		if n := commitFirstLineLen(a.commit); n > 50 {
			color := p.muted
			if n > 72 {
				color = p.warn
			}
			ui.Textf(c, "首行 %d 字符（建议不超过 72）", n).FontSize(10).TextColor(color)
		}
		stagedCount := a.changeCount(true)
		unstagedCount := a.changeCount(false)
		canCommit := !a.gitBusy && strings.TrimSpace(a.commit) != ""
		commitLabel := "提交已暂存的更改"
		if a.commitAmend {
			commitLabel = "修改上次提交 (Amend)"
		} else if stagedCount == 0 && unstagedCount > 0 {
			commitLabel = "暂存全部并提交"
		}
		ui.Row(c).FillWidth().Height(30).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, commitLabel).Grow(1).MinWidth(0).Height(30).Radius(5).
				Disabled(!canCommit).Clicked() {
				a.performCommit(false)
			}
			more := ui.ButtonBase(c).Size(28, 30).Shrink(0).Radius(5).Center().
				Background(p.card).Border(1, p.edge).Label("更多提交操作")
			if more.Hovered() {
				more.Background(p.edge)
			}
			more.Children(func() { ui.Icon(c, chevronDownIcon).Size(11, 11).TextColor(p.text) })
			more.Tooltip("更多提交与储藏操作")
			more.Menu(func(m *ui.Menu) {
				if m.Item("提交并推送").Chosen() {
					a.performCommit(true)
				}
				amendTitle := "修改上次提交 (Amend)"
				if a.commitAmend {
					amendTitle = "✓ 修改上次提交 (Amend)"
				}
				if m.Item(amendTitle).Chosen() {
					a.toggleCommitAmend()
				}
				if m.Item("撤销上次提交（保留暂存）").Chosen() {
					a.undoLastCommit()
				}
				m.Separator()
				if m.Item("储藏更改…").Chosen() {
					a.openStashPrompt(false)
				}
				if m.Item("储藏更改（含未跟踪文件）…").Chosen() {
					a.openStashPrompt(true)
				}
				if m.Item("管理储藏…").Chosen() {
					a.openStashList()
				}
				m.Separator()
				treeTitle := "按目录树查看更改"
				if a.commitTreeMode {
					treeTitle = "✓ 按目录树查看更改"
				}
				if m.Item(treeTitle).Chosen() {
					a.commitTreeMode = !a.commitTreeMode
				}
			})
		})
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
					staged := staged
					ui.Column(c).FillWidth().Gap(1).Children(func() {
						title := "工作区更改"
						if staged {
							title = "已暂存的更改"
						}
						var sectionChanges []workspace.Change
						for _, change := range a.repo.Changes {
							if change.Conflicted() {
								continue
							}
							if staged && change.Staged() || !staged && change.Unstaged() {
								sectionChanges = append(sectionChanges, change)
							}
						}
						count := len(sectionChanges)
						ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, title).FontSize(12).FontWeight(650).TextColor(p.text).Grow(1)
							if count > 0 {
								ui.Textf(c, "%d", count).FontSize(10.5).TextColor(p.muted).FontFeatures("tnum")
								if !a.gitBusy {
									if staged {
										if smallIconButton(c, minusIcon, "取消暂存全部更改", p) {
											a.unstageAllChanges()
										}
									} else {
										if smallIconButton(c, plusIcon, "暂存全部更改", p) {
											a.stageAllChanges()
										}
										if smallIconButton(c, discardIcon, "放弃全部工作区更改", p) {
											a.confirm = &confirmation{"放弃全部工作区更改？", "将还原所有已修改文件并删除未跟踪文件，此操作无法撤销。", func() {
												a.discardAllUnstagedChanges()
											}}
										}
									}
								}
							}
						})
						if a.commitTreeMode && count > 0 {
							tree := buildChangeTree(sectionChanges)
							a.renderChangeTree(c, p, tree, staged, 0)
						} else {
							for _, change := range sectionChanges {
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
	a.gitChangeRowIndented(c, p, change, staged, 0, change.Path)
}

func (a *app) gitChangeRowIndented(c *ui.Context, p palette, change workspace.Change, staged bool, indent float32, displayName string) {
	code, description := gitChangeStatus(change, staged)
	color := logCodeColor(code, p)
	ui.Row(c).FillWidth().Height(24).Padding(0, 0, 0, indent).Gap(2).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(24).Padding(0, 4).Gap(6).Radius(4).
			AlignItems(ui.Center).Justify(ui.Start).Label(change.Path)
		if b.Hovered() {
			b.Background(p.edge)
		}
		b.Tooltip(description + " · " + change.Path)
		b.Children(func() {
			ui.Text(c, code).Width(14).Shrink(0).Font("monospace").FontSize(10.5).FontWeight(650).
				TextColor(color).TextAlign(ui.Center).Label(description)
			ui.Text(c, displayName).Grow(1).MinWidth(0).FontSize(11).TextColor(p.text).SingleLine().Ellipsis("…").TruncateStart()
		})
		if b.Clicked() {
			a.openDiff(change, staged)
		}
		root := a.repo.Root
		icon, tip := plusIcon, "暂存 "+change.Path
		if staged {
			icon, tip = minusIcon, "取消暂存 "+change.Path
		}
		if !a.gitBusy && smallIconButton(c, icon, tip, p) {
			a.changeStage(change, staged)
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
			title := "提交历史"
			if a.commitPathFilter != "" {
				title = "路径历史"
			}
			ui.Text(c, title).FontSize(12).FontWeight(650).TextColor(p.text).Grow(1)
			if len(a.commits) > 0 {
				ui.Textf(c, "%d", len(a.commits)).FontSize(10.5).TextColor(p.muted)
			}
			if smallIconButton(c, refreshIcon, "刷新提交历史", p) {
				a.resetCommitHistory()
				a.loadCommits()
			}
		})
		if a.commitPathFilter != "" {
			ui.Row(c).FillWidth().Height(24).Shrink(0).Padding(0, 6).Gap(4).Radius(4).
				Background(p.selected).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.commitPathFilter).Font("monospace").FontSize(10.5).TextColor(p.text).
					Grow(1).MinWidth(0).SingleLine().Ellipsis("…").TruncateStart().Tooltip("当前仅显示影响此路径的提交：" + a.commitPathFilter)
				if smallIconButton(c, xIcon, "清除路径筛选", p) {
					a.clearFileHistoryFilter()
				}
			})
		}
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
