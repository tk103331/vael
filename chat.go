package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// A conversation owns its state and connection, including while hidden.
// The editor tab and session list both reference this same object.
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
	parent   *chatTab // Originating connection for child and fork notifications.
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
	conn           *acpConn
	cancel         context.CancelFunc
	starting       bool
	failed         bool
	run            int
	activeName     string
	canLoad        bool
	canList        bool
	canFork        bool
	sessionsLoaded bool

	forkPending string
	forkUpdates []acpUpdate
}

type chatState struct {
	session, status string
	lines           []agentLine
	input           string
	busy            bool
	pending         []acpPending
	plan            []acpPlanEntry
	planOpen        bool
	config          []acpConfigOption
	modes           []acpMode
	modeID          string

	historyLoading bool

	optionOpen      string
	scroll          ui.ScrollState
	allowed, denied map[string]string
	loading         bool
	commands        []acpAvailableCommand
	refs            []agentRef
	queue           []agentQueued
	used, size      int64
	cost            float64
	costCurrency    string
	usageWarned     bool
	command         string
	mentionOpen     bool
	mentionQuery    string
	mentionDir      bool
	dismissed       string
	caret           int
	caretPending    int
}

func (a *app) ensureChats() {
	if len(a.chatTabs) > 0 {
		return
	}
	tab := a.chat
	tab.id, tab.title, tab.agent = a.nextChatID(), "新对话", a.chosenAgentName()
	tab.updated, tab.draft = time.Now().Format(time.RFC3339), true
	a.chatTabs = []*chatTab{tab}
	a.chatSyncTitle()
}

func (a *app) nextChatID() string {
	a.chatSeq++
	return fmt.Sprintf("chat-%d", a.chatSeq)
}

func (a *app) chatActive() *chatTab {
	a.ensureChats()
	return a.chat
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
		a.ensureAgentStarted()
	}
}

// A child is driven by its parent. Opening the panel or reselecting a tab
// must neither launch another child process nor retry a failed connection.
func (a *app) ensureAgentStarted() {
	tab := a.chatActive()
	if tab.subagent {
		return
	}
	if tab.agent == "" {
		tab.agent = a.chosenAgentName()
	}
	if tab.agent == "" {
		return
	}
	a.agentChosen = tab.agent
	if tab.rt.conn == nil {
		if !tab.rt.failed {
			a.startAgent()
		}
	} else if !tab.rt.sessionsLoaded {
		a.loadAgentSessions()
	}
}

// session/load may omit the ID. A commands update can also arrive before
// the response, so only replace commands when the agent supplies a list.
func (s *chatState) applySession(session acpSession) {
	if session.SessionID != "" {
		s.session = session.SessionID
	}
	s.config = session.ConfigOptions
	s.modes = session.Modes.AvailableModes
	s.modeID = session.Modes.CurrentModeID
	if session.AvailableCommands != nil {
		s.commands = session.AvailableCommands
	}
	s.status = "已连接"
}

func (a *app) chatTitleOf(tab *chatTab) string {
	if tab == nil {
		return "新对话"
	}
	return tab.title
}

func (a *app) chatSyncTitle() {
	tab := a.chatActive()
	if tab.agent == "" {
		tab.agent = a.chosenAgentName()
	}
	if tab.titled {
		return
	}
	for i := len(a.chat.state.lines) - 1; i >= 0; i-- {
		if a.chat.state.lines[i].Kind != "you" {
			continue
		}
		title := strings.Join(strings.Fields(a.chat.state.lines[i].Text), " ")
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

func (a *app) chatSelect(i int) {
	if i >= 0 && i < len(a.chatTabs) {
		a.chat = a.chatTabs[i]
	}
}

func (a *app) chatNew() {
	a.chatNewWithIsolation(a.agentIsolatedWorktree)
}

func (a *app) chatNewWithIsolation(isolated bool) {
	a.ensureChats()
	tab := &chatTab{id: a.nextChatID(), title: "新对话", agent: a.chosenAgentName(), updated: time.Now().Format(time.RFC3339), draft: true}
	tab.isolated = isolated
	tab.state = blankChatState()
	a.chatTabs = append(a.chatTabs, tab)
	a.chatSelect(len(a.chatTabs) - 1)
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
	} else if tab := a.chatForSession(prompt.agent, session); tab != nil {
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
	session := tab.state.session
	if session != "" {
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
		a.chat = &chatTab{state: blankChatState()}
		a.rightPanel, a.agentPanelActive = false, false
	} else if a.chat == tab {
		a.chatSelect(min(i, len(a.chatTabs)-1))
	}
	a.cleanupChatWorktree(tab, session)
}

// cleanupChatWorktree removes the worktree an agent session made when the
// session is closed and the worktree holds nothing, and keeps it, with its
// branch, when there are changes or commits to lose.
func (a *app) cleanupChatWorktree(tab *chatTab, session string) {
	if tab == nil || tab.worktreePath == "" || tab.worktreeBase == "" {
		return
	}
	if filepath.Clean(tab.worktreePath) == filepath.Clean(a.root) {
		return
	}
	if tab.rt.conn != nil {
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
	agent := tab.agent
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
			if err := removeAgentWorktree(ctx, backend, root, path); err == nil {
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
					a.refreshWorktrees()
				}
				return
			}
			a.message, a.messageKind = "Agent Worktree 保留："+shortPath(path)+"（有未提交更改或新提交）。", "info"
		})
	}()
}

// chatWithTab scopes existing UI-thread handlers to their owner. It does
// not select an editor tab or copy state. Closed tabs drop late callbacks.
func (a *app) chatWithTab(tab *chatTab, fn func()) {
	if a.chatIndexOf(tab) < 0 {
		return
	}
	previous := a.chat
	a.chat = tab
	defer func() { a.chat = previous }()
	fn()
}

// History references are scoped to an Agent. Live updates instead follow
// the originating connection, since even two instances may return the same ID.
func (a *app) chatForSession(agent, session string) *chatTab {
	if session == "" {
		return nil
	}
	if agent == "" {
		agent = a.chosenAgentName()
	}
	for _, tab := range a.chatTabs {
		if tab.agent != agent {
			continue
		}
		if tab.state.session == session {
			return tab
		}
	}
	return nil
}
