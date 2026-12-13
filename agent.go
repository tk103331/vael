package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"vael/internal/core"
	"vael/internal/workspace"
)

// agentLine is a line of the conversation with the agent: what the user
// asked, what the agent said or thought, a tool it ran, and what the
// panel says of itself.
type agentLine struct {
	Kind string // "you", "agent", "thought", "tool", "note", "error"
	Text string
	// ID is the call of a tool, which its updates find the line by.
	ID string
	// State is how a tool is doing: pending, in_progress, completed,
	// failed.
	State string
	// Detail is what the tool gave: the words of its output, or the
	// files its diff touches.
	Detail string
	// ToolKind is what kind of tool it is: read, edit, execute, search…
	ToolKind string
	// Collapsed says what the line hides until it is clicked: the words
	// of a thought, or the detail of a tool.
	Collapsed bool
	markdown  *markdown.Options
}

// acpPending is a request of the agent that waits for the editor to say
// yes or no.
type acpPending struct {
	id  int
	ask acpPermission
}

// agentQueued is a message typed while the agent works: it waits in
// order, with the references that rode along when it was written, and
// goes as soon as the turn that runs ends.
type agentQueued struct {
	Text string
	Refs []agentRef
}

// loadAgents reads the agents the editor starts, and the one it starts by
// default.
func (a *app) loadAgents() {
	if a.agentsPath == "" {
		return
	}
	saved, err := workspace.LoadAgents(a.agentsPath)
	if err != nil {
		return
	}
	a.agents = saved
}

// saveAgents writes the agents down.
func (a *app) saveAgents() {
	if a.agentsPath == "" {
		return
	}
	a.report(workspace.SaveAgents(a.agentsPath, a.agents))
}

// newAgentSession makes a session, retrying without the editor's MCP
// server when the Agent rejects the list: some Agents validate it
// strictly, and the conversation matters more than the extra tools.
func newAgentSession(ctx context.Context, conn *acpConn, cwd string, mcpServers []any) (acpSession, bool, error) {
	var session acpSession
	err := conn.call(ctx, "session/new", map[string]any{
		"cwd": cwd, "mcpServers": mcpServers,
	}, &session)
	if err == nil || len(mcpServers) == 0 {
		return session, false, err
	}
	if retry := conn.call(ctx, "session/new", map[string]any{
		"cwd": cwd, "mcpServers": []any{},
	}, &session); retry == nil {
		return session, true, nil
	}
	return session, false, err
}

// startAgent runs the agent a conversation belongs to, and makes a session
// of it in the project. Each conversation has its own ACP instance.
func (a *app) startAgent() {
	if a.chat.rt.conn != nil || a.chat.rt.starting {
		return
	}
	a.chat.rt.failed = false
	a.ensureChats()
	tab := a.chatActive()
	name := tab.agent
	if name == "" {
		name = a.chosenAgentName()
		tab.agent = name
	}
	if name == "" {
		a.chat.state.status = "没有可用的 Agent"
		return
	}
	chosen := a.agentByName(name)
	if chosen == nil {
		a.chat.state.status = "没有可用的 Agent"
		return
	}
	a.agentChosen = name
	a.chat.rt.starting = true
	a.chat.rt.run++
	run := a.chat.rt.run
	ctx, cancel := context.WithCancel(context.Background())
	a.chat.rt.cancel = cancel
	a.chat.rt.conn = nil
	restore := tab.state.session != ""
	a.resetAgentUsage()
	a.chat.state.status = "启动中…"
	if !restore {
		a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "note", Text: "启动 " + chosen.Name + "…"})
	}
	command, projectRoot := chosen.Command, a.root
	env, defaults := maps.Clone(chosen.Env), maps.Clone(chosen.Defaults)
	worktreeBackend := a.backend
	worktreePath, worktreeBranch, worktreeBase := tab.worktreePath, tab.worktreeBranch, tab.worktreeBase
	if tab.isolated && tab.worktreePath == "" {
		a.chat.state.status = "正在创建隔离 worktree…"
	}
	connection := a.connection
	go func() {
		cwd := projectRoot
		if tab.isolated {
			if worktreePath == "" {
				var worktreeErr error
				worktreePath, worktreeBranch, worktreeBase, worktreeErr = createAgentWorktree(ctx, worktreeBackend, projectRoot, tab.id)
				if worktreeErr != nil {
					a.update(func() {
						a.chatWithTab(tab, func() {
							if run != a.chat.rt.run {
								return
							}
							a.chat.rt.starting, a.chat.state.status, a.chat.rt.cancel = false, "worktree 创建失败", nil
							a.chat.rt.failed = true
							a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: worktreeErr.Error()})
						})
					})
					cancel()
					return
				}
			}
			cwd = worktreePath
			a.update(func() {
				if tab.rt.run != run || a.chatIndexOf(tab) < 0 {
					return
				}
				tab.worktreePath, tab.worktreeBranch, tab.worktreeRoot, tab.worktreeBase = worktreePath, worktreeBranch, projectRoot, worktreeBase
				if a.bottomTab == "git" && a.gitTab == "worktrees" {
					a.refreshWorktrees()
				}
			})
		}
		handler := func(message acpMessage) { a.incomingAgent(tab, run, message) }
		var conn *acpConn
		var err error
		if connection != nil {
			var process core.Command
			process, err = connection.AgentCommand(command, env)
			if err == nil {
				conn, err = startACPProcess(ctx, exec.CommandContext(ctx, process.Program, process.Args...), handler)
			}
		} else {
			conn, err = startACP(ctx, command, env, handler)
		}
		if err != nil {
			a.update(func() {
				a.chatWithTab(tab, func() {
					if run != a.chat.rt.run {
						return
					}
					a.chat.rt.starting = false
					a.chat.state.status = "启动失败"
					a.chat.rt.failed = true
					a.chat.rt.cancel = nil
					a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: err.Error()})
					cancel()
				})
			})
			return
		}
		var init acpInitialize
		err = conn.call(ctx, "initialize", map[string]any{
			"protocolVersion": acpProtocolVersion,
			"clientCapabilities": map[string]any{
				"fs": map[string]any{"readTextFile": false, "writeTextFile": false},
				// What the editor can show: the boolean options of a
				// session, its notices, the compaction of its context,
				// the plans it keeps, and the child sessions it opens.
				"session": map[string]any{
					"configOptions": map[string]any{"boolean": map[string]any{}},
					"notices":       map[string]any{},
					"compaction":    map[string]any{},
				},
				"subagents": map[string]any{},
				"plan":      map[string]any{},
			},
			"clientInfo": map[string]any{"name": "Vael", "version": core.Version},
		}, &init)
		var session acpSession
		var withoutTools bool
		if err == nil && restore && !init.AgentCapabilities.LoadSession {
			err = fmt.Errorf("这个 Agent 不支持加载历史会话。")
		}
		if err == nil && !restore {
			mcpServers := []any{}
			// The embedded MCP server runs on the same host as the ACP Agent.
			// A local Vael executable is available here; remote Agents need a
			// separately installed Vael CLI and are left without this server.
			if connection == nil {
				if executable, executableErr := os.Executable(); executableErr == nil {
					mcpServers = append(mcpServers, map[string]any{
						"name": "vael", "command": executable,
						"args": []string{"--mcp-stdio", "--project", cwd},
						"env":  map[string]string{},
					})
				}
			}
			session, withoutTools, err = newAgentSession(ctx, conn, cwd, mcpServers)
			if err == nil && session.SessionID != "" && len(defaults) > 0 {
				session.ConfigOptions = applyAgentDefaults(ctx, conn, session.SessionID, defaults, session.ConfigOptions)
			}
		}
		a.update(func() {
			if a.chatIndexOf(tab) < 0 {
				conn.close()
				cancel()
				return
			}
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run {
					conn.close()
					return
				}
				if err != nil {
					a.chat.rt.starting = false
					a.chat.state.status = "连接失败"
					a.chat.rt.failed = true
					a.chat.rt.cancel = nil
					detail := err.Error()
					if words := conn.Errors(); words != "" {
						detail += "\n" + words
					}
					a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: detail})
					conn.close()
					cancel()
					return
				}
				a.chat.rt.starting = false
				a.chat.rt.failed = false
				a.chat.rt.conn = conn
				tab.rt.activeName = name
				tab.rt.canLoad = init.AgentCapabilities.LoadSession
				tab.rt.canList = init.canListSessions()
				tab.rt.canFork = init.canForkSessions()
				a.loadAgentSessions()
				if restore {
					a.loadAgentSession(cwd)
					return
				}
				tab.state.session = session.SessionID
				a.markChatCreated(session.SessionID, name)
				if tab.worktreePath != "" {
					meta := a.chatMetaOf(session.SessionID, name)
					meta.WorktreePath, meta.WorktreeBranch, meta.WorktreeRoot, meta.WorktreeBase = tab.worktreePath, tab.worktreeBranch, tab.worktreeRoot, tab.worktreeBase
					a.setChatMeta(session.SessionID, meta, name)
				}
				a.chat.state.config = session.ConfigOptions
				a.chat.state.modes = session.Modes.AvailableModes
				a.chat.state.modeID = session.Modes.CurrentModeID
				if session.AvailableCommands != nil {
					a.chat.state.commands = session.AvailableCommands
				}
				a.chat.state.status = "已连接"
				a.chat.rt.sessionsLoaded = false
				a.chat.state.lines = append(a.chat.state.lines,
					agentLine{Kind: "note", Text: name + " 已就绪。在项目 " + shortPath(cwd) + " 中工作。"})
				if withoutTools {
					a.chat.state.lines = append(a.chat.state.lines, agentLine{
						Kind: "note", Text: "这个 Agent 不接受编辑器的 MCP 工具，已在不带它的情况下启动。",
					})
				}
				a.flushChatOutbox(tab)
			})
		}, conn.close)
	}()
}

// ensureAgentStarted starts the agent the conversation belongs to, or the
// configured default and then the first available agent, when the panel
// opens.
func (a *app) ensureAgentStarted() {
	if tab := a.chatActive(); tab != nil && !tab.subagent && tab.agent != "" {
		a.ensureChatAgent(tab)
		return
	}
	if a.chat.rt.conn != nil || a.chat.rt.starting {
		return
	}
	chosen := a.agents.Chosen(a.agentChosen)
	if chosen == nil {
		return
	}
	a.agentChosen = chosen.Name
	a.startAgent()
}

// startAgentChoice opens a new conversation with an agent type: the
// running agent is kept when it is the same one, else it is replaced.
func (a *app) startAgentChoice(name string) {
	chosen := a.agents.Chosen(name)
	if chosen == nil {
		return
	}
	a.agentChosen = name
	a.chatNew()
	if a.chat.rt.conn == nil && !a.chat.rt.starting {
		a.startAgent()
	}
}

// chosenAgentName is the name of the agent the panel is on.
func (a *app) chosenAgentName() string {
	if chosen := a.agents.Chosen(a.agentChosen); chosen != nil {
		return chosen.Name
	}
	return ""
}

// agentNewChatButton creates a conversation, or starts another agent for
// it: the floating panel lists the agent types the settings hold.
func (a *app) agentNewChatButton(c *ui.Context, p palette) {
	b := ui.ButtonBase(c).Size(22, 22).Radius(4).Center().Label("新对话 · 选择 Agent")
	if a.agentNewOpen {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() { ui.Icon(c, plusIcon).Size(12, 12).TextColor(p.text) })
	b.Tooltip("新对话 · 选择 Agent 类型")
	if b.Clicked() {
		a.agentNewOpen = !a.agentNewOpen
	}
	ui.Popover(c, b, &a.agentNewOpen, func() { a.agentTypeMenu(c, p) })
}

// agentTypeMenu is the floating panel of the agent types.
func (a *app) agentTypeMenu(c *ui.Context, p palette) {
	ui.Column(c).Width(280).Padding(6).Gap(2).Children(func() {
		label := "新会话使用隔离 worktree"
		if a.agentIsolatedWorktree {
			label += " · 已启用"
		}
		a.agentMenuItem(c, p, branchIcon, label, func() {
			a.agentIsolatedWorktree = !a.agentIsolatedWorktree
		})
		ui.Divider(c).Margin(4, 0)
		if len(a.agents.Items) == 0 {
			ui.Text(c, "还没有配置 Agent").FontSize(11).TextColor(p.muted).Padding(6, 8)
		}
		for _, agent := range a.agents.Items {
			agent := agent
			current := agent.Name == a.chosenAgentName()
			b := ui.ButtonBase(c).FillWidth().Height(36).Padding(0, 8).Gap(8).
				Radius(5).AlignItems(ui.Center).Label("新对话 · " + agent.Name)
			if b.Hovered() {
				b.Background(p.edge)
			}
			b.Children(func() {
				a.drawAgentIcon(c, agent, 14, p.accent)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, agent.Name).FontSize(12).TextColor(p.text).SingleLine().Ellipsis("…")
					ui.Text(c, agent.Command).FontSize(9.5).TextColor(p.muted).
						Font("monospace").SingleLine().Ellipsis("…")
				})
				if current {
					ui.Icon(c, checkIcon).Size(11, 11).TextColor(p.accent)
				}
			})
			if b.Clicked() {
				a.agentNewOpen = false
				a.startAgentChoice(agent.Name)
			}
		}
		ui.Divider(c).Margin(4, 0)
		a.agentMenuItem(c, p, plusIcon, "在设置中添加…", func() {
			a.agentNewOpen = false
			a.settingsOpen, a.settingsSection = true, settingsAgent
		})
	})
}

// shortPath is the last part of a path, for the notes of the panel.
func shortPath(path string) string {
	if i := strings.LastIndexAny(path, "/\\"); i >= 0 && i+1 < len(path) {
		return path[i+1:]
	}
	return path
}

// stopAgent ends the agent, and the session with it.
func (a *app) stopAgent() {
	a.chat.rt.run++
	a.chat.rt.starting = false
	a.chat.rt.failed = false
	conn := a.chat.rt.conn
	session := a.chat.state.session
	a.chat.rt.conn, a.chat.state.session = nil, ""
	a.chat.rt.activeName = ""
	a.chat.state.historyLoading = false
	for _, child := range a.chatTabs {
		if child.parent == a.chat {
			child.parent = nil
		}
	}
	a.chat.state.busy = false
	a.chat.state.pending = nil
	a.chat.state.plan = nil
	a.chat.state.config = nil
	a.chat.state.modes = nil
	a.chat.state.modeID = ""
	a.chat.state.optionOpen = ""
	a.chat.state.commands = nil
	a.chat.state.command = ""
	a.chat.state.refs = nil
	a.resetAgentUsage()
	a.chat.state.mentionOpen = false

	a.chat.rt.sessionsLoaded = false

	a.chat.rt.canLoad = false
	a.chat.rt.canList = false
	a.chat.rt.canFork = false
	a.chat.rt.forkPending = ""
	a.chat.rt.forkUpdates = nil
	a.chat.state.loading = false
	a.chat.state.status = "已停止"
	if a.chat.rt.cancel != nil {
		a.chat.rt.cancel()
		a.chat.rt.cancel = nil
	}
	if conn == nil {
		return
	}
	if session != "" {
		_ = conn.notify("session/cancel", map[string]any{"sessionId": session})
	}
	conn.close()
}

// stopAgentFor stops the agent of a conversation of its own, whether it
// is the one showing or not.
func (a *app) stopAgentFor(tab *chatTab) {
	if tab == nil || a.chatIndexOf(tab) < 0 {
		return
	}
	a.chatWithTab(tab, a.stopAgent)
}

// incomingAgent takes what the agent says of its own accord, and what it
// asks of the editor.
func (a *app) incomingAgent(tab *chatTab, run int, message acpMessage) {
	switch message.Method {
	case "session/update":
		var update acpUpdate
		if err := json.Unmarshal(message.Params, &update); err != nil {
			return
		}
		a.update(func() {
			if run != tab.rt.run || a.chatIndexOf(tab) < 0 {
				return
			}
			target := tab
			if update.SessionID != "" && update.SessionID != tab.state.session && !(tab.rt.starting && tab.state.session == "") {
				// Only this connection's children can receive cross-session updates.
				// A loaded fork handles its own execution, but its creator can
				// still deliver the title after the fork response.
				target = nil
				for _, child := range a.chatTabs {
					if child.parent != tab || child.state.session != update.SessionID {
						continue
					}
					if child.subagent || child.rt.starting || child.state.loading || update.Update.SessionUpdate == "session_info_update" {
						target = child
						break
					}
				}
				if target == nil {
					if tab.rt.forkPending != "" {
						tab.rt.forkUpdates = append(tab.rt.forkUpdates, update)
					}
					return
				}
			}
			a.chatWithTab(target, func() {
				if agentExecutionUpdate(update.Update.SessionUpdate) {
					a.touchChatSession(target, update.SessionID)
				}
				a.applyAgentUpdate(update)
			})
		})
	case "session/request_permission":
		var ask acpPermission
		if err := json.Unmarshal(message.Params, &ask); err != nil {
			return
		}
		if message.ID == nil {
			return
		}
		id := *message.ID
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run {
					return
				}
				if ask.SessionID != "" && ask.SessionID != a.chat.state.session {
					if a.chat.rt.conn != nil {
						_ = a.chat.rt.conn.reply(id, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
					}
					return
				}
				a.queuePermission(acpPending{id: id, ask: ask})
			})
		})
	case "":
		// An answer, which nothing here waits for.
	default:
		// A request this editor does not do: tell the agent so, and let
		// it carry on.
		if message.ID == nil {
			return
		}
		id := *message.ID
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run {
					return
				}
				if a.chat.rt.conn != nil {
					_ = a.chat.rt.conn.replyError(id, -32601, "Vael 不支持 "+message.Method)
				}
			})
		})
	}
}

// applyAgentUpdate puts what the agent does into the conversation: the
// words it says, the tools it runs, the plan it keeps, and what it asks
// of the user.
func (a *app) applyAgentUpdate(update acpUpdate) {
	switch update.Update.SessionUpdate {
	case "agent_message_chunk":
		a.appendAgentLine("agent", update.Words())
	case "agent_thought_chunk":
		a.appendAgentLine("thought", update.Words())
	case "user_message_chunk":
		// The panel writes what the user said itself, except when a
		// previous session replays what they said.
		if a.chat.state.loading {
			a.appendAgentLine("you", update.Words())
		}
	case "tool_call":
		// A tool the agent takes up, which its updates then follow.
		for i := range a.chat.state.lines {
			if a.chat.state.lines[i].Kind == "tool" && a.chat.state.lines[i].ID == update.Update.ToolCallID {
				a.chat.state.lines[i].Text = toolTitle(update.Update.Title, update.Update.Kind)
				a.chat.state.lines[i].State = update.Update.Status
				a.chat.state.lines[i].ToolKind = update.Update.Kind
				return
			}
		}
		a.chat.state.lines = append(a.chat.state.lines, agentLine{
			Kind:     "tool",
			ID:       update.Update.ToolCallID,
			Text:     toolTitle(update.Update.Title, update.Update.Kind),
			State:    update.Update.Status,
			ToolKind: update.Update.Kind,
			Detail:   toolDetail(update.ToolParts(), update.Update.Locations),
		})
		a.followAgent()
	case "tool_call_update":
		for i := range a.chat.state.lines {
			line := &a.chat.state.lines[i]
			if line.Kind != "tool" || line.ID != update.Update.ToolCallID {
				continue
			}
			if update.Update.Title != "" || update.Update.Kind != "" {
				line.Text = toolTitle(update.Update.Title, update.Update.Kind)
			}
			if update.Update.Status != "" {
				line.State = update.Update.Status
			}
			if update.Update.Kind != "" {
				line.ToolKind = update.Update.Kind
			}
			if detail := toolDetail(update.ToolParts(), update.Update.Locations); detail != "" {
				line.Detail = detail
			}
			a.followAgent()
			return
		}
	case "plan":
		// The plan replaces the one before it: an agent replans as it
		// learns.
		a.chat.state.plan = update.Update.Entries
		if a.chat.state.planOpen || len(update.Update.Entries) > 0 {
			a.chat.state.planOpen = true
		}
	case "current_mode_update":
		if update.Update.CurrentModeID != "" {
			a.chat.state.modeID = update.Update.CurrentModeID
		}
	case "config_option_update":
		// The complete list of the session's selectors, as the agent
		// changed them itself.
		a.chat.state.config = update.Update.ConfigOptions
	case "available_commands_update":
		// The slash commands the agent offers. They are shown as
		// candidates as soon as "/" is typed in the composer.
		a.chat.state.commands = update.Update.AvailableCommands
	case "session_info_update":
		// The session names itself as the conversation moves on, unless
		// the user named it first.
		tab := a.chatActive()
		if title := strings.TrimSpace(update.Update.Title); title != "" && !tab.renamed {
			tab.title, tab.titled = title, true
			a.rememberChatTitle(update.SessionID, tab, title)
		}
	case "usage_update":
		// How much of the context window the session has filled, and what
		// it has spent so far.
		a.applyAgentUsage(update)
	case "notice":
		// Something the agent says to the user, outside the conversation.
		a.showAgentNotice(update)
	case "compaction_update":
		// The agent compressed the context of the session to keep going.
		a.applyAgentCompaction(update)
	case "plan_update":
		if plan := update.Update.Plan; plan != nil {
			a.chat.state.plan = plan.Entries
			if plan.Markdown != "" {
				a.chat.state.plan = []acpPlanEntry{{Content: plan.Markdown, Priority: "medium", Status: "in_progress"}}
			}
			a.chat.state.planOpen = true
		}
	case "plan_removed":
		a.chat.state.plan = nil
	case "subagent_update":
		// The agent opened a child session of its own: it gets a tab of
		// its own, as a subagent of the conversation.
		a.openSubagentTab(update)
	case "session_message":
		// A message the agent sent to another session, or one it sent to
		// this one.
		a.showSessionMessage(update, false)
	case "session_message_chunk":
		a.showSessionMessage(update, true)
	}
}

// showAgentNotice shows what the agent says to the user, as a notice
// above the window.
func (a *app) showAgentNotice(update acpUpdate) {
	title := strings.TrimSpace(update.Update.Title)
	if title == "" {
		return
	}
	text := title
	if description := strings.TrimSpace(update.Update.Description); description != "" {
		text += "：" + description
	}
	a.message = text
	switch strings.ToLower(update.Update.Severity) {
	case "warning", "warn":
		a.messageKind = "warning"
	case "error":
		a.messageKind = "error"
	default:
		a.messageKind = ""
	}
}

// applyAgentCompaction says that the agent compressed the context of the
// session, and what it kept of it.
func (a *app) applyAgentCompaction(update acpUpdate) {
	status := strings.TrimSpace(update.Update.Status)
	text := "上下文已压缩"
	switch strings.ToLower(status) {
	case "failed":
		text = "上下文压缩失败"
	case "in_progress", "pending":
		text = "正在压缩上下文"
	case "", "completed":
	default:
		text += "：" + status
	}
	if summary := compactionSummary(update.Update.Summary); summary != "" {
		text += "\n" + summary
	}
	a.appendAgentLine("note", text)
}

// compactionSummary reads what a compaction kept of the conversation.
func compactionSummary(summary []acpContent) string {
	var lines []string
	for _, block := range summary {
		if words := strings.TrimSpace(block.Reads()); words != "" {
			lines = append(lines, words)
		}
	}
	return strings.Join(lines, "\n")
}

// openSubagentTab opens the child session the agent made in a tab of its
// own, and keeps what the agent says about it there.
func (a *app) openSubagentTab(update acpUpdate) {
	session := strings.TrimSpace(update.Update.SessionID)
	if session == "" {
		return
	}
	title := strings.TrimSpace(update.Update.Title)
	if title == "" {
		title = "子 Agent"
	}
	state := strings.TrimSpace(update.Update.State)
	a.ensureChats()
	for _, tab := range a.chatTabs {
		if !tab.subagent || tab.parent != a.chat || tab.state.session != session {
			continue
		}
		if title != "" {
			tab.title, tab.titled = title, true
		}
		tab.subState = state
		return
	}
	now := time.Now().Format(time.RFC3339)
	tab := &chatTab{id: a.nextChatID(), title: title, agent: a.chatActive().agent, parent: a.chat, titled: true, updated: now,
		subagent: true, subState: state}
	tab.state = blankChatState()
	tab.state.session, tab.state.status = session, "子 Agent"
	a.chatTabs = append(a.chatTabs, tab)
	a.sortChatTabs()
}

// showSessionMessage shows a message the agent sent to another session,
// or one it sent to this one, in the conversation it belongs to.
func (a *app) showSessionMessage(update acpUpdate, chunk bool) {
	sender, recipient := update.Update.SenderSessionID, update.Update.RecipientSessionID
	text := ""
	if chunk {
		var block acpContent
		if len(update.Update.Content) > 0 {
			_ = json.Unmarshal(update.Update.Content, &block)
		}
		text = block.Reads()
	} else {
		var blocks []acpContent
		if len(update.Update.Content) > 0 {
			_ = json.Unmarshal(update.Update.Content, &blocks)
		}
		var lines []string
		for _, block := range blocks {
			if words := strings.TrimSpace(block.Reads()); words != "" {
				lines = append(lines, words)
			}
		}
		text = strings.Join(lines, "\n")
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	// The message goes from one session to another: the panel says which
	// way it went.
	other := recipient
	arrow := "→"
	if sender != "" && sender != a.chat.state.session {
		other, arrow = sender, "←"
	}
	name := a.chatNameOfSession(other)
	if arrow == "→" {
		a.appendAgentLine("relay", "→ "+name+"："+text)
	} else {
		a.appendAgentLine("relay", "← "+name+"："+text)
	}
}

// chatNameOfSession is the name of a session, as the panel knows it.
func (a *app) chatNameOfSession(session string) string {
	if session == "" {
		return "另一个会话"
	}
	if tab := a.chatForSession(a.chatActive().agent, session); tab != nil && strings.TrimSpace(tab.title) != "" {
		return tab.title
	}
	return shortSessionID(session)
}

// applyAgentUsage takes the context window and the cost of the session,
// warns once as the window fills, and keeps the usage of the tab it
// belongs to.
func (a *app) applyAgentUsage(update acpUpdate) {
	if update.Update.Size <= 0 {
		return
	}
	a.chat.state.used, a.chat.state.size = update.Update.Used, update.Update.Size
	if cost := update.Update.Cost; cost != nil {
		a.chat.state.cost, a.chat.state.costCurrency = cost.Amount, cost.Currency
	}
	percent := a.agentUsagePercent()
	switch {
	case percent >= 90 && !a.chat.state.usageWarned:
		a.chat.state.usageWarned = true
		a.message = fmt.Sprintf("上下文已用 %d%%，建议新建会话或让 Agent 压缩。", percent)
		a.messageKind = "warning"
	case percent < 80:
		a.chat.state.usageWarned = false
	}
}

// toolDetail reads what a tool gave: the words of its output, and the
// files its diff touches.
func toolDetail(parts []acpToolContent, locations []acpLocation) string {
	var lines []string
	for _, part := range parts {
		switch part.Type {
		case "content":
			if part.Content != nil {
				if words := strings.TrimSpace(part.Content.Reads()); words != "" {
					lines = append(lines, firstLines(words, 3))
				}
			}
		case "diff":
			if part.Path != "" {
				lines = append(lines, "修改 "+shortPath(part.Path))
			}
		case "terminal":
			if part.Terminal != "" {
				lines = append(lines, "在终端中运行")
			}
		}
	}
	for _, at := range locations {
		if at.Path != "" {
			line := "涉及 " + shortPath(at.Path)
			if at.Line != nil {
				line += ":" + strconv.Itoa(*at.Line)
			}
			lines = append(lines, line)
		}
	}
	return strings.Join(dedupe(lines), "\n")
}

// firstLines keeps the first n lines of words.
func firstLines(words string, n int) string {
	parts := strings.Split(strings.TrimSpace(words), "\n")
	if len(parts) > n {
		parts = append(parts[:n], "…")
	}
	return strings.Join(parts, "\n")
}

// dedupe keeps the first of each line.
func dedupe(lines []string) []string {
	seen := map[string]bool{}
	kept := lines[:0]
	for _, line := range lines {
		if seen[line] {
			continue
		}
		seen[line] = true
		kept = append(kept, line)
	}
	return kept
}

// toolTitle is what a tool of the agent is called.
func toolTitle(title, kind string) string {
	if strings.TrimSpace(title) != "" {
		return title
	}
	if kind != "" {
		return kind
	}
	return "工具"
}

// toolStatus is a status of a tool of the agent in words.
func toolStatus(status string) string {
	switch status {
	case "completed":
		return "已完成"
	case "failed":
		return "失败"
	case "in_progress":
		return "进行中"
	case "pending":
		return "等待中"
	}
	return status
}

// appendAgentLine adds to the conversation, keeping the chunks of one
// answer together.
func (a *app) appendAgentLine(kind, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if n := len(a.chat.state.lines); n > 0 && a.chat.state.lines[n-1].Kind == kind {
		a.chat.state.lines[n-1].Text += text
		a.followAgent()
		return
	}
	a.chat.state.lines = append(a.chat.state.lines, agentLine{
		Kind: kind, Text: text,
		// What the agent thought is folded away once it is done; the
		// line in progress shows, as the words come.
		Collapsed: kind == "thought",
	})
	a.followAgent()
}

// followAgent keeps the conversation at its end, unless the user scrolled
// away from it, as a chat does while the agent talks.
func (a *app) followAgent() {
	if a.chat.state.scroll.MaxY <= 0 || a.chat.state.scroll.Y >= a.chat.state.scroll.MaxY-40 {
		a.chat.state.scroll.Y = math.MaxFloat32
	}
}

// sendToAgent asks the agent what the box holds.
func (a *app) sendToAgent() {
	a.sendAgentText(a.chat.state.input)
}

// sendAgentText asks the agent what the words say, as the box and the
// text area do. While a turn runs the message waits in the queue instead,
// as the conversation keeps taking what the user types.
func (a *app) sendAgentText(text string) {
	text = strings.TrimSpace(text)
	refs := a.chat.state.refs
	if text == "" && len(refs) == 0 {
		return
	}
	if a.chat.rt.conn == nil || a.chat.state.session == "" || a.chat.state.loading {
		if a.agents.Chosen(a.agentChosen) == nil {
			a.chat.state.lines = append(a.chat.state.lines, agentLine{
				Kind: "note", Text: "还没有可用的 Agent：先在设置里添加一个。",
			})
			if tab := a.chatActive(); tab != nil {
				tab.draft = false
			}
			return
		}
		// The agent is not there yet: start it, and keep what the user
		// wrote for the moment its session exists.
		tab := a.chatActive()
		a.clearAgentComposer()
		a.markChatActivity(tab)
		tab.outbox = append(tab.outbox, agentQueued{Text: text, Refs: refs})
		a.chat.rt.failed = false
		a.ensureChatAgent(tab)
		return
	}
	if a.chat.state.busy {
		a.chat.state.queue = append(a.chat.state.queue, agentQueued{Text: text, Refs: refs})
		a.clearAgentComposer()
		return
	}
	a.clearAgentComposer()
	a.sendAgentMessage(text, refs)
}

// clearAgentComposer empties the box once its message went, or joined
// the queue.
func (a *app) clearAgentComposer() {
	a.chat.state.input, a.chat.state.refs, a.chat.state.command = "", nil, ""
	a.chat.state.mentionOpen, a.chat.state.dismissed = false, ""
	a.chat.state.caret, a.chat.state.caretPending = 0, -1
}

// sendAgentMessage starts a turn of the session that runs with a message
// and the references it carries. The caller has taken them from the box.
func (a *app) sendAgentMessage(text string, refs []agentRef) {
	if tab := a.chatActive(); tab != nil {
		a.markChatActivity(tab)
		tab.draft = false
	}
	if a.chat.rt.conn == nil || a.chat.state.session == "" {
		return
	}
	prompt := a.agentPromptBlocksWith(text, refs)
	shown := text
	if shown == "" {
		shown = "（图片）"
	}
	a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "you", Text: shown})
	a.chat.state.busy = true
	a.followAgent()
	a.chatSyncTitle()
	tab := a.chatActive()
	run, conn, session := a.chat.rt.run, a.chat.rt.conn, a.chat.state.session
	a.rememberChatTitle(session, tab, tab.title)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		defer cancel()
		var result acpPromptResult
		err := conn.call(ctx, "session/prompt", map[string]any{
			"sessionId": session,
			"prompt":    prompt,
		}, &result)
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run || conn != a.chat.rt.conn || session != a.chat.state.session {
					return
				}
				a.chat.state.busy = false
				if err != nil {
					a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: err.Error()})
				} else {
					switch result.StopReason {
					case "cancelled":
						a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "note", Text: "本轮已取消。"})
					case "input_required":
						a.chat.state.lines = append(a.chat.state.lines, agentLine{
							Kind: "note", Text: "Agent 需要你的补充：直接回答即可。",
						})
					case "refusal":
						a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "note", Text: "Agent 拒绝了这个请求。"})
					}
				}
				// The messages that waited for this turn go now, in order.
				a.flushAgentQueue()
				if err == nil && result.StopReason != "cancelled" && !a.chat.state.busy {
					a.notifyAgentDone()
				}
			})
		})
	}()
}

// notifyAgentDone says the agent finished a turn, when the window is not
// in front, as a desktop notification; a click brings the window back.
func (a *app) notifyAgentDone() {
	if !a.notifyAgent || a.win == nil || a.win.IsFocused() {
		return
	}
	title := "Agent 完成了这一轮"
	if tab := a.chatActive(); tab != nil && strings.TrimSpace(tab.title) != "" {
		title = tab.title + " · 完成"
	}
	body := "回到 Vael 继续对话。"
	for i := len(a.chat.state.lines) - 1; i >= 0; i-- {
		if a.chat.state.lines[i].Kind == "agent" {
			if words := strings.TrimSpace(a.chat.state.lines[i].Text); words != "" {
				body = firstLines(words, 2)
			}
			break
		}
	}
	note := mygo.NewNotification(mygo.NotificationOptions{
		ID:    "vael-agent-" + a.chat.state.session,
		Title: title,
		Body:  body,
		Group: "vael-agent",
	})
	go func() { _ = note.Show() }()
}

// flushAgentQueue starts the next message that waited while the agent
// worked, if one waits and no turn runs.
func (a *app) flushAgentQueue() {
	if a.chat.state.busy || len(a.chat.state.queue) == 0 {
		return
	}
	if a.chat.rt.conn == nil || a.chat.state.session == "" {
		return
	}
	item := a.chat.state.queue[0]
	a.chat.state.queue = a.chat.state.queue[1:]
	a.sendAgentMessage(item.Text, item.Refs)
}

// flushChatOutbox sends what the user wrote while the agent of a
// conversation was still starting, in order, as soon as its session is
// there.
func (a *app) flushChatOutbox(tab *chatTab) {
	if tab == nil || len(tab.outbox) == 0 {
		return
	}
	if a.chat.rt.conn == nil || a.chat.state.session == "" {
		return
	}
	items := tab.outbox
	tab.outbox = nil
	for _, item := range items {
		if a.chat.state.busy {
			a.chat.state.queue = append(a.chat.state.queue, item)
			continue
		}
		a.sendAgentMessage(item.Text, item.Refs)
	}
}

// steerAgent says a waiting message now: it goes to the front of the
// queue, and the turn that runs is cancelled, so that the agent reads it
// as soon as it stops.
func (a *app) steerAgent(index int) {
	if index < 0 || index >= len(a.chat.state.queue) {
		return
	}
	item := a.chat.state.queue[index]
	a.chat.state.queue = append(a.chat.state.queue[:index], a.chat.state.queue[index+1:]...)
	a.chat.state.queue = append([]agentQueued{item}, a.chat.state.queue...)
	if !a.chat.state.busy {
		a.flushAgentQueue()
		return
	}
	a.cancelAgentPrompt()
}

// editQueuedAgent takes a waiting message back to the box, with its
// references, so that it can be changed before it goes.
func (a *app) editQueuedAgent(index int) {
	if index < 0 || index >= len(a.chat.state.queue) {
		return
	}
	item := a.chat.state.queue[index]
	a.chat.state.queue = append(a.chat.state.queue[:index], a.chat.state.queue[index+1:]...)
	switch {
	case item.Text == "":
		// Only the references were waiting.
	case a.chat.state.input == "":
		a.chat.state.input = item.Text
	default:
		a.chat.state.input = strings.TrimRight(a.chat.state.input, "\n") + "\n" + item.Text
	}
	a.chat.state.refs = append(a.chat.state.refs, item.Refs...)
	a.chat.state.caretPending = len([]rune(a.chat.state.input))
}

// queuePermission puts a request of the agent in line, or answers it at
// once when the user said this kind of tool is always allowed.
func (a *app) queuePermission(pending acpPending) {
	ask := pending.ask
	key := permissionKey(ask)
	if option, ok := a.chat.state.allowed[key]; ok {
		if a.chat.rt.conn != nil {
			_ = a.chat.rt.conn.reply(pending.id, map[string]any{
				"outcome": map[string]any{"outcome": "selected", "optionId": option},
			})
			a.chat.state.lines = append(a.chat.state.lines, agentLine{
				Kind: "note", Text: "已允许（此前选择了总是允许）：" + toolTitle(ask.ToolCall.Title, ask.ToolCall.Kind),
			})
			a.followAgent()
		}
		return
	}
	if option, ok := a.chat.state.denied[key]; ok {
		if a.chat.rt.conn != nil {
			_ = a.chat.rt.conn.reply(pending.id, map[string]any{
				"outcome": map[string]any{"outcome": "selected", "optionId": option},
			})
			a.chat.state.lines = append(a.chat.state.lines, agentLine{
				Kind: "note", Text: "已拒绝（此前选择了总是拒绝）：" + toolTitle(ask.ToolCall.Title, ask.ToolCall.Kind),
			})
			a.followAgent()
		}
		return
	}
	a.chat.state.pending = append(a.chat.state.pending, pending)
}

// permissionKey is what a request of the agent is remembered by when the
// user allows it always.
func permissionKey(ask acpPermission) string {
	if ask.ToolCall.Kind != "" {
		return ask.ToolCall.Kind
	}
	return ask.ToolCall.Title
}

// answerAgent says yes or no to what the agent asked, and lets the next
// question in line show.
func (a *app) answerAgent(option acpPermissionOption) {
	if len(a.chat.state.pending) == 0 {
		return
	}
	pending := a.chat.state.pending[0]
	a.chat.state.pending = a.chat.state.pending[1:]
	title := toolTitle(pending.ask.ToolCall.Title, pending.ask.ToolCall.Kind)
	if strings.HasPrefix(option.Kind, "allow") {
		if option.Kind == "allow_always" && a.chat.rt.conn != nil {
			if a.chat.state.allowed == nil {
				a.chat.state.allowed = map[string]string{}
			}
			a.chat.state.allowed[permissionKey(pending.ask)] = option.OptionID
		}
		a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "note", Text: "已允许：" + title})
	} else {
		if option.Kind == "reject_always" && a.chat.rt.conn != nil {
			if a.chat.state.denied == nil {
				a.chat.state.denied = map[string]string{}
			}
			a.chat.state.denied[permissionKey(pending.ask)] = option.OptionID
		}
		a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "note", Text: "已拒绝：" + title})
	}
	a.followAgent()
	if a.chat.rt.conn == nil {
		return
	}
	_ = a.chat.rt.conn.reply(pending.id, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": option.OptionID},
	})
}

// agentView is the panel of the right that holds the conversation with
// the agent, and the box to ask it something.
func (a *app) agentView(c *ui.Context, p palette) {
	a.agentSessionListView(c, p)
}

// agentMenuItem is a choice of the agent menu.
func (a *app) agentMenuItem(c *ui.Context, p palette, icon *ui.SVG, text string, fn func()) {
	b := ui.ButtonBase(c).FillWidth().Height(28).Padding(0, 8).Gap(8).Radius(5).
		AlignItems(ui.Center).Label(text)
	if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(p.muted)
		ui.Text(c, text).FontSize(12).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
	})
	if b.Clicked() {
		fn()
	}
}

// restartAgentSession makes a new session of the agent that runs, so that
// it starts the project afresh.
func (a *app) restartAgentSession() {
	if a.chat.rt.conn == nil || a.chat.rt.starting {
		return
	}
	a.ensureChats()
	tab := a.chatActive()
	conn, projectRoot := a.chat.rt.conn, a.root
	backend, defaults := a.backend, maps.Clone(a.agentDefaults(tab.agent))
	worktreePath, worktreeBranch, worktreeBase := tab.worktreePath, tab.worktreeBranch, tab.worktreeBase
	connection := a.connection
	run := a.chat.rt.run
	a.chat.rt.starting = true
	a.chat.rt.failed = false
	a.chat.state.session = ""
	a.resetAgentUsage()
	a.chat.state.status = "新建会话中…"
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		cwd := projectRoot
		if tab.isolated {
			if worktreePath == "" {
				var worktreeErr error
				worktreePath, worktreeBranch, worktreeBase, worktreeErr = createAgentWorktree(ctx, backend, projectRoot, tab.id)
				if worktreeErr != nil {
					a.update(func() {
						a.chatWithTab(tab, func() {
							if run == a.chat.rt.run && a.chat.rt.conn == conn {
								a.chat.rt.starting = false
								a.chat.rt.failed = true
								a.chat.state.status = "worktree 创建失败"
								a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: worktreeErr.Error()})
							}
						})
					})
					return
				}
			}
			cwd = worktreePath
			a.update(func() {
				if tab.rt.run != run || a.chatIndexOf(tab) < 0 {
					return
				}
				tab.worktreePath, tab.worktreeBranch, tab.worktreeRoot, tab.worktreeBase = worktreePath, worktreeBranch, projectRoot, worktreeBase
				if a.bottomTab == "git" && a.gitTab == "worktrees" {
					a.refreshWorktrees()
				}
			})
		}
		mcpServers := []any{}
		if connection == nil {
			if executable, executableErr := os.Executable(); executableErr == nil {
				mcpServers = append(mcpServers, map[string]any{
					"name": "vael", "command": executable,
					"args": []string{"--mcp-stdio", "--project", cwd},
					"env":  map[string]string{},
				})
			}
		}
		var session acpSession
		var withoutTools bool
		session, withoutTools, err := newAgentSession(ctx, conn, cwd, mcpServers)
		if err == nil && session.SessionID != "" {
			if len(defaults) > 0 {
				session.ConfigOptions = applyAgentDefaults(ctx, conn, session.SessionID, defaults, session.ConfigOptions)
			}
		}
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run || a.chat.rt.conn != conn {
					return
				}
				if err != nil {
					a.chat.rt.starting = false
					a.chat.rt.failed = true
					a.chat.state.status = "新建会话失败"
					a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: err.Error()})
					return
				}
				a.chat.rt.starting = false
				a.chat.rt.failed = false
				tab.worktreePath, tab.worktreeBranch, tab.worktreeRoot, tab.worktreeBase = worktreePath, worktreeBranch, projectRoot, worktreeBase
				if worktreePath != "" && a.bottomTab == "git" && a.gitTab == "worktrees" {
					a.refreshWorktrees()
				}
				a.chat.state.session = session.SessionID
				a.markChatCreated(session.SessionID, tab.agent)
				if worktreePath != "" {
					meta := a.chatMetaOf(session.SessionID, tab.agent)
					meta.WorktreePath, meta.WorktreeBranch, meta.WorktreeRoot, meta.WorktreeBase = worktreePath, worktreeBranch, projectRoot, worktreeBase
					a.setChatMeta(session.SessionID, meta, tab.agent)
				}
				a.chat.state.config = session.ConfigOptions
				a.chat.state.modes = session.Modes.AvailableModes
				a.chat.state.modeID = session.Modes.CurrentModeID
				if session.AvailableCommands != nil {
					a.chat.state.commands = session.AvailableCommands
				}
				a.chat.state.status = "已连接"
				a.chat.rt.sessionsLoaded = false
				a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "note", Text: "已开始新的会话。"})
				if withoutTools {
					a.chat.state.lines = append(a.chat.state.lines, agentLine{
						Kind: "note", Text: "这个 Agent 不接受编辑器的 MCP 工具，已在不带它的情况下启动。",
					})
				}
				a.flushChatOutbox(tab)
			})
		})
	}()
}

// forkAgentSession makes a new session from the one the user chose, and
// opens it in a tab of its own: the conversation before the fork stays as
// it was.
func (a *app) forkAgentSession(source string) {
	if a.chat.rt.conn == nil || source == "" {
		a.message = "先启动 Agent，再分叉会话。"
		return
	}
	if !a.chat.rt.canFork {
		a.message = "这个 Agent 不支持分叉会话（session/fork）。"
		return
	}
	if a.chat.rt.forkPending != "" {
		return
	}
	parent := a.chatActive()
	name := "新会话"
	if tab := a.chatForSession(parent.agent, source); tab != nil && strings.TrimSpace(tab.title) != "" {
		name = tab.title
	}
	a.chat.rt.forkPending = source
	run, conn := a.chat.rt.run, a.chat.rt.conn
	cwd := a.root
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	go func() {
		defer cancel()
		var session acpSession
		err := conn.call(ctx, "session/fork", map[string]any{
			"sessionId": source, "cwd": cwd, "mcpServers": []any{},
		}, &session)
		a.update(func() {
			if a.chatIndexOf(parent) < 0 || run != parent.rt.run || parent.rt.conn != conn {
				return
			}
			parent.rt.forkPending = ""
			if err != nil || session.SessionID == "" {
				parent.rt.forkUpdates = nil
				if err == nil {
					err = fmt.Errorf("Agent 未返回会话 ID")
				}
				a.message, a.messageKind = "分叉失败："+err.Error(), "error"
				return
			}
			a.openForkedChat(parent, name, session)
		})
	}()
}

// openForkedChat is the tab of a session the agent forked from another
// one: it holds the new session, its selectors, and a note of where it
// came from.
func (a *app) openForkedChat(parent *chatTab, name string, session acpSession) {
	updates := parent.rt.forkUpdates
	parent.rt.forkUpdates = nil
	state := blankChatState()
	state.session, state.status = session.SessionID, "已连接"
	state.config = session.ConfigOptions
	state.modes = session.Modes.AvailableModes
	state.modeID = session.Modes.CurrentModeID
	if session.AvailableCommands != nil {
		state.commands = session.AvailableCommands
	}
	state.lines = append(state.lines, agentLine{Kind: "note", Text: "已从「" + name + "」分叉出新会话。"})
	tab := &chatTab{id: a.nextChatID(), title: "分叉：" + name, agent: parent.agent, parent: parent,
		updated: time.Now().Format(time.RFC3339), state: state}
	a.chatTabs = append(a.chatTabs, tab)
	a.chatSelect(len(a.chatTabs) - 1)
	a.markChatCreated(session.SessionID, tab.agent)
	a.openChatTab(tab)
	// What the agent said about the fork before it had a tab goes here.
	for _, update := range updates {
		if update.SessionID == session.SessionID {
			a.applyAgentUpdate(update)
		}
	}
	a.followAgent()
}

// cancelAgentPrompt ends the turn that runs.
func (a *app) cancelAgentPrompt() {
	if a.chat.rt.conn == nil || a.chat.state.session == "" {
		return
	}
	_ = a.chat.rt.conn.notify("session/cancel", map[string]any{"sessionId": a.chat.state.session})
	// The requests the agent asked are answered as cancelled, so that it
	// does not wait on them.
	for _, pending := range a.chat.state.pending {
		_ = a.chat.rt.conn.reply(pending.id, map[string]any{
			"outcome": map[string]any{"outcome": "cancelled"},
		})
	}
	a.chat.state.pending = nil
}

// agentEmptyView says what the panel does, before anything runs.
func (a *app) agentEmptyView(c *ui.Context, p palette) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if agent := a.activeAgent(); agent != nil {
			a.drawAgentIcon(c, *agent, 26, p.accent)
		} else {
			ui.Icon(c, agentIcon).Size(26, 26).TextColor(p.accent)
		}
		ui.Text(c, "让 Agent 读取项目、修改代码、运行命令。").FontSize(12).TextColor(p.text)
	})
	ui.Text(c, "Agent 通过 ACP（Agent Client Protocol）启动：选一个 Agent，点 ▶ 启动，"+
		"它会在此项目里开会话。").FontSize(11).TextColor(p.muted)
	ui.Text(c, "在设置中可以接入 ACP Registry 里的 Agent，或用自己的启动命令。").FontSize(11).TextColor(p.muted)
	if chosen := a.agents.Chosen(a.agentChosen); chosen != nil {
		ui.Text(c, "当前："+chosen.Name+" · "+chosen.Command).FontSize(10.5).
			TextColor(p.muted).Font("monospace")
	}
}

// agentLineView is one line of the conversation: a bubble of the user,
// the words of the agent, what it thought, or the tool it ran.
func (a *app) agentLineView(c *ui.Context, p palette, line *agentLine, index int) {
	switch line.Kind {
	case "note", "error":
		color := p.muted
		if line.Kind == "error" {
			color = p.danger
			ui.Column(c).FillWidth().Padding(8, 10).Radius(6).Background(p.wash).
				Children(func() {
					ui.Text(c, line.Text).FontSize(10.5).TextColor(color)
				})
			return
		}
		ui.Text(c, line.Text).FontSize(10.5).TextColor(color)
	case "relay":
		// A message that went from this session to another one, or came
		// from it.
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Width(2).FillHeight().Background(p.edge).Shrink(0)
			a.agentMarkdownLine(c, p, line, 10.5, false, p.muted)
		})
	case "tool":
		a.agentToolView(c, p, line)
	case "thought":
		a.agentThoughtView(c, p, line, index)
	case "you":
		a.agentMessageView(c, p, line, true, false)
	default:
		a.agentMessageView(c, p, line, false, a.chat.state.busy && index == len(a.chat.state.lines)-1)
	}
}

// agentSender is the mark at the top of what the agent says, before its
// thought, tools and words. The user's words are on the other side.
func (a *app) agentSender(c *ui.Context, p palette) {
	ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
		name := "Agent"
		if agent := a.activeAgent(); agent != nil {
			a.drawAgentIcon(c, *agent, 13, p.muted)
			name = agent.Name
		} else {
			ui.Icon(c, agentIcon).Size(13, 13).TextColor(p.muted)
		}
		ui.Text(c, name).FontSize(10).FontWeight(650).TextColor(p.muted)
	})
}

// agentThoughtView is what the agent thought before it answered: a folded
// line, which shows as it comes, until it is done or clicked.
func (a *app) agentThoughtView(c *ui.Context, p palette, line *agentLine, index int) {
	// The thought in progress shows while the agent is busy; once it is
	// done, it folds away unless the user opened it.
	open := !line.Collapsed
	if a.chat.state.busy && index == len(a.chat.state.lines)-1 {
		open = true
	}
	ui.Column(c).FillWidth().BorderWidth(0, 0, 0, 2).BorderColor(p.edge).
		Padding(2, 8).Gap(3).Children(func() {
		header := ui.ButtonBase(c).FillWidth().Height(20).Gap(4).AlignItems(ui.Center).Label("思考过程")
		if header.Hovered() {
			header.Background(p.edge)
		}
		header.Children(func() {
			icon := chevronDownIcon
			if !open {
				icon = chevronRightIcon
			}
			ui.Icon(c, icon).Size(8, 8).TextColor(p.muted)
			ui.Text(c, "过程").FontSize(10).TextColor(p.muted)
			ui.Textf(c, "%d 字", len([]rune(line.Text))).FontSize(9).TextColor(p.muted)
			if !open {
				ui.Text(c, firstLine(line.Text, 80)).FontSize(9.5).TextColor(p.muted).Grow(1).
					SingleLine().Ellipsis("…")
			}
		})
		if header.Clicked() {
			line.Collapsed = !line.Collapsed
		}
		if open {
			a.agentMarkdownLine(c, p, line, 10.5, a.chat.state.busy && index == len(a.chat.state.lines)-1, p.muted)
		}
	})
}

// agentToolView is a tool the agent ran: what it was, how it did, and what
// it gave.
func (a *app) agentToolView(c *ui.Context, p palette, line *agentLine) {
	hasDetail := strings.TrimSpace(line.Detail) != ""
	ui.Column(c).FillWidth().Background(p.wash).Radius(5).Padding(5, 8).Gap(2).Children(func() {
		header := ui.ButtonBase(c).FillWidth().Height(22).Gap(5).AlignItems(ui.Center).Label(line.Text)
		if header.Hovered() {
			header.Background(p.edge)
		}
		header.Children(func() {
			ui.Icon(c, toolKindIcon(line.ToolKind)).Size(11, 11).TextColor(p.muted)
			ui.Text(c, line.Text).FontSize(11).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
			if status := toolStatus(line.State); status != "" {
				color := p.muted
				switch line.State {
				case "completed":
					color = p.success
				case "failed":
					color = p.danger
				case "in_progress":
					color = p.accent
				}
				ui.Text(c, status).FontSize(9).TextColor(color)
			}
			if hasDetail {
				icon := chevronDownIcon
				if line.Collapsed {
					icon = chevronRightIcon
				}
				ui.Icon(c, icon).Size(8, 8).TextColor(p.muted)
			}
		})
		if header.Clicked() && hasDetail {
			line.Collapsed = !line.Collapsed
		}
		if hasDetail && !line.Collapsed {
			for _, row := range strings.Split(line.Detail, "\n") {
				ui.Text(c, row).FontSize(9.5).TextColor(p.muted).Font("monospace").
					LineHeight(1.4).Padding(0, 0, 0, 16)
			}
		}
	})
}

// toolKindIcon is the mark of a kind of tool, as the protocol names it.
func toolKindIcon(kind string) *ui.SVG {
	switch kind {
	case "read":
		return fileIcon
	case "edit":
		return pencilIcon
	case "delete":
		return trashIcon
	case "move":
		return filesIcon
	case "search":
		return searchIcon
	case "execute":
		return terminalIcon
	case "think":
		return agentIcon
	case "fetch":
		return globeIcon
	case "switch_mode":
		return repeatIcon
	}
	return taskIcon
}

// agentMessageView is what the user or the agent said, the user's in a
// bubble at the right, the agent's as running text.
func (a *app) agentMessageView(c *ui.Context, p palette, line *agentLine, mine, streaming bool) {
	if !mine {
		a.agentMarkdownLine(c, p, line, 11.5, streaming, p.text)
		return
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			ui.Box(c).Grow(1)
			ui.Text(c, "你").FontSize(10).FontWeight(650).TextColor(p.muted)
		})
		ui.Row(c).FillWidth().Children(func() {
			ui.Box(c).Grow(1)
			ui.Box(c).MaxWidthPercent(88).Padding(8, 10).Radius(6).
				Background(p.edge).Children(func() {
				a.agentMarkdownLine(c, p, line, 11.5, false, p.text)
			})
		})
	})
}

// agentMarkdown draws what the agent says: its prose, its lists, and its
// code, which stands apart in a block of its own.
func (a *app) agentMarkdown(c *ui.Context, p palette, text string, size float32, color ui.Color) {
	options := &markdown.Options{Theme: &markdown.Theme{FontSize: size, Text: color}}
	if options.Theme.Text == (ui.Color{}) {
		options.Theme.Text = p.text
	}
	a.agentMarkdownWithOptions(c, text, size, options, false)
}

func (a *app) agentMarkdownLine(c *ui.Context, p palette, line *agentLine, size float32, streaming bool, color ui.Color) {
	if line.markdown == nil {
		line.markdown = &markdown.Options{Theme: &markdown.Theme{FontSize: size, Text: color}}
	}
	line.markdown.Theme.FontSize = size
	line.markdown.Theme.Text = color
	a.agentMarkdownWithOptions(c, line.Text, size, line.markdown, streaming)
}

func (a *app) agentMarkdownWithOptions(c *ui.Context, text string, size float32, options *markdown.Options, streaming bool) {
	if options == nil {
		options = &markdown.Options{Theme: &markdown.Theme{FontSize: size}}
	}
	if options.Theme == nil {
		options.Theme = &markdown.Theme{FontSize: size}
	}
	options.Theme.FontSize = size
	options.WrapCode = true
	if streaming {
		markdown.Stream(c, text, options).FillWidth()
	} else {
		markdown.View(c, text, options).FillWidth()
	}
}

// agentBlock is a part of what the agent says: its words, or code.
type agentBlock struct {
	code bool
	lang string
	text string
}

// splitAgentText cuts what the agent says into prose and fenced code.
func splitAgentText(text string) []agentBlock {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var blocks []agentBlock
	var prose []string
	flush := func() {
		if len(prose) > 0 {
			blocks = append(blocks, agentBlock{text: strings.Join(prose, "\n")})
			prose = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		if fence := strings.TrimSpace(lines[i]); strings.HasPrefix(fence, "```") {
			flush()
			lang := strings.TrimSpace(strings.TrimPrefix(fence, "```"))
			var code []string
			for i++; i < len(lines); i++ {
				if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
					break
				}
				code = append(code, lines[i])
			}
			blocks = append(blocks, agentBlock{code: true, lang: lang, text: strings.Join(code, "\n")})
			continue
		}
		prose = append(prose, lines[i])
	}
	flush()
	return blocks
}

// agentSpans reads the words of a message: `code` in a monospace chip, and
// **bold** heavy.
func agentSpans(text string, size float32, color ui.Color, p palette) []ui.Span {
	var spans []ui.Span
	plain := func(part string) {
		for len(part) > 0 {
			open := strings.Index(part, "**")
			if open < 0 {
				spans = append(spans, ui.Span{Text: part, Size: size, Color: color})
				return
			}
			close := strings.Index(part[open+2:], "**")
			if close < 0 {
				spans = append(spans, ui.Span{Text: part, Size: size, Color: color})
				return
			}
			if open > 0 {
				spans = append(spans, ui.Span{Text: part[:open], Size: size, Color: color})
			}
			spans = append(spans, ui.Span{
				Text: part[open+2 : open+2+close], Size: size, Color: color, Weight: 650,
			})
			part = part[open+2+close+2:]
		}
	}
	for len(text) > 0 {
		at := strings.IndexByte(text, '`')
		if at < 0 {
			plain(text)
			break
		}
		if at > 0 {
			plain(text[:at])
		}
		rest := text[at+1:]
		close := strings.IndexByte(rest, '`')
		if close < 0 {
			plain(text[at:])
			break
		}
		if code := rest[:close]; code != "" {
			spans = append(spans, ui.Span{
				Text: code, Size: size - 0.5, Font: "monospace", Color: color,
				Background: p.wash, Radius: 3, PaddingX: 3,
			})
		}
		text = rest[close+1:]
	}
	return spans
}

// agentScrollButton goes back to the end of the conversation, floating
// over it when the user has scrolled away.
func (a *app) agentScrollButton(c *ui.Context, p palette) {
	if a.chat.state.scroll.MaxY <= 0 || a.chat.state.scroll.Y >= a.chat.state.scroll.MaxY-24 {
		return
	}
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(10).Height(28).Justify(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Size(28, 28).Radius(14).
			Center().Label("回到底部").Background(p.card).Border(1, p.edge)
		if b.Hovered() {
			b.Background(p.edge)
		}
		b.Children(func() {
			ui.Icon(c, arrowDownIcon).Size(13, 13).TextColor(p.text)
		})
		b.Tooltip("回到底部")
		if b.Clicked() {
			a.chat.state.scroll.ScrollTo(a.chat.state.scroll.X, math.MaxFloat32, ui.Smooth)
		}
	})
}

// agentBusyView says what the agent is doing, after the last line.
func (a *app) agentBusyView(c *ui.Context, p palette) {
	label := "正在回答…"
	if n := len(a.chat.state.lines); n > 0 {
		last := a.chat.state.lines[n-1]
		switch {
		case last.Kind == "thought":
			label = "正在思考…"
		case last.Kind == "tool" && (last.State == "pending" || last.State == "in_progress"):
			label = "正在运行工具…"
		}
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(p.accent)
		ui.Text(c, label).FontSize(10).TextColor(p.muted)
	})
}

// agentMark is how a step of the agent's work does: a dot, a tick, or a
// cross.
func (a *app) agentMark(c *ui.Context, p palette, state string) {
	switch state {
	case "completed":
		ui.Icon(c, checkIcon).Size(11, 11).TextColor(p.success)
	case "failed":
		ui.Icon(c, xIcon).Size(11, 11).TextColor(p.danger)
	case "in_progress":
		ui.Box(c).Size(7, 7).Radius(3.5).Background(p.accent)
	default:
		ui.Box(c).Size(7, 7).Radius(3.5).Border(1, p.muted)
	}
}

// agentPlanView is the plan the agent keeps for its work, above the box
// that asks it something.
func (a *app) agentPlanView(c *ui.Context, p palette) {
	if len(a.chat.state.plan) == 0 {
		return
	}
	done := 0
	for _, entry := range a.chat.state.plan {
		if entry.Status == "completed" {
			done++
		}
	}
	ui.Column(c).FillWidth().Padding(0, 10).Gap(3).Children(func() {
		header := ui.ButtonBase(c).FillWidth().Height(24).Gap(5).AlignItems(ui.Center).Radius(4).Label("任务")
		if header.Hovered() {
			header.Background(p.edge)
		}
		header.Children(func() {
			icon := chevronDownIcon
			if !a.chat.state.planOpen {
				icon = chevronRightIcon
			}
			ui.Icon(c, icon).Size(9, 9).TextColor(p.muted)
			ui.Text(c, "任务").FontSize(11).FontWeight(650).TextColor(p.text)
			ui.Textf(c, "%d/%d", done, len(a.chat.state.plan)).FontSize(9.5).
				TextColor(p.muted).FontFeatures("tnum").Grow(1)
		})
		if header.Clicked() {
			a.chat.state.planOpen = !a.chat.state.planOpen
		}
		if !a.chat.state.planOpen {
			return
		}
		ui.Scroll(c).FillWidth().MaxHeight(160).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for _, entry := range a.chat.state.plan {
					entry := entry
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						a.agentMark(c, p, entry.Status)
						color := p.text
						if entry.Status == "completed" {
							color = p.muted
						}
						ui.Text(c, entry.Content).FontSize(11).TextColor(color).
							Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					})
				}
			})
		})
	})
}

// agentPermissionView asks what the agent asked to do, and waits for the
// answer the agent offered.
func (a *app) agentPermissionView(c *ui.Context, p palette) {
	if len(a.chat.state.pending) == 0 {
		return
	}
	ask := a.chat.state.pending[0].ask
	ui.Column(c).FillWidth().Padding(8, 10).Gap(5).Background(p.warnSoft).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, toolKindIcon(ask.ToolCall.Kind)).Size(12, 12).TextColor(p.warn)
			ui.Text(c, "Agent 请求允许："+toolTitle(ask.ToolCall.Title, ask.ToolCall.Kind)).
				FontSize(11).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
		})
		if command := permissionCommand(ask.ToolCall.RawInput); command != "" {
			ui.Text(c, firstLines(command, 3)).FontSize(9.5).TextColor(p.muted).
				Font("monospace").Padding(0, 0, 0, 16)
		}
		ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
			for _, option := range ask.Options {
				option := option
				switch {
				case option.Kind == "allow_once":
					if ui.PrimaryButton(c, option.Name).Clicked() {
						a.answerAgent(option)
					}
				case strings.HasPrefix(option.Kind, "allow"):
					if ui.Button(c, option.Name).Clicked() {
						a.answerAgent(option)
					}
				default:
					if quiet(c, option.Name, false, p) {
						a.answerAgent(option)
					}
				}
			}
		})
		if len(a.chat.state.pending) > 1 {
			ui.Textf(c, "Agent 还在等你回答另外 %d 个请求。", len(a.chat.state.pending)-1).
				FontSize(9.5).TextColor(p.muted)
		} else {
			ui.Text(c, "Agent 在这一步等你回答。").
				FontSize(9.5).TextColor(p.muted)
		}
	})
}

// permissionCommand is the command a permission asks for, when it holds
// one: agents put it in rawInput, as words or a field.
func permissionCommand(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var words string
	if json.Unmarshal(raw, &words) == nil {
		return strings.TrimSpace(words)
	}
	var body struct {
		Command string `json:"command"`
		Cmd     string `json:"cmd"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	if body.Command != "" {
		return body.Command
	}
	return body.Cmd
}

// agentComposer is the box that asks the agent something: its session's
// selectors, the words, and the send that ends them. The send and the stop
// are one button inside the box, whose mark says which it is.
func (a *app) agentComposer(c *ui.Context, p palette) {
	// A child session the agent opened is its own: the panel shows what
	// happens there, and the user does not write in it.
	if tab := a.chatActive(); tab != nil && tab.subagent {
		a.agentSubagentComposer(c, p, tab)
		return
	}
	ui.Column(c).FillWidth().Padding(8).Gap(4).Children(func() {
		if len(a.chat.state.config) > 0 || len(a.chat.state.modes) > 0 {
			a.agentConfigBar(c, p)
		}
		a.agentQueueChips(c, p)
		a.agentRefChips(c, p)
		// The box sits in a box of its own, so that the button can float
		// in its corner: two lines to write in, up to six as the words
		// grow, with room on the right for the button. Pictures pasted
		// into it, or dropped on it, ride with the message.
		var input ui.Element
		box := ui.Box(c).FillWidth()
		box.Children(func() {
			input = ui.TextArea(c, &a.chat.state.input).FillWidth().Lines(2, 6).MinHeight(46).
				Padding(6, 40, 6, 8).Placeholder("询问 Agent… @ 引用文件 / 使用命令").Label("Agent 输入")
			input.OnPaste(func(text string) bool {
				data := c.Services().ReadClipboardData(transfer.PNG)
				if len(data.Items()) == 0 {
					return false
				}
				png, err := data.Read(transfer.PNG)
				if err != nil || len(png) == 0 {
					return false
				}
				a.update(func() { a.addAgentImage(png, "剪贴板图片") })
				return true
			})
			input.OnTextKey(func(k ui.TextKey) bool {
				if a.chat.state.mentionOpen && (k.Key == ui.KeyDown || k.Key == ui.KeyUp) {
					if candidates := a.agentCandidates(); len(candidates) > 0 {
						if k.Key == ui.KeyDown && a.agentMentionSelected < len(candidates)-1 {
							a.agentMentionSelected++
						} else if k.Key == ui.KeyUp && a.agentMentionSelected > 0 {
							a.agentMentionSelected--
						}
						a.agentCompletionList.ScrollIntoView(a.agentMentionSelected)
						return true
					}
				}
				if k.Key == ui.KeyEnter && k.Mods == 0 && a.chat.state.mentionOpen {
					if candidates := a.agentCandidates(); len(candidates) > 0 {
						selected := max(0, min(a.agentMentionSelected, len(candidates)-1))
						a.chooseAgentCandidate(candidates[selected])
						k.SetText("")
						return true
					}
				}
				// Enter sends, or joins the queue while the agent works;
				// Shift+Enter breaks the line.
				if k.Key != ui.KeyEnter || k.Mods != 0 {
					return false
				}
				text := k.Text()
				hadRefs := len(a.chat.state.refs) > 0
				a.sendAgentText(text)
				if strings.TrimSpace(text) != "" || hadRefs {
					k.SetText("")
				}
				return true
			})
			a.agentSendButton(c, p)
		})
		if files := box.DroppedFiles(); len(files) > 0 {
			a.attachAgentImages(files)
		}
		if box.FileDragOver() {
			box.Border(1, p.accent)
		}
		_, caret := input.TextSelection()
		a.chat.state.caret = caret
		if a.chat.state.caretPending >= 0 {
			input.SetTextSelection(a.chat.state.caretPending, a.chat.state.caretPending)
			a.chat.state.caret = a.chat.state.caretPending
			a.chat.state.caretPending = -1
		}
		a.updateAgentToken()
		a.agentCompletion(c, p, input)
		hint := "Enter 发送 · Shift+Enter 换行 · @ 引用文件 · / 命令 · 粘贴图片"
		switch {
		case a.chat.state.busy:
			hint = "正在工作… Enter 加入队列 · 点右下角停止"
			if len(a.chat.state.queue) > 0 {
				hint = "正在工作… 队列里的消息在完成后依次发送"
			}
		case a.chat.rt.starting:
			hint = "正在启动 Agent… 现在发送的消息会在连接后送出"
		case a.chat.rt.conn == nil:
			hint = "发送即启动 Agent · Shift+Enter 换行 · @ 引用文件 · / 命令"
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, hint).FontSize(9.5).TextColor(p.muted).Grow(1).SingleLine().Ellipsis("…")
			a.agentUsageView(c, p)
		})
	})
}

// agentSubagentComposer is what stands in for the box of a child session:
// the child works on what the main agent asked it, and the panel only
// shows how it goes.
func (a *app) agentSubagentComposer(c *ui.Context, p palette, tab *chatTab) {
	state := "空闲"
	switch strings.ToLower(tab.subState) {
	case "running":
		state = "工作中"
	case "requires_action":
		state = "等待主 Agent"
	case "idle":
		state = "空闲"
	}
	ui.Column(c).FillWidth().Padding(10, 8).Gap(4).Background(p.wash).Radius(6).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, branchIcon).Size(12, 12).TextColor(p.warn)
			ui.Text(c, "子 Agent 会话").FontSize(10.5).FontWeight(650).TextColor(p.text)
			ui.Box(c).Grow(1)
			ui.Text(c, state).FontSize(9.5).TextColor(p.muted)
		})
		ui.Text(c, "这个会话由主 Agent 驱动，这里只看它做了什么。").FontSize(9.5).TextColor(p.muted)
	})
}

// agentSendButton is the send of the composer, and the stop of the turn
// that runs: one button, whose mark says which it is.
func (a *app) agentSendButton(c *ui.Context, p palette) {
	busy := a.chat.state.busy
	ready := strings.TrimSpace(a.chat.state.input) != "" || len(a.chat.state.refs) > 0
	enabled := busy || ready
	icon, tip := arrowUpIcon, "发送"
	if busy {
		icon, tip = stopIcon, "停止"
	}
	b := ui.ButtonBase(c).Absolute().Right(6).Bottom(6).Size(26, 26).Radius(13).
		Center().Label(tip)
	theme := c.Theme()
	switch {
	case !enabled:
		b.Background(p.edge)
	case b.Hovered():
		b.Background(theme.AccentHover)
	default:
		b.Background(theme.Accent)
	}
	b.Children(func() {
		color := p.muted
		if enabled {
			color = theme.AccentText
		}
		ui.Icon(c, icon).Size(13, 13).TextColor(color)
	})
	b.Tooltip(tip)
	if enabled && b.Clicked() {
		if busy {
			a.cancelAgentPrompt()
			return
		}
		a.sendToAgent()
	}
}
