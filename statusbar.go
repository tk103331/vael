package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// detectIndent reports how the text indents: with tabs, or with how many
// spaces. It reads the leading whitespace of the lines that have some, and
// takes the greatest common divisor of the space indents as the unit.
func detectIndent(text string) (tabs bool, width int) {
	width = 4
	tabLines, spaceLines, unit := 0, 0, 0
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" {
			continue
		}
		lead := line[:len(line)-len(trimmed)]
		if strings.Contains(lead, "\t") {
			tabLines++
			continue
		}
		spaceLines++
		if n := len(lead); n > 0 {
			unit = gcd(unit, n)
		}
	}
	if tabLines > spaceLines {
		return true, 4
	}
	if unit >= 2 && unit <= 8 {
		return false, unit
	}
	return false, 4
}

// gcd is the greatest common divisor of a and b, with 0 as the identity.
func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// convertIndent rewrites the leading whitespace of every line: to width
// spaces, or to tabs of that width. The text of the lines is untouched.
func convertIndent(text string, tabs bool, width int) string {
	if width < 1 {
		width = 4
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		lead := line[:len(line)-len(trimmed)]
		if lead == "" {
			continue
		}
		columns := 0
		for _, r := range lead {
			if r == '\t' {
				columns += width
			} else {
				columns++
			}
		}
		if tabs {
			lines[i] = strings.Repeat("\t", columns/width) + strings.Repeat(" ", columns%width) + trimmed
		} else {
			lines[i] = strings.Repeat(" ", columns) + trimmed
		}
	}
	return strings.Join(lines, "\n")
}

// indentOf reports the indentation of the tab's text, cached for the
// version of the buffer it was read from.
func (f *fileTab) indentOf() (tabs bool, width int) {
	version := f.state.Buffer.Version()
	if !f.indentDone || f.indentVersion != version {
		f.indentTabs, f.indentWidth = detectIndent(f.state.Buffer.String())
		f.indentVersion, f.indentDone = version, true
	}
	return f.indentTabs, f.indentWidth
}

// setIndent converts the indentation of the file that is open, as one edit
// that Undo takes back.
func (a *app) setIndent(f *fileTab, tabs bool, width int) {
	text := f.state.Buffer.String()
	next := convertIndent(text, tabs, width)
	if next == text {
		return
	}
	f.state.Buffer.Set(next)
}

// indentWidget is the status bar's indentation: what the file uses, and the
// menu that converts it, as an IDE's.
func (a *app) indentWidget(c *ui.Context, p palette, f *fileTab) {
	tabs, width := f.indentOf()
	label := fmt.Sprintf("空格: %d", width)
	if tabs {
		label = "制表符"
	}
	b := ui.ButtonBase(c).Height(20).Padding(0, 5).Radius(4).Label(label)
	b.Children(func() { ui.Text(c, label).FontSize(11).TextColor(p.muted) })
	b.Tooltip("缩进：点击转换")
	b.Menu(func(m *ui.Menu) {
		for _, w := range []int{2, 4, 8} {
			if m.Item(fmt.Sprintf("空格：%d", w)).Chosen() {
				a.setIndent(f, false, w)
			}
		}
		if m.Item("制表符").Chosen() {
			a.setIndent(f, true, width)
		}
	})
}

// lineEndingWidget is the status bar's line ending, and the menu that
// switches it between LF and CRLF.
func (a *app) lineEndingWidget(c *ui.Context, p palette, f *fileTab) {
	ending := "LF"
	if f.state.Buffer.LineEnding() == "\r\n" {
		ending = "CRLF"
	}
	b := ui.ButtonBase(c).Height(20).Padding(0, 5).Radius(4).Label(ending)
	b.Children(func() { ui.Text(c, ending).FontSize(11).TextColor(p.muted) })
	b.Tooltip("行尾符：点击切换")
	b.Menu(func(m *ui.Menu) {
		if m.Item("LF（Unix）").Chosen() {
			f.state.Buffer.SetLineEnding("\n")
		}
		if m.Item("CRLF（Windows）").Chosen() {
			f.state.Buffer.SetLineEnding("\r\n")
		}
	})
}

func (a *app) statusBar(c *ui.Context, p palette) {
	w, _ := c.Size()
	compact := w < 800
	text := func(value string) ui.Element {
		return ui.Text(c, value).FontSize(11).TextColor(p.muted).MinWidth(0).SingleLine().Ellipsis("…")
	}
	ui.Row(c).FillWidth().Height(statusBarHeight).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
		status := "本地"
		if a.connection != nil {
			status = "已连接 · " + strings.ToUpper(a.connection.Kind)
			if a.environmentInfo.OS != "" {
				status += " · " + a.environmentInfo.OS + "/" + a.environmentInfo.Arch
			}
		}
		if a.disconnected {
			status = "连接已断开"
			if !a.reconnectOff {
				status += " · 自动重连中"
				if a.reconnectAttempt > 1 {
					status += fmt.Sprintf("（第 %d 次）", a.reconnectAttempt)
				}
			}
		}
		if a.connecting {
			status = "正在连接…"
		}
		stateLabel := text(status).MinWidth(32).MaxWidth(210)
		if a.disconnected || a.connecting {
			stateLabel.MinWidth(88).TextColor(p.warn).Tooltip(status)
		}
		if a.connectionError != "" {
			stateLabel.Tooltip(status + " · " + a.connectionError)
		} else if a.connection != nil && (a.environmentInfo.Version != "" || a.environmentInfo.Home != "") {
			details := []string{status}
			if version := a.environmentInfo.Version; version != "" {
				details = append(details, "核心 "+version)
			}
			if home := a.environmentInfo.Home; home != "" {
				details = append(details, "HOME "+home)
			}
			stateLabel.Tooltip(strings.Join(details, " · "))
		}
		if a.connection != nil && !a.connecting && a.disconnected {
			if smallIconButton(c, refreshIcon, "重新连接", p) {
				a.reconnect()
			}
			if !a.reconnectOff {
				if smallIconButton(c, xIcon, "停止重连", p) {
					a.stopReconnect()
				}
			}
		}
		if a.connecting {
			if smallIconButton(c, xIcon, "取消连接", p) {
				a.cancelConnection()
			}
		}
		if a.task.running {
			if quiet(c, "任务运行中…", false, p) {
				a.showLeftPanel("tasks")
			}
		}
		if a.repo != nil {
			ui.Icon(c, gitIcon).Size(12, 12).Shrink(0).TextColor(p.muted)
			text(a.repo.Branch).MaxWidth(160).Tooltip(a.repo.Branch)
			text(fmt.Sprintf("%d 项变更", len(a.repo.Changes))).Shrink(0)
		} else if !compact {
			text("无 Git 仓库")
		}
		// What the language server of the file says, and a way to
		// its settings.
		if labelText := a.lspStatus(); labelText != "" {
			label := text(labelText).MaxWidth(160)
			if problems := a.lspProblemText(); problems != "" {
				label.Tooltip(problems)
			}
			if a.lspProblems() > 0 {
				label.Cursor(ui.CursorPointer)
			}
		}
		if text := a.debugStatus(); text != "" {
			if quiet(c, text, false, p) {
				a.showBottomPanel("debug")
			}
		}
		if len(a.reviewComments) > 0 {
			a.diffReviewToolbarControls(c, p)
		}
		if f := a.active(); f != nil && !compact {
			path := f.path
			if f.chat != nil {
				path = "Agent · " + a.chatTitleOf(f.chat)
			} else if rel, err := a.relativePath(a.root, path); err == nil {
				path = rel
			}
			text(path).Tooltip(path)
		}
		ui.Spacer(c)
		if f := a.active(); f != nil && f.state != nil {
			pos := f.state.CursorPos()
			text(fmt.Sprintf("行 %d，列 %d", pos.Line+1, pos.Col+1)).Shrink(0).FontFeatures("tnum")
			if selection := []rune(f.state.SelectedText()); len(selection) > 0 {
				text(fmt.Sprintf("选中 %d 字符", len(selection))).FontFeatures("tnum")
			}
			if markdownExt(f.path) && !compact {
				if words, mins := f.markdownStats(); words > 0 {
					text(fmt.Sprintf("%d 字 · 约 %d 分钟", words, mins)).Shrink(0).FontFeatures("tnum")
				}
			}
			state := "已保存"
			if f.state.Buffer.Modified() {
				state = "未保存"
			}
			if f.saving {
				state = "正在保存…"
			}
			save := text(state).Shrink(0)
			if state != "已保存" {
				save.TextColor(p.accent)
			}
			if !compact {
				text("UTF-8")
			}
			a.indentWidget(c, p, f)
			a.lineEndingWidget(c, p, f)
			a.languageWidget(c, p, f)
		}
	})
}
