package main

import (
	"strconv"

	"github.com/egoist/mygo/ui"
)

// panelPosition is where a panel stands in the window.
type panelPosition int

const (
	panelLeft panelPosition = iota
	panelRight
	panelBottom
)

// panel is a tool window of the editor: its icon and name, where it
// stands, the title of the bar above it, and what it draws. The bars of
// the window, and the shell that holds the panel, read these, so that a
// panel is one value and not a case of switches scattered about.
type panel struct {
	// ID is what the state and a saved session name the panel by.
	ID string
	// Name is what the panel is called in the window.
	Name string
	// Tip is what the button of the panel's bar says on hover, and to
	// assistive technology.
	Tip string
	// Title is what the bar above the panel says, when it draws one of
	// its own.
	Title string
	Icon  *ui.SVG
	// Position is where the panel stands: left, right or bottom.
	Position panelPosition
	// Hidden marks a panel no bar shows, which the command palette opens.
	Hidden bool
	// Header draws the bar above the panel when it needs one of its own,
	// as the sessions of the terminal or the branch of the commit panel
	// do. A panel without one gets Title.
	Header func(a *app, c *ui.Context, p palette)
	// View draws the panel itself.
	View func(a *app, c *ui.Context, p palette)
	// Badge says what the button of the panel shows on its icon, as
	// the count of changes does, or "" for nothing.
	Badge func(a *app) string
}

// panels are the tool windows of the editor, in the order the bars show
// them.
var panels = []panel{
	{
		ID: "files", Name: "文件", Tip: "文件", Icon: filesIcon, Position: panelLeft,
		Header: (*app).filesHeader, View: (*app).filesView,
	},
	{
		ID: "commit", Name: "Commit", Tip: "Commit", Icon: gitIcon, Position: panelLeft,
		Header: (*app).gitHeader, View: (*app).gitView,
		Badge: func(a *app) string {
			if a.repo == nil || len(a.repo.Changes) == 0 {
				return ""
			}
			return strconv.Itoa(len(a.repo.Changes))
		},
	},
	{
		ID: "github", Name: "GitHub", Tip: "GitHub PR 与 Issue", Icon: githubIcon, Position: panelLeft,
		Header: (*app).githubHeader, View: (*app).githubView,
		Badge: func(a *app) string { return a.githubBadge() },
	},
	{
		ID: "outline", Name: "大纲", Tip: "显示/隐藏大纲", Title: "大纲", Icon: outlineIcon,
		Position: panelRight, View: (*app).outlineView,
	},
	{
		ID: "agent", Name: "Agent", Tip: "显示/隐藏 Agent", Title: "Agent", Icon: agentIcon,
		Position: panelRight, View: (*app).agentView,
	},
	{
		// A panel of a plugin, drawn by the editor from the tree the
		// plugin asks for: hidden, and opened by the palette, as a
		// prototype of what a plugin contributes.
		ID: "plugin-demo", Name: "插件面板", Title: "插件面板（原型）",
		Position: panelRight, Hidden: true, View: (*app).pluginDemoPanel,
	},
	{
		// A panel of a plugin that really runs: the tree it asked for in
		// its last answer.
		ID: "plugin", Name: "插件", Title: "插件",
		Position: panelRight, Hidden: true, View: (*app).pluginPanel,
	},
	{
		ID: "terminal", Name: "终端", Tip: "面板：终端", Icon: terminalIcon, Position: panelBottom,
		Header: (*app).terminalHeader, View: (*app).terminalView,
	},
	{
		ID: "git", Name: "Git 日志", Tip: "面板：Git", Title: "Git", Icon: logIcon, Position: panelBottom,
		Header: (*app).gitPanelHeader, View: (*app).logView,
	},
	{
		ID: "ports", Name: "端口", Tip: "面板：端口转发", Title: "端口转发", Icon: portsIcon,
		Position: panelBottom, View: (*app).portForwardView,
		Badge: func(a *app) string {
			if len(a.forwards) == 0 {
				return ""
			}
			return strconv.Itoa(len(a.forwards))
		},
	},
	{
		ID: "problems", Name: "问题", Tip: "面板：问题", Title: "问题", Icon: alertIcon,
		Position: panelBottom, Header: (*app).problemHeader, View: (*app).problemView,
		Badge: func(a *app) string { return a.problemBadge() },
	},
	{
		ID: "todo", Name: "TODO", Tip: "面板：TODO", Title: "TODO", Icon: todoIcon,
		Position: panelBottom, Header: (*app).todoHeader, View: (*app).todoView,
		Badge: func(a *app) string {
			if len(a.todoResults.Matches) == 0 {
				return ""
			}
			return strconv.Itoa(len(a.todoResults.Matches))
		},
	},
	{
		ID: "http-client", Name: "HTTP", Tip: "面板：HTTP Client", Title: "HTTP Client", Icon: globeIcon,
		Position: panelBottom, Header: (*app).httpHeader, View: (*app).httpClientView,
	},
	{
		ID: "debug", Name: "调试", Tip: "面板：调试", Title: "调试", Icon: debugIcon,
		Position: panelBottom, View: (*app).debugView,
	},
	// The panels no bar shows: the command palette opens them.
	{
		ID: "search", Name: "项目搜索", Hidden: true, Position: panelLeft,
		View: (*app).searchView,
	},
	{
		ID: "symbols", Name: "项目符号", Hidden: true, Position: panelLeft,
		View: (*app).symbolSearchView,
	},
	{
		ID: "tasks", Name: "任务", Hidden: true, Position: panelLeft,
		View: (*app).taskView,
	},
}

// panelAt is the panel of an ID at a position, or nil.
func panelAt(id string, position panelPosition) *panel {
	for i := range panels {
		if panels[i].ID == id && panels[i].Position == position {
			return &panels[i]
		}
	}
	return nil
}

// Explicit navigation reveals tools hidden by focus mode. Session restore
// and background updates leave focus alone.
func (a *app) showLeftPanel(id string) {
	a.zen, a.sidebar, a.section = false, true, id
	a.panelFocus = id
}

func (a *app) showRightPanel(id string) {
	a.zen, a.rightPanel, a.rightSection = false, true, id
	a.panelFocus = id
	if id == "agent" {
		a.agentPanelActive = false
	}
}

func (a *app) showBottomPanel(id string) {
	a.zen, a.showBottom, a.bottomTab = false, true, id
	a.panelFocus = id
}

// A command targets the field for one build only. Select an existing query
// for reuse, but leave drafts and prepared commands intact.
func (a *app) panelInput(c *ui.Context, id string, input ui.Element) {
	// A later click or command gives the field priority over a slow file read.
	if a.panelFocus == id || input.Clicked() || input.Changed() {
		a.openVersion++
	}
	if a.panelFocus == id {
		input.Bind(&a.panelInputHandle)
		if id == "commit" || id == "tasks" {
			a.panelInputHandle.Focus(c)
		} else {
			a.panelInputHandle.SelectAll(c)
		}
	}
	if input.Shortcut(0, ui.KeyEscape) {
		a.panelFocus = "editor"
	}
}

func (a *app) togglePanel(visible *bool) {
	*visible, a.zen = a.zen || !*visible, false
}

func (a *app) toggleTerminal() {
	if a.bottomTab == "terminal" {
		a.togglePanel(&a.showBottom)
	} else {
		a.showTerminal()
	}
}

// panelsAt are the panels a bar shows, in order.
func panelsAt(position panelPosition) []panel {
	var shown []panel
	for _, item := range panels {
		if item.Position == position && !item.Hidden {
			shown = append(shown, item)
		}
	}
	return shown
}

// defaultPanel is the panel of a position that opens when none is chosen.
func defaultPanel(position panelPosition) *panel {
	for i := range panels {
		if panels[i].Position == position && !panels[i].Hidden {
			return &panels[i]
		}
	}
	return nil
}
