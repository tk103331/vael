package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"vael/internal/workspace"
)

// markdownWordStats counts CJK characters and non-CJK words in a Markdown
// document (skipping YAML/TOML frontmatter) and estimates reading minutes.
func markdownWordStats(text string) (words, minutes int) {
	body := stripFrontmatter(text)
	inWord := false
	for _, r := range body {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			words++
			inWord = false
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '\'':
			if !inWord {
				words++
				inWord = true
			}
		default:
			inWord = false
		}
	}
	if words > 0 {
		minutes = max(1, (words+219)/220)
	}
	return words, minutes
}

func stripFrontmatter(text string) string {
	for _, delim := range []string{"---", "+++"} {
		if strings.HasPrefix(text, delim+"\n") || strings.HasPrefix(text, delim+"\r\n") {
			rest := text[len(delim):]
			if idx := strings.Index(rest, "\n"+delim); idx >= 0 {
				after := rest[idx+1+len(delim):]
				if nl := strings.IndexByte(after, '\n'); nl >= 0 {
					return after[nl+1:]
				}
				return ""
			}
		}
	}
	return text
}

func (f *fileTab) markdownStats() (words, minutes int) {
	if f == nil || f.state == nil {
		return 0, 0
	}
	ver := f.state.Buffer.Version()
	if !f.mdStatsDone || f.mdStatsVersion != ver {
		f.mdWords, f.mdMinutes = markdownWordStats(f.state.Buffer.String())
		f.mdStatsVersion, f.mdStatsDone = ver, true
	}
	return f.mdWords, f.mdMinutes
}

// breadcrumbDirPopover lists sibling files/subfolders of dir so clicking a
// breadcrumb folder segment navigates directly without opening the sidebar.
func (a *app) breadcrumbDirPopover(c *ui.Context, p palette, dir string, pane int) {
	entries, loaded := a.entries[dir]
	if !loaded && !a.loading[dir] {
		a.loadDir(dir)
	}
	ui.Column(c).Width(260).Padding(4).Gap(2).Children(func() {
		ui.Row(c).FillWidth().Padding(2, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, filepath.Base(dir)).FontSize(11).FontWeight(650).TextColor(p.muted).Grow(1).SingleLine().Ellipsis("…")
			if smallIconButton(c, filesIcon, "在文件树中显示", p) {
				a.crumbOpenKey = ""
				a.revealInTree(dir)
				a.sidebar = true
				a.section = "files"
			}
		})
		ui.Divider(c)
		if a.loading[dir] && len(entries) == 0 {
			ui.Text(c, "加载中…").FontSize(11).TextColor(p.muted).Padding(6)
			return
		}
		if len(entries) == 0 {
			ui.Text(c, "目录为空").FontSize(11).TextColor(p.muted).Padding(6)
			return
		}
		ui.Scroll(c).FillWidth().MaxHeight(300).Children(func() {
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for _, e := range entries {
					e := e
					row := ui.ButtonBase(c.Key(e.Path)).FillWidth().Height(26).Padding(0, 8).Gap(6).Radius(4).
						AlignItems(ui.Center).Label(e.Name)
					if row.Hovered() {
						row.Background(p.edge)
					}
					row.Children(func() {
						if e.Dir {
							ui.Icon(c, folderIcon).Size(12, 12).TextColor(p.accent)
						} else {
							a.markView(c, p, a.markFor(e.Name))
						}
						ui.Text(c, e.Name).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					})
					if row.Clicked() {
						if e.Dir {
							a.crumbDirOverride = e.Path
							a.loadDir(e.Path)
						} else {
							a.crumbOpenKey = ""
							a.crumbDirOverride = ""
							a.focusPaneOn(pane)
							a.openFile(e.Path)
						}
					}
				}
			})
		})
	})
}

// breadcrumbSymbolsPopover lists the file's symbols or Markdown headings when
// the file name segment of the breadcrumb is clicked.
func (a *app) breadcrumbSymbolsPopover(c *ui.Context, p palette, f *fileTab, pane int) {
	if f == nil || f.state == nil {
		return
	}
	symbols := documentSymbols(f.path, f.state.Buffer.Snapshot())
	ui.Column(c).Width(280).Padding(4).Gap(2).Children(func() {
		ui.Row(c).FillWidth().Padding(2, 6).AlignItems(ui.Center).Children(func() {
			ui.Textf(c, "符号 (%d)", len(symbols)).FontSize(11).FontWeight(650).TextColor(p.muted).Grow(1)
			if smallIconButton(c, filesIcon, "在文件树中显示", p) {
				a.crumbOpenKey = ""
				a.revealInTree(f.path)
				a.sidebar = true
				a.section = "files"
			}
		})
		ui.Divider(c)
		if len(symbols) == 0 {
			ui.Text(c, "当前文件没有可导航的符号").FontSize(11).TextColor(p.muted).Padding(6)
			return
		}
		ui.Scroll(c).FillWidth().MaxHeight(320).Children(func() {
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for i, sym := range symbols {
					sym := sym
					row := ui.ButtonBase(c.Key(fmt.Sprintf("%d-%s", i, sym.Name))).FillWidth().Height(26).Padding(0, 8).Gap(6).Radius(4).
						AlignItems(ui.Center).Label(sym.Name)
					if row.Hovered() {
						row.Background(p.edge)
					}
					row.Children(func() {
						ui.Text(c, sym.Kind).Font("monospace").FontSize(9.5).TextColor(p.accent).Width(28).Shrink(0)
						ui.Text(c, sym.Name).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
						ui.Textf(c, ":%d", sym.Line).Font("monospace").FontSize(10).TextColor(p.muted).Shrink(0)
					})
					if row.Clicked() {
						a.crumbOpenKey = ""
						a.focusPaneOn(pane)
						if !a.jumpMarkdownPreview(f, sym) {
							a.jumpToBreadcrumbSymbol(f, sym)
						}
					}
				}
			})
		})
	})
}

func (a *app) jumpToBreadcrumbSymbol(f *fileTab, sym workspace.Symbol) {
	if f == nil || f.state == nil {
		return
	}
	from := a.currentLocation()
	if sym.Offset >= 0 && sym.Offset <= f.state.Buffer.Len() {
		f.state.Select(sym.Offset, sym.Offset)
	} else if sym.Line > 0 {
		f.state.GoTo(f.state.Buffer.Pos(f.state.Buffer.Snapshot().LineStart(max(0, min(sym.Line-1, f.state.Buffer.LineCount()-1)))))
	}
	a.panelFocus = "editor"
	a.rememberNavigation(from, f.path)
}
