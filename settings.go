package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
	"vael/internal/workspace"
)

// The parts of the settings: how the editor looks, how it edits, and the
// agents it starts.
const (
	settingsLook   = "look"
	settingsEditor = "editor"
	settingsEnv    = "env"
	settingsLSP    = "lsp"
	settingsAgent  = "agent"
	settingsPlugin = "plugin"
	settingsAbout  = "about"
)

// resetSettingsSection puts the settings of a section back the way they
// were when Vael opened.
func (a *app) resetSettingsSection(id string) {
	switch id {
	case settingsLook:
		a.setTheme("vael-dark")
		a.setTerminalTheme(terminalFollow)
		a.iconID = "badges"
		a.fontFamily = "monospace"
		a.fontSize = DefaultFontSize
		a.lineHeight = 150
		a.activitySize = 28
		a.applyFontSize()
	case settingsEditor:
		a.wrap = false
		a.guides, a.autoClose, a.numbers, a.minimap = true, true, true, true
		a.pageGuide = 0
		a.autoSave = autoSaveOff
		a.trimOnSave, a.finalNewline, a.formatOnSave = false, false, false
		a.organizeImportsOnSave, a.fixAllOnSave = false, false
		a.diffEditMode, a.inlineBlame = false, true
		a.startupWelcome, a.confirmBeforeQuit = false, false
		a.tabSize = 0
		a.indent = int(editor.IndentAuto)
		a.whitespace = int(editor.WhitespaceSelection)
	}
	a.message, a.messageKind = "已恢复默认设置", "success"
}

// aboutSettings is what Vael is, and what it does with the user's work.
func (a *app) aboutSettings(c *ui.Context, p palette) {
	a.settingsRow(c, p, "Vael", "版本 "+core.Version+" · "+runtime.Version(), func() {})
	a.shellCommandSettings(c, p)
	a.settingsRow(c, p, "隐私", "在本机运行：没有账号，没有遥测，也不上传你的使用数据。", func() {})
	a.settingsRow(c, p, "Agent 与插件", "通过 ACP 与本地插件工作；代码与对话只在你选择的工具之间流动。", func() {})
}

// settingsMatch tells whether a setting fits the search the user typed.
// An empty search fits everything.
func (a *app) settingsMatch(label, hint string) bool {
	query := strings.ToLower(strings.TrimSpace(a.settingsQuery))
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(label), query) ||
		strings.Contains(strings.ToLower(hint), query)
}

// settingsPage is the name, the description and the icon of a section.
func (a *app) settingsPage(id string) (string, string, *ui.SVG) {
	switch id {
	case settingsEditor:
		return "编辑器", "换行、缩进、显示与保存", codeIcon
	case settingsEnv:
		return "环境", "本机、SSH、WSL、Docker 与 Dev Container", globeIcon
	case settingsLSP:
		return "语言服务器", "LSP 诊断、补全、跳转与格式化", lspIcon
	case settingsAgent:
		return "ACP Agent", "自定义 Agent、模型、通知与 ACP Registry 市场", agentIcon
	case settingsPlugin:
		return "插件", "插件市场、安装、主题与图标主题", puzzleIcon
	case settingsAbout:
		return "关于", "版本与隐私", infoIcon
	}
	return "外观", "主题、图标、字体、字号与行高", sunIcon
}

var settingsSections = []string{settingsLook, settingsEditor, settingsEnv, settingsLSP, settingsAgent, settingsPlugin, settingsAbout}

func (a *app) settingsView(c *ui.Context, p palette) {
	if !a.settingsOpen {
		a.settingsQuery = ""
		return
	}
	if a.settingsSection == "" {
		a.settingsSection = settingsLook
	}
	a.settingsShown = 0
	w, h := c.Size()
	width, height := min(w-44, 956), min(h-44, 666)
	compact := width < 670
	side, inset := float32(196), float32(24)
	if width < 840 {
		side, inset = 156, 16
	}
	if compact {
		side, inset = 52, 12
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Row(c).Size(width, height).Padding(8).Children(func() {
			a.settingsSidebar(c, p, side, compact, height >= 500)
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Padding(0, inset, 0, inset).Children(func() {
				a.settingsHeader(c, p, min(250, width*0.38))
				ui.Box(c).FillWidth().Height(1).Background(p.edge)
				query := strings.TrimSpace(a.settingsQuery)
				a.settingsContent(c, p, query)
				ui.Box(c).FillWidth().Height(1).Background(p.edge)
				ui.Row(c).FillWidth().Height(54).Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
					if query == "" && (a.settingsSection == settingsLook || a.settingsSection == settingsEditor) {
						if quiet(c, "恢复默认", false, p) {
							a.resetSettingsSection(a.settingsSection)
						}
					}
					ui.Box(c).Grow(1)
					if !compact {
						ui.Text(c, "设置随会话保留").FontSize(11).TextColor(p.muted)
					}
					if ui.PrimaryButton(c, "完成").Width(76).Height(31).Radius(6).Clicked() {
						open = false
					}
				})
			})
		})
	}).Padding(0).Radius(12).Border(1, p.edge)
	if !open || !a.settingsOpen {
		a.applyLSPSettings()
		a.settingsOpen = false
		a.settingsQuery = ""
	}
}

func (a *app) settingsSidebar(c *ui.Context, p palette, side float32, compact, headings bool) {
	ui.Column(c).Width(side).Shrink(0).FillHeight().Background(p.wash).Radius(8).Padding(10, 7).Gap(6).Children(func() {
		ui.Row(c).FillWidth().Height(40).Shrink(0).Padding(0, 10).AlignItems(ui.Center).Gap(9).Children(func() {
			ui.Icon(c, gearIcon).Size(18, 18).TextColor(p.muted)
			if !compact {
				ui.Text(c, "设置").FontSize(17).FontWeight(650).TextColor(p.text)
			}
		})
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, id := range settingsSections {
					if !compact && headings {
						switch id {
						case settingsLook:
							settingsHeading(c, p, "偏好设置")
						case settingsEnv:
							settingsHeading(c, p, "开发工具")
						case settingsAbout:
							settingsHeading(c, p, "应用")
						}
					}
					a.settingsTab(c, p, id, compact)
				}
			})
		})
		config := ui.ButtonBase(c).FillWidth().Height(34).Padding(0, 10).Gap(8).Radius(6).Label("打开配置目录")
		if config.Hovered() {
			config.Background(p.edge)
		}
		config.Children(func() {
			ui.Icon(c, folderIcon).Size(15, 15).TextColor(p.muted)
			if !compact {
				ui.Text(c, "打开配置目录").FontSize(12).TextColor(p.muted).Grow(1)
			}
		})
		if compact {
			config.Tooltip("打开配置目录")
		}
		if config.Clicked() {
			if dir, err := os.UserConfigDir(); err == nil {
				mygoShellOpenPath(filepath.Join(dir, "vael"))
			}
		}
	})
}

func (a *app) settingsHeader(c *ui.Context, p palette, searchWidth float32) {
	ui.Row(c).FillWidth().Height(58).Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		name, _, _ := a.settingsPage(a.settingsSection)
		if strings.TrimSpace(a.settingsQuery) != "" {
			name = "搜索结果"
		}
		ui.Text(c, name).FontSize(18).FontWeight(650).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		search := ui.Row(c).Width(searchWidth).Height(32).AlignItems(ui.Center).Padding(0, 6, 0, 10).Gap(7).Radius(7).Background(p.wash).Border(1, p.edge)
		search.Children(func() {
			ui.Icon(c, searchIcon).Size(14, 14).TextColor(p.muted)
			input := ui.TextInputBase(c, &a.settingsQuery).Grow(1).MinWidth(0).Height(28).FontSize(12).Placeholder("搜索所有设置").Label("搜索设置")
			if input.Focused() {
				search.Border(1, p.accent)
			}
			if a.settingsQuery != "" && smallIconButton(c, xIcon, "清空搜索", p) {
				a.settingsQuery = ""
			}
		})
	})
}

func (a *app) settingsContent(c *ui.Context, p palette, query string) {
	// These pages keep their tools in place and scroll only the lists.
	if query == "" && (a.settingsSection == settingsAgent || a.settingsSection == settingsPlugin) {
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(10, 0).Children(func() {
			if a.settingsSection == settingsPlugin {
				a.pluginSettings(c, p)
			} else {
				a.agentsSettings(c, p)
			}
		})
		return
	}
	ui.Scroll(c).Key("settings/" + a.settingsSection + "/" + query).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(10, 10, 14, 0).Children(func() {
			switch {
			case query != "":
				a.settingsResults(c, p)
			case a.settingsSection == settingsEditor:
				a.editorSettings(c, p)
			case a.settingsSection == settingsEnv:
				a.environmentsSettings(c, p)
			case a.settingsSection == settingsLSP:
				a.lspSettingsView(c, p)
			case a.settingsSection == settingsAbout:
				a.aboutSettings(c, p)
			default:
				a.lookSettings(c, p)
			}
		})
	})
}

// Search the real controls. Management pages are links so typing never
// starts a probe, queries a marketplace or opens a connection.
func (a *app) settingsResults(c *ui.Context, p palette) {
	a.lookSettings(c, p)
	a.editorSettings(c, p)
	a.agentNotificationSetting(c, p)
	a.aboutSettings(c, p)
	for _, id := range settingsSections {
		name, hint, icon := a.settingsPage(id)
		if !a.settingsMatch(name, hint) {
			continue
		}
		a.settingsShown++
		b := ui.ButtonBase(c).FillWidth().Height(52).Padding(0, 10).Radius(6).Gap(10).Label("前往" + name)
		if b.Hovered() {
			b.Background(p.selected)
		}
		b.Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(p.accent)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontSize(13).TextColor(p.text)
				ui.Text(c, hint).FontSize(11).TextColor(p.muted).SingleLine().Ellipsis("…")
			})
			ui.Icon(c, chevronRightIcon).Size(14, 14).TextColor(p.muted)
		})
		if b.Clicked() {
			a.selectSettingsSection(id)
			return
		}
	}
	if a.settingsShown == 0 {
		ui.Column(c).FillWidth().Padding(54, 8).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, searchIcon).Size(25, 25).TextColor(p.muted)
			ui.Text(c, "没有匹配的设置").FontSize(14).FontWeight(600).TextColor(p.text)
			if quiet(c, "清除搜索条件", false, p) {
				a.settingsQuery = ""
			}
		})
	}
}

func settingsHeading(c *ui.Context, p palette, title string) {
	ui.Text(c, title).FontSize(11).FontWeight(650).TextColor(p.muted).Padding(12, 10, 5, 10)
}

func (a *app) selectSettingsSection(section string) {
	a.settingsSection, a.settingsQuery = section, ""
	a.themeMenuOpen, a.iconThemeMenuOpen, a.fontMenuOpen = false, false, false
	a.agentAddOpen = false
	a.agentRegistryOpen = false
	a.agentEditName, a.agentEditValueName, a.agentEditCommand = "", "", ""
}

// settingsBadge is the count beside a section of the settings: how many
// servers, agents or plugins it holds.
func (a *app) settingsBadge(section string) string {
	var count int
	switch section {
	case settingsLSP:
		count = len(a.lspOn)
	case settingsAgent:
		count = len(a.agents.Items)
	case settingsPlugin:
		count = len(a.plugins)
	}
	if count == 0 {
		return ""
	}
	return strconv.Itoa(count)
}

func (a *app) settingsTab(c *ui.Context, p palette, section string, compact bool) {
	label, _, icon := a.settingsPage(section)
	active := a.settingsSection == section && strings.TrimSpace(a.settingsQuery) == ""
	b := ui.ButtonBase(c).FillWidth().Height(34).Padding(0, 10).Radius(6).Gap(9).Label(label)
	color := p.muted
	if active {
		b.Background(p.selected)
		color = p.accent
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(color)
		if compact {
			return
		}
		ui.Text(c, label).FontSize(12.5).FontWeight(550).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		if count := a.settingsBadge(section); count != "" {
			ui.Text(c, count).FontSize(11).FontFeatures("tnum").TextColor(p.muted)
		}
	})
	if compact {
		b.Tooltip(label)
	}
	if b.Clicked() {
		a.selectSettingsSection(section)
	}
}

func (a *app) settingsGroup(c *ui.Context, p palette, title string, rows func()) {
	if strings.TrimSpace(a.settingsQuery) != "" {
		rows()
		return
	}
	settingsHeading(c, p, title)
	ui.Column(c).FillWidth().Radius(8).Border(1, p.edge).Padding(2, 4).Children(rows)
}

func (a *app) settingsRow(c *ui.Context, p palette, label, hint string, control func()) {
	if !a.settingsMatch(label, hint) {
		return
	}
	a.settingsShown++
	row := ui.Row(c).Key(label).FillWidth().Padding(8, 10).Gap(10).Radius(6).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(p.wash.Alpha(0.55))
	}
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, label).FontSize(13).FontWeight(550).TextColor(p.text).SingleLine().Ellipsis("…")
			if hint != "" {
				ui.Text(c, hint).FontSize(11.5).TextColor(p.muted).FillWidth()
			}
		})
		control()
	})
}

func (a *app) settingsSwitch(c *ui.Context, p palette, label, hint string, on *bool) {
	a.settingsRow(c, p, label, hint, func() { ui.Switch(c, on).Label(label + "开关") })
}

func (a *app) settingsChoice(c *ui.Context, p palette, label, hint string, options []settingsOption, value *int) {
	a.settingsRow(c, p, label, hint, func() {
		selected := 0
		for i, option := range options {
			if *value == option.value {
				selected = i
			}
		}
		parts := ui.SegmentedBase(c, &selected, len(options))
		parts.Track.Shrink(0).Padding(3).Gap(2).Radius(7).Background(p.wash).Label(label).Children(func() {
			for i, option := range options {
				b := parts.Segment(i).Height(24).Padding(0, 9).Radius(5).Center().Label(label + "：" + option.label)
				color := p.muted
				if i == selected {
					b.Background(p.selected)
					color = p.text
				} else if b.Hovered() {
					b.Background(p.edge)
				}
				b.Children(func() { ui.Text(c, option.label).FontSize(11.5).TextColor(color).SingleLine() })
			}
		})
		if parts.Track.Changed() {
			*value = options[selected].value
		}
	})
}

type settingsOption struct {
	label string
	value int
}

func settingsPicker(c *ui.Context, p palette, label, value string, open *bool, query *string) ui.Element {
	b := ui.ButtonBase(c).Width(186).Height(30).Padding(0, 10).Radius(6).Gap(7).Background(p.wash).Border(1, p.edge).Label(label + "：" + value)
	if *open {
		b.Border(1, p.accent)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		if label == "选择主题" {
			ui.Box(c).Size(12, 12).Radius(6).Background(p.card).Border(3, p.accent)
		}
		ui.Text(c, value).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12).TextColor(p.text)
		ui.Icon(c, chevronDownIcon).Size(11, 11).TextColor(p.muted)
	})
	if b.Clicked() {
		*open = !*open
		*query = ""
	}
	return b
}

func (a *app) lookSettings(c *ui.Context, p palette) {
	a.settingsGroup(c, p, "界面", func() {
		a.settingsRow(c, p, "主题", "界面与编辑器的配色", func() {
			settingsPicker(c, p, "选择主题", a.themeName(), &a.themeMenuOpen, &a.themeQuery)
			if a.themeMenuOpen {
				a.themeMenu(c, p)
			}
		})
		a.settingsRow(c, p, "图标主题", "文件树与标签页的文件图标", func() {
			settingsPicker(c, p, "图标主题", a.iconThemeName(), &a.iconThemeMenuOpen, &a.iconThemeQuery)
			if a.iconThemeMenuOpen {
				a.iconThemeMenu(c, p)
			}
		})
		mode := a.terminalTheme
		a.settingsChoice(c, p, "终端配色", "单独设置终端的明暗主题", []settingsOption{
			{"跟随界面", terminalFollow}, {"浅色", terminalLight}, {"深色", terminalDark},
		}, &mode)
		if mode != a.terminalTheme {
			a.setTerminalTheme(mode)
		}
		a.settingsChoice(c, p, "图标栏大小", "左右两侧图标栏的按钮大小", []settingsOption{{"小", 24}, {"标准", 28}, {"大", 32}}, &a.activitySize)
	})
	a.settingsGroup(c, p, "编辑器字体", func() {
		a.settingsRow(c, p, "字体", "编辑器与终端的等宽字体", func() {
			b := settingsPicker(c, p, "字体", a.fontName(), &a.fontMenuOpen, &a.fontQuery)
			ui.Popover(c, b, &a.fontMenuOpen, func() { a.fontMenu(c, p) })
		})
		a.settingsRow(c, p, "字号", "可选范围 9–24", func() {
			ui.Row(c).AlignItems(ui.Center).Background(p.wash).Radius(6).Gap(3).Children(func() {
				if iconButton(c, minusIcon, "缩小字号", false, p) {
					a.zoom(-1)
				}
				size := a.fontSize
				if size == 0 {
					size = DefaultFontSize
				}
				ui.Textf(c, "%d", int(size)).FontSize(13).FontWeight(600).TextColor(p.text).FontFeatures("tnum").Width(34).TextAlign(ui.Center)
				if iconButton(c, plusIcon, "放大字号", false, p) {
					a.zoom(1)
				}
			})
		})
		height := int(a.lineHeightValue())
		a.settingsChoice(c, p, "行高", "代码行之间的距离", []settingsOption{{"紧凑", 120}, {"标准", 150}, {"宽松", 180}}, &height)
		if height != int(a.lineHeightValue()) {
			a.lineHeight = float32(height)
			a.applyFontSize()
		}
	})
	if strings.TrimSpace(a.settingsQuery) == "" {
		settingsHeading(c, p, "预览")
		size := a.fontSize
		if size == 0 {
			size = DefaultFontSize
		}
		ui.Row(c).FillWidth().Padding(12, 15).Gap(16).Radius(8).Background(p.wash).Clip().Children(func() {
			for i, line := range []string{"1\n2\n3", "func greet(name string) string {\n    return \"Hello, \" + name\n}"} {
				color := p.text
				if i == 0 {
					color = p.muted
				}
				ui.Text(c, line).Font(a.fontFamilyName()).FontSize(size).LineHeight(a.editorLineHeight()).TextColor(color).Shrink(0)
			}
		})
	}
}

// lineHeightValue is the height of a line as a percentage, 150 when the
// editor's own.
func (a *app) lineHeightValue() float32 {
	if a.lineHeight == 0 {
		return 150
	}
	return a.lineHeight
}

// editorSettings is how the editor edits: wrapping, indentation, and what
// it shows.
func (a *app) editorSettings(c *ui.Context, p palette) {
	a.settingsGroup(c, p, "输入与缩进", func() {
		a.settingsSwitch(c, p, "自动换行", "长行在窗口宽度处折行", &a.wrap)
		a.settingsChoice(c, p, "Tab 宽度", "一个制表符与一级缩进占几列", []settingsOption{
			{"跟随语言", 0}, {"2", 2}, {"4", 4}, {"8", 8},
		}, &a.tabSize)
		a.settingsChoice(c, p, "缩进", "按 Tab 时插入什么", []settingsOption{
			{"跟随语言", int(editor.IndentAuto)},
			{"空格", int(editor.IndentSpaces)},
			{"制表符", int(editor.IndentTabs)},
		}, &a.indent)
		a.settingsSwitch(c, p, "自动闭合括号", "输入括号或引号时成对插入", &a.autoClose)
	})
	a.settingsGroup(c, p, "显示", func() {
		a.settingsChoice(c, p, "显示空白", "空格与制表符何时显示为点与箭头", []settingsOption{
			{"选中时", int(editor.WhitespaceSelection)},
			{"从不", int(editor.WhitespaceNone)},
			{"总是", int(editor.WhitespaceAll)},
			{"行尾", int(editor.WhitespaceTrailing)},
		}, &a.whitespace)
		a.settingsSwitch(c, p, "缩进参考线", "用竖线标出缩进层级", &a.guides)
		a.settingsChoice(c, p, "页宽参考线", "在某一列画一条竖线，标出建议的行宽", []settingsOption{
			{"关闭", 0}, {"80 列", 80}, {"100 列", 100}, {"120 列", 120},
		}, &a.pageGuide)
		a.settingsSwitch(c, p, "行号", "在左侧显示行号", &a.numbers)
		a.settingsSwitch(c, p, "缩略图", "在编辑器右侧显示整份文件的缩略图，可点击或拖动跳转", &a.minimap)
	})
	a.settingsGroup(c, p, "保存", func() {
		a.savingSettings(c, p)
	})
}

func (a *app) agentNotificationSetting(c *ui.Context, p palette) {
	a.settingsSwitch(c, p, "Agent 完成时通知", "Vael 在后台时，发送系统通知", &a.notifyAgent)
}

// agentsSettings is the ACP agents the editor starts: those it knows, and
// the ways to add one.
func (a *app) agentsSettings(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().FillHeight().MinHeight(0).Gap(10).Children(func() {
		a.agentNotificationSetting(c, p)
		ui.Divider(c)
		if a.agentSettingsTab == "" {
			a.agentSettingsTab = "configured"
		}
		if a.agentRegistryOpen {
			a.agentSettingsTab = "market"
		}
		ui.Row(c).FillWidth().Gap(4).Children(func() {
			for _, tab := range []struct{ id, label string }{{"configured", "已配置"}, {"market", "ACP Agent 市场"}} {
				active := a.agentSettingsTab == tab.id
				b := ui.ButtonBase(c).Grow(1).Height(30).Padding(0, 10).Radius(5).Center().Label(tab.label)
				if active {
					b.Background(p.selected)
				} else if b.Hovered() {
					b.Background(p.edge)
				}
				b.Children(func() { ui.Text(c, tab.label).FontSize(11).FontWeight(600).TextColor(p.text) })
				if b.Clicked() {
					a.agentSettingsTab = tab.id
					a.agentRegistryOpen = tab.id == "market"
					if tab.id == "market" {
						a.agentAddOpen = false
						a.loadRegistry(false)
					}
				}
			}
		})
		ui.Divider(c)
		if a.agentSettingsTab == "market" {
			if !a.registryLoading && len(a.registry) == 0 && a.registryErr == "" {
				a.loadRegistry(false)
			}
			a.agentRegistryView(c, p)
			return
		}
		a.agentSettingsMaster(c, p)
	})
}

// agentSettingsMaster is the two panes of the Agent settings: the agents
// on the left, and what the chosen one is and starts new sessions with on
// the right.
func (a *app) agentSettingsMaster(c *ui.Context, p palette) {
	a.ensureAgentProbes()
	if a.agentByName(a.agentSettingsSelected) == nil {
		a.agentSettingsSelected = a.agents.Default
		if a.agentByName(a.agentSettingsSelected) == nil && len(a.agents.Items) > 0 {
			a.agentSettingsSelected = a.agents.Items[0].Name
		}
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(10).Children(func() {
		ui.Column(c).Width(180).FillHeight().MinHeight(0).Gap(6).Children(func() {
			ui.TextInput(c, &a.agentSettingsQuery).FillWidth().Height(26).Padding(2, 6).
				Placeholder("搜索 Agent").Label("搜索 Agent")
			ui.Scroll(c).FillWidth().Grow(1).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, "已安装").FontSize(10).FontWeight(650).TextColor(p.muted).Padding(4, 4, 0, 4)
					shown := 0
					for _, agent := range a.agents.Items {
						agent := agent
						if !agentMatchesQuery(agent, a.agentSettingsQuery) {
							continue
						}
						shown++
						a.agentSettingsListRow(c, p, agent)
					}
					if shown == 0 {
						ui.Text(c, "没有匹配的 Agent").FontSize(10).TextColor(p.muted).Padding(4, 4)
					}
				})
			})
			if quiet(c, "添加自定义 Agent…", false, p) {
				a.agentAddOpen = true
				a.agentEditName = ""
				a.agentAddName, a.agentAddCommand = "", ""
			}
			if quiet(c, "从 ACP Registry 添加…", false, p) {
				a.agentSettingsTab = "market"
				a.agentRegistryOpen = true
				a.agentAddOpen = false
				a.loadRegistry(false)
			}
		})
		ui.Divider(c)
		ui.Column(c).Grow(1).FillHeight().MinHeight(0).Children(func() {
			if a.agentAddOpen {
				ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() { a.agentAddView(c, p) })
				return
			}
			agent := a.agentByName(a.agentSettingsSelected)
			if agent == nil {
				ui.Text(c, "选择一个 Agent，或添加一个自定义 Agent。").
					FontSize(11).TextColor(p.muted).Padding(8)
				return
			}
			ui.Scroll(c).FillWidth().Grow(1).Children(func() {
				ui.Column(c).FillWidth().Padding(0, 4, 8, 0).Gap(9).Children(func() {
					a.agentSettingsDetail(c, p, *agent)
				})
			})
		})
	})
}

// agentSettingsListRow is one Agent of the settings list.
func (a *app) agentSettingsListRow(c *ui.Context, p palette, agent workspace.Agent) {
	b := ui.ButtonBase(c).FillWidth().Height(34).Padding(0, 7).Gap(7).
		Radius(5).AlignItems(ui.Center).Label(agent.Name)
	if a.agentSettingsSelected == agent.Name {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		a.drawAgentIcon(c, agent, 13, p.accent)
		ui.Text(c, agent.Name).FontSize(11).TextColor(p.text).Grow(1).
			MinWidth(0).SingleLine().Ellipsis("…")
		if agent.Name == a.agents.Default {
			ui.Icon(c, checkIcon).Size(9, 9).TextColor(p.accent)
		}
		if probe := a.agentProbes[agent.Name]; probe != nil && probe.version != "" {
			ui.Text(c, probe.version).FontSize(8.5).TextColor(p.muted).SingleLine()
		}
	})
	if b.Clicked() {
		a.agentSettingsSelected = agent.Name
		a.agentEditName = ""
		a.agentAddOpen = false
	}
}

// agentSettingsDetail shows one Agent: its version, how it starts, and
// the choices its new sessions begin with.
func (a *app) agentSettingsDetail(c *ui.Context, p palette, agent workspace.Agent) {
	probe := a.agentProbes[agent.Name]
	ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
		a.drawAgentIcon(c, agent, 24, p.accent)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, agent.Name).FontSize(15).FontWeight(650).TextColor(p.text).
				SingleLine().Ellipsis("…")
			status := "已配置"
			color := p.muted
			switch {
			case probe != nil && probe.loading:
				status = "正在检查…"
			case probe != nil && probe.err != "":
				status = "启动失败"
				color = p.danger
			case probe != nil && probe.version != "":
				status = "可用"
				color = p.success
			}
			ui.Text(c, "● "+status).FontSize(10).TextColor(color)
		})
		if agent.Name == a.agents.Default {
			ui.Text(c, "默认 Agent").FontSize(9.5).TextColor(p.accent)
		} else if quiet(c, "设为默认", false, p) {
			a.agents.Default = agent.Name
			a.saveAgents()
		}
	})
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "CLI 版本").FontSize(10.5).TextColor(p.muted).Width(70)
		version := "—"
		if probe != nil && probe.version != "" {
			version = probe.version
		} else if probe != nil && probe.loading {
			version = "读取中…"
		}
		ui.Text(c, version).FontSize(11).TextColor(p.text).Grow(1)
		if quiet(c, "检查更新", false, p) {
			a.probeAgent(agent.Name)
		}
	})
	ui.Divider(c)
	ui.Text(c, "启动").FontSize(10).FontWeight(650).TextColor(p.muted)
	ui.Text(c, "命令：").FontSize(9.5).TextColor(p.muted)
	ui.Text(c, agent.Command).FontSize(10).TextColor(p.text).Font("monospace").SingleLine().Ellipsis("…")
	if len(agent.Env) > 0 {
		keys := make([]string, 0, len(agent.Env))
		for key := range agent.Env {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			ui.Text(c, key+"="+agent.Env[key]).FontSize(9).TextColor(p.muted).
				Font("monospace").SingleLine().Ellipsis("…")
		}
	}
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		if quiet(c, "编辑…", false, p) {
			a.agentEditName = agent.Name
			a.agentEditValueName = agent.Name
			a.agentEditCommand = agent.Command
			a.agentAddOpen = false
		}
		if quiet(c, "移除", false, p) {
			if a.agents.Default == agent.Name {
				a.agents.Default = ""
			}
			a.agents.Remove(agent.Name)
			a.closeAgentProbe(agent.Name)
			if a.agentSettingsSelected == agent.Name {
				a.agentSettingsSelected = ""
			}
			a.agentEditName = ""
			a.saveAgents()
		}
	})
	if a.agentEditName == agent.Name {
		a.agentEditView(c, p)
	}
	ui.Divider(c)
	ui.Text(c, "新任务").FontSize(10).FontWeight(650).TextColor(p.muted)
	ui.Text(c, "下面选择的默认值用于这个 Agent 的新会话。").FontSize(9).TextColor(p.muted)
	switch {
	case probe == nil || probe.loading:
		ui.Text(c, "正在读取这个 Agent 的新会话选项…").FontSize(10).TextColor(p.muted)
	case probe.err != "":
		ui.Text(c, probe.err).FontSize(10).TextColor(p.danger)
	case len(probe.config) == 0:
		ui.Text(c, "这个 Agent 没有可设置的会话选项。").FontSize(10).TextColor(p.muted)
	default:
		for _, option := range probe.config {
			a.agentDefaultRow(c, p, agent.Name, option)
		}
	}
}

// agentDefaultRow is one selector of a new session: the default the
// settings keep for this Agent.
func (a *app) agentDefaultRow(c *ui.Context, p palette, name string, option acpConfigOption) {
	if option.ID == "" {
		return
	}
	agent := a.agentByName(name)
	if agent == nil {
		return
	}
	label := option.Name
	if label == "" {
		label = option.ID
	}
	key := name + "\x1f" + option.ID
	open := a.agentDefaultOpen && a.agentDefaultKey == key
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, label).FontSize(11).TextColor(p.text)
			if option.Description != "" {
				ui.Text(c, option.Description).FontSize(9).TextColor(p.muted).
					SingleLine().Ellipsis("…")
			}
		})
		pick := agentDefaultName(agent, option)
		b := ui.ButtonBase(c).Width(190).Height(26).Padding(0, 8).Gap(6).
			Radius(5).AlignItems(ui.Center).Label("默认 " + label + "：" + pick)
		if open {
			b.Background(p.selected)
		} else if b.Hovered() {
			b.Background(p.edge)
		}
		b.Children(func() {
			ui.Text(c, pick).FontSize(10.5).TextColor(p.text).Grow(1).MinWidth(0).
				SingleLine().Ellipsis("…")
			ui.Icon(c, chevronDownIcon).Size(9, 9).TextColor(p.muted)
		})
		if b.Clicked() {
			if open {
				a.agentDefaultOpen = false
			} else {
				a.agentDefaultOpen, a.agentDefaultKey = true, key
				a.agentDefaultQuery = ""
			}
		}
		if open {
			ui.Popover(c, b, &a.agentDefaultOpen, func() {
				a.agentDefaultMenu(c, p, agent, option)
			})
		}
	})
}

// agentDefaultMenu lists the values a new session may start with, with
// "默认" meaning the Agent's own value.
func (a *app) agentDefaultMenu(c *ui.Context, p palette, agent *workspace.Agent, option acpConfigOption) {
	ui.Column(c).Width(230).Padding(6).Gap(2).Children(func() {
		ui.Text(c, option.Name).FontSize(10.5).FontWeight(650).TextColor(p.muted).Padding(4, 4)
		choices := []acpConfigChoice{}
		if option.IsBoolean() {
			choices = append(choices, acpConfigChoice{Name: "开", Value: "true"}, acpConfigChoice{Name: "关", Value: "false"})
		} else {
			choices = append(choices, option.Options...)
		}
		if len(choices) > 10 {
			ui.TextInput(c, &a.agentDefaultQuery).FillWidth().Height(26).Padding(2, 6).
				Placeholder("过滤选项…").Label("过滤默认值")
			choices = filterConfigChoices(choices, a.agentDefaultQuery)
		}
		rows := append([]acpConfigChoice{{Name: "默认"}}, choices...)
		ui.Scroll(c).FillWidth().MaxHeight(240).Children(func() {
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for _, choice := range rows {
					choice := choice
					chosen := agentDefaultChoiceChosen(*agent, option, choice)
					row := ui.ButtonBase(c).FillWidth().Height(30).Padding(0, 8).Gap(6).
						Radius(5).AlignItems(ui.Center).Label("默认值 " + choice.Name)
					if row.Hovered() {
						row.Background(p.edge)
					}
					row.Children(func() {
						ui.Text(c, choice.Name).FontSize(11).TextColor(p.text).Grow(1).
							MinWidth(0).SingleLine().Ellipsis("…")
						if chosen {
							ui.Icon(c, checkIcon).Size(11, 11).TextColor(p.accent)
						}
					})
					if row.Clicked() {
						if agent.Defaults == nil {
							agent.Defaults = map[string]any{}
						}
						if choice.Name == "默认" {
							delete(agent.Defaults, option.ID)
						} else if option.IsBoolean() {
							agent.Defaults[option.ID] = choice.Value == "true"
						} else {
							agent.Defaults[option.ID] = choice.Value
						}
						a.saveAgents()
						a.agentDefaultOpen = false
					}
				}
			})
		})
	})
}

func agentDefaultName(agent *workspace.Agent, option acpConfigOption) string {
	value := agent.Defaults[option.ID]
	if value == nil {
		return "默认"
	}
	if option.IsBoolean() {
		if on, ok := agentDefaultBool(value); ok {
			if on {
				return "开"
			}
			return "关"
		}
		return "默认"
	}
	for _, choice := range option.Options {
		if choice.Value == value {
			return choice.Name
		}
	}
	return "默认"
}

func agentDefaultChoiceChosen(agent workspace.Agent, option acpConfigOption, choice acpConfigChoice) bool {
	value := agent.Defaults[option.ID]
	if choice.Name == "默认" {
		return value == nil
	}
	if option.IsBoolean() {
		on, ok := agentDefaultBool(value)
		return ok && (on && choice.Value == "true" || !on && choice.Value == "false")
	}
	return choice.Value == value
}

func agentMatchesQuery(agent workspace.Agent, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(agent.Name), query) ||
		strings.Contains(strings.ToLower(agent.Command), query)
}

// agentEditView edits the name and launch command of an installed agent.
// Registry environment variables and its icon stay attached to the entry.
func (a *app) agentEditView(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().Padding(8).Gap(7).Background(p.wash).Radius(6).Children(func() {
		ui.Text(c, "更改启动命令后，下次启动 Agent 时生效。").FontSize(9.5).TextColor(p.muted)
		if agent := a.agentByName(a.agentEditName); agent != nil {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				a.drawAgentIcon(c, *agent, 24, p.accent)
				ui.Text(c, "Agent 图标").FontSize(10.5).TextColor(p.muted).Grow(1)
				if quiet(c, "选择图片", false, p) {
					a.chooseAgentImage(a.agentEditName)
				}
				if agent.Icon == "" || strings.HasPrefix(agent.Icon, agentIdenticonPrefix) {
					if quiet(c, "重新生成", false, p) {
						a.regenerateAgentIcon(a.agentEditName)
					}
				}
			})
		}
		name := ui.TextInput(c, &a.agentEditValueName).FillWidth().Height(28).Padding(2, 6).
			Placeholder("Agent 名称").Label("Agent 名称")
		command := ui.TextInput(c, &a.agentEditCommand).FillWidth().Height(28).Padding(2, 6).
			Placeholder("启动命令").Label("启动命令")
		submitted := name.Submitted() || command.Submitted()
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1)
			if quiet(c, "取消", false, p) {
				a.agentEditName, a.agentEditValueName, a.agentEditCommand = "", "", ""
			}
			if ui.PrimaryButton(c, "保存修改").Clicked() || submitted {
				a.saveAgentEdit()
			}
		})
	})
}

func (a *app) saveAgentEdit() {
	oldName := a.agentEditName
	name, command := strings.TrimSpace(a.agentEditValueName), strings.TrimSpace(a.agentEditCommand)
	if name == "" || command == "" {
		a.message = "请填写 Agent 名称与启动命令。"
		return
	}
	if name != oldName && a.agents.Has(name) {
		a.message = "已有同名 Agent。"
		return
	}
	for _, agent := range a.agents.Items {
		if agent.Name != oldName {
			continue
		}
		agent.Name, agent.Command = name, command
		if err := a.agents.Add(agent); err != nil {
			a.report(err)
			return
		}
		break
	}
	if a.agents.Default == oldName {
		a.agents.Default = name
	}
	if a.agentSettingsSelected == oldName {
		a.agentSettingsSelected = name
	}
	a.agentEditName, a.agentEditValueName, a.agentEditCommand = "", "", ""
	a.saveAgents()
	a.closeAgentProbe(oldName)
	a.probeAgent(name)
}

func (a *app) agentByName(name string) *workspace.Agent {
	for i := range a.agents.Items {
		if a.agents.Items[i].Name == name {
			return &a.agents.Items[i]
		}
	}
	return nil
}

func (a *app) regenerateAgentIcon(name string) {
	agent := a.agentByName(name)
	if agent == nil {
		return
	}
	agent.Icon = newAgentIdenticon()
	a.saveAgents()
}

// agentRegistryView offers the agents of the ACP registry: the index is
// fetched from its site, and each agent is added as its npx or uvx package
// or as the binary for this platform.
func (a *app) agentRegistryView(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(6).Gap(4).Background(p.wash).Radius(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, "ACP Registry").FontSize(11.5).FontWeight(650).TextColor(p.text).Grow(1)
			switch {
			case a.registryLoading:
				ui.Text(c, "读取中…").FontSize(10).TextColor(p.muted)
			case len(a.registry) > 0:
				ui.Textf(c, "%d 个 Agent", len(a.registry)).FontSize(10).TextColor(p.muted)
			}
			if quiet(c, "刷新", false, p) {
				a.loadRegistry(true)
			}
		})
		if a.registryErr != "" {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, a.registryErr).FontSize(10).TextColor(p.danger).Grow(1).SingleLine().Ellipsis("…")
				if quiet(c, "重试", false, p) {
					a.loadRegistry(true)
				}
			})
		}
		if len(a.registry) > 0 {
			ui.TextInput(c, &a.registryQuery).FillWidth().Height(26).Padding(2, 6).
				Placeholder("搜索名字或描述…").Label("搜索 ACP Registry")
			matches := a.registryMatches()
			ui.List(c, nil, len(matches), func(i int) {
				a.registryRow(c, p, matches[i])
			}).FillWidth().Grow(1).MinHeight(0)
			if len(matches) == 0 {
				ui.Text(c, "没有匹配的 Agent。").FontSize(10.5).TextColor(p.muted)
			}
			ui.Text(c, "npx／uvx 直接以包启动，二进制会下载到配置目录；点一个即加入。").
				FontSize(9.5).TextColor(p.muted).Padding(4, 2)
		}
	})
}

// registryRow is an agent of the registry: its name, its description and
// how it would be added here.
func (a *app) registryRow(c *ui.Context, p palette, agent acpRegistryAgent) {
	installed := a.agents.Has(agent.Name)
	kind := acpRegistryKind(agent, runtime.GOOS, runtime.GOARCH, a.hasRegistryTool)
	status := a.registryStatus[agent.ID]
	b := ui.ButtonBase(c).Key(agent.ID).FillWidth().Height(40).Padding(0, 8).Gap(8).Radius(5).
		AlignItems(ui.Center).Label(agent.Name)
	if b.Hovered() && !installed {
		b.Background(p.edge)
	}
	b.Children(func() {
		if svg := a.agentSVG(workspace.Agent{Icon: agent.Icon}); svg != nil {
			ui.Image(c, svg).Size(14, 14).TextColor(p.muted)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, agent.Name).FontSize(12).TextColor(p.text).SingleLine().Ellipsis("…")
				ui.Text(c, "v"+agent.Version).FontSize(9).TextColor(p.muted)
			})
			ui.Text(c, registryDescription(agent)).FontSize(9.5).TextColor(p.muted).
				SingleLine().Ellipsis("…")
		})
		switch {
		case installed:
			ui.Icon(c, checkIcon).Size(11, 11).TextColor(p.accent)
		case status != "":
			ui.Text(c, status).FontSize(9.5).TextColor(p.muted).SingleLine().Ellipsis("…")
		default:
			ui.Text(c, registryKindLabel(kind)).FontSize(9.5).TextColor(p.muted)
			ui.Icon(c, plusIcon).Size(10, 10).TextColor(p.muted)
		}
	})
	if b.Clicked() && !installed && status != "下载中…" {
		a.addRegistryAgent(agent, kind)
	}
	b.Tooltip(registryTooltip(agent, kind))
}

// registryDescription is what a row says of an agent: what it does, or
// where it comes from when it says nothing.
func registryDescription(agent acpRegistryAgent) string {
	if agent.Description != "" {
		return agent.Description
	}
	if agent.Repository != "" {
		return agent.Repository
	}
	return agent.ID
}

// registryKindLabel names how an agent is added.
func registryKindLabel(kind string) string {
	switch kind {
	case "npx", "uvx":
		return kind
	case "binary":
		return "二进制"
	}
	return "此平台无分发"
}

// registryTooltip is the longer word of a row: the package or binary, and
// what it runs.
func registryTooltip(agent acpRegistryAgent, kind string) string {
	switch kind {
	case "npx":
		return acpPackageCommand("npx", agent.Distribution.Npx)
	case "uvx":
		return acpPackageCommand("uvx", agent.Distribution.Uvx)
	case "binary":
		target, platform, ok := acpBinaryFor(agent, runtime.GOOS, runtime.GOARCH)
		if ok {
			return platform + " · " + target.Archive
		}
	}
	return registryDescription(agent)
}

// registryMatches are the agents of the index that hold what is searched.
func (a *app) registryMatches() []acpRegistryAgent {
	query := strings.ToLower(strings.TrimSpace(a.registryQuery))
	if query == "" {
		return a.registry
	}
	var matches []acpRegistryAgent
	for _, agent := range a.registry {
		if strings.Contains(strings.ToLower(agent.Name), query) ||
			strings.Contains(strings.ToLower(agent.ID), query) ||
			strings.Contains(strings.ToLower(agent.Description), query) {
			matches = append(matches, agent)
		}
	}
	return matches
}

// agentAddView is the form that adds an agent of the user's own.
func (a *app) agentAddView(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().Padding(8).Gap(8).Background(p.wash).Radius(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if a.agentAddIcon != "" {
				if img := a.agentImage(workspace.Agent{Icon: a.agentAddIcon}); img != nil {
					ui.Image(c, img).Size(24, 24).Fit(ui.Cover).Radius(4)
				} else {
					ui.Icon(c, agentIcon).Size(24, 24)
				}
			} else {
				ui.Icon(c, agentIcon).Size(24, 24)
			}
			ui.Text(c, "Agent 图标").FontSize(10.5).TextColor(p.muted).Grow(1)
			if quiet(c, "选择图片", false, p) {
				a.chooseAgentImage("")
			}
		})
		name := ui.TextInput(c, &a.agentAddName).FillWidth().Height(28).Padding(2, 6).
			Placeholder("名称，如 Claude Code").Label("Agent 名称")
		command := ui.TextInput(c, &a.agentAddCommand).FillWidth().Height(28).Padding(2, 6).
			Placeholder("启动命令，如 npx -y @zed-industries/claude-code-acp").
			Label("启动命令")
		submitted := name.Submitted() || command.Submitted()
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "命令在项目目录中执行，标准输入输出讲 ACP。").
				FontSize(9.5).TextColor(p.muted).Grow(1)
			if ui.PrimaryButton(c, "添加").Clicked() || submitted {
				a.addAgentFromForm()
			}
		})
	})
}

// addAgentFromForm puts what the form holds among the agents.
func (a *app) addAgentFromForm() {
	name := strings.TrimSpace(a.agentAddName)
	command := strings.TrimSpace(a.agentAddCommand)
	if name == "" || command == "" {
		a.message = "请填写 Agent 名称与启动命令。"
		return
	}
	if a.agents.Has(name) {
		a.message = "已有同名 Agent。"
		return
	}
	icon := a.agentAddIcon
	if icon == "" {
		icon = newAgentIdenticon()
	}
	if err := a.agents.Add(workspace.Agent{Name: name, Command: command, Icon: icon}); err != nil {
		a.report(err)
		return
	}
	if a.agents.Default == "" {
		a.agents.Default = name
	}
	a.agentChosen = name
	a.agentAddOpen = false
	a.agentAddName, a.agentAddCommand, a.agentAddIcon = "", "", ""
	a.agentSettingsSelected = name
	a.saveAgents()
	a.probeAgent(name)
}
