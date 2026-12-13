package main

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The sessions an agent knows about, as ACP names them: the button in the
// bar lists them with session/list, and a click loads one with session/load
// if the agent supports it.
// https://agentclientprotocol.com/protocol/v1/session-list

// agentImportButton brings sessions an agent knows into the list: the
// ones Vael did not make are not listed until they are imported.
func (a *app) agentImportButton(c *ui.Context, p palette) {
	wasOpen := a.agentImportOpen
	b := ui.ButtonBase(c).Size(24, 24).Radius(4).Center().Label("导入会话")
	if wasOpen {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() { ui.Icon(c, downloadIcon).Size(13, 13).TextColor(p.muted) })
	b.Tooltip("导入会话")
	if b.Clicked() {
		a.agentImportOpen = !a.agentImportOpen
		if a.agentImportOpen {
			a.openImportAgent()
		}
	}
	ui.Popover(c, b, &a.agentImportOpen, func() { a.agentImportMenu(c, p) })
	// Closing the panel keeps the agent it started: the next opening reads
	// the sessions it already holds instead of starting it again.
}

// openImportAgent chooses the agent of the import list: the one of the
// conversation showing, or the one the settings chose.
func (a *app) openImportAgent() {
	if a.agentByName(a.agentImportName) == nil {
		a.agentImportName = a.chat.rt.activeName
		if a.agentByName(a.agentImportName) == nil {
			a.agentImportName = a.chosenAgentName()
		}
	}
	// A failed start waits for an explicit refresh, not every menu opening.
	if a.importErr == "" {
		a.startImportAgent(a.agentImportName)
	}
}

// chooseImportAgent reads the sessions of another agent, in an ACP
// instance of its own, so the import never touches a conversation.
func (a *app) chooseImportAgent(name string) {
	a.agentImportAgentMenu = false
	a.startImportAgent(name)
}

// Only a live probe can be reused. Opening the menu while it was probing
// may be the first chance to attach the completed process.
func (a *app) startImportAgent(name string) {
	if a.agentByName(name) == nil {
		return
	}
	probe := a.agentProbes[name]
	if name == a.agentImportName && probe != nil {
		if a.importConn != nil && a.importConn == probe.conn && !a.importConn.Closed() {
			return
		}
		if a.importStarting && probe.loading {
			return
		}
	}
	a.stopImportAgent()
	a.agentImportName = name
	a.importQuery = ""
	if probe != nil && probe.conn != nil && !probe.conn.Closed() {
		a.attachImportProbe(name)
		return
	}
	a.importStarting, a.importLoading = true, true
	a.probeAgent(name)
}

// stopImportAgent lets go of the import list; the ACP process itself
// stays cached with the probe that started it.
func (a *app) stopImportAgent() {
	a.importRun++
	a.importConn = nil
	a.importStarting, a.importLoading = false, false
	a.importErr = ""
	a.importCanList = false
	a.importSessions = nil
	a.agentImportAgentMenu = false
}

// loadImportSessions asks the import agent for its sessions again.
func (a *app) loadImportSessions() {
	if a.importConn == nil || a.importConn.Closed() {
		if !a.importStarting && a.agentImportName != "" {
			a.startImportAgent(a.agentImportName)
		}
		return
	}
	if !a.importCanList || a.importLoading {
		return
	}
	a.loadImportSessionsWith(a.importConn, a.importRun, a.root)
}

// listSessions reads all pages under one deadline. The caller owns the
// connection and decides whether the result is still current.
func (conn *acpConn) listSessions(cwd, agent string) ([]acpSessionInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var sessions []acpSessionInfo
	cursor := ""
	for page := 0; page < 1000; page++ {
		params := map[string]any{"cwd": cwd}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var list acpSessionList
		if err := conn.call(ctx, "session/list", params, &list); err != nil {
			return nil, err
		}
		for i := range list.Sessions {
			list.Sessions[i].Agent = agent
		}
		sessions = append(sessions, list.Sessions...)
		if list.Next == "" || list.Next == cursor {
			break
		}
		cursor = list.Next
	}
	return sessions, nil
}

func (a *app) loadImportSessionsWith(conn *acpConn, run int, cwd string) {
	a.importLoading = true
	a.importErr = ""
	agent := a.agentImportName
	go func() {
		sessions, err := conn.listSessions(cwd, agent)
		a.update(func() {
			if run != a.importRun {
				return
			}
			a.importLoading = false
			if err != nil {
				a.importErr = "读取失败：" + err.Error()
				return
			}
			a.importSessions = sessions
		})
	}()
}

// agentImportMenu lists the sessions an agent knows that Vael does not
// manage yet; importing one adds it to the list.
func (a *app) agentImportMenu(c *ui.Context, p palette) {
	ui.Column(c).Width(360).Padding(6).Gap(2).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, "导入会话").FontSize(11.5).FontWeight(650).TextColor(p.text).Grow(1)
			if quiet(c, "刷新", false, p) {
				a.loadImportSessions()
			}
		})
		if len(a.agents.Items) == 0 {
			ui.Text(c, "还没有配置 Agent").FontSize(10).TextColor(p.muted).Padding(4, 4)
			return
		}
		a.agentImportAgentSelector(c, p)
		switch {
		case a.importStarting:
			ui.Text(c, "正在启动 "+a.agentImportName+"…").FontSize(10).TextColor(p.muted).Padding(4, 4)
		case a.importErr != "":
			ui.Text(c, a.importErr).FontSize(10).TextColor(p.danger).Padding(4, 4)
		case a.importLoading:
			ui.Text(c, "读取中…").FontSize(10).TextColor(p.muted).Padding(4, 4)
		case !a.importCanList:
			ui.Text(c, "这个 Agent 不支持列出会话（session/list）。").
				FontSize(10).TextColor(p.muted).Padding(4, 4)
		case len(a.importSessions) == 0:
			ui.Text(c, "Agent 没有可导入的会话。").FontSize(10).TextColor(p.muted).Padding(4, 4)
		default:
			ui.TextInput(c, &a.importQuery).FillWidth().Height(26).Padding(2, 6).
				Placeholder("搜索会话…").Label("搜索导入会话")
			sessions := filterImportSessions(a.importSessions, a.importQuery)
			if len(sessions) == 0 {
				ui.Text(c, "没有匹配的会话").FontSize(10).TextColor(p.muted).Padding(4, 4)
				return
			}
			ui.Scroll(c).FillWidth().MaxHeight(340).Children(func() {
				ui.Column(c).FillWidth().Gap(1).Children(func() {
					for _, session := range sessions {
						a.agentImportRow(c, p, session)
					}
				})
			})
		}
	})
}

// filterImportSessions keeps the sessions whose title, ID, or Agent holds
// the query.
func filterImportSessions(sessions []acpSessionInfo, query string) []acpSessionInfo {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return sessions
	}
	filtered := make([]acpSessionInfo, 0, len(sessions))
	for _, session := range sessions {
		if strings.Contains(strings.ToLower(session.Title), query) ||
			strings.Contains(strings.ToLower(session.SessionID), query) ||
			strings.Contains(strings.ToLower(shortSessionID(session.SessionID)), query) ||
			strings.Contains(strings.ToLower(session.Agent), query) {
			filtered = append(filtered, session)
		}
	}
	return filtered
}

// agentImportAgentSelector chooses whose sessions the import list shows.
func (a *app) agentImportAgentSelector(c *ui.Context, p palette) {
	label := "选择 Agent"
	if chosen := a.agents.Chosen(a.agentImportName); chosen != nil {
		label = "Agent：" + chosen.Name
	}
	b := ui.ButtonBase(c).FillWidth().Height(28).Padding(0, 8).Gap(6).
		Radius(5).AlignItems(ui.Center).Label(label)
	if a.agentImportAgentMenu {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		if chosen := a.agents.Chosen(a.agentImportName); chosen != nil {
			a.drawAgentIcon(c, *chosen, 13, p.muted)
		} else {
			ui.Icon(c, agentIcon).Size(13, 13).TextColor(p.muted)
		}
		ui.Text(c, label).FontSize(11).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
		ui.Icon(c, chevronDownIcon).Size(9, 9).TextColor(p.muted)
	})
	if b.Clicked() {
		a.agentImportAgentMenu = !a.agentImportAgentMenu
	}
	ui.Popover(c, b, &a.agentImportAgentMenu, func() {
		ui.Column(c).Width(240).Padding(6).Gap(2).Children(func() {
			for _, agent := range a.agents.Items {
				agent := agent
				row := ui.ButtonBase(c).FillWidth().Height(30).Padding(0, 8).Gap(6).
					Radius(5).AlignItems(ui.Center).Label("导入 " + agent.Name)
				if row.Hovered() {
					row.Background(p.edge)
				}
				row.Children(func() {
					a.drawAgentIcon(c, agent, 12, p.accent)
					ui.Text(c, agent.Name).FontSize(11).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
					if agent.Name == a.agentImportName {
						ui.Icon(c, checkIcon).Size(10, 10).TextColor(p.accent)
					}
				})
				if row.Clicked() {
					a.chooseImportAgent(agent.Name)
				}
			}
		})
	})
}

func (a *app) agentImportRow(c *ui.Context, p palette, session acpSessionInfo) {
	meta := a.chatMetaOf(session.SessionID, session.Agent)
	ui.Row(c).FillWidth().Height(38).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			title := strings.TrimSpace(session.Title)
			if title == "" {
				title = shortSessionID(session.SessionID)
			}
			ui.Text(c, title).FontSize(11).TextColor(p.text).SingleLine().Ellipsis("…")
			ui.Text(c, shortSessionID(session.SessionID)+" · "+sessionWhen(session.UpdatedAt)).
				FontSize(9).TextColor(p.muted).SingleLine().Ellipsis("…")
		})
		if meta.CreatedByVael {
			ui.Text(c, "已导入").FontSize(9.5).TextColor(p.muted)
		} else if quiet(c, "导入", false, p) {
			a.importAgentSession(session)
		}
	})
}

func (a *app) importAgentSession(session acpSessionInfo) {
	agent := session.Agent
	if agent == "" {
		agent = a.agentImportName
	}
	if agent == "" {
		agent = a.chat.rt.activeName
	}
	meta := a.chatMetaOf(session.SessionID, agent)
	meta.Agent = agent
	meta.SessionID = session.SessionID
	meta.CreatedByVael = true
	if meta.ID == "" {
		meta.ID = a.nextChatID()
	}
	if meta.Title == "" {
		meta.Title = strings.TrimSpace(session.Title)
	}
	meta.UpdatedAt = session.UpdatedAt
	a.setChatMeta(session.SessionID, meta, agent)
	// The list shows every conversation Vael made or imported, whichever
	// agent it belongs to; the metadata holds the ones the current ACP
	// instance does not list.
	a.reindexVaelSessions(nil)
}

// sortSessions puts the newest conversation first; sessions of the same
// moment keep one order, as the list behind them is a map.
func sortSessions(sessions []acpSessionInfo) {
	sort.SliceStable(sessions, func(i, j int) bool {
		if sessions[i].UpdatedAt != sessions[j].UpdatedAt {
			return sessions[i].UpdatedAt > sessions[j].UpdatedAt
		}
		return sessions[i].SessionID < sessions[j].SessionID
	})
}

// loadAgentSessions asks the agent for the sessions of this project.
func (a *app) loadAgentSessions() {
	if !a.chat.rt.canList || a.chat.rt.conn == nil || a.chat.state.historyLoading {
		return
	}
	tab := a.chatActive()
	a.chat.state.historyLoading = true
	conn, run, cwd := a.chat.rt.conn, a.chat.rt.run, a.root
	agent := a.chat.rt.activeName
	if agent == "" {
		agent = a.chosenAgentName()
	}
	go func() {
		sessions, err := conn.listSessions(cwd, agent)
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run {
					return
				}
				a.chat.state.historyLoading = false
				a.chat.rt.sessionsLoaded = true
				// A failed background refresh leaves the persisted list intact.
				if err == nil {
					a.reindexVaelSessions(sessions)
				}
			})
		})
	}()
}

// A history tab already knows its identity before its connection starts.
// Replay into that same tab, preserving any note or early updates from a fork.
func (a *app) loadAgentSession(cwd string) {
	tab := a.chatActive()
	conn, run, id := tab.rt.conn, tab.rt.run, tab.state.session
	tab.state.loading = true
	tab.state.status = "加载会话中…"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var loaded acpSession
		err := conn.call(ctx, "session/load", map[string]any{
			"sessionId":  id,
			"cwd":        cwd,
			"mcpServers": []any{},
		}, &loaded)
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != tab.rt.run || conn != tab.rt.conn || id != tab.state.session {
					return
				}
				tab.state.loading = false
				if err != nil {
					a.stopAgent()
					tab.state.session = id
					tab.rt.failed = true
					tab.state.status = "加载失败"
					tab.state.lines = append(tab.state.lines, agentLine{Kind: "error", Text: err.Error()})
					return
				}
				if loaded.SessionID != "" {
					tab.state.session = loaded.SessionID
				}
				a.chat.state.config = loaded.ConfigOptions
				a.chat.state.modes = loaded.Modes.AvailableModes
				a.chat.state.modeID = loaded.Modes.CurrentModeID
				if loaded.AvailableCommands != nil {
					a.chat.state.commands = loaded.AvailableCommands
				}
				a.chat.state.status = "已连接"
				a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "note", Text: "已加载会话：" + tab.title})
				a.followAgent()
				a.flushChatOutbox(tab)
			})
		})
	}()
}

// shortSessionID is a session's ID in a row, without making it the whole
// row: sessions are long tokens.
func shortSessionID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:8] + "…" + id[len(id)-4:]
}

// sessionWhen is when a session was last written, in short words.
func sessionWhen(updated string) string {
	if updated == "" {
		return ""
	}
	if at, err := time.Parse(time.RFC3339, updated); err == nil {
		since := time.Since(at)
		switch {
		case since < time.Minute:
			return "刚刚"
		case since < time.Hour:
			return itoa(int(since.Minutes())) + " 分钟前"
		case since < 24*time.Hour:
			return itoa(int(since.Hours())) + " 小时前"
		case since < 7*24*time.Hour:
			return itoa(int(since.Hours()/24)) + " 天前"
		}
		return at.Format("2006-01-02")
	}
	if len(updated) > 16 {
		return strings.ReplaceAll(updated[:16], "T", " ")
	}
	return updated
}
