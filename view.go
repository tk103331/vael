package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

type palette struct {
	wash, card, text, muted, edge, accent, selected ui.Color
	warn, warnSoft, success, danger                 ui.Color
}

func solidIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="currentColor" stroke="none">` + body + `</svg>`))
}

func lineIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var filesIcon = lineIcon(`<path d="M8 15V4a2 2 0 0 1 2-2h6l5 5v8a2 2 0 0 1-2 2h-9a2 2 0 0 1-2-2zM16 2v5h5M4 7a1 1 0 0 0-1 1v12a2 2 0 0 0 2 2h9a1 1 0 0 0 1-1"/>`)
var gitIcon = lineIcon(`<circle cx="6" cy="5" r="3"/><circle cx="6" cy="19" r="3"/><circle cx="18" cy="5" r="3"/><path d="M6 8v8M18 8c0 6-12 1-12 8"/>`)
var searchIcon = lineIcon(`<circle cx="10" cy="10" r="7"/><path d="m15 15 6 6"/>`)
var terminalIcon = lineIcon(`<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m6 9 4 3-4 3m7 0h5"/>`)
var logIcon = lineIcon(`<path d="M3 12a9 9 0 1 0 3-6.7"/><polyline points="3 4 3 9 8 9"/><polyline points="12 8 12 12 15 14"/>`)
var outlineIcon = lineIcon(`<rect x="3" y="3" width="6" height="5" rx="1"/><path d="M6 8v10a1 1 0 0 0 1 1h5M6 12h6M14 5.5h7M15 12h6M15 19h6"/>`)
var plusIcon = lineIcon(`<line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>`)
var folderIcon = lineIcon(`<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>`)
var globeIcon = lineIcon(`<circle cx="12" cy="12" r="10"/><line x1="2" y1="12" x2="22" y2="12"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/>`)
var monitorIcon = lineIcon(`<rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/>`)
var bottomPanelIcon = lineIcon(`<rect x="2" y="3" width="20" height="18" rx="3"/><rect x="5" y="14" width="14" height="4" rx="1" fill="currentColor" stroke="none"/>`)
var rightPanelIcon = lineIcon(`<rect x="2" y="3" width="20" height="18" rx="3"/><rect x="15" y="6" width="4" height="12" rx="1" fill="currentColor" stroke="none"/>`)
var sidebarIcon = lineIcon(`<rect x="2" y="3" width="20" height="18" rx="3"/><rect x="5" y="6" width="4" height="12" rx="1" fill="currentColor" stroke="none"/>`)
var moonIcon = lineIcon(`<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>`)
var sunIcon = lineIcon(`<circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/>`)
var filePlusIcon = lineIcon(`<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="12" y1="18" x2="12" y2="12"/><line x1="9" y1="15" x2="15" y2="15"/>`)
var folderPlusIcon = lineIcon(`<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/><line x1="12" y1="11" x2="12" y2="17"/><line x1="9" y1="14" x2="15" y2="14"/>`)
var refreshIcon = lineIcon(`<polyline points="23 4 23 10 17 10"/><polyline points="1 20 1 14 7 14"/><path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"/>`)
var trashIcon = lineIcon(`<polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>`)
var xIcon = lineIcon(`<line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>`)
var chevronDownIcon = lineIcon(`<polyline points="6 9 12 15 18 9"/>`)
var chevronRightIcon = lineIcon(`<polyline points="9 6 15 12 9 18"/>`)
var chevronLeftIcon = lineIcon(`<polyline points="15 6 9 12 15 18"/>`)
var checkIcon = lineIcon(`<polyline points="20 6 9 17 4 12"/>`)
var tagIcon = lineIcon(`<path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z"/><line x1="7" y1="7" x2="7.01" y2="7"/>`)
var arrowUpIcon = lineIcon(`<line x1="12" y1="19" x2="12" y2="5"/><polyline points="5 12 12 5 19 12"/>`)
var arrowDownIcon = lineIcon(`<line x1="12" y1="5" x2="12" y2="19"/><polyline points="19 12 12 19 5 12"/>`)
var starIcon = solidIcon(`<polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/>`)
var pinIcon = lineIcon(`<path d="M9 3h6l-1 5 4 4H6l4-4z"/><line x1="12" y1="12" x2="12" y2="21"/>`)
var puzzleIcon = lineIcon(`<path d="M9 3h6v3h3v6h-3v3H9v-3H6V6h3z"/>`)
var portsIcon = lineIcon(`<path d="M8 3v5m8-5v5M5 8h14v3a7 7 0 0 1-14 0zM12 18v4M3 8h18"/>`)
var todoIcon = lineIcon(`<path d="m2.5 6 2 2 3.5-4M11.5 6H22m-19.5 6 2 2 3.5-4M11.5 12H22M3 19h4m4.5 0H22"/>`)
var debugIcon = lineIcon(`<path d="M8 8V7a4 4 0 0 1 8 0v1M9 4 7 2m8 2 2-2M6 10 3 7m15 3 3-3M6 14H2m16 0h4M6 18l-3 3m15-3 3 3M12 13v8"/><rect x="6" y="8" width="12" height="13" rx="5"/>`)
var pauseIcon = lineIcon(`<rect x="7" y="5" width="3" height="14" rx="1"/><rect x="14" y="5" width="3" height="14" rx="1"/>`)
var stepOverIcon = lineIcon(`<path d="M5 5a9 9 0 0 1 13 7"/><polyline points="13 12 18 12 18 7"/><line x1="12" y1="20" x2="12" y2="13"/>`)
var stepInIcon = lineIcon(`<line x1="12" y1="4" x2="12" y2="14"/><polyline points="8 10 12 14 16 10"/><line x1="5" y1="19" x2="19" y2="19"/>`)
var stepOutIcon = lineIcon(`<line x1="12" y1="14" x2="12" y2="4"/><polyline points="8 8 12 4 16 8"/><line x1="5" y1="19" x2="19" y2="19"/>`)
var infoIcon = lineIcon(`<circle cx="12" cy="12" r="9"/><line x1="12" y1="11" x2="12" y2="17"/><line x1="12" y1="7.5" x2="12.01" y2="7.5"/>`)
var pencilIcon = lineIcon(`<path d="M17 3a2.828 2.828 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5L17 3z"/>`)
var playIcon = lineIcon(`<polygon points="6 4 20 12 6 20 6 4"/>`)
var stopIcon = lineIcon(`<rect x="6" y="6" width="12" height="12" rx="2"/>`)
var xCircleIcon = lineIcon(`<circle cx="12" cy="12" r="10"/><line x1="15" y1="9" x2="9" y2="15"/><line x1="9" y1="9" x2="15" y2="15"/>`)
var cloudDownloadIcon = lineIcon(`<polyline points="8 17 12 21 16 17"/><line x1="12" y1="12" x2="12" y2="21"/><path d="M20.88 18.09A5 5 0 0 0 18 9h-1.26A8 8 0 1 0 3 16.29"/>`)
var downloadIcon = lineIcon(`<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="3" x2="12" y2="15"/>`)
var uploadIcon = lineIcon(`<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/>`)
var fileIcon = lineIcon(`<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/>`)
var diffIcon = lineIcon(`<polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/>`)
var minimizeIcon = lineIcon(`<line x1="5" y1="12" x2="19" y2="12"/>`)
var maximizeIcon = lineIcon(`<rect x="5" y="5" width="14" height="14" rx="1"/>`)
var minusIcon = lineIcon(`<line x1="5" y1="12" x2="19" y2="12"/>`)
var gearIcon = lineIcon(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"/>`)
var repeatIcon = lineIcon(`<polyline points="17 1 21 5 17 9"/><path d="M3 11V9a4 4 0 0 1 4-4h14"/><polyline points="7 23 3 19 7 15"/><path d="M21 13v2a4 4 0 0 1-4 4H3"/>`)
var taskIcon = lineIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3m6 0h4"/>`)
var copyIcon = lineIcon(`<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`)
var branchIcon = lineIcon(`<line x1="6" y1="3" x2="6" y2="15"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/>`)
var eyeIcon = lineIcon(`<path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/>`)
var graphIcon = lineIcon(`<circle cx="6" cy="6" r="2.5"/><circle cx="6" cy="18" r="2.5"/><circle cx="18" cy="12" r="2.5"/><path d="M6 8.5v7M8.5 6H14a2 2 0 0 1 2 2v1.5"/>`)
var commitIcon = lineIcon(`<circle cx="12" cy="12" r="3.4"/><line x1="2" y1="12" x2="8.6" y2="12"/><line x1="15.4" y1="12" x2="22" y2="12"/>`)
var codeIcon = lineIcon(`<polyline points="8 6 3 12 8 18"/><polyline points="16 6 21 12 16 18"/>`)
var dataIcon = lineIcon(`<ellipse cx="12" cy="6" rx="7" ry="3"/><path d="M5 6v6c0 1.7 3.1 3 7 3s7-1.3 7-3V6"/><path d="M5 12v6c0 1.7 3.1 3 7 3s7-1.3 7-3v-6"/>`)
var docIcon = lineIcon(`<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="8" y1="13" x2="16" y2="13"/><line x1="8" y1="17" x2="13" y2="17"/>`)
var styleIcon = lineIcon(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="3"/>`)
var markupIcon = lineIcon(`<polyline points="9 6 4 12 9 18"/><polyline points="15 6 20 12 15 18"/><line x1="13" y1="4" x2="11" y2="20"/>`)
var imageIcon = lineIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="m21 16-5-5-8 8"/>`)
var lspIcon = lineIcon(`<polyline points="3 12 7 12 10 5 14 19 17 12 21 12"/>`)
var alertIcon = lineIcon(`<path d="M12 3 2 21h20L12 3z"/><line x1="12" y1="9" x2="12" y2="14"/><line x1="12" y1="17.5" x2="12.01" y2="17.5"/>`)
var agentIcon = lineIcon(`<path d="M10 3c1 6 2 7 8 8-6 1-7 2-8 8-1-6-2-7-8-8 6-1 7-2 8-8ZM19 2v5m-2.5-2.5h5M19 16v6m-3-3h6"/>`)
var historyIcon = lineIcon(`<path d="M3 12a9 9 0 1 0 3-6.7"/><polyline points="3 4 3 9 8 9"/><polyline points="12 7 12 12 16 14"/>`)
var symbolsIcon = lineIcon(`<circle cx="12" cy="12" r="3"/><path d="M12 2v3m0 14v3M2 12h3m14 0h3M5 5l2 2m10 10 2 2M19 5l-2 2M7 17l-2 2"/>`)
var compactTreeIcon = lineIcon(`<path d="M4 6h4m3 0h4m3 0h2M4 12h4m3 0h4m3 0h2M4 18h4m3 0h4m3 0h2"/><path d="M8 4v4m0 2v4m0 2v4"/>`)
var collapseAllIcon = lineIcon(`<path d="M4 6h16M4 18h16"/><polyline points="8 11 12 8 16 11"/><polyline points="8 13 12 16 16 13"/>`)

const (
	titleBarHeight     = 40
	statusBarHeight    = 28
	defaultSideWidth   = 248
	defaultRightShare  = 72
	defaultEditorShare = 62
)

func (a *app) activityBarWidth() float32 { return float32(a.activitySize + 6) }

func (a *app) activityBar(c *ui.Context, p palette) ui.Element {
	return ui.Column(c).Width(a.activityBarWidth()).Shrink(0).FillHeight().Padding(6, 2).Gap(4).AlignItems(ui.Center).Background(p.wash).BorderColor(p.edge)
}

func (a *app) activityView(c *ui.Context, p palette) {
	// As wide as the strip of the tool window at the bottom.
	a.activityBar(c, p).BorderWidth(0, 1, 0, 0).Children(func() {
		for _, item := range panelsAt(panelLeft) {
			active := a.sidebar && a.section == item.ID
			if a.panelButton(c, p, item, active).Clicked() {
				if active {
					a.sidebar = false
					continue
				}
				a.sidebar = true
				a.section = item.ID
				if item.ID == "commit" {
					a.refreshGit()
				}
			}
		}
		// The language servers, at the bottom of the bar: a click opens
		// what each of them does, as an IDE's status widget does.
		ui.Spacer(c)
		running, problems := a.lspTotals()
		count := ""
		if problems > 0 {
			count = itoa(problems)
		}
		lsp := a.activityButton(c, p, lspIcon, "语言服务器", count, a.lspMenuOpen).Tooltip(a.lspTooltip(running, problems))
		if lsp.Clicked() {
			a.lspMenuOpen = !a.lspMenuOpen
		}
		ui.Popover(c, lsp, &a.lspMenuOpen, func() { a.lspMenu(c, p) })
		themeTip, themeIcon := "切换到深色", moonIcon
		if a.dark {
			themeTip, themeIcon = "切换到浅色", sunIcon
		}
		if a.activityButton(c, p, themeIcon, themeTip, "", false).Tooltip(themeTip).Clicked() {
			a.toggleDark()
		}
		if a.activityButton(c, p, gearIcon, "设置", "", a.settingsOpen).Tooltip("设置").Clicked() {
			a.settingsOpen = !a.settingsOpen
		}
	})
}

// Reserve space for the badge inside the same click target at every bar size.
func (a *app) activityButton(c *ui.Context, p palette, icon *ui.SVG, label, count string, active bool) ui.Element {
	size := float32(a.activitySize)
	glyph := size/2 + 4
	b := ui.ButtonBase(c).Size(size, size).Radius(6).Center().Label(label).Checked(active)
	color := p.muted
	if active {
		b.Background(p.selected)
		color = p.accent
	} else if b.Hovered() {
		b.Background(p.edge)
		color = p.text
	}
	if icon == lspIcon && count != "" {
		color = p.warn
	}
	b.Children(func() {
		mark := ui.Icon(c, icon).Size(glyph, glyph).TextColor(color)
		if count == "" {
			return
		}
		// One digit fits in the corner. Wider counts need the space below the icon.
		if len(count) == 1 {
			mark.Margin(0, 4, 4, 0)
		} else {
			glyph = min(glyph, size-11)
			mark.Size(glyph, glyph).Margin(0, 0, 10, 0)
			if len(count) > 2 {
				count = "99+"
			}
		}
		ui.Text(c, count).Absolute().Right(0).Bottom(0).MinWidth(12).Padding(0.5, 2).Radius(6).
			FontSize(8.5).FontWeight(700).FontFeatures("tnum").TextAlign(ui.Center).SingleLine().
			Background(color.Mix(p.text, 0.2)).TextColor(p.card)
	})
	return b
}

func (a *app) panelButton(c *ui.Context, p palette, item panel, active bool) ui.Element {
	tip, count := item.Tip, ""
	if item.Badge != nil {
		count = item.Badge(a)
		if count != "" {
			tip += " · " + count
		}
	}
	return a.activityButton(c, p, item.Icon, item.Tip, count, active).Tooltip(tip)
}

// rightBar is the bar of icons on the right of the window: the panels it
// holds, as the bar on the left holds the tools of the project.
func (a *app) rightBar(c *ui.Context, p palette) {
	// As wide as the strip of the tool window at the bottom.
	a.activityBar(c, p).BorderWidth(0, 0, 0, 1).Children(func() {
		for _, item := range panelsAt(panelRight) {
			active := a.rightPanel && a.rightSection == item.ID
			if a.panelButton(c, p, item, active).Clicked() {
				if active {
					a.rightPanel = false
					continue
				}
				a.rightSection = item.ID
				a.rightPanel = true
				if item.ID == "agent" {
					a.ensureAgentStarted()
				}
			}
		}
	})
}

// Reserve space for both activity bars and each one-pixel divider. The
// nested splits share a budget so their minima fit even in a narrow window.
func (a *app) panelLimits(width float32) (left, right ui.SplitLimits) {
	bar := a.activityBarWidth()
	room := width - 2*bar
	if a.sidebar {
		left.FirstMin, left.FirstMax = min(160, room/3), 640
		room -= left.FirstMin + 1
	}
	if a.rightPanel {
		right.SecondMin = min(140, room/2)
		room -= right.SecondMin + 1
	}
	right.FirstMin = min(264, max(0, room))
	left.SecondMin = bar + right.FirstMin
	if a.rightPanel {
		left.SecondMin += right.SecondMin + 1
	}
	return left, right
}

// workspaceView is the editor with the tool window at the bottom, and the
// panels of the right, which stand beside them.
func (a *app) workspaceView(c *ui.Context, p palette, limits ui.SplitLimits) {
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		middle := func() {
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
				editor := func() { ui.Column(c).Fill().Background(p.card).Children(func() { a.editorView(c, p) }) }
				if a.showBottom && !a.zen {
					_, h := c.Size()
					room := max(0, h-titleBarHeight-statusBarHeight-3) // title, status and dividers
					bottom := min(156, room/2)
					ui.SplitVerticalPercent(c, &a.editorShare, editor, func() { a.bottomView(c, p) }).
						SplitLimits(ui.SplitLimits{FirstMin: min(120, room-bottom), SecondMin: bottom}).
						SplitReset(defaultEditorShare).Label("底部面板分隔条").Fill()
				} else {
					editor()
				}
			})
		}
		if a.zen {
			middle()
			return
		}
		if a.rightPanel {
			// The panels take their share of the room, on the right, and
			// the divider between them can be dragged.
			ui.SplitPercent(c, &a.rightShare, middle, func() { a.rightView(c, p) }).
				SplitLimits(limits).SplitReset(defaultRightShare).Label("右侧面板分隔条").Grow(1).FillHeight().MinWidth(0)
		} else {
			middle()
		}
		a.rightBar(c, p)
	})
}

// showTerminal opens the terminal in the tool window at the bottom.
func (a *app) showTerminal() {
	a.showBottomPanel("terminal")
}

// bottomView is the tool window at the bottom, which spans the whole width
// as an IDE's: the terminal, whose sessions sit in its title bar, and the
// Git log.
func (a *app) bottomView(c *ui.Context, p palette) {
	ui.Row(c).Fill().Background(p.card).Children(func() {
		a.bottomStrip(c, p)
		ui.Divider(c)
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			item := panelAt(a.bottomTab, panelBottom)
			if item == nil {
				item = defaultPanel(panelBottom)
			}
			if item == nil {
				return
			}
			ui.Row(c).FillWidth().Height(34).Shrink(0).Padding(0, 6, 0, 8).Background(p.card.Mix(p.wash, 0.5)).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(p.edge).Children(func() {
				if item.Header != nil {
					item.Header(a, c, p)
				} else {
					ui.Text(c, item.Title).FontSize(12).FontWeight(700).TextColor(p.text).Padding(0, 10, 0, 8)
					ui.Box(c).Grow(1)
				}
				if iconButton(c, chevronDownIcon, "隐藏面板", false, p) {
					a.showBottom = false
				}
			})
			item.View(a, c, p)
		})
	})
}

// rightView is the panel of the right: the outline of the file that is
// open, the agent, or one the palette opened.
func (a *app) rightView(c *ui.Context, p palette) {
	item := panelAt(a.rightSection, panelRight)
	if item == nil {
		item = defaultPanel(panelRight)
	}
	if item == nil {
		return
	}
	ui.Column(c).Fill().Background(p.card).Children(func() {
		// The title is as tall as the bar of the tabs of the editor, so
		// that their lines meet.
		ui.Row(c).FillWidth().Height(36).Shrink(0).Padding(0, 8, 0, 10).Gap(6).Background(p.card.Mix(p.wash, 0.5)).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.edge).Children(func() {
			if item.ID == "agent" {
				ui.Icon(c, agentIcon).Size(14, 14).TextColor(p.accent)
				ui.Text(c, item.Title).FontSize(12).FontWeight(650).TextColor(p.text).SingleLine().Shrink(0)
				ui.Box(c).Grow(1)
				if a.chat.state.status != "" {
					ui.Text(c, a.chat.state.status).FontSize(9.5).TextColor(p.muted).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(a.chat.state.status)
				}
				a.agentImportButton(c, p)
				a.agentNewChatButton(c, p)
				return
			}
			if item.ID == "outline" {
				ui.Icon(c, outlineIcon).Size(14, 14).TextColor(p.muted)
			}
			ui.Text(c, item.Title).FontSize(12).FontWeight(650).TextColor(p.text).Shrink(0)
			if f := a.active(); item.ID == "outline" && f != nil && f.state != nil {
				ui.Text(c, filepath.Base(f.path)).FontSize(11).TextColor(p.muted).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(f.path)
			}
		})
		if item.Header != nil {
			item.Header(a, c, p)
		}
		item.View(a, c, p)
	})
}

// iconButton is a quiet button that shows an icon and says what it does to
// assistive technology and on hover. It reports whether it was clicked.
func iconButton(c *ui.Context, icon *ui.SVG, tip string, selected bool, p palette) bool {
	b := ui.ButtonBase(c).Size(28, 28).Radius(6).Center().Label(tip)
	fg := p.muted
	if selected {
		fg = p.accent
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(fg) })
	b.Tooltip(tip)
	return b.Clicked()
}

// smallIconButton is an icon button of the tight rows, such as a change of
// the Git panel.
func smallIconButton(c *ui.Context, icon *ui.SVG, tip string, p palette) bool {
	b := ui.ButtonBase(c).Size(22, 22).Radius(4).Center().Label(tip)
	if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() { ui.Icon(c, icon).Size(12, 12).TextColor(p.text) })
	b.Tooltip(tip)
	return b.Clicked()
}

// lightButton is a traffic light of macOS: a round, colored button, at the
// left of the self-drawn title bar.
func (a *app) lightButton(c *ui.Context, color, tip string, fn func()) {
	// The label names the light for assistive technology; the empty child
	// keeps the text from being drawn inside the dot.
	b := ui.ButtonBase(c).Size(12, 12).Radius(6).Background(ui.Hex(color)).Label(tip)
	b.Children(func() { ui.Box(c) })
	b.Tooltip(tip)
	if b.Clicked() && a.win != nil {
		fn()
	}
}

// winButton is one of the window's controls of Windows and Linux.
func (a *app) winButton(c *ui.Context, icon *ui.SVG, tip string, hover ui.Color, fn func(), p palette) {
	b := ui.ButtonBase(c).FillHeight().Padding(0, 12).Label(tip)
	if b.Hovered() {
		b.Background(hover)
	}
	b.Children(func() { ui.Icon(c, icon).Size(14, 14) })
	b.Tooltip(tip)
	if b.Clicked() && a.win != nil {
		fn()
	}
}

// windowControls draws the window's controls, for the window has no title
// bar of its own: the traffic lights on macOS, and minimize, maximize and
// close elsewhere. The close button turns red while hovered, as Windows'
// does.
func (a *app) windowControls(c *ui.Context, p palette) {
	if runtime.GOOS == "darwin" {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.lightButton(c, "#ff5f57", "关闭窗口", func() { a.win.Close() })
			a.lightButton(c, "#febc2e", "最小化窗口", func() { a.win.Minimize() })
			a.lightButton(c, "#28c840", "最大化窗口", func() { a.win.ToggleMaximize() })
		})
		return
	}
	a.winButton(c, minimizeIcon, "最小化窗口", p.edge, func() { a.win.Minimize() }, p)
	a.winButton(c, maximizeIcon, "最大化窗口", p.edge, func() { a.win.ToggleMaximize() }, p)
	a.winButton(c, xIcon, "关闭窗口", p.danger, func() { a.win.Close() }, p)
}

// Reveal a selection change once, so manual scrolling can still move away
// from the active tab. Each tab strip owns its own selection history.
func revealTab(tab ui.Element, active bool) {
	wasActive := ui.Local(tab, "active", func() bool { return false })
	if active && !*wasActive {
		tab.ScrollIntoView()
	}
	*wasActive = active
}

// editorTab is one tab of the editor: the file it shows, and the button
// that closes it. The tab of the file that is open is filled, the others
// are plain until the pointer is over them.
func (a *app) editorTab(c *ui.Context, p palette, pane, i int, tab *fileTab) {
	active := i == a.paneIndex(pane)
	globalIndex := a.globalTabIndex(tab.path)
	name := filepath.Base(tab.path)
	if tab.chat != nil {
		name = a.chatTitleOf(tab.chat)
	}
	if tab.commitDiff != nil {
		name = tab.path
	}
	if tab.ghItem != nil {
		name = tab.path
	}
	b := ui.ButtonBase(c.Key(tab)).Height(35).Padding(0, 10).Gap(6).AlignItems(ui.Center).Label(name)
	revealTab(b, active)
	if active {
		b.Background(p.card).BorderWidth(0, 0, 2, 0).BorderColor(p.accent)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		fg := p.muted
		if active {
			fg = p.text
		}
		if tab.chat != nil {
			if agent := a.agents.Chosen(tab.chat.agent); agent != nil {
				a.drawAgentIcon(c, *agent, 12, p.accent)
			} else {
				ui.Image(c, a.agentTabLogo(tab.chat)).Size(12, 12).Shrink(0).TextColor(p.accent)
			}
		} else if tab.ghItem != nil {
			ui.Icon(c, githubIcon).Size(12, 12).TextColor(p.accent)
		} else if tab.diff != nil || tab.commitDiff != nil {
			ui.Icon(c, diffIcon).Size(12, 12).TextColor(fg)
		} else {
			switch tab.view {
			case viewMarkdown:
				ui.Icon(c, docIcon).Size(12, 12).TextColor(fg)
			case viewImage:
				ui.Icon(c, imageIcon).Size(12, 12).TextColor(fg)
			case viewVideo:
				ui.Icon(c, playIcon).Size(12, 12).TextColor(fg)
			case viewBytes:
				ui.Icon(c, dataIcon).Size(12, 12).TextColor(fg)
			default:
				a.markView(c, p, a.markFor(name))
			}
		}
		title := ui.Text(c, name).FontSize(12).TextColor(fg).MaxWidth(180).SingleLine().Ellipsis("…").TruncateMiddle()
		if tab.preview {
			title.Italic()
		}
		if (tab.state != nil && tab.state.Buffer.Modified()) || (tab.diff != nil && tab.diffSavePath != "" && tab.diff.New != nil && tab.diff.New.Modified()) {
			ui.Text(c, "●").FontSize(8).TextColor(p.accent)
		}
		close := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Label("关闭 " + name)
		if close.Hovered() {
			close.Background(p.edge)
		}
		close.Children(func() {
			ui.Icon(c, xIcon).Size(9, 9).TextColor(p.muted)
		})
		if close.Clicked() {
			a.closePaneTab(pane, i)
		}
	})
	// The tooltip says where the file is, or what the conversation is.
	tip := tab.path
	if tab.chat != nil {
		tip = name + " · Agent 对话"
	}
	switch tab.view {
	case viewMarkdown:
		tip += " · Markdown 预览"
	case viewImage:
		tip += " · 图片预览"
	case viewVideo:
		tip += " · 视频"
	case viewBytes:
		tip += " · 字节视图"
	}
	if tab.preview {
		tip += " · 预览：双击标签页固定"
	}
	b.Tooltip(tip)
	if b.DoubleClicked() {
		tab.preview = false
	}
	if middleClicked(b) {
		a.closePaneTab(pane, i)
	}
	if b.Clicked() {
		a.focusPaneTab(pane, i)
		a.panelFocus = "editor"
	}
	tabMenu(c, a, tab, globalIndex, b)
}

func (a *app) colors() palette {
	return a.theme().Palette
}
func quiet(c *ui.Context, text string, selected bool, p palette) bool {
	return quietRow(c, text, selected, p).Clicked()
}

// quietRow is the row quiet builds, so that a caller can give it a context
// menu of its own.
func quietRow(c *ui.Context, text string, selected bool, p palette) ui.Element {
	b := ui.ButtonBase(c).Height(28).Padding(0, 9).Radius(6).Center().Label(text)
	if selected {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() { ui.Text(c, text).FontSize(12).TextColor(p.text).MinWidth(0).SingleLine().Ellipsis("…") })
	return b
}

// titleSwitcher keeps the menu anchor and its full name available even when
// only the icon fits. The label is the only flexible part of the button.
func titleSwitcher(c *ui.Context, p palette, label, name string, icon func()) ui.Element {
	b := ui.ButtonBase(c).Height(28).Padding(0, 6).Radius(6).Gap(5).AlignItems(ui.Center).Label(label)
	if name != "" {
		b.Shrink(1).MinWidth(76).MaxWidth(206)
	}
	if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		icon()
		if name != "" {
			ui.Text(c, name).FontSize(12).TextColor(p.text).MinWidth(0).SingleLine().Ellipsis("…").TruncateMiddle()
		}
		ui.Icon(c, chevronDownIcon).Size(9, 9).Shrink(0).TextColor(p.muted)
	})
	return b
}

func (a *app) branchSwitcher(c *ui.Context, p palette, label string) ui.Element {
	b := titleSwitcher(c, p, label+a.repo.Branch, a.repo.Branch, func() { ui.Icon(c, gitIcon).Size(14, 14).Shrink(0).TextColor(p.muted) })
	b.Tooltip("切换分支与 Git 操作 · " + a.repo.Branch)
	if b.Clicked() {
		a.branchMenuOpen = !a.branchMenuOpen
		if a.branchMenuOpen {
			a.loadBranches()
		}
	}
	return b
}

func (a *app) titleBar(c *ui.Context, p palette) {
	w, _ := c.Size()
	mac := runtime.GOOS == "darwin"
	compact := w < 800
	ui.Row(c).FillWidth().Height(titleBarHeight).Shrink(0).AlignItems(ui.Center).Gap(4).Padding(0, 8, 0, 12).Children(func() {
		if mac {
			a.windowControls(c, p)
			ui.Box(c).Width(8).Shrink(0).FillHeight().DragWindow()
		}
		ui.Image(c, vaelLogo).Size(24, 24).Shrink(0).Label("VAEL").DragWindow()
		if !compact {
			ui.Text(c, "VAEL").FontSize(11).FontWeight(700).LetterSpacing(1.5).TextColor(p.text).Padding(0, 10, 0, 1).Shrink(0).DragWindow()
		}
		envName, envKind := "本机环境", ""
		if a.connection != nil {
			envName, envKind = a.connection.Target, a.connection.Kind
			if envName == "" {
				envName = strings.ToUpper(envKind)
			}
		}
		envText := envName
		if compact && a.connection == nil {
			envText = ""
		}
		env := titleSwitcher(c, p, "环境："+envName, envText, func() { environmentMark(c, envKind, 14, p) })
		env.Tooltip("工作环境 · " + envName)
		if env.Clicked() {
			a.envMenuOpen = !a.envMenuOpen
		}
		ui.Popover(c, env, &a.envMenuOpen, func() { a.environmentMenu(c, p) })
		name := filepath.Base(a.root)
		if a.root == "" {
			name = "打开项目"
		}
		project := titleSwitcher(c, p, "项目："+name, name, func() {
			if a.root != "" {
				a.projectBadgeView(c, p, a.root)
			} else {
				ui.Icon(c, folderIcon).Size(14, 14).TextColor(p.muted)
			}
		})
		project.MinWidth(92)
		if a.root == "" {
			project.Tooltip(name)
		} else {
			project.Tooltip("切换项目 · " + a.root)
		}
		if project.Clicked() {
			a.projectMenuOpen = !a.projectMenuOpen
		}
		ui.Popover(c, project, &a.projectMenuOpen, func() { a.projectMenu(c, p) })
		if a.repo != nil {
			a.worktreeSwitcher(c, p, compact)
			branch := a.branchSwitcher(c, p, "分支：")
			ui.Popover(c, branch, &a.branchMenuOpen, func() { a.branchMenu(c, p) })
		}
		ui.Box(c).Grow(1).MinWidth(24).FillHeight().DragWindow()
		search := ui.ButtonBase(c).Size(28, 28).Radius(7).Center().Label("快速打开文件…")
		if w >= 1000 {
			search.Width(min(260, w*0.18)).Padding(0, 9).Gap(8).Background(p.card).Border(1, p.edge)
		}
		if search.Hovered() {
			search.Background(p.edge)
		}
		key := "Ctrl+P"
		if mac {
			key = "⌘P"
		}
		search.Children(func() {
			ui.Icon(c, searchIcon).Size(14, 14).TextColor(p.muted)
			if w >= 1000 {
				ui.Text(c, "快速打开文件").FontSize(12).TextColor(p.muted).Grow(1)
				ui.Text(c, key).FontSize(11).TextColor(p.muted)
			}
		})
		search.Tooltip("快速打开文件…  " + key)
		if search.Clicked() {
			a.quickQuery = ""
			a.quickOpen = true
		}
		ui.Box(c).Size(1, 16).Background(p.edge)
		if iconButton(c, sidebarIcon, "显示/隐藏侧栏", !a.zen && a.sidebar, p) {
			a.togglePanel(&a.sidebar)
		}
		if iconButton(c, bottomPanelIcon, "显示/隐藏底部面板", !a.zen && a.showBottom, p) {
			a.togglePanel(&a.showBottom)
		}
		if iconButton(c, rightPanelIcon, "显示/隐藏结构面板", !a.zen && a.rightPanel, p) {
			a.togglePanel(&a.rightPanel)
		}
		if !mac {
			ui.Box(c).Width(2)
			a.windowControls(c, p)
		}
	})
}

func (a *app) view(c *ui.Context) {
	p := a.colors()
	c.SetTheme(a.editorTheme())
	// An edit pins the preview a single click opened, before the tabs
	// show it as one.
	a.pinPreviews()
	// Opening the agent's panel starts the agent chosen last, so that
	// the conversation is ready to use.
	panelAgent := a.rightPanel && a.rightSection == "agent"
	if panelAgent && !a.agentPanelActive {
		a.ensureAgentStarted()
		// Opening the panel shows the conversation it is on, as a tab with
		// the editor's files.
		if tab := a.chatActive(); tab != nil {
			a.openChatTab(tab)
		}
	}
	a.agentPanelActive = panelAgent
	ui.Column(c).Fill().Background(p.wash).Children(func() {
		a.titleBar(c, p)
		ui.Divider(c)
		ui.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			if !a.zen {
				a.activityView(c, p)
			}
			w, _ := c.Size()
			left, right := a.panelLimits(w)
			workspace := func() { a.workspaceView(c, p, right) }
			if a.sidebar && !a.zen {
				ui.Split(c, &a.sideWidth, func() { a.sidebarView(c, p) }, workspace).
					SplitLimits(left).SplitReset(defaultSideWidth).Label("左侧面板分隔条").Grow(1).FillHeight().MinWidth(0)
			} else {
				workspace()
			}
		})
		if a.panelFocus == "editor" {
			if source := c.Resolve(a.sourceViews[a.focusPane]); source.Valid() {
				source.Focus()
			}
		}
		a.panelFocus = ""
		if !a.zen {
			ui.Divider(c)
			a.statusBar(c, p)
		}
	})
	a.workspaceSymbolPicker(c, p)
	a.actionView(c, p)
	a.referenceView(c, p)
	a.symbolPromptView(c, p)
	a.dialogs(c, p)
	a.projectPromptView(c, p)
	a.projectOpenPromptView(c, p)
	a.remoteProjectPickerView(c, p)
	a.clonePromptView(c, p)
	a.branchPromptView(c, p)
	a.branchRenamePromptView(c, p)
	a.revisionPromptView(c, p)
	a.compareView(c, p)
	a.fileCompareView(c, p)
	a.tagsManagerView(c, p)
	a.remotesManagerView(c, p)
	a.stashViews(c, p)
	a.saveAsPromptView(c, p)
	a.editorReviewPromptView(c, p)
	a.githubNewIssueDialog(c, p)
	a.languagePickerView(c, p)
	a.settingsView(c, p)
	a.quickOpenView(c, p)
	a.recentView(c, p)
	a.paletteView(c, p)
	a.toastView(c, p)
}

// sidebarView is the panel of the left the bar chose: the files of the
// project, the commits, or one the palette opened.
func (a *app) sidebarView(c *ui.Context, p palette) {
	item := panelAt(a.section, panelLeft)
	if item == nil {
		item = defaultPanel(panelLeft)
	}
	if item == nil {
		return
	}
	ui.Column(c).Fill().Padding(8).Gap(8).Children(func() {
		if item.Header != nil {
			item.Header(a, c, p)
		}
		item.View(a, c, p)
	})
}

// filesHeader is the bar of the files panel: what the tree holds, and the
// ways to add to it.
func (a *app) filesHeader(c *ui.Context, p palette) {
	ui.Row(c).FillWidth().Height(28).Shrink(0).AlignItems(ui.Center).Children(func() {
		if a.root == "" {
			ui.Text(c, "文件").FontSize(12).FontWeight(650).TextColor(p.text)
			return
		}
		ui.Text(c, filepath.Base(a.root)).FontSize(12).FontWeight(650).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(a.root)
		tip := "合并单子目录"
		if a.compactFolders {
			tip = "逐层显示目录"
		}
		if iconButton(c, compactTreeIcon, tip, a.compactFolders, p) {
			a.compactFolders = !a.compactFolders
		}
		if iconButton(c, collapseAllIcon, "折叠全部目录", false, p) {
			a.collapseAllFolders()
		}
		if iconButton(c, refreshIcon, "刷新文件树与仓库", false, p) {
			a.refreshIndex()
			a.loadDir(a.root)
			a.refreshGit()
			for path := range a.expanded {
				if path != a.root && a.expanded[path] {
					a.loadDir(path)
				}
			}
		}
		if iconButton(c, filePlusIcon, "新建文件", false, p) {
			a.prompt = &namePrompt{}
		}
		if iconButton(c, folderPlusIcon, "新建目录", false, p) {
			a.prompt = &namePrompt{directory: true}
		}
	})
}

func panelOptions(c *ui.Context, width float32) ui.Element {
	w, h := c.Size()
	return ui.Scroll(c).Width(min(width, w-32)).MaxHeight(min(360, h-80)).Padding(4, 10, 4, 4).Gap(1)
}

func (a *app) panelFilter(c *ui.Context, p palette, id string, value *string, label, hint string) (input ui.Element) {
	ui.Row(c).FillWidth().Gap(3).AlignItems(ui.Center).Children(func() {
		input = ui.TextInput(c.Key(value), value).Grow(1).MinWidth(0).Height(27).Padding(2, 6).Placeholder(hint).Label(label)
		a.panelInput(c, id, input)
		if *value != "" && smallIconButton(c, xIcon, "清空"+label, p) {
			*value = ""
			input.Focus()
		}
	})
	return input
}

func (a *app) treeEntryVisible(e workspace.Entry) bool {
	return e.Dir || a.filter == "" || containsText(e.Name, a.filter, false)
}

// filesView shows the file filter and the project tree.
func (a *app) filesView(c *ui.Context, p palette) {
	if a.root == "" {
		ui.Text(c, "打开项目后，在这里浏览文件。").FontSize(12).TextColor(p.muted).Padding(4)
		menuRow(c, p, folderIcon, "打开目录…", "", a.chooseProject)
		menuRow(c, p, gitIcon, "克隆仓库…", "", a.openClonePrompt)
		return
	}
	a.panelFilter(c, p, "files", &a.filter, "筛选文件", "筛选已加载的文件…")
	ui.ScrollBoth(c).Key(a.filter).FillWidth().Grow(1).MinHeight(0).TrackScroll(&a.treeScroll).Children(func() {
		// The tree takes the room its widest row needs, and the scroll
		// shows the part the panel cannot. A grid of one track keeps
		// that width, which the rows fill.
		width := a.treeScroll.Bounds(c).W
		if width <= 0 {
			width = a.sideWidth - 16
		}
		treeWidth := a.treeWidth(c, a.root, 0)
		if treeWidth == 0 && !a.loading[a.root] {
			message := "目录为空"
			if a.filter != "" {
				message = "没有匹配的文件"
			}
			ui.Text(c, message).FontSize(11).TextColor(p.muted)
			return
		}
		width = max(width, treeWidth)
		ui.Grid(c).ColumnTracks(ui.Fixed(width)).Gap(2).Children(func() {
			a.tree(c, p, a.root, 0, width)
		})
	})
}

func (a *app) treeWidth(c *ui.Context, dir string, depth int) float32 {
	if depth > 40 {
		return 0
	}
	width := float32(0)
	for _, e := range a.entries[dir] {
		if !a.treeEntryVisible(e) {
			continue
		}
		chain, label := a.treeFolderChain(e)
		name, _ := c.MeasureText(0, ui.Span{Text: label, Size: 12})
		// The indent, the name, the icons before it, and a little room:
		// the name is shown whole, and the scroll shows the part of a
		// long one the panel cannot.
		width = max(width, float32(8+depth*13)+name+44)
		if e.Dir && treeChainExpanded(a.expanded, chain) {
			width = max(width, a.treeWidth(c, chain[len(chain)-1].Path, depth+1))
		}
	}
	return width
}

func (a *app) tree(c *ui.Context, p palette, dir string, depth int, width float32) {
	if depth > 40 {
		return
	}
	if a.loading[dir] {
		ui.Text(c, "加载中…").FontSize(11).TextColor(p.muted)
	}
	for _, e := range a.entries[dir] {
		if !a.treeEntryVisible(e) {
			continue
		}
		e := e
		chain, displayName := a.treeFolderChain(e)
		if e.Dir && len(chain) > 1 {
			e = chain[len(chain)-1]
		}
		expanded := treeChainExpanded(a.expanded, chain)
		left := float32(8 + depth*13)
		row := ui.ButtonBase(c).Width(width).Height(28).Radius(6).
			Padding(0, 8, 0, left).AlignItems(ui.Center).Label(displayName)
		active := a.active()
		if active != nil && active.path == e.Path {
			row.Background(p.selected)
		} else if row.Hovered() {
			row.Background(p.edge)
		}
		row.Children(func() {
			if e.Dir {
				chevron := chevronRightIcon
				if expanded {
					chevron = chevronDownIcon
				}
				ui.Icon(c, chevron).Size(10, 10).TextColor(p.muted)
				ui.Icon(c, folderIcon).Size(14, 14).TextColor(p.accent)
				ui.Box(c).Width(6)
				ui.Text(c, displayName).FontSize(12).TextColor(p.text).Grow(1).SingleLine()
			} else {
				nameColor, tip := a.treeColor(e.Path, p)
				ui.Box(c).Width(24).Center().Children(func() {
					a.markView(c, p, a.markFor(e.Name))
				})
				name := ui.Text(c, e.Name).FontSize(12).TextColor(nameColor).Grow(1).SingleLine()
				if tip != "" {
					name.Tooltip(e.Name + " · " + tip)
				}
			}
		})
		row.ContextMenu(func(m *ui.Menu) {
			if m.Item("打开").Chosen() {
				if e.Dir {
					a.expanded[e.Path] = true
					a.loadDir(e.Path)
				} else {
					a.openFile(e.Path)
				}
			}
			targetDir := e.Path
			if !e.Dir {
				targetDir = filepath.Dir(e.Path)
			}
			if m.Item("新建文件…").Chosen() {
				a.prompt = &namePrompt{dir: targetDir}
			}
			if m.Item("新建目录…").Chosen() {
				a.prompt = &namePrompt{dir: targetDir, directory: true}
			}
			if m.Item("在终端中打开").Chosen() {
				a.startTerminalInDir(targetDir)
			}
			if a.connection == nil && m.Item(revealInSystemLabel()).Chosen() {
				mygo.Shell.ShowItemInFolder(e.Path)
			}
			m.Separator()
			if m.Item("重命名…").Chosen() {
				a.renameTarget, a.renameValue = e.Path, e.Name
			}
			if m.Item("创建副本").Chosen() {
				a.duplicateEntry(e.Path)
			}
			m.Separator()
			delLabel := "删除"
			if a.connection == nil {
				delLabel = trashItemLabel()
			}
			if m.Item(delLabel).Chosen() {
				a.deleteTarget = e.Path
			}
			m.Separator()
			if m.Item("添加到对话").Chosen() {
				kind := "file"
				if e.Dir {
					kind = "dir"
				}
				if rel, err := a.relativePath(a.root, e.Path); err == nil {
					a.addAgentRef(agentRef{Kind: kind, Path: e.Path, Rel: rel})
				}
			}
			if m.Item("复制路径").Chosen() {
				mygo.Clipboard.WriteText(e.Path)
			}
			if rel, err := a.relativePath(a.root, e.Path); err == nil {
				if m.Item("复制相对路径").Chosen() {
					mygo.Clipboard.WriteText(rel)
				}
			}
			if !e.Dir {
				m.Separator()
				if m.Item("选择以进行比较").Chosen() {
					a.selectFileForCompare(e.Path)
				}
				if a.comparePickPath != "" && a.comparePickPath != e.Path {
					if m.Item("与 " + filepath.Base(a.comparePickPath) + " 比较").Chosen() {
						a.compareTwoFiles(a.comparePickPath, e.Path)
					}
				}
			}
			if a.repo != nil {
				m.Separator()
				histLabel := "查看文件历史"
				if e.Dir {
					histLabel = "查看目录历史"
				}
				if m.Item(histLabel).Chosen() {
					a.openFileHistory(e.Path, e.Dir)
				}
			}
		})
		if row.DoubleClicked() && !e.Dir {
			// A double click takes the file for good, out of preview.
			a.openFile(e.Path)
		} else if row.Clicked() {
			if e.Dir {
				if expanded {
					for _, folder := range chain {
						delete(a.expanded, folder.Path)
					}
				} else {
					a.expanded[chain[0].Path] = true
					a.loadDir(chain[0].Path)
				}
			} else {
				a.openPreview(e.Path)
			}
		}
		if e.Dir && expanded {
			a.tree(c, p, e.Path, depth+1, width)
		}
	}
}

func (a *app) treeFolderChain(entry workspace.Entry) ([]workspace.Entry, string) {
	chain := []workspace.Entry{entry}
	if !entry.Dir || !a.compactFolders {
		return chain, entry.Name
	}
	for len(chain) < 40 {
		last := chain[len(chain)-1]
		children, loaded := a.entries[last.Path]
		if !loaded {
			a.loadDir(last.Path)
			break
		}
		if len(children) != 1 || !children[0].Dir {
			break
		}
		chain = append(chain, children[0])
	}
	parts := make([]string, len(chain))
	for i, folder := range chain {
		parts[i] = folder.Name
	}
	return chain, strings.Join(parts, "/")
}

func treeChainExpanded(expanded map[string]bool, chain []workspace.Entry) bool {
	for _, folder := range chain {
		if expanded[folder.Path] {
			return true
		}
	}
	return false
}

func (a *app) editorView(c *ui.Context, p palette) {
	a.updateFocusPane(c)
	a.syncVideoPlayback()
	if !a.split || a.zen {
		a.editorPane(c, p, 0)
		return
	}
	ui.SplitPercent(c, &a.splitShare,
		func() { a.editorPane(c, p, 0) },
		func() { a.editorPane(c, p, 1) }).Fill()
}

// editorPane is one of the editor's panes: its strip of tabs, the place of
// the file, and the file.
func (a *app) editorPane(c *ui.Context, p palette, pane int) {
	f := a.paneTab(pane)
	// A conversation is a tab too: choosing it loads the session it keeps,
	// as choosing a file loads the file.
	if f != nil && f.chat != nil && f.chat != a.chatActive() {
		if i := a.chatIndexOf(f.chat); i >= 0 {
			a.chatSelect(i)
		}
	}
	splitPreview := a.isSplitDocumentPreview(pane, f)
	column := ui.Column(c).Fill().MinWidth(0)
	if a.split && f != nil && (f.view == viewImage || f.view == viewSVG || f.view == viewMarkdown || f.inlinePreview) && column.FocusWithin() {
		a.focusPaneOn(pane)
	}
	column.Children(func() {
		if splitPreview {
			// The preview belongs to the source tab in the other pane, so it
			// has no second tab strip or duplicate breadcrumb of its own.
			ui.Row(c).FillWidth().Height(36).Shrink(0).
				BorderWidth(0, 0, 1, 0).BorderColor(p.edge)
		} else {
			a.editorTabStrip(c, p, pane)
			if !a.zen && (f == nil || f.chat == nil) {
				a.breadcrumbOfPane(c, p, f, pane)
			}
		}
		if f == nil {
			if pane == 1 {
				a.emptyPaneView(c, p)
			} else {
				a.welcomeView(c, p)
			}
			return
		}
		if f.chat != nil {
			a.agentCenterView(c, p)
			return
		}
		if f.ghItem != nil {
			a.githubTabView(c, p, f.ghItem, pane)
			return
		}
		if note, ok := a.stale[f.path]; ok {
			ui.Row(c).FillWidth().Padding(7, 10).Gap(8).Background(p.warnSoft).AlignItems(ui.Center).Children(func() {
				ui.Text(c, note).FontSize(11.5).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
				if quiet(c, "对比磁盘版本", false, p) {
					a.compareWithDisk(f)
				}
				if quiet(c, "重新加载", false, p) {
					if f.view == viewImage || f.view == viewBytes {
						a.reloadPreview(f)
					} else {
						a.reloadFile(f)
					}
				}
				if quiet(c, "保留我的修改", false, p) {
					delete(a.stale, f.path)
				}
			})
		}
		if f.commitDiff != nil {
			a.commitDiffView(c, p, f.commitDiff, pane)
			return
		}
		if f.diff != nil {
			a.fileDiffToolbar(c, p, f)
			f.diff.Layout = a.diffLayout
			f.diff.ExpandUnchanged = a.diffExpandUnchanged
			a.syncDiffAnnotations(f.diffFile, f.diff)
			editor.DiffView(c, f.diff).FillWidth().Grow(1)
			return
		}
		if f.inlinePreview {
			a.inlineDocumentPreviewView(c, p, f, pane)
			return
		}
		if a.isSplitDocumentPreview(pane, f) {
			if markdownExt(f.path) {
				a.markdownPreviewView(c, p, f, true)
			} else if svgExt(f.path) {
				a.svgPreviewView(c, p, f, true)
			}
			return
		}
		switch f.view {
		case viewMarkdown:
			a.markdownPreviewView(c, p, f, false)
			return
		case viewSVG:
			a.svgPreviewView(c, p, f, false)
			return
		case viewHTML:
			a.htmlPreviewView(c, p, f, false)
			return
		case viewImage:
			a.imagePreviewView(c, p, f)
			return
		case viewBytes:
			a.bytesView(c, p, f)
			return
		case viewVideo:
			a.videoPreviewView(c, p, f, pane)
			return
		case viewJSONL:
			a.jsonlPreviewView(c, p, f, pane)
			return
		}
		a.documentSourceView(c, p, f, pane)
	})
}

func (a *app) documentSourceView(c *ui.Context, p palette, f *fileTab, pane int) {
	if f == nil || f.state == nil {
		return
	}
	a.conflictToolbar(c, p, f, pane)
	a.autoSaveOnChange(f)
	a.styleEditor(f.state)
	a.lspEditor(f)
	a.debugMarks(f)
	a.updateInlineBlame(f)
	a.maybeAutoDetectLanguage(f)
	tab := f
	f.state.OnGutterClick = func(line int) { a.debugGutterClick(tab, line) }
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		view := editor.View(c, f.state).Bind(&a.sourceViews[pane]).FillHeight().Grow(1).MinWidth(0)
		// Rebuilding a split can mount the editor in the same frame as a
		// panel. Only the first pass may give it the default focus.
		mounted := ui.Local(view, "mounted", func() bool { return false })
		if !*mounted && pane == a.focusPane && !c.FocusTakesText() {
			view.Focus()
		}
		*mounted = true
		if a.minimap {
			ui.Divider(c)
			a.minimapView(c, p, f)
		}
	})
}

// editorTabStrip is a pane's bar of tabs and its split control.
func (a *app) editorTabStrip(c *ui.Context, p palette, pane int) {
	tabs := a.tabs
	if pane == 1 {
		tabs = a.rightTabs
	} else if a.leftTabs != nil {
		tabs = a.leftTabs
	}
	ui.Row(c).FillWidth().Height(36).Shrink(0).AlignItems(ui.Center).Background(p.card.Mix(p.wash, 0.55)).
		BorderWidth(0, 0, 1, 0).BorderColor(p.edge).Children(func() {
		ui.ScrollHorizontal(c).FillHeight().Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Height(35).Gap(1).AlignItems(ui.Center).Children(func() {
				for i, f := range tabs {
					a.editorTab(c, p, pane, i, f)
				}
			})
		})
		ui.Row(c).Shrink(0).Padding(0, 6).Gap(2).AlignItems(ui.Center).Children(func() {
			if len(tabs) > 1 {
				overflow := ui.ButtonBase(c).Size(24, 24).Radius(6).Center().Label("全部标签页")
				if overflow.Hovered() {
					overflow.Background(p.edge)
				}
				overflow.Children(func() { ui.Icon(c, chevronDownIcon).Size(12, 12).TextColor(p.muted) })
				overflow.Tooltip("全部标签页")
				overflow.Menu(func(m *ui.Menu) {
					for i, tab := range tabs {
						name := filepath.Base(tab.path)
						if tab.chat != nil {
							name = a.chatTitleOf(tab.chat)
						}
						if m.Item(name).Chosen() {
							a.focusPaneTab(pane, i)
						}
					}
				})
			}
			if tab := a.paneTab(pane); scriptKind(tab) != "" && iconButton(c, playIcon, "在终端运行当前脚本", false, p) {
				a.focusPaneOn(pane)
				a.runScript(tab)
			}
			if pane == 0 {
				if iconButton(c, plusIcon, "新建未命名草稿标签页", false, p) {
					a.newUntitledTab()
				}
			}
			if pane == 1 {
				if iconButton(c, xIcon, "取消拆分", false, p) {
					a.splitEditor()
				}
			} else if iconButton(c, splitIcon, "拆分编辑器", a.split, p) {
				a.splitEditor()
			}
		})
	})
}

// welcomeView is what the editor shows without a file.
func (a *app) welcomeView(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Center().Children(func() {
		ui.Scroll(c).FillWidth().MinHeight(0).Shrink(1).AlignItems(ui.Center).Padding(20, 14).Gap(18).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Image(c, vaelLogo).Size(52, 52)
				ui.Text(c, "Vael").FontSize(32).FontWeight(700).TextColor(p.text)
			})
			ui.Row(c).FillWidth().Wrap().Justify(ui.Center).Gap(8).Children(func() {
				if ui.PrimaryButton(c, "打开项目").Clicked() {
					a.chooseProject()
				}
				if ui.Button(c, "新建项目").Clicked() {
					a.openProjectPrompt()
				}
				if ui.Button(c, "启动终端").Clicked() {
					a.newTerminal()
				}
			})
			if recent := a.recentProjects(6); len(recent) > 0 {
				ui.Column(c).FillWidth().MaxWidth(440).Gap(3).Children(func() {
					ui.Text(c, "最近项目").FontSize(12).FontWeight(650).TextColor(p.muted).Padding(6, 8)
					ui.Box(c).FillWidth().Height(1).Background(p.edge)
					for _, e := range recent {
						a.environmentRow(c, p, e)
					}
				})
			}
		})
	})
}

// styleEditor puts the settings of the editor on a file's state, so that
// a change in them shows at once in every tab.
func (a *app) styleEditor(st *editor.State) {
	st.Font = a.editorFont()
	st.SoftWrap = a.wrap
	st.TabSize = a.tabSize
	st.Indent = editor.IndentStyle(a.indent)
	st.Whitespace = editor.Whitespace(a.whitespace)
	st.LineHeight = a.editorLineHeight()
	st.NoIndentGuides = !a.guides
	if a.pageGuide > 0 {
		st.WrapGuides = []int{a.pageGuide}
	} else {
		st.WrapGuides = nil
	}
	st.NoAutoClose = !a.autoClose
	if a.numbers {
		st.LineNumbers = editor.LineNumbersOn
	} else {
		st.LineNumbers = editor.LineNumbersOff
	}
}

// bottomStrip is the bar on the left of the tool window at the bottom: its
// own buttons choose the panel, as an IDE's stripe.
func (a *app) bottomStrip(c *ui.Context, p palette) {
	strip := ui.Scroll(c).Width(a.activityBarWidth()).Shrink(0).FillHeight().Background(p.wash)
	// Reveal the selection when it moves or stops fitting. Leave manual
	// scrolling alone while the selection and available space stay the same.
	type selection struct {
		id     string
		height float32
		size   int
	}
	last := ui.Local(strip, "selection", func() selection { return selection{} })
	now := selection{a.bottomTab, strip.Bounds().H, a.activitySize}
	reveal := now.id != last.id || now.height < last.height || now.size != last.size
	*last = now
	strip.Children(func() {
		ui.Column(c).FillWidth().Padding(6, 2).AlignItems(ui.Center).Gap(2).Children(func() {
			for _, item := range panelsAt(panelBottom) {
				active := a.bottomTab == item.ID
				button := a.panelButton(c, p, item, active)
				if active && reveal {
					button.ScrollIntoView()
				}
				if button.Clicked() {
					if item.ID == "todo" {
						a.showTodos()
					} else {
						a.bottomTab = item.ID
					}
				}
			}
		})
	})
}

// terminalHeader is the title bar of the terminal: the sessions, a button
// for a new one, and the list of all of them.
func (a *app) terminalHeader(c *ui.Context, p palette) {
	ui.Text(c, "终端").FontSize(12).FontWeight(700).TextColor(p.text).Padding(0, 10, 0, 8)
	ui.ScrollHorizontal(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		ui.Row(c).Height(32).AlignItems(ui.Center).Children(func() {
			closed := -1
			for i, t := range a.terms {
				if a.terminalTab(c, p, i, t) {
					closed = i
				}
			}
			if closed >= 0 {
				a.closeTerminal(closed)
			}
		})
	})
	if current := a.currentTerminal(); current != nil {
		if iconButton(c, searchIcon, "搜索终端输出 (⌘/Ctrl+F)", current.searchOpen, p) {
			a.toggleTerminalSearch()
		}
		label := "拆分终端"
		if current.split != nil {
			label = "取消终端拆分"
		}
		if iconButton(c, splitIcon, label, current.split != nil, p) {
			a.splitTerminal()
		}
	}
	if iconButton(c, plusIcon, "新建终端", false, p) {
		a.newTerminal()
	}
	if len(a.terms) > 0 {
		sessions := ui.ButtonBase(c).Size(24, 24).Radius(4).Center().Label("终端会话")
		if a.termMenuOpen {
			sessions.Background(p.selected)
		} else if sessions.Hovered() {
			sessions.Background(p.edge)
		}
		sessions.Children(func() {
			ui.Icon(c, chevronDownIcon).Size(10, 10).TextColor(p.muted)
		})
		if sessions.Clicked() {
			a.termMenuOpen = !a.termMenuOpen
		}
		ui.Popover(c, sessions, &a.termMenuOpen, func() {
			ui.Column(c).Width(200).Padding(4).Gap(1).Children(func() {
				_, h := c.Size()
				ui.Scroll(c).FillWidth().MaxHeight(min(320, h/2)).Gap(1).Children(func() {
					for i, t := range a.terms {
						a.logOption(c, p, t.name, i == a.termSelected, func() {
							a.selectTerminal(i)
							a.termMenuOpen = false
						})
					}
				})
				ui.Divider(c)
				a.logOption(c, p, "结束当前终端", false, func() {
					a.termMenuOpen = false
					a.closeTerminal(a.termSelected)
				})
			})
		})
	}
}

func (a *app) terminalView(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		if current := a.currentTerminal(); current != nil {
			if pair := current.split; pair != nil {
				ui.SplitPercent(c, &pair.share,
					func() { a.terminalPane(c, pair.left) },
					func() { a.terminalPane(c, pair.right) }).
					SplitLimits(ui.SplitLimits{FirstMin: 80, SecondMin: 80}).
					SplitReset(50).Fill().Label("终端分隔条")
			} else {
				a.terminalPane(c, current)
			}
		} else {
			ui.Column(c).FillWidth().Grow(1).Center().Gap(10).Children(func() {
				ui.Icon(c, terminalIcon).Size(24, 24).TextColor(p.muted)
				if ui.Button(c, "启动项目终端").Clicked() {
					a.newTerminal()
				}
			})
		}
	})
}

// terminalTab is a session of the terminal: its name, and a close button
// that shows on the chosen tab and on hover.
func (a *app) terminalTab(c *ui.Context, p palette, index int, t *shellTab) (closing bool) {
	selected := index == a.termSelected
	group := ui.Row(c).Key(t).Height(32).Padding(0, 2).AlignItems(ui.Center)
	revealTab(group, selected)
	if selected {
		group.BorderWidth(0, 0, 2, 0).BorderColor(p.accent)
	}
	group.Children(func() {
		name := ui.ButtonBase(c).Height(30).Padding(0, 8).Radius(4).AlignItems(ui.Center).Label(t.name)
		if !selected && name.Hovered() {
			name.Background(p.edge)
		}
		name.Children(func() {
			fg := p.muted
			if selected {
				fg = p.text
			}
			if t.split != nil {
				ui.Icon(c, splitIcon).Size(11, 11).TextColor(fg)
			}
			ui.Text(c, t.name).FontSize(11.5).TextColor(fg).MaxWidth(160).SingleLine().Ellipsis("…").Tooltip(t.name)
		})
		if name.Clicked() {
			a.selectTerminal(index)
		}
		if selected || group.Hovered() {
			close := ui.ButtonBase(c).Size(18, 30).Radius(4).Center().Label("结束 " + t.name)
			if close.Hovered() {
				close.Background(p.edge)
			}
			close.Children(func() {
				ui.Icon(c, xIcon).Size(9, 9).TextColor(p.muted)
			})
			closing = close.Clicked()
		}
	})
	return closing
}

// Keep the same tab when a preceding one closes. If the active tab closes,
// prefer its next neighbor, falling back to the last remaining tab.
func selectionAfterClose(selected, closed, remaining int) int {
	if closed < selected {
		selected--
	}
	return min(max(selected, 0), remaining-1)
}

// gitSectionCount is the title of a section of the Git panel, with how
// many things it holds.
func (a *app) gitSectionCount(c *ui.Context, p palette, title string, count int) {
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(650).TextColor(p.text).Grow(1)
		if count > 0 {
			ui.Textf(c, "%d", count).FontSize(10.5).TextColor(p.muted).FontFeatures("tnum")
		}
	})
}

// changeCount is how many changes a section of the panel holds.
func (a *app) changeCount(staged bool) int {
	count := 0
	if a.repo == nil {
		return 0
	}
	for _, change := range a.repo.Changes {
		if change.Conflicted() {
			continue
		}
		if staged && change.Staged() || !staged && change.Unstaged() {
			count++
		}
	}
	return count
}

// gitHeader is the bar of the commit panel: the branch the repository is
// on, and the ways its commits travel.
func (a *app) gitHeader(c *ui.Context, p palette) {
	if a.repo == nil || a.refreshing {
		return
	}
	if a.branches == nil && !a.branchesLoading {
		a.loadBranches()
	}
	ui.Row(c).FillWidth().Gap(2).AlignItems(ui.Center).Children(func() {
		a.branchSwitcher(c, p, "切换分支：").Grow(1).MinWidth(60)
		if smallIconButton(c, diffIcon, reviewTitle, p) {
			a.openReview()
		}
		if !a.gitBusy && smallIconButton(c, cloudDownloadIcon, "从所有远端获取", p) {
			a.gitRemote("fetch", "--all")
		}
		if !a.gitBusy && smallIconButton(c, downloadIcon, "拉取", p) {
			a.gitRemote("pull", "--ff-only")
		}
		if !a.gitBusy && smallIconButton(c, uploadIcon, "推送", p) {
			a.gitRemote("push")
		}
	})
}

// gitView is the commit panel: the message of the next commit, the
// changes of the working tree, and the commits already made.
func (a *app) gitView(c *ui.Context, p palette) {
	if a.refreshing {
		ui.Text(c, "正在读取仓库…").FontSize(12).TextColor(p.muted)
	}
	if a.repo == nil {
		ui.Text(c, "当前文件夹没有可用的 Git 仓库。").FontSize(12).TextColor(p.muted)
		if a.gitError != "" {
			ui.Text(c, a.gitError).FontSize(11).TextColor(p.muted)
		}
		return
	}
	if a.commits == nil && !a.commitsLoading {
		a.loadCommits()
	}
	if a.commitShare <= 0 || a.commitShare >= 100 {
		a.commitShare = 60
	}
	// Keep at least one file and one history row reachable after resizing.
	changesMin := float32(126)
	if a.gitOperation != "" {
		changesMin += 64
	}
	ui.SplitVerticalPercent(c, &a.commitShare,
		func() { a.gitChangesView(c, p) },
		func() { a.gitHistoryView(c, p) }).
		SplitLimits(ui.SplitLimits{FirstMin: changesMin, SecondMin: 74}).
		FillWidth().Grow(1).MinHeight(0).Label("Commit 面板分隔条").SplitReset(60)
}
func (a *app) dialogs(c *ui.Context, p palette) {
	a.connectionDialog(c, p)
	a.devcontainerDialog(c, p)
	a.worktreePromptView(c, p)
	if a.prompt != nil {
		open := true
		prompt := a.prompt
		ui.Modal(c, &open, func() {
			ui.Column(c).Width(400).Padding(22).Gap(16).Children(func() {
				title := "新建文件"
				if prompt.directory {
					title = "新建目录"
				}
				ui.Text(c, title).FontSize(17).FontWeight(650)
				where := "在项目根目录创建"
				if prompt.dir != "" && prompt.dir != a.root {
					if rel, err := a.relativePath(a.root, prompt.dir); err == nil {
						where = "在 " + rel + " 中创建"
					} else {
						where = "在 " + prompt.dir + " 中创建"
					}
				}
				ui.Text(c, where).FontSize(12).TextColor(p.muted)
				input := ui.TextInput(c, &prompt.name).FillWidth().Placeholder("名称").AutoFocus()
				submitted := input.Submitted()
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						open = false
					}
					if ui.PrimaryButton(c, "创建").Clicked() || submitted {
						a.create()
					}
				})
			})
		})
		if !open {
			a.prompt = nil
		}
	}
	if a.chatRename != nil {
		open := true
		rename := a.chatRename
		ui.Modal(c, &open, func() {
			ui.Column(c).Width(400).Padding(22).Gap(16).Children(func() {
				ui.Text(c, "重命名对话").FontSize(17).FontWeight(650)
				ui.Text(c, "名字只保存在 Vael 里，Agent 之后改的标题不会覆盖它。").FontSize(12).TextColor(p.muted)
				input := ui.TextInput(c, &rename.value).FillWidth().Placeholder("名称").AutoFocus()
				submitted := input.Submitted()
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						open = false
					}
					if ui.PrimaryButton(c, "保存").Clicked() || submitted {
						a.renameChat()
						open = false
					}
				})
			})
		})
		if !open {
			a.chatRename = nil
		}
	}
	a.pluginInstallDialog(c, p)
	if a.branchFrom != "" {
		open := true
		from := a.branchFrom
		short := from
		if len(short) > 8 {
			short = short[:8]
		}
		ui.Modal(c, &open, func() {
			ui.Column(c).Width(400).Padding(22).Gap(16).Children(func() {
				ui.Text(c, "创建分支").FontSize(17).FontWeight(650)
				ui.Text(c, "从提交 "+short+" 创建").FontSize(12).TextColor(p.muted)
				input := ui.TextInput(c, &a.branchName).FillWidth().Placeholder("分支名称").AutoFocus()
				submitted := input.Submitted()
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						open = false
					}
					if ui.PrimaryButton(c, "创建").Clicked() || submitted {
						name := strings.TrimSpace(a.branchName)
						a.branchFrom = ""
						open = false
						if name != "" {
							a.createBranchFrom(name, from)
						}
					}
				})
			})
		})
		if !open {
			a.branchFrom = ""
		}
	}
	if a.deleteTarget != "" {
		path := a.deleteTarget
		a.deleteTarget = ""
		name := filepath.Base(path)
		if a.connection == nil {
			a.confirm = &confirmation{trashItemLabel() + "？", "将把“" + name + "”" + trashItemLabel() + "。", func() { a.deleteEntry(path) }}
		} else {
			a.confirm = &confirmation{"删除“" + name + "”？", "此操作会永久删除该文件或目录，无法撤销。", func() { a.deleteEntry(path) }}
		}
	}
	if a.renameTarget != "" {
		open := true
		target := a.renameTarget
		ui.Modal(c, &open, func() {
			ui.Column(c).Width(420).Padding(22).Gap(16).Children(func() {
				ui.Text(c, "重命名").FontSize(17).FontWeight(650)
				ui.Text(c, target).FontSize(11).TextColor(p.muted)
				input := ui.TextInput(c, &a.renameValue).FillWidth().Placeholder("新名称").AutoFocus()
				submitted := input.Submitted()
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						open = false
					}
					if ui.PrimaryButton(c, "重命名").Clicked() || submitted {
						name := a.renameValue
						a.renameTarget = ""
						open = false
						a.renameEntry(target, name)
					}
				})
			})
		})
		if !open {
			a.renameTarget = ""
			a.renameValue = ""
		}
	}
	if a.confirm != nil {
		open := true
		confirm := a.confirm
		ui.Modal(c, &open, func() {
			ui.Column(c).Width(420).Padding(22).Gap(16).Children(func() {
				ui.Text(c, confirm.title).FontSize(17).FontWeight(650)
				ui.Text(c, confirm.message).FontSize(13).TextColor(p.muted)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						open = false
					}
					if ui.PrimaryButton(c, "继续").Clicked() {
						a.confirm = nil
						confirm.action()
						open = false
					}
				})
			})
		})
		if !open {
			a.confirm = nil
		}
	}
	if a.updater.open {
		open := true
		u := &a.updater
		ui.Modal(c, &open, func() {
			ui.Column(c).Width(520).Padding(22).Gap(14).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, "软件更新").FontSize(17).FontWeight(650)
					ui.Spacer(c)
					ui.Text(c, "当前版本 "+mygo.App.Version()).FontSize(11.5).TextColor(p.muted)
				})
				switch {
				case u.disabled:
					ui.Text(c, "这个版本不支持自动更新，请从 Releases 下载对应系统的安装包。").FontSize(13).TextColor(p.muted)
				case u.installing:
					ui.Text(c, "正在下载并安装 "+u.version+"…").FontSize(13)
					ui.Progress(c, u.progress).FillWidth()
					ui.Text(c, fmt.Sprintf("%d%%", int(u.progress*100))).FontSize(11.5).TextColor(p.muted)
				case u.installed:
					ui.Text(c, "新版本已安装，重启 Vael 后生效。").FontSize(13)
				case u.checking:
					ui.Text(c, "正在检查更新…").FontSize(13).TextColor(p.muted)
				case u.err != "":
					ui.Text(c, "更新失败："+u.err).FontSize(13).TextColor(p.danger)
				case u.latest:
					ui.Text(c, "已是最新版本。").FontSize(13).TextColor(p.muted)
				case u.version != "":
					ui.Text(c, "新版本 "+u.version+" 可用").FontSize(13).FontWeight(600)
					if u.notes != "" {
						ui.Scroll(c).FillWidth().MaxHeight(240).Children(func() {
							a.agentMarkdown(c, p, u.notes, 12, p.text)
						})
					}
				}
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					switch {
					case u.installing:
					case u.installed:
						if ui.Button(c, "稍后").Clicked() {
							open = false
						}
						if ui.PrimaryButton(c, "立即重启").Clicked() {
							u.open, open = false, false
							mygo.App.Relaunch()
						}
					case u.version != "" && u.err == "" && !u.checking:
						if ui.Button(c, "稍后").Clicked() {
							open = false
						}
						if ui.PrimaryButton(c, "下载并安装").Clicked() {
							a.installUpdate()
						}
					case u.err != "":
						if ui.Button(c, "关闭").Clicked() {
							open = false
						}
						if ui.PrimaryButton(c, "重试").Clicked() {
							a.checkUpdates(true)
						}
					default:
						if ui.Button(c, "关闭").Clicked() {
							open = false
						}
					}
				})
			})
		})
		if !open {
			u.open = false
		}
	}
	if a.updater.notice && !a.updater.open {
		version := a.updater.version
		a.updater.notice = false
		c.AddToast(ui.Toast{
			ID:          "update",
			Title:       "发现新版本 " + version,
			Description: "在「命令 → 检查更新…」里查看并安装。",
			Action:      "查看",
			OnAction:    func() { a.update(func() { a.updater.open = true }) },
		})
	}
	if a.message != "" {
		kind := a.toastKind()
		title := "提示"
		switch kind {
		case "success":
			title = "成功"
		case "error":
			title = "错误"
		}
		c.AddToast(ui.Toast{Title: title, Description: a.message, Type: kind})
		a.message, a.messageKind = "", ""
	}
}
