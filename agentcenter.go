package main

import (
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// chatEndedPeriods are the parts the ended conversations are shown in:
// the ones of today, of the week before it, and older ones.
var chatEndedPeriods = []string{"今天", "近 7 天", "7 天前"}

type chatListItem struct {
	index   int
	tab     *chatTab
	history bool
	session acpSessionInfo
}

type chatSection struct {
	label string
	items []chatListItem
}

type chatGroup struct {
	label    string
	items    []chatListItem
	sections []chatSection
}

func (g chatGroup) count() int {
	count := len(g.items)
	for _, section := range g.sections {
		count += len(section.items)
	}
	return count
}

// agentSessionListView is the Agent panel: the conversations of the project,
// the ones that run and the ones that ended, the newest first.
func (a *app) agentSessionListView(c *ui.Context, p palette) {
	a.ensureChats()
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		if len(a.chatTabs) == 0 {
			ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
				ui.Text(c, "还没有会话").FontSize(12).TextColor(p.text)
				if quiet(c, "新建对话", false, p) {
					a.chatNew()
				}
			})
			return
		}
		ui.Row(c).FillWidth().Padding(6, 6, 2, 6).Children(func() {
			ui.TextInput(c, &a.chatListQuery).FillWidth().Height(26).Padding(2, 6).
				Placeholder("搜索会话…").Label("搜索会话")
		})
		groups := a.chatGroups()
		if len(groups) == 0 {
			ui.Text(c, "没有匹配的会话").FontSize(11).TextColor(p.muted).Padding(10, 8)
			return
		}
		ui.Scroll(c).FillWidth().FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(6).Gap(2).Children(func() {
				for _, group := range groups {
					ui.Row(c).FillWidth().Height(24).Padding(4, 6, 0, 6).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, group.label).FontSize(10).FontWeight(650).TextColor(p.muted).Grow(1)
						ui.Textf(c, "%d", group.count()).FontSize(9.5).TextColor(p.muted).FontFeatures("tnum")
					})
					for _, item := range group.items {
						a.chatListItemRow(c, p, item)
					}
					for _, section := range group.sections {
						ui.Row(c).FillWidth().Height(22).Padding(4, 6, 0, 16).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, section.label).FontSize(9.5).FontWeight(550).TextColor(p.muted).Grow(1)
							ui.Textf(c, "%d", len(section.items)).FontSize(9).TextColor(p.muted).FontFeatures("tnum")
						})
						for _, item := range section.items {
							a.chatListItemRow(c, p, item)
						}
					}
				}
			})
		})
	})
}

func (a *app) chatGroups() []chatGroup {
	var active []chatListItem
	ended := map[string][]chatListItem{}
	now := time.Now()
	query := strings.ToLower(strings.TrimSpace(a.chatListQuery))
	open := map[string]bool{}
	for i, tab := range a.chatTabs {
		if tab.state.session != "" {
			open[tab.state.session] = true
		}
		if tab.rt.pendingHistory != nil {
			open[tab.rt.pendingHistory.SessionID] = true
		}
		state := tab.state
		if i == a.chatSel {
			state = a.chatState()
		}
		if !chatMatchesQuery(tab, state, query) {
			continue
		}
		item := chatListItem{index: i, tab: tab}
		// Only a conversation the agent is working in is running; one
		// that waits, starts, or sits ready has ended its turn.
		if state.busy {
			active = append(active, item)
		} else {
			period := chatEndedPeriod(chatUpdated(tab), now)
			ended[period] = append(ended[period], item)
		}
	}
	// The sessions the agent kept of this project belong in the list too,
	// under the days they were last written.
	for _, session := range a.vaelSessions {
		if open[session.SessionID] {
			continue
		}
		if !chatSessionMatchesQuery(a, session, query) {
			continue
		}
		period := chatEndedPeriod(sessionUpdated(session), now)
		ended[period] = append(ended[period], chatListItem{
			index: -1, history: true, session: session,
		})
	}
	result := make([]chatGroup, 0, 2)
	if len(active) > 0 {
		sortChatItems(active)
		result = append(result, chatGroup{label: "进行中", items: active})
	}
	var sections []chatSection
	for _, period := range chatEndedPeriods {
		items := ended[period]
		if len(items) == 0 {
			continue
		}
		sortChatItems(items)
		sections = append(sections, chatSection{label: period, items: items})
	}
	if len(sections) > 0 {
		result = append(result, chatGroup{label: "已结束", sections: sections})
	}
	return result
}

func sortChatItems(items []chatListItem) {
	sort.SliceStable(items, func(i, j int) bool {
		left, right := chatItemUpdated(items[i]), chatItemUpdated(items[j])
		if !left.Equal(right) {
			return left.After(right)
		}
		return chatItemTitle(items[i]) < chatItemTitle(items[j])
	})
}

func chatItemUpdated(item chatListItem) time.Time {
	if item.history {
		return sessionUpdated(item.session)
	}
	return chatUpdated(item.tab)
}

func chatItemTitle(item chatListItem) string {
	if item.history {
		return item.session.Title
	}
	if item.tab == nil {
		return ""
	}
	return item.tab.title
}

func sessionUpdated(session acpSessionInfo) time.Time {
	updated, err := time.Parse(time.RFC3339, session.UpdatedAt)
	if err != nil {
		return time.Time{}
	}
	return updated
}

// chatMatchesQuery tells whether a conversation's title, agent, or words
// hold the query of the list.
func chatMatchesQuery(tab *chatTab, state chatState, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(tab.title), query) ||
		strings.Contains(strings.ToLower(tab.agent), query) {
		return true
	}
	for _, line := range state.lines {
		if strings.Contains(strings.ToLower(line.Text), query) {
			return true
		}
	}
	return false
}

// chatSessionMatchesQuery tells whether a session of the history holds
// the query of the list.
func chatSessionMatchesQuery(a *app, session acpSessionInfo, query string) bool {
	if query == "" {
		return true
	}
	for _, text := range []string{
		a.chatTitleOfSession(session), session.Title, session.Agent, session.SessionID,
	} {
		if strings.Contains(strings.ToLower(text), query) {
			return true
		}
	}
	return false
}

// chatEndedPeriod names the part of the ended conversations a time falls
// in: today, the six days before it, or older.
func chatEndedPeriod(updated, now time.Time) string {
	startOfDay := func(t time.Time) time.Time {
		year, month, day := t.Date()
		return time.Date(year, month, day, 0, 0, 0, 0, t.Location())
	}
	if updated.IsZero() {
		return "7 天前"
	}
	days := int(startOfDay(now).Sub(startOfDay(updated)).Hours() / 24)
	switch {
	case days <= 0:
		return "今天"
	case days < 7:
		return "近 7 天"
	}
	return "7 天前"
}

// chatGroupOf says where a conversation belongs: running, waiting for the
// user, a draft with no session, ready, a child session, or ended.
func chatGroupOf(tab *chatTab, state chatState) string {
	switch {
	case tab.subagent:
		return "子 Agent"
	case state.busy:
		return "进行中"
	case len(state.pending) > 0:
		return "等待输入"
	case state.session == "":
		return "草稿"
	case state.status == "已停止", state.status == "连接已断开",
		strings.Contains(state.status, "失败"), strings.Contains(state.status, "断开"):
		return "已结束"
	default:
		return "已就绪"
	}
}

func chatUpdated(tab *chatTab) time.Time {
	if tab == nil {
		return time.Time{}
	}
	updated, err := time.Parse(time.RFC3339, tab.updated)
	if err != nil {
		return time.Time{}
	}
	return updated
}

func chatTimeLabel(tab *chatTab) string {
	updated := chatUpdated(tab)
	if updated.IsZero() {
		return ""
	}
	now := time.Now()
	if updated.Year() == now.Year() && updated.YearDay() == now.YearDay() {
		return updated.Format("15:04")
	}
	if updated.Year() == now.Year() {
		return updated.Format("01-02")
	}
	return updated.Format("2006-01-02")
}

// chatListItemRow is one row of the panel, a conversation of a tab or a
// session the agent kept.
func (a *app) chatListItemRow(c *ui.Context, p palette, item chatListItem) {
	if item.history {
		a.chatHistoryRow(c, p, item)
		return
	}
	a.chatListRow(c, p, item)
}

// chatHistoryRow is a session of the agent's history that is not open:
// clicking it loads the session in a tab of its own.
func (a *app) chatHistoryRow(c *ui.Context, p palette, item chatListItem) {
	session := item.session
	title := a.chatTitleOfSession(session)
	meta := a.chatMetaOf(session.SessionID, session.Agent)
	agentName := meta.Agent
	if agentName == "" {
		agentName = session.Agent
	}
	if agentName == "" {
		agentName = a.chosenAgentName()
	}
	b := ui.ButtonBase(c).FillWidth().Height(46).Padding(4, 7).Gap(7).Radius(5).
		AlignItems(ui.Center).Label(title)
	if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		if agent := a.agentByName(agentName); agent != nil {
			a.drawAgentIcon(c, *agent, 14, p.accent)
		} else {
			ui.Icon(c, a.agentTabLogo(&chatTab{agent: agentName})).Size(14, 14).Shrink(0).TextColor(p.accent)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(11.5).FontWeight(550).TextColor(p.text).
					Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				if meta.Pinned {
					ui.Icon(c, pinIcon).Size(9, 9).Shrink(0).TextColor(p.warn)
				}
			})
			detail := agentName
			if when := sessionWhen(session.UpdatedAt); when != "" {
				detail += " · " + when
			}
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, detail).FontSize(9.5).TextColor(p.muted).Grow(1).
					MinWidth(0).SingleLine().Ellipsis("…")
				ui.Text(c, "历史").FontSize(9).TextColor(p.muted)
			})
		})
	})
	b.Tooltip(title)
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item("打开对话").Chosen() {
			a.openHistorySession(session)
		}
		label := "置顶对话"
		if meta.Pinned {
			label = "取消置顶"
		}
		if m.Item(label).Chosen() {
			a.toggleChatPin(session.SessionID, session.Agent)
		}
		if m.Item("重命名…").Chosen() {
			a.chatRename = &chatRenamePrompt{session: session.SessionID, agent: session.Agent, value: title}
		}
		if a.agentCanFork && session.SessionID != "" {
			if m.Item("分叉对话…").Chosen() {
				a.forkAgentSession(session.SessionID)
			}
		}
		m.Separator()
		if m.Item("从列表中删除").Chosen() {
			a.deleteChat(session.SessionID, session.Agent, nil)
		}
	})
	if b.Clicked() {
		a.openHistorySession(session)
	}
}

// chatListRow is one conversation of the panel: what it is, how it is
// doing, and where it works.
func (a *app) chatListRow(c *ui.Context, p palette, item chatListItem) {
	tab := item.tab
	selected := a.chatTabShown(tab)
	b := ui.ButtonBase(c).FillWidth().Height(46).Padding(4, 7).Gap(7).Radius(5).
		AlignItems(ui.Center).Label(tab.title)
	if selected {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		if agent := a.agents.Chosen(tab.agent); agent != nil {
			a.drawAgentIcon(c, *agent, 14, p.accent)
		} else {
			ui.Icon(c, a.agentTabLogo(tab)).Size(14, 14).Shrink(0).TextColor(p.accent)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tab.title).FontSize(11.5).FontWeight(550).TextColor(p.text).
					Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				if a.chatMetaOf(tab.state.session, tab.agent).Pinned {
					ui.Icon(c, pinIcon).Size(9, 9).Shrink(0).TextColor(p.warn)
				}
				if tab.subagent {
					ui.Icon(c, branchIcon).Size(9, 9).Shrink(0).TextColor(p.warn)
				}
				if tab.worktreePath != "" {
					ui.Icon(c, branchIcon).Size(9, 9).Shrink(0).TextColor(p.accent)
				}
			})
			detail := tab.agent
			if detail == "" {
				detail = a.chosenAgentName()
			}
			if when := chatTimeLabel(tab); when != "" {
				detail += " · " + when
			}
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, detail).FontSize(9.5).TextColor(p.muted).Grow(1).
					MinWidth(0).SingleLine().Ellipsis("…")
				switch chatGroupOf(tab, a.chatStateIfActive(item.index)) {
				case "进行中":
					ui.Text(c, "进行中").FontSize(9).TextColor(p.accent)
				case "等待输入":
					ui.Text(c, "等待输入").FontSize(9).TextColor(p.warn)
				case "已结束":
					ui.Text(c, "已结束").FontSize(9).TextColor(p.muted)
				}
			})
		})
	})
	b.Tooltip(tab.title)
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item("重命名对话…").Chosen() {
			a.chatRename = &chatRenamePrompt{tab: tab, session: tab.state.session, value: tab.title}
		}
		if a.agentCanFork && tab.state.session != "" {
			if m.Item("分叉对话…").Chosen() {
				a.forkAgentSession(tab.state.session)
			}
		}
		if session := tab.state.session; session != "" {
			label := "置顶对话"
			if a.chatMetaOf(session, tab.agent).Pinned {
				label = "取消置顶"
			}
			if m.Item(label).Chosen() {
				a.toggleChatPin(session, tab.agent)
			}
		}
		if m.Item("关闭对话").Chosen() {
			a.chatClose(item.index)
		}
		m.Separator()
		if m.Item("从列表中删除").Chosen() {
			a.deleteChat(tab.state.session, tab.agent, tab)
		}
	})
	if b.Clicked() {
		a.openChatCenter(item.index)
	}
}

func (a *app) chatStateIfActive(index int) chatState {
	if index == a.chatSel {
		return a.chatState()
	}
	if index >= 0 && index < len(a.chatTabs) {
		return a.chatTabs[index].state
	}
	return chatState{}
}

// openChatCenter shows a conversation in the middle of the window, in a
// tab of the editor beside the files.
func (a *app) openChatCenter(index int) {
	a.ensureChats()
	if index < 0 || index >= len(a.chatTabs) {
		return
	}
	if index != a.chatSel {
		a.chatSave()
		a.chatActivate(index)
	}
	a.rightPanel, a.rightSection = true, "agent"
	tab := a.chatActive()
	if tab == nil {
		return
	}
	a.openChatTab(tab)
}

// agentCenterView is the conversation in the middle of the window: the
// message stream, with the composer under it, or a composer alone in the
// middle of a new conversation.
func (a *app) agentCenterView(c *ui.Context, p palette) {
	tab := a.chatActive()
	if tab == nil {
		return
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Height(38).Padding(0, 16).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.edge).Children(func() {
			if agent := a.agents.Chosen(tab.agent); agent != nil {
				a.drawAgentIcon(c, *agent, 14, p.accent)
			} else {
				ui.Icon(c, agentIcon).Size(14, 14).TextColor(p.accent)
			}
			ui.Text(c, a.chatTitleOf(tab)).FontSize(12).FontWeight(650).TextColor(p.text).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if tab.worktreePath != "" {
				ui.Icon(c, branchIcon).Size(11, 11).TextColor(p.accent)
				ui.Text(c, "Worktree").FontSize(9.5).TextColor(p.muted)
			}
			if a.agentStatus != "" {
				statusColor := p.muted
				switch {
				case a.agentStatus == "已连接":
					statusColor = p.success
				case strings.Contains(a.agentStatus, "失败"), strings.Contains(a.agentStatus, "断开"):
					statusColor = p.danger
				}
				ui.Box(c).Size(6, 6).Radius(3).Background(statusColor).Shrink(0)
				ui.Text(c, a.agentStatus).FontSize(9.5).TextColor(statusColor).SingleLine().Ellipsis("…")
			}
		})
		if tab.draft && !a.agentHasUserMessage() {
			a.agentCenterStart(c, p)
			return
		}
		a.agentConversationBody(c, p)
	})
}

// agentCenterStart is a new conversation: only the composer, in the
// middle, until the user writes the first message.
func (a *app) agentCenterStart(c *ui.Context, p palette) {
	ui.Box(c).FillWidth().Grow(1).MinHeight(0).Center().Padding(18).Children(func() {
		ui.Column(c).Width(720).Gap(12).Padding(20, 22).Radius(12).
			Background(p.wash).Border(1, p.edge).Children(func() {
			ui.Row(c).FillWidth().Gap(11).AlignItems(ui.Center).Children(func() {
				if agent := a.activeAgent(); agent != nil {
					a.drawAgentIcon(c, *agent, 26, p.accent)
				} else {
					ui.Icon(c, agentIcon).Size(26, 26).TextColor(p.accent)
				}
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, "开始新对话").FontSize(15).FontWeight(650).TextColor(p.text)
					name := a.chosenAgentName()
					if name == "" {
						name = "选择一个 Agent"
					}
					detail := name + " · " + a.agentStatus
					if a.agentStatus == "" {
						detail = name
					}
					ui.Text(c, detail).FontSize(10.5).TextColor(p.muted)
				})
				if a.agentConn == nil && !a.agentStarting && !a.chatActive().subagent {
					if quiet(c, "启动 Agent", false, p) {
						a.startAgent()
					}
				}
			})
			if line := a.lastAgentError(); line != "" {
				summary := ui.Text(c, firstLine(line, 140)).FontSize(10).TextColor(p.danger).
					SingleLine().Ellipsis("…")
				summary.Tooltip(line)
			}
			a.agentComposer(c, p)
		})
	})
}

// lastAgentError is the last thing that went wrong in the conversation,
// shown as a line of its own in a new one rather than a stream of logs.
func (a *app) lastAgentError() string {
	for i := len(a.agentLines) - 1; i >= 0; i-- {
		if a.agentLines[i].Kind == "error" {
			return a.agentLines[i].Text
		}
	}
	return ""
}

// agentConversationBody is the stream of a conversation and its composer:
// what the right panel used to hold, now in the middle of the window.
func (a *app) agentConversationBody(c *ui.Context, p palette) {
	ui.Box(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c).FillWidth().FillHeight().TrackScroll(&a.agentScroll).Children(func() {
			// The stream keeps a column of its own in the middle, so that
			// prose does not run the whole width of a wide window.
			ui.Row(c).FillWidth().Justify(ui.Center).Padding(0, 24).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(880).Padding(16, 0).Gap(12).Children(func() {
					wasAgent := false
					for i := range a.agentLines {
						line := &a.agentLines[i]
						isAgent := line.Kind == "thought" || line.Kind == "tool" || line.Kind == "agent"
						if isAgent && !wasAgent {
							a.agentSender(c, p)
						}
						a.agentLineView(c, p, line, i)
						wasAgent = isAgent
					}
					if a.agentBusy {
						a.agentBusyView(c, p)
					}
				})
			})
		})
		a.agentScrollButton(c, p)
	})
	ui.Row(c).FillWidth().Justify(ui.Center).Padding(0, 24).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(880).Children(func() {
			a.agentPlanView(c, p)
			a.agentPermissionView(c, p)
		})
	})
	ui.Divider(c)
	ui.Row(c).FillWidth().Justify(ui.Center).Padding(0, 24).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(880).Children(func() {
			a.agentComposer(c, p)
		})
	})
}

// agentHasUserMessage tells whether the user has written in the
// conversation; before that, a new conversation shows only the composer,
// whatever the agent has said while starting.
func (a *app) agentHasUserMessage() bool {
	for _, line := range a.agentLines {
		if line.Kind == "you" {
			return true
		}
	}
	return false
}

// agentExecutionUpdate tells whether an update is the agent working,
// rather than the session's metadata arriving as it starts or replays.
func agentExecutionUpdate(kind string) bool {
	switch kind {
	case "agent_message_chunk", "agent_thought_chunk",
		"tool_call", "tool_call_update",
		"plan", "plan_update", "plan_removed",
		"session_message", "session_message_chunk",
		"subagent_update":
		return true
	}
	return false
}

// touchChatSession moves a conversation to the top of its group when
// something happens in it.
func (a *app) touchChatSession(session string) {
	if session == "" {
		return
	}
	now := time.Now().Format(time.RFC3339)
	for _, tab := range a.chatTabs {
		if tab.state.session == session {
			// Loading replays the old conversation: it is not new work.
			if tab.state.loading || (a.chatActive() == tab && a.agentLoading) {
				return
			}
			tab.updated = now
			if meta := a.chatMetaOf(session, tab.agent); meta.CreatedByVael {
				meta.UpdatedAt = now
				a.chats[chatMetaKey(tab.agent, session)] = meta
			}
			return
		}
	}
}
