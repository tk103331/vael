package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const maxClosedTabs = 30

// closedTab remembers a file tab that was closed so Cmd/Ctrl+Shift+T can bring
// it back in the same pane at the same cursor offset.
type closedTab struct {
	path   string
	cursor int
	pane   int
}

func (a *app) recordClosedTab(f *fileTab) {
	if f == nil || f.path == "" || f.untitled || f.chat != nil || f.diff != nil || f.commitDiff != nil || f.ghItem != nil {
		return
	}
	cursor := 0
	if f.state != nil {
		cursor = f.state.Cursor()
	}
	pane := 0
	if a.split {
		for _, rt := range a.rightTabs {
			if rt == f {
				pane = 1
				break
			}
		}
	}
	rec := closedTab{path: f.path, cursor: cursor, pane: pane}
	// Deduplicate so reopening doesn't bounce on the same file twice.
	kept := a.closedTabs[:0]
	for _, existing := range a.closedTabs {
		if existing.path != rec.path {
			kept = append(kept, existing)
		}
	}
	kept = append(kept, rec)
	if len(kept) > maxClosedTabs {
		kept = kept[len(kept)-maxClosedTabs:]
	}
	a.closedTabs = kept
}

func (a *app) reopenClosedTab() {
	for len(a.closedTabs) > 0 {
		rec := a.closedTabs[len(a.closedTabs)-1]
		a.closedTabs = a.closedTabs[:len(a.closedTabs)-1]
		if a.tabForPath(rec.path) != nil {
			continue
		}
		if a.split && (rec.pane == 0 || rec.pane == 1) {
			a.focusPane = rec.pane
		}
		offset := rec.cursor
		a.openFileMode(rec.path, false, func(st *editor.State) {
			n := st.Buffer.Len()
			if offset < 0 {
				offset = 0
			} else if offset > n {
				offset = n
			}
			st.Select(offset, offset)
		})
		return
	}
	a.message, a.messageKind = "没有可重新打开的已关闭标签页。", "info"
}

// saveAll saves every modified open file tab.
func (a *app) saveAll() {
	if !a.requireProject() {
		return
	}
	count := 0
	for _, f := range a.tabs {
		if f.state != nil && f.diff == nil && f.state.Buffer.Modified() && !f.saving {
			a.saveTab(f)
			count++
		}
	}
	if count == 0 {
		a.message, a.messageKind = "没有需要保存的文件。", "info"
	} else {
		a.message, a.messageKind = fmt.Sprintf("正在保存 %d 个文件…", count), "success"
	}
}

// middleClicked reports a completed middle-button click on el so tabs can close
// without focusing first.
func middleClicked(el ui.Element) bool {
	wasDown := ui.Local(el, "middleDown", func() bool { return false })
	btn, pressed := el.PressedButton()
	down := pressed && btn == 2
	clicked := *wasDown && !down && el.Hovered()
	*wasDown = down
	return clicked
}

type languageOption struct {
	id   string // "" for auto-detect, "plain" for plain text, or language name
	name string
	hint string
	lang *editor.Language
}

func (a *app) availableLanguages() []*editor.Language {
	seen := map[string]bool{}
	var list []*editor.Language
	for _, ps := range a.pluginSyntax {
		if ps != nil && ps.language != nil && ps.language.Name != "" {
			key := strings.ToLower(ps.language.Name)
			if !seen[key] {
				seen[key] = true
				list = append(list, ps.language)
			}
		}
	}
	for _, lang := range editor.Languages() {
		if lang == nil || lang.Name == "" {
			continue
		}
		key := strings.ToLower(lang.Name)
		if !seen[key] {
			seen[key] = true
			list = append(list, lang)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}

func (a *app) languageByName(name string) *editor.Language {
	for _, lang := range a.availableLanguages() {
		if strings.EqualFold(lang.Name, name) {
			return lang
		}
	}
	return editor.LanguageNamed(name)
}

func (a *app) tabLanguageName(f *fileTab) string {
	if f == nil || f.state == nil {
		return ""
	}
	if f.languageOverride == "plain" {
		return "纯文本"
	}
	if lang := f.state.Buffer.Language(); lang != nil && lang.Name != "" {
		return lang.Name
	}
	return "纯文本"
}

// canonicalLSPLanguage maps an editor language name to the LSP language ID
// plugins register in contributes.languageServers.
func canonicalLSPLanguage(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "go", "golang":
		return "go"
	case "typescript", "tsx", "typescriptreact":
		return "typescript"
	case "javascript", "jsx", "javascriptreact":
		return "javascript"
	case "python":
		return "python"
	case "rust":
		return "rust"
	case "c":
		return "c"
	case "c++", "cpp":
		return "cpp"
	case "lua":
		return "lua"
	case "json", "jsonc":
		return "json"
	case "html":
		return "html"
	case "css":
		return "css"
	case "yaml", "yml":
		return "yaml"
	case "markdown":
		return "markdown"
	case "shell", "bash", "sh", "zsh":
		return "shellscript"
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}

func (a *app) setTabLanguage(f *fileTab, id string) {
	if f == nil || f.state == nil || f.diff != nil {
		return
	}
	// Close the document on any previous language server and clear stale diagnostics.
	a.lspDidClose(f)
	f.state.SetDiagnostics(f.state.Buffer.Version(), nil)

	f.languageOverride = id
	switch id {
	case "":
		f.state.Buffer.SetLanguage(a.languageForFile(f.path))
	case "plain":
		f.state.Buffer.SetLanguage(nil)
	default:
		f.state.Buffer.SetLanguage(a.languageByName(id))
	}
	a.lspDidOpen(f)
}

func (a *app) openLanguagePicker() {
	f := a.active()
	if f == nil || f.state == nil || f.diff != nil {
		a.message, a.messageKind = "请先打开一个文本文件。", "info"
		return
	}
	a.languageQuery = ""
	a.languageSelected = 0
	a.languagePickerOpen = true
}

func (a *app) languageOptions(f *fileTab) []languageOption {
	autoHint := "按文件名自动识别"
	if detected := a.languageForFile(f.path); detected != nil && detected.Name != "" {
		autoHint = "当前自动识别为 " + detected.Name
	}
	all := []languageOption{
		{id: "", name: "自动检测", hint: autoHint},
		{id: "plain", name: "纯文本", hint: "关闭语法高亮与语言服务器"},
	}
	for _, lang := range a.availableLanguages() {
		hint := ""
		if len(lang.Extensions) > 0 {
			hint = strings.Join(lang.Extensions[:min(4, len(lang.Extensions))], " ")
		}
		all = append(all, languageOption{id: lang.Name, name: lang.Name, hint: hint, lang: lang})
	}
	query := strings.ToLower(strings.TrimSpace(a.languageQuery))
	if query == "" {
		return all
	}
	var filtered []languageOption
	for _, opt := range all {
		if strings.Contains(strings.ToLower(opt.name), query) ||
			strings.Contains(strings.ToLower(opt.id), query) ||
			strings.Contains(strings.ToLower(opt.hint), query) {
			filtered = append(filtered, opt)
		}
	}
	return filtered
}

func (a *app) languageWidget(c *ui.Context, p palette, f *fileTab) {
	label := a.tabLanguageName(f)
	if label == "" {
		return
	}
	b := ui.ButtonBase(c).Height(20).Padding(0, 5).Radius(4).Label("语言模式：" + label)
	if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() { ui.Text(c, label).FontSize(11).TextColor(p.muted).MaxWidth(96).SingleLine().Ellipsis("…") })
	b.Tooltip("语言模式：" + label + " · 点击切换")
	if b.Clicked() {
		a.openLanguagePicker()
	}
}

func (a *app) languagePickerView(c *ui.Context, p palette) {
	if !a.languagePickerOpen {
		return
	}
	f := a.active()
	if f == nil || f.state == nil || f.diff != nil {
		a.languagePickerOpen = false
		return
	}
	matches := a.languageOptions(f)
	choose := func(idx int) {
		if idx < 0 || idx >= len(matches) {
			return
		}
		opt := matches[idx]
		a.languagePickerOpen = false
		a.languageQuery = ""
		a.setTabLanguage(f, opt.id)
	}
	w, h := c.Size()
	ui.Modal(c, &a.languagePickerOpen, func() {
		ui.Column(c).Width(min(460, w-72)).Padding(16).Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "更改语言模式").FontSize(13).FontWeight(650).Grow(1)
				ui.Text(c, "当前："+a.tabLanguageName(f)).FontSize(10.5).TextColor(p.muted)
			})
			input := ui.TextInput(c, &a.languageQuery).FillWidth().Placeholder("搜索语言名称或扩展名…").Label("更改语言模式").AutoFocus()
			if len(matches) == 0 {
				ui.Text(c, "没有匹配的语言").FontSize(12).TextColor(p.muted)
				return
			}
			state := pickerList(input, a.languageQuery, &a.languageSelected, len(matches))
			state.SelectionColor, state.SelectionTextColor = p.selected, p.text
			state.Key = func(i int) any { return matches[i].id + ":" + matches[i].name }
			state.Label = func(i int) string { return matches[i].name }
			list := ui.List(c, state, len(matches), func(i int) {
				opt := matches[i]
				selected := i == a.languageSelected
				row := ui.Row(c).FillWidth().Height(30).Padding(0, 8).Gap(8).Radius(5).AlignItems(ui.Center)
				if !selected && row.Hovered() {
					row.Background(p.edge)
				}
				row.Children(func() {
					ui.Text(c, opt.name).FontSize(12).TextColor(p.text).SingleLine()
					if opt.hint != "" {
						ui.Text(c, opt.hint).FontSize(10.5).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					}
					if f.languageOverride == opt.id {
						ui.Text(c, "当前").FontSize(10).TextColor(p.accent)
					}
				})
				if row.RowClicked() {
					choose(i)
				}
			}).FillWidth().MaxHeight(min(360, h-180))
			if pickerSubmitted(input, list, a.languageSelected, len(matches)) {
				choose(a.languageSelected)
			}
			ui.Text(c, "↑↓ 选择 · Enter 切换 · Esc 关闭").FontSize(10).TextColor(p.muted)
		})
	})
}

// runSaveCodeActions asks the file's language server for source code actions
// (such as source.organizeImports or source.fixAll) across the entire document,
// applies any returned edits for the file, and calls done.
func (a *app) runSaveCodeActions(tab *fileTab, kinds []string, done func()) bool {
	if tab == nil || tab.state == nil || tab.diff != nil || len(kinds) == 0 {
		return false
	}
	server := a.lspServerForTab(tab)
	if server == nil {
		return false
	}
	session := a.lsps[server.Language]
	if session == nil || session.wire == nil {
		return false
	}
	state := tab.state
	text := state.Buffer.String()
	path, generation, version := tab.path, a.generation, state.Buffer.Version()
	endPos := positionIn(text, len(text), session.encoding)
	fullRange := lspRange{
		Start: lspPosition{Line: 0, Character: 0},
		End:   endPos,
	}
	session.wire.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": fileURI(path)},
		"range":        fullRange,
		"context": map[string]any{
			"diagnostics": diagnosticsIn(state, fullRange, session.encoding),
			"only":        kinds,
		},
	}, func(result json.RawMessage, err error) {
		if a.generation != generation || tab.path != path || a.tabForPath(path) != tab || tab.state != state || state.Buffer.Version() != version {
			return
		}
		if err == nil {
			for _, action := range lspCodeActions(result) {
				if !codeActionMatchesKinds(action.kind, kinds) {
					continue
				}
				a.applyAction(action)
			}
		}
		if done != nil {
			done()
		}
	})
	return true
}

func codeActionMatchesKinds(kind string, wanted []string) bool {
	if kind == "" {
		return len(wanted) == 1
	}
	for _, w := range wanted {
		if kind == w || strings.HasPrefix(kind, w+".") {
			return true
		}
	}
	return false
}

func (a *app) organizeImportsCommand() {
	tab := a.active()
	if tab == nil || tab.state == nil || tab.diff != nil {
		return
	}
	if !a.runSaveCodeActions(tab, []string{"source.organizeImports"}, nil) {
		a.message, a.messageKind = "当前文件没有就绪的语言服务器。", "info"
	}
}

func (a *app) fixAllCommand() {
	tab := a.active()
	if tab == nil || tab.state == nil || tab.diff != nil {
		return
	}
	if !a.runSaveCodeActions(tab, []string{"source.fixAll"}, nil) {
		a.message, a.messageKind = "当前文件没有就绪的语言服务器。", "info"
	}
}

func (a *app) runEditorCommand(cmd editor.Command) {
	tab := a.active()
	if tab == nil || tab.state == nil || tab.diff != nil {
		return
	}
	tab.state.Run(cmd)
}
