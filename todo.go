package main

import (
	"context"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"vael/internal/workspace"
)

var todoPattern = regexp.MustCompile(`(?i)\b(?:TODO|FIXME|XXX)\b`)

// showTodos opens the TODO tool window and refreshes it when it has no scan
// in flight. The scan runs through the project core, including for remote
// workspaces.
func (a *app) showTodos() {
	a.showBottomPanel("todo")
	if !a.todoLoading {
		a.scanTodos()
	}
}

func (a *app) scanTodos() {
	a.scanTodosFrom(workspace.FileIndex{})
}

func (a *app) scanTodosFrom(index workspace.FileIndex) {
	if !a.requireProject() {
		return
	}
	if a.todoCancel != nil {
		a.todoCancel()
	}
	ctx, cancel := context.WithCancel(a.projectCtx)
	a.todoCancel = cancel
	a.todoLoading, a.todoError = true, ""
	a.todoRequest++
	request, generation := a.todoRequest, a.generation
	backend, root := a.backend, a.root
	go func() {
		var err error
		if index.Files == nil {
			index, err = backend.Index(ctx, root)
		}
		var found workspace.SearchResults
		if err == nil {
			found, err = backend.SearchOptions(ctx, root, index.Files,
				`\b(?:TODO|FIXME|XXX)\b.*`, workspace.SearchOptions{Regex: true})
		}
		a.update(func() {
			defer cancel()
			if request != a.todoRequest || generation != a.generation {
				return
			}
			a.todoLoading, a.todoCancel = false, nil
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.todoResults = workspace.SearchResults{}
				a.todoError = err.Error()
				return
			}
			if found.Matches == nil {
				found.Matches = []workspace.SearchMatch{}
			}
			found.Limited = found.Limited || index.Limited
			a.todoResults = found
			a.todoError = ""
		})
	}()
}

func (a *app) todoHeader(c *ui.Context, p palette) {
	ui.Text(c, "TODO").FontSize(12).FontWeight(700).TextColor(p.text).Padding(0, 6)
	ui.Box(c).Grow(1).MinWidth(0).Children(func() { a.panelFilter(c, p, "todo", &a.todoQuery, "筛选 TODO", "内容或路径…") })
	if iconButton(c, refreshIcon, "重新扫描 TODO", false, p) {
		a.scanTodos()
	}
}

func (a *app) todoView(c *ui.Context, p palette) {
	if a.todoResults.Matches == nil && a.todoError == "" && !a.todoLoading && !a.indexing && !a.disconnected && len(a.index.Files) > 0 {
		a.scanTodosFrom(a.index)
	}
	loading := a.todoLoading || a.todoResults.Matches == nil && a.indexing
	ui.Scroll(c).Key(a.todoQuery).FillWidth().Grow(1).MinHeight(0).Padding(4, 8).Gap(2).Children(func() {
		if a.todoError != "" {
			ui.Text(c, a.todoError).FillWidth().FontSize(11).TextColor(p.warn)
			return
		}
		if loading {
			ui.Text(c, "正在扫描工作区文件…").FontSize(11).TextColor(p.muted)
		}
		if a.todoResults.Limited {
			ui.Text(c, "结果已截断").FontSize(10).TextColor(p.warn)
		}
		if n := a.todoResults.Skipped; n > 0 {
			ui.Textf(c, "已跳过 %d 个文件", n).FontSize(10).TextColor(p.muted)
		}
		found := false
		for _, match := range a.todoResults.Matches {
			if a.todoQuery != "" && !containsText(match.Text, a.todoQuery, false) && !containsText(match.Path, a.todoQuery, false) {
				continue
			}
			found = true
			where := match.Path + ":" + itoa(match.Line)
			row := ui.ButtonBase(c).FillWidth().Height(42).Padding(3, 5).Gap(6).Radius(4).AlignItems(ui.Center).Label(match.Text).Tooltip(match.Text + "\n" + where)
			if row.Hovered() {
				row.Background(p.edge)
			}
			row.Children(func() {
				kind := strings.ToUpper(todoPattern.FindString(match.Text))
				color := p.accent
				if kind == "FIXME" || kind == "XXX" {
					color = p.warn
				}
				ui.Text(c, kind).FontSize(9.5).FontWeight(700).TextColor(color).Width(34).SingleLine()
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, match.Text).FontSize(11.5).TextColor(p.text).SingleLine().Ellipsis("…")
					ui.Text(c, where).FontSize(10).TextColor(p.muted).SingleLine().Ellipsis("…").TruncateStart()
				})
			})
			if row.Clicked() {
				a.openSearchResult(match)
			}
		}
		if !found && !loading {
			message := "没有找到 TODO、FIXME 或 XXX 注释。"
			if a.todoQuery != "" {
				message = "没有匹配的注释"
			}
			ui.Text(c, message).FontSize(11).TextColor(p.muted).Padding(6)
		}
	})
}
