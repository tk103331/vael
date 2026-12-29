package main

import (
	"fmt"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

// loadSymbols asks the core for the declarations of the project, so that
// they can be searched and jumped to.
func (a *app) loadSymbols() {
	a.loadSymbolsFrom(workspace.FileIndex{})
}

func (a *app) loadSymbolsFrom(index workspace.FileIndex) {
	if !a.requireProject() {
		return
	}
	if a.symbolsLoading {
		return
	}
	a.symbolsLoading = true
	ctx := a.projectCtx
	generation, root := a.generation, a.root
	refresh := index.Files == nil
	backend := a.backend
	go func() {
		var err error
		if refresh {
			index, err = backend.Index(ctx, root)
		}
		var symbols []workspace.Symbol
		if err == nil {
			symbols, err = backend.Symbols(ctx, root, index.Files, 4000)
		}
		a.update(func() {
			if generation != a.generation || ctx.Err() != nil {
				return
			}
			a.symbolsLoading = false
			ready := a.onSymbols
			a.onSymbols = nil
			a.report(err)
			if err == nil {
				a.symbols = symbols
				if refresh {
					a.index = index
				}
			}
			if a.symbols == nil {
				a.symbols = []workspace.Symbol{}
			}
			if err == nil && ready != nil {
				ready()
			}
		})
	}()
}

// Share the parsed outline between the side panel and symbol picker so
// that typing a filter doesn't reparse a whole Markdown document.
type documentOutline struct {
	buffer  *editor.Buffer
	path    string
	version uint64
	symbols []workspace.Symbol
}

func (f *fileTab) localSymbols() []workspace.Symbol {
	buffer := f.state.Buffer
	cache := &f.outline
	if cache.buffer != buffer || cache.path != f.path || cache.version != buffer.Version() {
		snapshot := buffer.Snapshot()
		*cache = documentOutline{buffer, f.path, snapshot.Version(), documentSymbols(f.path, snapshot)}
	}
	return cache.symbols
}

// outlineView shows the declarations of the file that is open. It follows
// the edits, as it reads the text the editor shows.
func (a *app) outlineView(c *ui.Context, p palette) {
	f := a.active()
	if f == nil || f.state == nil {
		ui.Text(c, "打开一个文件以查看它的结构。").FontSize(12).TextColor(p.muted).Padding(12)
		return
	}
	body := ui.Column(c.Key(f.state.Buffer)).FillWidth().Grow(1).MinHeight(0)
	query := ui.Local(body, "outline", func() string { return "" })
	all := f.localSymbols()
	symbols := all
	body.Children(func() {
		if len(symbols) == 0 {
			message := "该文件没有可识别的声明。"
			if markdownExt(f.path) {
				message = "该文档没有标题。"
			}
			ui.Text(c, message).FontSize(12).TextColor(p.muted).Padding(12)
			return
		}
		ui.Box(c).FillWidth().Padding(6, 6, 0, 6).Children(func() { a.panelFilter(c, p, "outline", query, "筛选大纲", "筛选大纲…") })
		if *query != "" {
			symbols = nil
			for _, symbol := range all {
				if containsText(symbol.Name, *query, false) {
					symbols = append(symbols, symbol)
				}
			}
		}
		if len(symbols) == 0 {
			ui.Text(c, "没有匹配的声明").FontSize(11).TextColor(p.muted).Padding(8)
			return
		}
		ui.List(c.Key(*query), nil, len(symbols), func(i int) {
			symbol := symbols[i]
			row := ui.ButtonBase(c).FillWidth().Height(28).Padding(0, 6).Gap(4).AlignItems(ui.Center).Radius(4).Label(symbol.Name).Tooltip(symbol.Name)
			if row.Hovered() {
				row.Background(p.edge)
			}
			if markdownExt(f.path) {
				row.Padding(0, 6, 0, 6+float32(symbol.Kind[1]-'1')*10)
			}
			row.Children(func() {
				ui.Text(c, symbol.Kind).FontSize(9.5).TextColor(p.accent).Width(38)
				ui.Text(c, symbol.Name).FontSize(12).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				ui.Text(c, fmt.Sprintf("%d", symbol.Line)).FontSize(10).TextColor(p.muted).Shrink(0)
			})
			if row.Clicked() {
				a.jumpToSymbol(f, symbol)
			}
		}).FillWidth().Grow(1).MinHeight(0)

	})
}

// jumpToSymbol puts the caret on a declaration of the file that is open.
func (a *app) jumpToSymbol(f *fileTab, symbol workspace.Symbol) {
	if f.state == nil {
		return
	}
	if !a.jumpMarkdownPreview(f, symbol) {
		a.openFileAt(f.path, symbol.Offset, symbol.Offset)
	}
}

// goToDefinition jumps to the declaration of the word under the caret, as
// the project symbols know it.
func (a *app) goToDefinition(f *fileTab, offset int) {
	if f == nil || f.state == nil {
		return
	}
	text := f.state.Buffer.String()
	word := wordAt(text, offset)
	if word == "" {
		return
	}
	if len(a.symbols) == 0 || a.symbolsLoading {
		a.loadSymbols()
		if a.symbolsLoading {
			current := a.definitionRequest(f)
			a.onSymbols = func() {
				if current() {
					a.findDefinition(word)
				}
			}
		}
		return
	}
	a.findDefinition(word)
}

// Both the index and a language server can answer after the user has
// moved on. Only a response for the same source and pane can navigate.
func (a *app) definitionRequest(f *fileTab) func() bool {
	a.openVersion++
	version, pane, revision := a.openVersion, a.focusPane, f.state.Buffer.Version()
	return func() bool {
		return version == a.openVersion && pane == a.focusPane && f == a.active() && f.state.Buffer.Version() == revision
	}
}

func (a *app) findDefinition(word string) {
	for _, symbol := range a.symbols {
		if symbol.Name != word {
			continue
		}
		a.openProjectSymbol(symbol, true)
		return
	}
	a.message = "项目中没有找到 “" + word + "” 的声明。"
}

// wordAt is the identifier around an offset of a text.
func wordAt(text string, offset int) string {
	if offset < 0 || offset > len(text) {
		return ""
	}
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	start := offset
	for start > 0 {
		r, size := decodeRune(text[start-1:])
		if !isWord(r) {
			break
		}
		start -= size
	}
	end := offset
	for end < len(text) {
		r, size := decodeRune(text[end:])
		if !isWord(r) {
			break
		}
		end += size
	}
	return text[start:end]
}

func decodeRune(text string) (rune, int) {
	for _, r := range text {
		return r, len(string(r))
	}
	return 0, 0
}

// symbolSearchView shows the declarations of the project that hold a query.
func (a *app) symbolSearchView(c *ui.Context, p palette) {
	if a.symbols == nil && !a.symbolsLoading && !a.indexing && !a.disconnected && len(a.index.Files) > 0 {
		a.loadSymbolsFrom(a.index)
	}
	loading := a.symbolsLoading || a.symbols == nil && a.indexing
	ui.Text(c, "项目符号").FontSize(13).FontWeight(650).TextColor(p.text)
	input := a.panelFilter(c, p, "symbols", &a.symbolQuery, "项目符号搜索", "搜索函数、类型或类…")
	submitted := input.Submitted()
	ui.Row(c).FillWidth().Gap(4).Children(func() {
		if loading {
			ui.Text(c, "正在读取符号…").FontSize(11).TextColor(p.muted)
		} else {
			ui.Text(c, fmt.Sprintf("%d 个符号", len(a.symbols))).FontSize(11).TextColor(p.muted)
		}
		ui.Spacer(c)
		if quiet(c, "刷新", false, p) || submitted {
			a.loadSymbols()
		}
	})
	matches := workspace.MatchSymbols(a.symbols, a.symbolQuery, 200)
	ui.Scroll(c).Key(a.symbolQuery).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, symbol := range matches {
				symbol := symbol
				where := symbol.Path + ":" + itoa(symbol.Line)
				row := ui.ButtonBase(c).FillWidth().Height(42).Padding(3, 6).Radius(4).Label(symbol.Name).Tooltip(symbol.Name + " · " + where)
				if row.Hovered() {
					row.Background(p.edge)
				}
				row.Children(func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						ui.Text(c, symbol.Name).FontSize(12).TextColor(p.text).SingleLine().Ellipsis("…")
						ui.Text(c, symbol.Kind+" · "+where).FontSize(10).TextColor(p.muted).SingleLine().Ellipsis("…").TruncateStart()
					})
				})
				if row.Clicked() {
					a.openSymbol(symbol)
				}
			}
		})
	})
	if len(matches) == 0 && !loading {
		ui.Text(c, "没有匹配的符号。").FontSize(12).TextColor(p.muted)
	}
}

// symbolsCommand is the palette's command that opens the symbol search.
func (a *app) symbolsCommand() {
	a.showLeftPanel("symbols")
	if len(a.symbols) == 0 {
		a.loadSymbols()
	}
}

// workspaceSymbolsCommand opens the project's declarations in a window of
// their own, as Zed's and VS Code's Go to Symbol in Workspace does.
func (a *app) workspaceSymbolsCommand() {
	a.workspaceSymbolsOpen = true
	a.workspaceSymbolQuery = ""
	a.workspaceSymbolSelected = 0
	if len(a.symbols) == 0 && !a.symbolsLoading {
		a.loadSymbols()
	}
}

// workspaceSymbolPicker is the window of the project's declarations: type
// to filter them, Enter to go to the one chosen.
func (a *app) workspaceSymbolPicker(c *ui.Context, p palette) {
	if !a.workspaceSymbolsOpen {
		return
	}
	matches := workspace.MatchSymbols(a.symbols, a.workspaceSymbolQuery, 200)
	open := func(index int) {
		if index < 0 || index >= len(matches) {
			return
		}
		a.workspaceSymbolsOpen = false
		a.openSymbol(matches[index])
	}
	w, h := c.Size()
	ui.Modal(c, &a.workspaceSymbolsOpen, func() {
		ui.Column(c).Width(min(680, w-72)).Padding(16).Gap(10).Children(func() {
			ui.Text(c, "工作区符号").FontSize(15).FontWeight(650)
			input := ui.TextInput(c, &a.workspaceSymbolQuery).FillWidth().
				Placeholder("搜索函数、类型或类…").Label("工作区符号搜索").AutoFocus()
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				if a.symbolsLoading {
					ui.Text(c, "正在读取符号…").FontSize(11).TextColor(p.muted).Grow(1)
				} else {
					ui.Textf(c, "%d 个符号", len(a.symbols)).FontSize(11).TextColor(p.muted).Grow(1)
				}
				if quiet(c, "刷新", false, p) {
					a.loadSymbols()
				}
			})
			state := pickerList(input, a.workspaceSymbolQuery, &a.workspaceSymbolSelected, len(matches))
			state.KeepAccent = true
			state.Key = func(i int) any { return matches[i].Path + "|" + matches[i].Name + "|" + fmt.Sprint(matches[i].Line) }
			state.Label = func(i int) string { return matches[i].Name }
			list := ui.List(c, state, len(matches), func(i int) {
				symbol := matches[i]
				b := ui.Row(c).FillWidth().Height(30).Padding(0, 8).Gap(6).Radius(5).Label(symbol.Name)
				if b.Hovered() {
					b.Background(p.edge)
				}
				// The kind and the place are faint beside the name, but on
				// the chosen row's color they must still read.
				kindColor, pathColor := p.accent, p.muted
				if i == a.workspaceSymbolSelected {
					kindColor, pathColor = p.text, p.text
				}
				b.Children(func() {
					ui.Text(c, symbol.Kind).FontSize(9.5).TextColor(kindColor).Width(38)
					ui.Text(c, symbol.Name).FontSize(12).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
					ui.Text(c, symbol.Path+":"+fmt.Sprint(symbol.Line)).FontSize(10).TextColor(pathColor).SingleLine().Ellipsis("…")
				})
				if b.RowClicked() {
					open(i)
				}
			}).MaxHeight(min(360, h-224))
			if a.workspaceSymbolsOpen && pickerSubmitted(input, list, a.workspaceSymbolSelected, len(matches)) {
				open(a.workspaceSymbolSelected)
			}
			if len(matches) == 0 && !a.symbolsLoading {
				ui.Text(c, "没有匹配的符号。").FontSize(12).TextColor(p.muted)
			}
			ui.Text(c, "↑↓ 选择 · Enter 跳转 · Esc 关闭").FontSize(10).TextColor(p.muted)
		})
	})
}

// openSymbol opens the file of a declaration and puts the caret on it.
func (a *app) openSymbol(symbol workspace.Symbol) {
	a.openProjectSymbol(symbol, false)
}

func (a *app) openProjectSymbol(symbol workspace.Symbol, lineStart bool) {
	full := a.joinPath(a.root, symbol.Path)
	// The index describes the disk copy. Only use an unambiguous match
	// when edits have moved or removed the declaration.
	if tab := a.tabForPath(full); tab != nil && tab.state != nil && tab.state.Buffer.Modified() {
		var found workspace.Symbol
		for _, candidate := range workspace.SymbolsInFile(full, tab.state.Buffer.String()) {
			if candidate.Name != symbol.Name || candidate.Kind != symbol.Kind {
				continue
			}
			if found.Line != 0 {
				found = workspace.Symbol{}
				break
			}
			found = candidate
		}
		if found.Line == 0 {
			a.openFile(full)
			a.message = "此文件有未保存的修改，无法唯一定位声明，请在大纲中查找。"
			return
		}
		symbol = found
	}
	if lineStart {
		a.openFileAt(full, symbol.Offset, symbol.Offset)
	} else {
		a.openFileLine(full, symbol.Line, symbol.Column)
	}
}
