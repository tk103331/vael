package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"vael/internal/core"
	"vael/internal/workspace"
)

var lockIcon = lineIcon(`<rect x="4" y="10" width="16" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>`)
var unlockIcon = lineIcon(`<rect x="4" y="10" width="16" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 7-2"/>`)

// worktreePrompt is the dialog that makes a worktree: a new branch, an
// existing one, or a detached checkout, with the files it should copy.
type worktreePrompt struct {
	Name, From, Location string
	Existing, Detached   bool
	// Pull makes the worktree from a pull or merge request: PullRequest is
	// its number, #number or URL.
	Pull         bool
	PullRequest  string
	Setup        string
	CopyIncludes bool
	OpenAfter    bool
	Error        string
	Loading      bool
}

// linkedWorktreeName is the branch of the worktree the project is open in,
// when it is a linked one rather than the repository's main worktree.
func (a *app) linkedWorktreeName() (string, bool) {
	root := filepath.Clean(a.root)
	for i, worktree := range a.worktrees {
		if filepath.Clean(worktree.Path) != root || i == 0 {
			continue
		}
		if worktree.Branch != "" {
			return worktree.Branch, true
		}
		if worktree.Detached {
			return "分离 HEAD " + shortHash(worktree.Head), true
		}
		return filepath.Base(worktree.Path), true
	}
	return "", false
}

// worktreeName is what the title bar says the project's worktree is: the
// main worktree, the branch of another one, or the branch the repository is
// on when the list is not read yet.
func (a *app) worktreeName() string {
	root := filepath.Clean(a.root)
	for i, worktree := range a.worktrees {
		if filepath.Clean(worktree.Path) != root {
			continue
		}
		if i == 0 {
			return "主工作区"
		}
		if worktree.Branch != "" {
			return worktree.Branch
		}
		if worktree.Detached {
			return "分离 HEAD " + shortHash(worktree.Head)
		}
		return filepath.Base(worktree.Path)
	}
	if a.repo != nil && a.repo.Branch != "" {
		return a.repo.Branch
	}
	return "主工作区"
}

// worktreeSwitcher is the title bar's worktree menu: the worktrees of the
// repository, and the way to manage them.
func (a *app) worktreeSwitcher(c *ui.Context, p palette) {
	name := a.worktreeName()
	label := "Worktree：" + name
	b := ui.ButtonBase(c).Height(24).Padding(0, 6).Radius(5).Gap(5).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		ui.Icon(c, branchIcon).Size(12, 12).TextColor(p.muted)
		ui.Text(c, name).FontSize(12).TextColor(p.text).SingleLine().Ellipsis("…")
		ui.Icon(c, chevronDownIcon).Size(9, 9).TextColor(p.muted)
	})
	b.Tooltip("切换 Worktree · " + a.root)
	if b.Clicked() {
		a.worktreeMenuOpen = !a.worktreeMenuOpen
		if a.worktreeMenuOpen {
			a.loadWorktrees()
		}
	}
	ui.Popover(c, b, &a.worktreeMenuOpen, func() { a.worktreeMenu(c, p) })
}

func (a *app) worktreeMenu(c *ui.Context, p palette) {
	ui.Column(c).Width(320).Padding(6).Gap(2).Children(func() {
		ui.Row(c).FillWidth().Height(28).Padding(0, 6).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "仓库 Worktree").FontSize(11.5).FontWeight(650).TextColor(p.text).Grow(1)
			if iconButton(c, refreshIcon, "刷新 Worktree", a.worktreesLoading, p) {
				a.loadWorktrees()
			}
		})
		if a.worktreesLoading && len(a.worktrees) == 0 {
			ui.Text(c, "正在读取 Worktree…").FontSize(10.5).TextColor(p.muted).Padding(4, 6)
		}
		if a.worktreesError != "" {
			ui.Text(c, a.worktreesError).FontSize(10.5).TextColor(p.warn).Padding(4, 6)
		}
		root := filepath.Clean(a.root)
		for i, worktree := range a.worktrees {
			worktree, i := worktree, i
			current := filepath.Clean(worktree.Path) == root
			title := worktree.Branch
			if title == "" && worktree.Detached {
				title = "分离 HEAD " + shortHash(worktree.Head)
			}
			if title == "" {
				title = "未命名分支"
			}
			if i == 0 {
				title = "主工作区 · " + title
			}
			if changes := a.worktreeChanges[worktree.Path]; changes > 0 {
				title += fmt.Sprintf(" · %d 项更改", changes)
			}
			if worktree.Prunable {
				title += " · 目录已丢失"
			}
			row := ui.ButtonBase(c).FillWidth().Height(40).Padding(0, 8).Gap(8).Radius(5).
				AlignItems(ui.Center).Label("Worktree " + title)
			if current {
				row.Background(p.selected)
			} else if row.Hovered() && !worktree.Prunable {
				row.Background(p.edge)
			}
			row.Children(func() {
				ui.Icon(c, branchIcon).Size(13, 13).Shrink(0).TextColor(p.muted)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					color := p.text
					if worktree.Prunable {
						color = p.muted
					}
					ui.Text(c, title).FontSize(11.5).TextColor(color).SingleLine().Ellipsis("…")
					ui.Text(c, worktree.Path).Font("monospace").FontSize(9.5).TextColor(p.muted).
						SingleLine().Ellipsis("…")
				})
				if worktree.Locked {
					ui.Icon(c, lockIcon).Size(10, 10).Shrink(0).TextColor(p.warn)
				}
				if current {
					ui.Icon(c, checkIcon).Size(11, 11).Shrink(0).TextColor(p.accent)
				}
			})
			if worktree.Prunable {
				row.Tooltip("目录已丢失：" + worktree.Path)
				continue
			}
			if row.Clicked() {
				a.switchWorktree(worktree)
			}
		}
		if len(a.worktrees) == 0 && !a.worktreesLoading && a.worktreesError == "" {
			ui.Text(c, "没有可显示的 Worktree。").FontSize(10.5).TextColor(p.muted).Padding(4, 6)
		}
		ui.Divider(c).Margin(4, 0)
		a.environmentMenuItem(c, p, plusIcon, "新建 Worktree…", func() {
			a.worktreeMenuOpen = false
			a.openWorktreePrompt()
		})
		a.environmentMenuItem(c, p, gearIcon, "管理 Worktree…", func() {
			a.worktreeMenuOpen = false
			a.showWorktrees()
		})
	})
}

// worktreeProjectName names the repository of a folder that Vael put in a
// worktree folder, so a worktree reads as the project it belongs to.
func worktreeProjectName(root string) (string, bool) {
	clean := filepath.ToSlash(filepath.Clean(root))
	index := strings.LastIndex(clean, "/.vael-worktrees/")
	if index < 0 {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(clean[index:], "/.vael-worktrees/"), "/")
	if len(parts) < 2 {
		return "", false
	}
	name := parts[0]
	if dash := strings.LastIndexByte(name, '-'); dash > 0 && len(name)-dash-1 == 8 {
		name = name[:dash]
	}
	return name, name != ""
}

// repoName is the folder of the repository's main worktree, so that every
// worktree of it keeps the same name and badge.
func (a *app) repoName() string {
	if len(a.worktrees) > 0 {
		if name := filepath.Base(filepath.Clean(a.worktrees[0].Path)); name != "." && name != "" {
			return name
		}
	}
	return filepath.Base(a.root)
}

// worktreeOfBranch is the worktree that has a branch checked out, when the
// project is not the one open in it. Git refuses to check out such a branch
// twice, so choosing it opens its worktree instead.
func (a *app) worktreeOfBranch(branch string) (workspace.Worktree, bool) {
	for _, worktree := range a.worktrees {
		if worktree.Branch != branch {
			continue
		}
		if filepath.Clean(worktree.Path) == filepath.Clean(a.root) {
			continue
		}
		return worktree, true
	}
	return workspace.Worktree{}, false
}

// switchWorktree opens another worktree of the repository in the same
// environment, and takes the project there.
func (a *app) switchWorktree(worktree workspace.Worktree) {
	a.worktreeMenuOpen = false
	if filepath.Clean(worktree.Path) == filepath.Clean(a.root) {
		return
	}
	a.openProjectAt(worktree.Path, a.currentEnvironment())
}

func (a *app) showWorktrees() {
	a.showBottom, a.bottomTab, a.gitTab = true, "git", "worktrees"
	a.loadWorktrees()
}

func (a *app) loadWorktrees() {
	if !a.worktreesLoading {
		a.refreshWorktrees()
	}
}

// A Git change invalidates even a pending list or status count.
func (a *app) refreshWorktrees() {
	if a.backend == nil || a.root == "" {
		return
	}
	a.worktreesLoading = true
	a.worktreeRequest++
	request := a.worktreeRequest
	root, generation, backend, ctx := a.root, a.generation, a.backend, a.projectCtx
	go func() {
		output, err := backend.Git(ctx, root, "worktree", "list", "--porcelain")
		items := workspace.ParseWorktrees(output)
		a.update(func() {
			if generation != a.generation || request != a.worktreeRequest {
				return
			}
			a.worktreesLoading = false
			a.worktreesError = ""
			if err != nil {
				a.worktreesError = err.Error()
				return
			}
			a.worktrees = items
			a.loadWorktreeChanges(items, generation, request)
		})
	}()
}

// loadWorktreeChanges counts the uncommitted changes of each worktree in
// the background, so the list says what removing one would lose.
func (a *app) loadWorktreeChanges(items []workspace.Worktree, generation, request int) {
	backend, ctx := a.backend, a.projectCtx
	for _, worktree := range items {
		if worktree.Bare || worktree.Prunable {
			continue
		}
		worktree := worktree
		go func() {
			output, err := backend.Git(ctx, worktree.Path, "status", "--porcelain")
			if err != nil {
				return
			}
			count := 0
			for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
				if strings.TrimSpace(line) != "" {
					count++
				}
			}
			a.update(func() {
				if generation != a.generation || request != a.worktreeRequest {
					return
				}
				if a.worktreeChanges == nil {
					a.worktreeChanges = map[string]int{}
				}
				a.worktreeChanges[worktree.Path] = count
			})
		}()
	}
}

func (a *app) worktreeView(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(6).Padding(8).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "仓库 Worktree").FontSize(12).FontWeight(650).TextColor(p.text).Grow(1)
			if quiet(c, "新建…", a.gitBusy, p) {
				a.openWorktreePrompt()
			}
			if iconButton(c, refreshIcon, "刷新 Worktree", a.worktreesLoading, p) {
				a.loadWorktrees()
			}
		})
		ui.Text(c, "每个 worktree 有独立工作目录；移除前 Git 会检查未提交更改。").
			FontSize(10.5).TextColor(p.muted)
		if a.worktreesError != "" {
			ui.Text(c, a.worktreesError).FontSize(11).TextColor(p.warn)
		}
		if prunable := a.prunableWorktrees(); prunable > 0 {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Textf(c, "%d 条记录指向已丢失的目录。", prunable).FontSize(10.5).TextColor(p.warn).Grow(1)
				if quiet(c, "清理记录", a.gitBusy, p) {
					a.pruneWorktrees()
				}
			})
		}
		if a.worktreesLoading && len(a.worktrees) == 0 {
			ui.Text(c, "正在读取 worktree…").FontSize(11).TextColor(p.muted)
		}
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for _, worktree := range a.worktrees {
					a.worktreeRow(c, p, worktree)
				}
				if len(a.worktrees) == 0 && !a.worktreesLoading && a.worktreesError == "" {
					ui.Text(c, "没有可显示的 Worktree。").FontSize(11).TextColor(p.muted)
				}
			})
		})
	})
}

// worktreeRow is one worktree of the panel: its branch, its folder, whether
// it is locked or gone, and what can be done with it.
func (a *app) worktreeRow(c *ui.Context, p palette, worktree workspace.Worktree) {
	active := filepath.Clean(worktree.Path) == filepath.Clean(a.root)
	label := worktree.Branch
	if label == "" && worktree.Detached {
		label = "分离 HEAD " + shortHash(worktree.Head)
	}
	if worktree.Bare {
		label = "Bare 仓库"
	}
	if label == "" {
		label = "未命名分支"
	}
	textColor := p.text
	if worktree.Prunable {
		textColor = p.muted
	}
	ui.Row(c).FillWidth().Gap(8).Padding(7).Background(p.card).Radius(6).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				title := label
				if active {
					title += " · 当前"
				}
				ui.Text(c, title).FontSize(11.5).FontWeight(650).TextColor(textColor).
					SingleLine().Ellipsis("…")
				if worktree.Locked {
					ui.Icon(c, lockIcon).Size(10, 10).Shrink(0).TextColor(p.warn)
				}
				if worktree.Prunable {
					ui.Text(c, "目录已丢失").FontSize(9.5).Shrink(0).TextColor(p.warn)
				}
			})
			ui.Text(c, worktree.Path).Font("monospace").FontSize(9.5).TextColor(p.muted).
				SingleLine().Ellipsis("…")
			if changes := a.worktreeChanges[worktree.Path]; changes > 0 && !worktree.Prunable {
				ui.Textf(c, "%d 项未提交更改", changes).FontSize(9.5).TextColor(p.warn)
			}
			if worktree.Prunable && worktree.PruneReason != "" {
				ui.Text(c, worktree.PruneReason).FontSize(9.5).TextColor(p.muted).SingleLine().Ellipsis("…")
			} else if worktree.Locked && worktree.LockReason != "" {
				ui.Text(c, "已锁定 · "+worktree.LockReason).FontSize(9.5).TextColor(p.warn).
					SingleLine().Ellipsis("…")
			}
		})
		if worktree.Prunable {
			if quiet(c, "清理记录", a.gitBusy, p) {
				a.pruneWorktrees()
			}
			return
		}
		if !active && !worktree.Bare && quiet(c, "打开", false, p) {
			a.switchWorktree(worktree)
		}
		if !active && !worktree.Bare {
			if iconButton(c, diffIcon, "与当前工作区比较", a.gitBusy, p) {
				a.openWorktreeCompare(worktree)
			}
			if iconButton(c, downloadIcon, "迁移未提交改动到当前工作区", a.gitBusy, p) {
				a.migrateWorktreeChanges(worktree)
			}
		}
		if !worktree.Bare {
			icon, tip := lockIcon, "锁定 Worktree"
			if worktree.Locked {
				icon, tip = unlockIcon, "解锁 Worktree"
			}
			if iconButton(c, icon, tip, a.gitBusy, p) {
				a.setWorktreeLock(worktree, !worktree.Locked)
			}
		}
		if !active && !worktree.Bare && quiet(c, "移除", a.gitBusy || worktree.Locked, p) {
			a.removeWorktree(worktree)
		}
	})
}

// prunableWorktrees counts the worktrees whose folder is gone.
func (a *app) prunableWorktrees() int {
	count := 0
	for _, worktree := range a.worktrees {
		if worktree.Prunable {
			count++
		}
	}
	return count
}

// setWorktreeLock protects a worktree from being moved, removed or pruned,
// as a running agent's worktree is.
func (a *app) setWorktreeLock(worktree workspace.Worktree, lock bool) {
	if a.repo == nil || a.gitBusy {
		return
	}
	root := a.repo.Root
	a.gitAction(func() error {
		args := []string{"worktree", "lock"}
		if !lock {
			args = []string{"worktree", "unlock"}
		}
		_, err := a.backend.Git(a.projectCtx, root, append(args, worktree.Path)...)
		return err
	})
}

// pruneWorktrees drops the records of worktrees whose folders are gone.
func (a *app) pruneWorktrees() {
	if a.repo == nil || a.gitBusy {
		return
	}
	root := a.repo.Root
	a.gitAction(func() error {
		_, err := a.backend.Git(a.projectCtx, root, "worktree", "prune")
		return err
	})
}

func (a *app) openWorktreePrompt() {
	if a.repo == nil {
		return
	}
	location := strings.TrimSpace(a.worktreeLocation)
	if location == "" {
		location = defaultWorktreeBase(a.repo.Root)
	}
	a.worktreePrompt = &worktreePrompt{Location: location, CopyIncludes: true, OpenAfter: true}
	prompt := a.worktreePrompt
	root, backend, ctx := a.repo.Root, a.backend, a.projectCtx
	go func() {
		text, err := backend.Read(ctx, a.joinPath(root, ".vael/worktree-setup"))
		if err != nil {
			return
		}
		a.update(func() {
			if a.worktreePrompt == prompt {
				prompt.Setup = strings.TrimSpace(text)
			}
		})
	}()
}

func (a *app) worktreePromptView(c *ui.Context, p palette) {
	prompt := a.worktreePrompt
	if prompt == nil {
		return
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(520).Padding(22).Gap(12).Children(func() {
			ui.Text(c, "新建 Worktree").FontSize(17).FontWeight(650)
			ui.Text(c, "一个分支一个工作目录，可并行工作而不互相影响。").
				FontSize(10.5).TextColor(p.muted)

			ui.Row(c).FillWidth().Gap(4).Children(func() {
				for _, mode := range []struct {
					label    string
					existing bool
					detached bool
					pull     bool
				}{
					{"新分支", false, false, false},
					{"检出现有分支", true, false, false},
					{"分离 HEAD", false, true, false},
					{"PR/MR", false, false, true},
				} {
					mode := mode
					selected := prompt.Existing == mode.existing && prompt.Detached == mode.detached && prompt.Pull == mode.pull
					if quiet(c, mode.label, selected, p) && !prompt.Loading {
						prompt.Existing, prompt.Detached, prompt.Pull = mode.existing, mode.detached, mode.pull
					}
				}
			})

			if prompt.Pull {
				ui.TextInput(c, &prompt.PullRequest).FillWidth().Height(30).Padding(2, 8).Radius(5).
					Placeholder("例如 123、#123 或 PR/MR 链接").Label("PR/MR 编号或链接").
					ReadOnly(prompt.Loading)
				ui.TextInput(c, &prompt.Name).FillWidth().Height(30).Padding(2, 8).Radius(5).
					Placeholder("留空为 pr-编号").Label("目录名称（可选）").ReadOnly(prompt.Loading)
			} else {
				label := "分支名称"
				placeholder := "例如 feature/search"
				if prompt.Detached {
					label = "目录名称"
					placeholder = "留空按时间命名"
				} else if prompt.Existing {
					label = "现有分支"
					placeholder = "例如 main"
				}
				ui.TextInput(c, &prompt.Name).FillWidth().Height(30).Padding(2, 8).Radius(5).
					Placeholder(placeholder).Label(label).ReadOnly(prompt.Loading)
				if !prompt.Existing {
					ui.TextInput(c, &prompt.From).FillWidth().Height(30).Padding(2, 8).Radius(5).
						Placeholder("留空使用当前 HEAD").Label("来源分支、标签或修订").ReadOnly(prompt.Loading)
				}
			}
			ui.TextInput(c, &prompt.Location).FillWidth().Height(30).Padding(2, 8).Radius(5).
				Placeholder("D:\\worktrees 或 /home/dev/worktrees").Label("位置（目录会创建在其下）").
				ReadOnly(prompt.Loading)
			ui.TextInput(c, &prompt.Setup).FillWidth().Height(30).Padding(2, 8).Radius(5).
				Placeholder("例如 go mod download").Label("创建后运行（可选）").
				ReadOnly(prompt.Loading)
			ui.Text(c, ".vael/worktree-setup 中的命令会预填这里。").
				FontSize(9.5).TextColor(p.muted)

			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				if quiet(c, "复制 .worktreeinclude 中的忽略文件", prompt.CopyIncludes, p) && !prompt.Loading {
					prompt.CopyIncludes = !prompt.CopyIncludes
				}
				ui.Text(c, "复制 .env、依赖等 Git 忽略的本地文件").
					FontSize(9.5).TextColor(p.muted).Grow(1)
			})
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				if quiet(c, "创建后打开", prompt.OpenAfter, p) && !prompt.Loading {
					prompt.OpenAfter = !prompt.OpenAfter
				}
				ui.Text(c, "在当前环境中打开新的工作目录").FontSize(9.5).TextColor(p.muted).Grow(1)
			})
			if prompt.Error != "" {
				ui.Text(c, prompt.Error).FontSize(11).TextColor(p.danger)
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					open = false
				}
				label := "创建"
				if prompt.Loading {
					label = "正在创建…"
				}
				if ui.PrimaryButton(c, label).Disabled(prompt.Loading).Clicked() {
					a.createWorktreeFromPrompt()
				}
			})
		})
	})
	if !open {
		a.worktreePrompt = nil
	}
}

func (a *app) createWorktreeFromPrompt() {
	prompt := a.worktreePrompt
	if prompt == nil || prompt.Loading || a.repo == nil || a.gitBusy {
		return
	}
	name := strings.TrimSpace(prompt.Name)
	if prompt.Pull {
		if strings.TrimSpace(prompt.PullRequest) == "" {
			prompt.Error = "请输入 PR/MR 编号或链接"
			return
		}
	} else if !prompt.Detached && name == "" {
		prompt.Error = "请输入分支名称"
		return
	}
	location := strings.TrimSpace(prompt.Location)
	if location == "" {
		prompt.Error = "请输入 Worktree 位置"
		return
	}
	prompt.Loading = true
	prompt.Error = ""
	root, backend, ctx := a.repo.Root, a.backend, a.projectCtx
	existing, detached, from, pull := prompt.Existing, prompt.Detached, prompt.From, prompt.Pull
	pullRequest := prompt.PullRequest
	setup, copyIncludes, openAfter := strings.TrimSpace(prompt.Setup), prompt.CopyIncludes, prompt.OpenAfter
	go func() {
		err := a.ensureHostDirectory(ctx, backend, location)
		var pr pullRequestInfo
		if err == nil && pull {
			pr, err = fetchPullRequest(ctx, backend, root, pullRequest)
		}
		dir := worktreeDirName(name)
		if pull && name == "" {
			dir = fmt.Sprintf("pr-%d", pr.Number)
		}
		if detached && name == "" {
			dir = "detached-" + time.Now().Format("20060102-150405")
		}
		path := ""
		if err == nil {
			path = a.unusedWorktreePath(ctx, backend, location, dir)
		}
		switch {
		case err != nil:
		case pull:
			err = addWorktree(ctx, backend, root, worktreeAdd{Path: path, Detached: true, From: "FETCH_HEAD"})
		default:
			err = addWorktree(ctx, backend, root, worktreeAdd{
				Path: path, Branch: name, From: from, Existing: existing, Detached: detached,
			})
		}
		copied := 0
		if err == nil && copyIncludes {
			copied, err = a.copyWorktreeIncludes(ctx, backend, root, path)
		}
		a.update(func() {
			if a.worktreePrompt != prompt {
				return
			}
			prompt.Loading = false
			if err != nil {
				prompt.Error = err.Error()
				return
			}
			a.worktreePrompt = nil
			a.worktreeLocation = location
			a.loadWorktrees()
			message := "Worktree 已创建。"
			if pull {
				message = fmt.Sprintf("已拉取 PR/MR #%d 并创建 Worktree。", pr.Number)
			}
			if copied > 0 {
				message += fmt.Sprintf(" 复制了 %d 个忽略文件。", copied)
			}
			if setup != "" {
				message += " 正在初始化…"
			}
			a.message, a.messageKind = message, "success"
			if openAfter {
				a.openProjectAt(path, a.currentEnvironment())
			}
			if setup != "" {
				a.runWorktreeSetup(backend, path, setup)
			}
		})
	}()
}

// runWorktreeSetup runs the command a new worktree should have run, and
// says how it went without holding the worktree open.
func (a *app) runWorktreeSetup(backend *core.Client, path, command string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		result, err := backend.Run(ctx, path, command, 10*time.Minute)
		a.update(func() {
			switch {
			case err != nil:
				a.message, a.messageKind = "Worktree 初始化失败："+err.Error(), "error"
			case result.Code != 0:
				detail := tailLine(result.Output)
				if detail != "" {
					detail = "：" + detail
				}
				a.message, a.messageKind = fmt.Sprintf("Worktree 初始化退出码 %d%s", result.Code, detail), "error"
			default:
				a.message, a.messageKind = "Worktree 初始化完成。", "success"
			}
		})
	}()
}

func shortHash(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 8 {
		return value[:8]
	}
	return value
}

func (a *app) removeWorktree(worktree workspace.Worktree) {
	if a.repo == nil || filepath.Clean(worktree.Path) == filepath.Clean(a.root) {
		return
	}
	for _, tab := range a.chatTabs {
		if filepath.Clean(tab.worktreePath) == filepath.Clean(worktree.Path) && tab.state.session == a.agentSession && a.agentConn != nil {
			a.message, a.messageKind = "请先停止正在使用此 worktree 的 Agent，再移除。", "error"
			return
		}
	}
	root, path, backend, ctx := a.repo.Root, worktree.Path, a.backend, a.projectCtx
	a.gitAction(func() error {
		_, err := backend.Git(ctx, root, "worktree", "remove", path)
		return err
	})
}
