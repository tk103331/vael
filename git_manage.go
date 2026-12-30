package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
)

type gitTagInfo struct {
	name    string
	subject string
	age     string
}

type gitRemoteInfo struct {
	name     string
	fetchURL string
	pushURL  string
}

func parseGitTags(output string) []gitTagInfo {
	var tags []gitTagInfo
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x00", 3)
		name := strings.TrimSpace(parts[0])
		if name == "" {
			continue
		}
		tag := gitTagInfo{name: name}
		if len(parts) >= 2 {
			tag.subject = strings.TrimSpace(parts[1])
		}
		if len(parts) >= 3 {
			tag.age = strings.TrimSpace(parts[2])
		}
		tags = append(tags, tag)
	}
	return tags
}

func parseGitRemotes(output string) []gitRemoteInfo {
	byName := map[string]*gitRemoteInfo{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name, url := fields[0], fields[1]
		kind := ""
		if len(fields) >= 3 {
			kind = strings.Trim(fields[2], "()")
		}
		info := byName[name]
		if info == nil {
			info = &gitRemoteInfo{name: name}
			byName[name] = info
		}
		if kind == "push" {
			info.pushURL = url
		} else {
			info.fetchURL = url
			if info.pushURL == "" {
				info.pushURL = url
			}
		}
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]gitRemoteInfo, 0, len(names))
	for _, name := range names {
		out = append(out, *byName[name])
	}
	return out
}

// --- Compare Active File With Branch / Revision ---

func (a *app) showCompareFileWithRef() {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	f := a.active()
	if f == nil || f.state == nil || f.diff != nil {
		a.message, a.messageKind = "请先打开一个代码文件。", "info"
		return
	}
	a.fileCompareOpen = true
	a.fileCompareQuery = ""
	a.fileCompareSelected = 0
	if len(a.branches) == 0 && len(a.remoteBranches) == 0 {
		a.loadBranches()
	}
}

func (a *app) compareFileWithRef(tab *fileTab, ref string) {
	ref = strings.TrimSpace(ref)
	if ref == "" || tab == nil || tab.state == nil || a.repo == nil {
		return
	}
	rel, err := a.gitRel(a.repo.Root, tab.path)
	if err != nil || rel == "" || strings.HasPrefix(rel, "..") {
		a.message, a.messageKind = "该文件不在当前 Git 仓库内。", "info"
		return
	}
	rel = filepath.ToSlash(rel)
	backend, ctx, root, gen := a.backend, a.projectCtx, a.repo.Root, a.generation
	go func() {
		oldText, err := backend.Git(ctx, root, "show", ref+":"+rel)
		a.update(func() {
			if gen != a.generation {
				return
			}
			if err != nil {
				a.report(fmt.Errorf("无法读取 %s 中的 %s：%w", ref, rel, err))
				return
			}
			before := editor.NewBuffer(oldText)
			before.SetLanguage(tab.state.Buffer.Language())
			after := tab.state.Buffer
			title := filepath.Base(tab.path) + " (" + ref + " ↔ 本地)"
			diff := &editor.DiffState{
				Old: before, New: after, Layout: a.diffLayout,
				ExpandUnchanged: a.diffExpandUnchanged,
				Editable:        a.diffEditMode,
				HunkActions:     true,
				KeepScrollbars:  true, Font: a.editorFont(), LineHeight: a.editorLineHeight(),
			}
			diffTab := &fileTab{
				path:         title,
				diff:         diff,
				diffFile:     rel,
				diffSavePath: tab.path,
				diffOriginal: tab.original,
			}
			a.attachDiffReviewHooks(diffTab, rel, diff)
			a.tabs = append(a.tabs, diffTab)
			a.focusTab(len(a.tabs) - 1)
		})
	}()
}

func (a *app) fileCompareView(c *ui.Context, p palette) {
	if !a.fileCompareOpen {
		return
	}
	f := a.active()
	if f == nil || f.state == nil {
		a.fileCompareOpen = false
		return
	}
	query := strings.TrimSpace(a.fileCompareQuery)
	lower := strings.ToLower(query)
	var refs []string
	seen := map[string]bool{}
	add := func(items []string) {
		for _, item := range items {
			if seen[item] {
				continue
			}
			if lower == "" || strings.Contains(strings.ToLower(item), lower) {
				seen[item] = true
				refs = append(refs, item)
			}
		}
	}
	add([]string{"HEAD", "HEAD~1"})
	add(a.branches)
	add(a.remoteBranches)
	if query != "" && !seen[query] {
		refs = append([]string{query}, refs...)
	}

	w, h := c.Size()
	ui.Modal(c, &a.fileCompareOpen, func() {
		ui.Column(c).Width(min(480, w-72)).Padding(16).Gap(8).Children(func() {
			ui.Text(c, "与分支或修订比较："+filepath.Base(f.path)).FontSize(14).FontWeight(650)
			ui.Text(c, "选择分支，或直接输入提交哈希、标签、HEAD~N 后回车").FontSize(11).TextColor(p.muted)
			input := ui.TextInput(c, &a.fileCompareQuery).FillWidth().Placeholder("分支名、标签或提交哈希…").AutoFocus()
			if len(refs) == 0 {
				ui.Text(c, "没有匹配的引用").FontSize(12).TextColor(p.muted)
				return
			}
			state := pickerList(input, a.fileCompareQuery, &a.fileCompareSelected, len(refs))
			state.SelectionColor, state.SelectionTextColor = p.selected, p.text
			state.Key = func(i int) any { return refs[i] }
			state.Label = func(i int) string { return refs[i] }
			list := ui.List(c, state, len(refs), func(i int) {
				ref := refs[i]
				row := ui.Row(c).FillWidth().Height(28).Padding(0, 8).Gap(6).Radius(5).AlignItems(ui.Center)
				if i != a.fileCompareSelected && row.Hovered() {
					row.Background(p.edge)
				}
				row.Children(func() {
					ui.Icon(c, branchIcon).Size(11, 11).TextColor(p.muted)
					ui.Text(c, ref).Font("monospace").FontSize(11.5).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
				})
				if row.RowClicked() {
					a.fileCompareOpen = false
					a.compareFileWithRef(f, ref)
				}
			}).FillWidth().MaxHeight(min(320, h-200))
			if pickerSubmitted(input, list, a.fileCompareSelected, len(refs)) {
				chosen := refs[a.fileCompareSelected]
				a.fileCompareOpen = false
				a.compareFileWithRef(f, chosen)
			}
		})
	})
}

// --- Compare Two Commits ---

func (a *app) selectCommitForCompare(hash string) {
	a.logComparePick = hash
	a.message, a.messageKind = "已选基准提交 "+shortCommit(hash)+"，可在另一条提交上右键比较。", "info"
}

func (a *app) openCommitRangeDiff(baseHash, headHash string) {
	if a.repo == nil || baseHash == "" || headHash == "" || !a.requireProject() {
		return
	}
	title := shortCommit(baseHash) + ".." + shortCommit(headHash)
	for i, tab := range a.tabs {
		if d := tab.commitDiff; d != nil && d.compare == title {
			a.focusTab(i)
			return
		}
	}
	ctx, cancel := context.WithCancel(a.projectCtx)
	d := &commitDiff{
		compare: title,
		parent:  baseHash,
		hash:    headHash,
		subject: "提交对比 " + title,
		loading: true,
		cancel:  cancel,
	}
	tab := &fileTab{path: title, commitDiff: d}
	a.tabs = append(a.tabs, tab)
	a.focusTab(len(a.tabs) - 1)
	backend, root, generation := a.backend, a.repo.Root, a.generation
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
		files, err := readCommitRangeFiles(ctx, backend, root, baseHash, headHash)
		if err != nil {
			apply(func() {
				d.loading, d.err, d.cancel = false, err.Error(), nil
				cancel()
			})
			return
		}
		apply(func() {
			d.files = append([]commitDiffFile(nil), files...)
		})
		for i, file := range files {
			if ctx.Err() != nil {
				return
			}
			old, next, err := readCommitDiffFile(ctx, backend, root, d, file)
			apply(func() {
				f := &d.files[i]
				if err != nil {
					f.note = "读取差异失败：" + err.Error()
					return
				}
				if strings.ContainsRune(old, '\x00') || strings.ContainsRune(next, '\x00') {
					f.note = "二进制文件"
					return
				}
				before, after := editor.NewBuffer(old), editor.NewBuffer(next)
				before.SetLanguage(a.languageForFile(file.original))
				after.SetLanguage(a.languageForFile(file.path))
				f.diff = &editor.DiffState{Old: before, New: after, Layout: a.diffLayout, ExpandUnchanged: a.diffExpandUnchanged, FitContent: true}
			})
		}
		apply(func() {
			d.loading, d.cancel = false, nil
			cancel()
		})
	}()
}

func readCommitRangeFiles(ctx context.Context, backend *core.Client, root, baseHash, headHash string) ([]commitDiffFile, error) {
	out, err := backend.Git(ctx, root, "diff-tree", "-r", "--no-commit-id", "--name-status", "-z", "-M", baseHash, headHash, "--")
	if err != nil {
		return nil, err
	}
	return parseCommitDiffFiles(out), nil
}

// --- Git Tags Manager ---

func (a *app) openTagsManager() {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	a.tagsOpen = true
	a.tagsQuery = ""
	a.loadGitTags()
}

func (a *app) loadGitTags() {
	if a.repo == nil || a.disconnected {
		return
	}
	a.tagsLoading = true
	backend, ctx, root, gen := a.backend, a.projectCtx, a.repo.Root, a.generation
	go func() {
		out, err := backend.Git(ctx, root, "tag", "-l", "--sort=-creatordate", "--format=%(refname:short)%00%(subject)%00%(creatordate:relative)")
		a.update(func() {
			if gen != a.generation {
				return
			}
			a.tagsLoading = false
			if err != nil {
				a.report(err)
				return
			}
			a.gitTags = parseGitTags(out)
		})
	}()
}

func (a *app) createGitTag(name, message string, push bool) {
	name = strings.TrimSpace(name)
	if a.repo == nil || name == "" {
		a.message, a.messageKind = "请输入标签名称。", "info"
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		var args []string
		if msg := strings.TrimSpace(message); msg != "" {
			args = []string{"tag", "-a", name, "-m", msg}
		} else {
			args = []string{"tag", name}
		}
		if _, err := backend.Git(ctx, root, args...); err != nil {
			return err
		}
		if push {
			if _, err := backend.Git(ctx, root, "push", "origin", name); err != nil {
				return err
			}
		}
		return nil
	}, func() {
		a.tagNewName, a.tagNewMessage = "", ""
		a.invalidateGitHistory()
		a.loadGitTags()
		if push {
			a.message, a.messageKind = "已创建并推送标签 "+name+"。", "success"
		} else {
			a.message, a.messageKind = "已创建标签 "+name+"。", "success"
		}
	})
}

func (a *app) pushGitTag(name string) {
	if a.repo == nil || name == "" {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, "push", "origin", name)
		return err
	}, func() {
		a.message, a.messageKind = "已推送标签 "+name+" 到 origin。", "success"
	})
}

func (a *app) deleteGitTag(name string) {
	if a.repo == nil || name == "" {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, "tag", "-d", name)
		return err
	}, func() {
		a.invalidateGitHistory()
		a.loadGitTags()
		a.message, a.messageKind = "已删除本地标签 "+name+"。", "success"
	})
}

func (a *app) tagsManagerView(c *ui.Context, p palette) {
	if !a.tagsOpen {
		return
	}
	w, h := c.Size()
	query := strings.ToLower(strings.TrimSpace(a.tagsQuery))
	var shown []gitTagInfo
	for _, tag := range a.gitTags {
		if query == "" || strings.Contains(strings.ToLower(tag.name), query) || strings.Contains(strings.ToLower(tag.subject), query) {
			shown = append(shown, tag)
		}
	}
	ui.Modal(c, &a.tagsOpen, func() {
		ui.Column(c).Width(min(560, w-72)).Padding(16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Icon(c, tagIcon).Size(14, 14).TextColor(p.accent)
				ui.Text(c, "Git 标签管理 (Tags)").FontSize(14).FontWeight(650).Grow(1)
				if smallIconButton(c, refreshIcon, "刷新标签列表", p) {
					a.loadGitTags()
				}
			})
			// Quick create row
			ui.Column(c).FillWidth().Padding(8).Gap(6).Radius(6).Background(p.wash).Border(1, p.edge).Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &a.tagNewName).Width(150).Height(26).Padding(2, 6).Placeholder("新标签名，如 v1.0.0")
					ui.TextInput(c, &a.tagNewMessage).Grow(1).MinWidth(0).Height(26).Padding(2, 6).Placeholder("说明（可选，填写即创建附注标签）…")
					if ui.PrimaryButton(c, "创建").Height(26).Disabled(a.gitBusy || strings.TrimSpace(a.tagNewName) == "").Clicked() {
						a.createGitTag(a.tagNewName, a.tagNewMessage, a.tagNewPush)
					}
				})
				ui.Checkbox(c, &a.tagNewPush, "创建后立即推送到 origin")
			})
			ui.TextInput(c, &a.tagsQuery).FillWidth().Placeholder("搜索已有标签…")
			if a.tagsLoading && len(shown) == 0 {
				ui.Text(c, "正在读取标签…").FontSize(12).TextColor(p.muted)
				return
			}
			if len(shown) == 0 {
				ui.Text(c, "暂无匹配的标签。").FontSize(12).TextColor(p.muted)
				return
			}
			ui.Scroll(c).FillWidth().MaxHeight(min(300, h-280)).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, tag := range shown {
						tag := tag
						ui.Row(c).FillWidth().Padding(6, 8).Gap(6).Radius(5).Background(p.card).Border(1, p.edge).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
								ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Text(c, tag.name).Font("monospace").FontSize(11.5).FontWeight(650).TextColor(p.accent).Shrink(0)
									ui.Text(c, tag.age).FontSize(10).TextColor(p.muted).Shrink(0)
								})
								if tag.subject != "" {
									ui.Text(c, tag.subject).FontSize(11).TextColor(p.muted).SingleLine().Ellipsis("…")
								}
							})
							if quiet(c, "检出", false, p) {
								a.tagsOpen = false
								a.checkoutRevision(tag.name)
							}
							if quiet(c, "推送", false, p) {
								a.pushGitTag(tag.name)
							}
							if smallIconButton(c, trashIcon, "删除标签 "+tag.name, p) {
								name := tag.name
								a.confirm = &confirmation{"删除标签？", "确认删除本地标签 “" + name + "”？", func() {
									a.deleteGitTag(name)
								}}
							}
						})
					}
				})
			})
		})
	})
}

// --- Git Remotes Manager ---

func (a *app) openRemotesManager() {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	a.remotesOpen = true
	a.loadGitRemotes()
}

func (a *app) loadGitRemotes() {
	if a.repo == nil || a.disconnected {
		return
	}
	a.remotesLoading = true
	backend, ctx, root, gen := a.backend, a.projectCtx, a.repo.Root, a.generation
	go func() {
		out, err := backend.Git(ctx, root, "remote", "-v")
		a.update(func() {
			if gen != a.generation {
				return
			}
			a.remotesLoading = false
			if err != nil {
				a.report(err)
				return
			}
			a.gitRemotes = parseGitRemotes(out)
		})
	}()
}

func (a *app) saveGitRemote(name, url string, update bool) {
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	if a.repo == nil || name == "" || url == "" {
		a.message, a.messageKind = "请输入远端名称和地址。", "info"
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		if update {
			_, err := backend.Git(ctx, root, "remote", "set-url", name, url)
			return err
		}
		_, err := backend.Git(ctx, root, "remote", "add", name, url)
		return err
	}, func() {
		a.remoteNewName, a.remoteNewURL, a.remoteEditName = "", "", ""
		a.loadGitRemotes()
		a.message, a.messageKind = "已保存远端 "+name+"。", "success"
	})
}

func (a *app) removeGitRemote(name string) {
	if a.repo == nil || name == "" {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, "remote", "remove", name)
		return err
	}, func() {
		a.loadGitRemotes()
		a.invalidateGitHistory()
		a.message, a.messageKind = "已移除远端 "+name+"。", "success"
	})
}

func (a *app) remotesManagerView(c *ui.Context, p palette) {
	if !a.remotesOpen {
		return
	}
	w, h := c.Size()
	ui.Modal(c, &a.remotesOpen, func() {
		ui.Column(c).Width(min(580, w-72)).Padding(16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Icon(c, globeIcon).Size(14, 14).TextColor(p.accent)
				ui.Text(c, "Git 远端仓库管理 (Remotes)").FontSize(14).FontWeight(650).Grow(1)
				if smallIconButton(c, refreshIcon, "刷新远端列表", p) {
					a.loadGitRemotes()
				}
			})
			// Add / edit form
			ui.Row(c).FillWidth().Padding(8).Gap(6).Radius(6).Background(p.wash).Border(1, p.edge).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c, &a.remoteNewName).Width(110).Height(26).Padding(2, 6).Placeholder("名称，如 upstream").Disabled(a.remoteEditName != "")
				ui.TextInput(c, &a.remoteNewURL).Grow(1).MinWidth(0).Height(26).Padding(2, 6).Placeholder("Git 仓库地址 (https:// 或 git@...)")
				btnLabel := "添加"
				if a.remoteEditName != "" {
					btnLabel = "更新"
				}
				if ui.PrimaryButton(c, btnLabel).Height(26).Disabled(a.gitBusy || strings.TrimSpace(a.remoteNewName) == "" || strings.TrimSpace(a.remoteNewURL) == "").Clicked() {
					a.saveGitRemote(a.remoteNewName, a.remoteNewURL, a.remoteEditName != "")
				}
				if a.remoteEditName != "" && quiet(c, "取消", false, p) {
					a.remoteEditName, a.remoteNewName, a.remoteNewURL = "", "", ""
				}
			})
			if a.remotesLoading && len(a.gitRemotes) == 0 {
				ui.Text(c, "正在读取远端仓库…").FontSize(12).TextColor(p.muted)
				return
			}
			if len(a.gitRemotes) == 0 {
				ui.Text(c, "当前仓库未配置远端地址。").FontSize(12).TextColor(p.muted)
				return
			}
			ui.Scroll(c).FillWidth().MaxHeight(min(300, h-260)).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, rem := range a.gitRemotes {
						rem := rem
						ui.Row(c).FillWidth().Padding(6, 8).Gap(6).Radius(5).Background(p.card).Border(1, p.edge).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
								ui.Text(c, rem.name).Font("monospace").FontSize(11.5).FontWeight(650).TextColor(p.accent)
								ui.Text(c, rem.fetchURL).Font("monospace").FontSize(10.5).TextColor(p.muted).SingleLine().Ellipsis("…").Tooltip(rem.fetchURL)
							})
							if quiet(c, "获取", false, p) {
								a.gitRemote("fetch", rem.name, "--prune")
							}
							if smallIconButton(c, pencilIcon, "修改地址 "+rem.name, p) {
								a.remoteEditName = rem.name
								a.remoteNewName = rem.name
								a.remoteNewURL = rem.fetchURL
							}
							if smallIconButton(c, trashIcon, "移除远端 "+rem.name, p) {
								name := rem.name
								a.confirm = &confirmation{"移除远端仓库？", "确认从本地配置中移除远端 “" + name + "”？", func() {
									a.removeGitRemote(name)
								}}
							}
						})
					}
				})
			})
		})
	})
}
