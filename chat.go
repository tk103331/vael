package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Conversations live in tabs: the panel lists them, and each one is also a
// tab of the editor beside the files. The fields on app hold the chosen
// tab's state, so the agent code keeps working unchanged; switching a tab
// saves and loads them together.

type chatTab struct {
	id             string
	title          string
	agent          string
	updated        string
	isolated       bool
	worktreePath   string
	worktreeBranch string
	worktreeRoot   string
	worktreeBase   string
	// titled says the title is the session's own, from the agent or from
	// the user's rename; the panel then leaves it alone.
	titled bool
	// renamed says the user named it, so the agent's title does not
	// replace it.
	renamed bool
	// subagent says this tab is the child session the agent opened, and
	// subState what that child is doing.
	subagent bool
	subState string
	// draft marks a conversation the user has not written in yet: it shows
	// the composer alone, in the middle, until the first message.
	draft bool
	// outbox holds what the user sent while the agent was still starting;
	// the messages go once the session exists.
	outbox []agentQueued
	// rt is the ACP connection and what belongs to it: every conversation
	// runs its own agent, so switching a tab keeps the other one alive.
	rt    chatRuntime
	state chatState
}

// chatRuntime is what a conversation keeps of its own ACP instance: the
// process, the session it runs, and what that agent can do.
type chatRuntime struct {
	conn              *acpConn
	cancel            context.CancelFunc
	starting          bool
	failed            bool
	run               int
	activeName        string
	canLoad           bool
	canList           bool
	canFork           bool
	pendingHistory    *acpSessionInfo
	pendingKeep       bool
	sessionsLoaded    bool
	availableSessions []acpSessionInfo
	forkPending       string
	forkUpdates       []acpUpdate
}

type chatState struct {
	session, status             string
	lines                       []agentLine
	input                       string
	busy                        bool
	pending                     []acpPending
	plan                        []acpPlanEntry
	planOpen                    bool
	config                      []acpConfigOption
	modes                       []acpMode
	modeID                      string
	sessions                    []acpSessionInfo
	historyOpen, historyLoading bool
	historyErr                  string
	optionOpen                  string
	scroll                      ui.ScrollState
	allowed, denied             map[string]string
	loading                     bool
	commands                    []acpAvailableCommand
	refs                        []agentRef
	queue                       []agentQueued
	used, size                  int64
	cost                        float64
	costCurrency                string
	usageWarned                 bool
	command                     string
	mentionOpen                 bool
	mentionQuery                string
	mentionDir                  bool
	dismissed                   string
	caret                       int
	caretPending                int
}

func (a *app) ensureChats() {
	if len(a.chatTabs) > 0 {
		if a.chatSel < 0 || a.chatSel >= len(a.chatTabs) {
			a.chatSel = len(a.chatTabs) - 1
		}
		return
	}
	tab := &chatTab{id: a.nextChatID(), title: "新对话", agent: a.chosenAgentName(),
		updated: time.Now().Format(time.RFC3339), state: a.chatState(), draft: true}
	a.chatTabs = []*chatTab{tab}
	a.chatSel = 0
	a.chatSyncTitle()
}

func (a *app) nextChatID() string {
	a.chatSeq++
	return fmt.Sprintf("chat-%d", a.chatSeq)
}

func (a *app) chatState() chatState {
	return chatState{
		session: a.agentSession, status: a.agentStatus, lines: a.agentLines,
		input: a.agentInput, busy: a.agentBusy, pending: a.agentPending,
		plan: a.agentPlan, planOpen: a.agentPlanOpen, config: a.agentConfig,
		modes: a.agentModes, modeID: a.agentModeID, sessions: a.agentSessions,
		historyOpen: a.agentHistoryOpen, historyLoading: a.agentHistoryLoading,
		historyErr: a.agentHistoryErr, optionOpen: a.agentOptionOpen,
		scroll: a.agentScroll, allowed: a.agentAllowed, denied: a.agentDenied,
		loading: a.agentLoading, commands: a.agentCommands, refs: a.agentRefs,
		queue:        a.agentQueue,
		used:         a.agentUsed,
		size:         a.agentSize,
		cost:         a.agentCost,
		costCurrency: a.agentCostCurrency,
		usageWarned:  a.agentUsageWarned,
		command:      a.agentCommand, mentionOpen: a.agentMentionOpen,
		mentionQuery: a.agentMentionQuery, mentionDir: a.agentMentionDir,
		dismissed: a.agentMentionDismissed, caret: a.agentCaret,
		caretPending: a.agentCaretPending,
	}
}

func (a *app) setChatState(s chatState) {
	a.agentSession, a.agentStatus, a.agentLines = s.session, s.status, s.lines
	a.agentInput, a.agentBusy, a.agentPending = s.input, s.busy, s.pending
	a.agentPlan, a.agentPlanOpen, a.agentConfig = s.plan, s.planOpen, s.config
	a.agentModes, a.agentModeID = s.modes, s.modeID
	a.agentSessions, a.agentHistoryOpen, a.agentHistoryLoading = s.sessions, s.historyOpen, s.historyLoading
	a.agentHistoryErr, a.agentOptionOpen, a.agentScroll = s.historyErr, s.optionOpen, s.scroll
	a.agentAllowed, a.agentDenied, a.agentLoading = s.allowed, s.denied, s.loading
	a.agentCommands, a.agentRefs, a.agentCommand = s.commands, s.refs, s.command
	a.agentQueue = s.queue
	a.agentUsed, a.agentSize = s.used, s.size
	a.agentCost, a.agentCostCurrency, a.agentUsageWarned = s.cost, s.costCurrency, s.usageWarned
	a.agentMentionOpen, a.agentMentionQuery, a.agentMentionDir = s.mentionOpen, s.mentionQuery, s.mentionDir
	a.agentMentionDismissed, a.agentCaret, a.agentCaretPending = s.dismissed, s.caret, s.caretPending
}

// chatSaveRuntime keeps the ACP instance a conversation runs with it.
func (a *app) chatSaveRuntime(tab *chatTab) {
	tab.rt = chatRuntime{
		conn: a.agentConn, cancel: a.agentCancel, starting: a.agentStarting,
		failed: a.agentFailed, run: a.agentRun, activeName: a.agentActiveName,
		canLoad: a.agentCanLoad, canList: a.agentCanList, canFork: a.agentCanFork,
		pendingHistory: a.agentPendingHistory, sessionsLoaded: a.agentSessionsLoaded,
		pendingKeep:       a.agentPendingKeep,
		availableSessions: a.agentAvailableSessions,
		forkPending:       a.forkPending, forkUpdates: a.forkUpdates,
	}
}

// chatLoadRuntime gives over the ACP instance the conversation keeps, as
// choosing its tab does.
func (a *app) chatLoadRuntime(tab *chatTab) {
	rt := tab.rt
	a.agentConn, a.agentCancel, a.agentStarting = rt.conn, rt.cancel, rt.starting
	a.agentFailed = rt.failed
	a.agentRun, a.agentActiveName = rt.run, rt.activeName
	a.agentCanLoad, a.agentCanList, a.agentCanFork = rt.canLoad, rt.canList, rt.canFork
	a.agentPendingHistory, a.agentSessionsLoaded = rt.pendingHistory, rt.sessionsLoaded
	a.agentPendingKeep = rt.pendingKeep
	a.agentAvailableSessions = rt.availableSessions
	a.forkPending, a.forkUpdates = rt.forkPending, rt.forkUpdates
}

func (a *app) chatActive() *chatTab {
	a.ensureChats()
	return a.chatTabs[a.chatSel]
}

// chatTabPrefix marks the path of a conversation's tab, so that it lives
// in the editor's strip beside the files without being read as one.
const chatTabPrefix = "vael-chat://"

// chatTabOf finds the tab that shows a conversation, when it is open.
func (a *app) chatTabOf(chat *chatTab) *fileTab {
	if chat == nil {
		return nil
	}
	for _, f := range a.tabs {
		if f.chat == chat {
			return f
		}
	}
	return nil
}

// openChatTab shows a conversation as a tab of the editor and gives it
// the keyboard, where a file would open in its place.
func (a *app) openChatTab(chat *chatTab) {
	if chat == nil {
		return
	}
	if a.chatTabOf(chat) == nil {
		a.tabs = append(a.tabs, &fileTab{path: chatTabPrefix + chat.id, chat: chat})
	}
	if i := a.globalTabIndex(chatTabPrefix + chat.id); i >= 0 {
		a.focusTab(i)
	}
}

// chatTabShown says the tab that shows a conversation is the one with the
// keyboard, which is how the panel marks the session it is on.
func (a *app) chatTabShown(chat *chatTab) bool {
	f := a.active()
	return f != nil && f.chat != nil && f.chat == chat
}

// selectChatTab loads the conversation a tab shows and runs its agent, as
// choosing the tab does.
func (a *app) selectChatTab(tab *fileTab) {
	if tab == nil || tab.chat == nil {
		return
	}
	if i := a.chatIndexOf(tab.chat); i >= 0 {
		a.chatSelect(i)
	}
	a.ensureChatAgent(tab.chat)
}

// ensureChatAgent runs the agent a conversation belongs to, opening it the
// moment the conversation is shown rather than making the user press a
// button first. Every conversation has its own ACP instance, so another
// one running keeps running.
func (a *app) ensureChatAgent(tab *chatTab) {
	if tab == nil || tab.subagent {
		return
	}
	if tab.agent == "" {
		tab.agent = a.chosenAgentName()
	}
	if a.chatActive() != tab {
		if i := a.chatIndexOf(tab); i >= 0 {
			a.chatSelect(i)
		}
	}
	if tab.agent != "" {
		a.agentChosen = tab.agent
	}
	if a.agentConn == nil && !a.agentStarting && !a.agentFailed {
		a.startAgent()
		return
	}
	if a.agentConn != nil && a.agentSession == "" && !a.agentStarting {
		a.restartAgentSession()
		return
	}
	if a.agentConn != nil && a.agentCanList && !a.agentSessionsLoaded && !a.agentHistoryLoading {
		a.loadAgentSessions()
	}
}

// retryChatAgent starts a conversation's agent again after a failure, as
// the play button and a message do; merely choosing the tab does not.
func (a *app) retryChatAgent(tab *chatTab) {
	if tab == nil {
		return
	}
	if a.chatActive() != tab {
		if i := a.chatIndexOf(tab); i >= 0 {
			a.chatSelect(i)
		}
	}
	a.agentFailed = false
	a.ensureChatAgent(tab)
}

func (a *app) chatSave() {
	tab := a.chatActive()
	if tab.agent == "" {
		tab.agent = a.chosenAgentName()
	}
	tab.state = a.chatState()
	a.chatSaveRuntime(tab)
	a.chatSyncTitle()
}

func (a *app) chatTitleOf(tab *chatTab) string {
	if tab == nil {
		return "新对话"
	}
	return tab.title
}

func (a *app) chatSyncTitle() {
	tab := a.chatActive()
	if tab.titled {
		return
	}
	for i := len(a.agentLines) - 1; i >= 0; i-- {
		if a.agentLines[i].Kind != "you" {
			continue
		}
		title := strings.Join(strings.Fields(a.agentLines[i].Text), " ")
		if len([]rune(title)) > 28 {
			title = string([]rune(title)[:28]) + "…"
		}
		tab.title = title
		return
	}
	if tab.title == "" {
		tab.title = "新对话"
	}
}

// chatActivate loads a tab without saving the current one first.
func (a *app) chatActivate(i int) {
	if i < 0 || i >= len(a.chatTabs) {
		return
	}
	a.chatSel = i
	a.setChatState(a.chatTabs[i].state)
	a.chatLoadRuntime(a.chatTabs[i])
}

func (a *app) chatSelect(i int) {
	if i < 0 || i >= len(a.chatTabs) || i == a.chatSel {
		return
	}
	a.chatSave()
	a.chatActivate(i)
}

func (a *app) chatNew() {
	a.chatNewWithIsolation(a.agentIsolatedWorktree)
}

func (a *app) chatNewWithIsolation(isolated bool) {
	a.ensureChats()
	a.chatSave()
	tab := &chatTab{id: a.nextChatID(), title: "新对话", agent: a.chosenAgentName(), updated: time.Now().Format(time.RFC3339), draft: true}
	tab.isolated = isolated
	tab.state = blankChatState()
	a.chatTabs = append(a.chatTabs, tab)
	a.chatActivate(len(a.chatTabs) - 1)
	a.openChatTab(tab)
}

func (a *app) chatIndexOf(chat *chatTab) int {
	for i, tab := range a.chatTabs {
		if tab == chat {
			return i
		}
	}
	return -1
}

// renameChat gives a conversation the name the user typed; the agent's
// own title updates do not replace it, and the name is kept with the
// session for the history.
func (a *app) renameChat() {
	prompt := a.chatRename
	if prompt == nil {
		return
	}
	defer func() { a.chatRename = nil }()
	title := strings.TrimSpace(prompt.value)
	if title == "" {
		return
	}
	session := prompt.session
	if prompt.tab != nil && a.chatIndexOf(prompt.tab) >= 0 {
		if session == "" {
			session = prompt.tab.state.session
		}
		prompt.tab.title, prompt.tab.titled, prompt.tab.renamed = title, true, true
	} else if tab := a.chatForSession(session); tab != nil {
		tab.title, tab.titled, tab.renamed = title, true, true
	}
	if session != "" {
		agent := prompt.agent
		if agent == "" {
			agent = a.chosenAgentName()
		}
		if prompt.tab != nil && prompt.tab.agent != "" {
			agent = prompt.tab.agent
		}
		meta := a.chatMetaOf(session, agent)
		meta.Title = title
		a.setChatMeta(session, meta, agent)
	}
}

func blankChatState() chatState {
	return chatState{status: "新会话", caretPending: -1}
}

func (a *app) chatClose(i int) {
	a.ensureChats()
	if i < 0 || i >= len(a.chatTabs) {
		return
	}
	tab := a.chatTabs[i]
	a.chatSave()
	if session := tab.state.session; session != "" {
		meta := a.chatMetaOf(session, tab.agent)
		if meta.CreatedByVael && tab.updated != "" && meta.UpdatedAt != tab.updated {
			meta.UpdatedAt = tab.updated
			a.setChatMeta(session, meta, tab.agent)
		}
	}
	a.stopAgentFor(tab)
	a.chatTabs = append(a.chatTabs[:i], a.chatTabs[i+1:]...)
	// The tab of the conversation goes with the session: the panel and the
	// editor keep showing sessions, not the view of one that is gone.
	for j, f := range a.tabs {
		if f.chat == tab {
			a.closeTab(j)
			break
		}
	}
	if len(a.chatTabs) == 0 {
		a.chatSel = 0
		a.rightPanel = false
		a.agentPanelActive = false
		a.cleanupChatWorktree(tab)
		return
	}
	if a.chatSel >= len(a.chatTabs) {
		a.chatSel = len(a.chatTabs) - 1
	}
	if i <= a.chatSel {
		a.chatActivate(a.chatSel)
	} else {
		a.chatSave()
	}
	a.cleanupChatWorktree(tab)
}

// cleanupChatWorktree removes the worktree an agent session made when the
// session is closed and the worktree holds nothing, and keeps it, with its
// branch, when there are changes or commits to lose.
func (a *app) cleanupChatWorktree(tab *chatTab) {
	if tab == nil || tab.worktreePath == "" || tab.worktreeBase == "" {
		return
	}
	if filepath.Clean(tab.worktreePath) == filepath.Clean(a.root) {
		return
	}
	if tab.state.session != "" && tab.state.session == a.agentSession && a.agentConn != nil {
		a.message, a.messageKind = "Agent 仍在运行，Worktree 保留："+shortPath(tab.worktreePath)+"。", "info"
		return
	}
	backend := a.backend
	if backend == nil {
		return
	}
	root, path, branch, base := tab.worktreeRoot, tab.worktreePath, tab.worktreeBranch, tab.worktreeBase
	if root == "" {
		root = a.root
	}
	session, agent := tab.state.session, tab.agent
	generation := a.generation
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		clean := true
		if status, err := backend.Git(ctx, path, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
			clean = false
		}
		if clean {
			out, err := backend.Git(ctx, path, "rev-list", "--count", base+"..HEAD")
			if err != nil {
				clean = false
			} else if count := strings.TrimSpace(out); count != "0" && count != "" {
				clean = false
			}
		}
		removed := false
		if clean {
			if _, err := backend.Git(ctx, root, "worktree", "remove", path); err == nil {
				removed = true
				if strings.HasPrefix(branch, "vael/") {
					_, _ = backend.Git(ctx, root, "branch", "-D", "--", branch)
				}
			}
		}
		a.update(func() {
			if generation != a.generation {
				return
			}
			if removed {
				if session != "" {
					meta := a.chatMetaOf(session, agent)
					meta.WorktreePath, meta.WorktreeBranch, meta.WorktreeRoot, meta.WorktreeBase = "", "", "", ""
					a.setChatMeta(session, meta, agent)
				}
				a.message, a.messageKind = "Agent Worktree 已清理。", "success"
				if a.bottomTab == "git" && a.gitTab == "worktrees" {
					a.loadWorktrees()
				}
				return
			}
			a.message, a.messageKind = "Agent Worktree 保留："+shortPath(path)+"（有未提交更改或新提交）。", "info"
		})
	}()
}

// chatWithSession runs an answer for a session in the tab it belongs to,
// so an in-flight answer never lands in the conversation the user is
// looking at now.
func (a *app) chatWithSession(session string, fn func()) {
	if session == "" {
		fn()
		return
	}
	if tab := a.chatForSession(session); tab != nil {
		a.chatWithTab(tab, fn)
		return
	}
	fn()
}

// chatWithTab runs an answer on the tab it started in.
func (a *app) chatWithTab(tab *chatTab, fn func()) {
	if tab == nil {
		fn()
		return
	}
	a.ensureChats()
	from := a.chatSel
	target := -1
	for i, t := range a.chatTabs {
		if t == tab {
			target = i
			break
		}
	}
	if target < 0 {
		fn()
		return
	}
	if target == from {
		// The tab is the one that is showing: what the answer changed is
		// kept, so that the session it belongs to is written down.
		fn()
		a.chatSave()
		return
	}
	a.chatSave()
	a.chatActivate(target)
	fn()
	a.chatSave()
	a.chatActivate(from)
}

// chatForSession finds the tab an answer belongs to, when a caller needs
// more than a callback around it.
func (a *app) chatForSession(session string) *chatTab {
	a.ensureChats()
	for _, tab := range a.chatTabs {
		if tab.state.session == session {
			return tab
		}
		// A session being loaded keeps the tab it will belong to, while
		// the new session of its agent still holds the tab.
		if tab.rt.pendingHistory != nil && tab.rt.pendingHistory.SessionID == session {
			return tab
		}
	}
	return nil
}
