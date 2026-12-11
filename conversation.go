package main

import (
	"strconv"
	"strings"
	"time"

	"vael/internal/workspace"
)

// The agent panel keeps its conversations as tabs of its own. Past
// sessions come from the agent's session/list and open in a tab when
// chosen; the history list groups them by how long ago they were written.

// chatPeriods are the groups of the history list, newest first.
var chatPeriods = []string{"今天", "昨天", "最近 7 天", "最近 30 天", "更早"}

// chatPeriod is the group a time belongs to.
func chatPeriod(when string, now time.Time) string {
	at, err := time.Parse(time.RFC3339, when)
	if err != nil {
		return "更早"
	}
	at, now = at.In(now.Location()), now.In(now.Location())
	day := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	}
	switch days := int(day(now).Sub(day(at)).Hours() / 24); {
	case days <= 0:
		return "今天"
	case days == 1:
		return "昨天"
	case days < 7:
		return "最近 7 天"
	case days < 30:
		return "最近 30 天"
	}
	return "更早"
}

// chatMetaOf is what the editor remembers of a session; a session it has
// not seen again gives the zero value.
func chatMetaKey(agent, session string) string { return agent + "\x1f" + session }

func (a *app) chatMetaOf(session string, agent ...string) workspace.Chat {
	if session == "" {
		return workspace.Chat{}
	}
	name := a.chosenAgentName()
	if len(agent) > 0 && agent[0] != "" {
		name = agent[0]
	}
	if meta, ok := a.chats[chatMetaKey(name, session)]; ok {
		return meta
	}
	// Read metadata saved before conversations were keyed by Agent and
	// session ID. The next edit saves it under the namespaced key.
	if meta, ok := a.chats[session]; ok && (meta.Agent == "" || meta.Agent == name) {
		return meta
	}
	return workspace.Chat{}
}

// setChatMeta remembers a name or a pin of a session, and writes them
// down.
func (a *app) setChatMeta(session string, meta workspace.Chat, agent ...string) {
	if session == "" {
		return
	}
	name := meta.Agent
	if len(agent) > 0 && agent[0] != "" {
		name = agent[0]
	}
	if name == "" {
		name = a.chosenAgentName()
	}
	meta.Agent, meta.SessionID = name, session
	key := chatMetaKey(name, session)
	if meta.CreatedByVael && meta.ID == "" {
		meta.ID = a.chatIDForSession(session)
	}
	if a.chats == nil {
		a.chats = workspace.Chats{}
	}
	if meta.Title == "" && !meta.Pinned && !meta.CreatedByVael {
		delete(a.chats, key)
		if legacy, ok := a.chats[session]; ok && (legacy.Agent == "" || legacy.Agent == name) {
			delete(a.chats, session)
		}
	} else {
		a.chats[key] = meta
		if legacy, ok := a.chats[session]; ok && (legacy.Agent == "" || legacy.Agent == name) {
			delete(a.chats, session)
		}
	}
	if a.chatsPath != "" {
		a.report(workspace.SaveChats(a.chatsPath, a.chats))
	}
}

// prepareChatIDs keeps the conversation IDs Vael gave stable across runs:
// it reserves the numbers already in chats.json and gives the records
// saved before IDs existed one of their own.
func (a *app) prepareChatIDs() {
	max := 0
	for _, meta := range a.chats {
		if number, ok := chatIDNumber(meta.ID); ok && number > max {
			max = number
		}
	}
	if max > a.chatSeq {
		a.chatSeq = max
	}
	changed := false
	for key, meta := range a.chats {
		if meta.CreatedByVael && meta.ID == "" {
			meta.ID = a.nextChatID()
			a.chats[key] = meta
			changed = true
		}
	}
	if changed && a.chatsPath != "" {
		a.report(workspace.SaveChats(a.chatsPath, a.chats))
	}
	a.reindexVaelSessions(nil)
}

// reindexVaelSessions keeps the list of Vael's conversations stable: the
// records of chats.json are there before an agent lists its sessions, and
// a fresh session/list only fills in their details.
func (a *app) reindexVaelSessions(fresh []acpSessionInfo) {
	byKey := map[string]acpSessionInfo{}
	for _, session := range a.vaelSessions {
		if session.SessionID == "" {
			continue
		}
		agent := session.Agent
		if agent == "" {
			agent = a.chosenAgentName()
		}
		if a.chatMetaOf(session.SessionID, agent).CreatedByVael {
			session.Agent = agent
			byKey[chatMetaKey(agent, session.SessionID)] = session
		}
	}
	for _, session := range fresh {
		if session.SessionID == "" {
			continue
		}
		agent := session.Agent
		if agent == "" {
			agent = a.agentActiveName
		}
		if agent == "" {
			agent = a.chosenAgentName()
		}
		meta := a.chatMetaOf(session.SessionID, agent)
		if !meta.CreatedByVael {
			continue
		}
		session.Agent = agent
		if meta.Title != "" {
			session.Title = meta.Title
		}
		byKey[chatMetaKey(agent, session.SessionID)] = session
	}
	for key, meta := range a.chats {
		if !meta.CreatedByVael {
			continue
		}
		id, agent := meta.SessionID, meta.Agent
		if i := strings.IndexByte(key, '\x1f'); i >= 0 {
			if agent == "" {
				agent = key[:i]
			}
			if id == "" {
				id = key[i+1:]
			}
		}
		if id == "" {
			id = key
		}
		if agent == "" {
			agent = a.chosenAgentName()
		}
		if agent == "" || id == "" {
			continue
		}
		k := chatMetaKey(agent, id)
		session, ok := byKey[k]
		if !ok {
			session = acpSessionInfo{SessionID: id, Agent: agent}
		}
		if meta.Title != "" {
			session.Title = meta.Title
		}
		if session.UpdatedAt == "" {
			session.UpdatedAt = meta.UpdatedAt
		}
		byKey[k] = session
	}
	result := make([]acpSessionInfo, 0, len(byKey))
	for _, session := range byKey {
		result = append(result, session)
	}
	sortSessions(result)
	a.vaelSessions = result
}

func chatIDNumber(id string) (int, bool) {
	if !strings.HasPrefix(id, "chat-") {
		return 0, false
	}
	number, err := strconv.Atoi(strings.TrimPrefix(id, "chat-"))
	if err != nil {
		return 0, false
	}
	return number, true
}

// chatIDForSession is the Vael ID of a session: the ID of the tab that
// holds it, when it is open, or a new one for a session the list keeps.
func (a *app) chatIDForSession(session string) string {
	for _, tab := range a.chatTabs {
		if tab.state.session == session {
			return tab.id
		}
		if tab.rt.pendingHistory != nil && tab.rt.pendingHistory.SessionID == session {
			return tab.id
		}
	}
	return a.nextChatID()
}

// markChatCreated records that Vael created this ACP session, which
// configured Agent owns it, and the ID Vael gave the conversation.
func (a *app) markChatCreated(session, agent string) {
	if session == "" {
		return
	}
	meta := a.chatMetaOf(session, agent)
	meta.CreatedByVael = true
	meta.Agent = agent
	if meta.UpdatedAt == "" {
		meta.UpdatedAt = time.Now().Format(time.RFC3339)
	}
	if meta.ID == "" {
		if tab := a.chatActive(); tab != nil {
			meta.ID = tab.id
		} else {
			meta.ID = a.nextChatID()
		}
	}
	if meta.Title == "" {
		if tab := a.chatActive(); tab != nil {
			meta.Title = strings.TrimSpace(tab.title)
		}
	}
	a.setChatMeta(session, meta, agent)
	a.reindexVaelSessions(nil)
}

// markChatActivity moves a conversation's time for what the user sent or
// what the agent did, and writes it down: opening a tab never does.
func (a *app) markChatActivity(tab *chatTab) {
	if tab == nil {
		return
	}
	now := time.Now().Format(time.RFC3339)
	tab.updated = now
	session := tab.state.session
	if a.chatActive() == tab && a.agentSession != "" {
		session = a.agentSession
	}
	if session == "" {
		return
	}
	meta := a.chatMetaOf(session, tab.agent)
	if !meta.CreatedByVael {
		return
	}
	meta.UpdatedAt = now
	a.setChatMeta(session, meta, tab.agent)
	a.reindexVaelSessions(nil)
}

// rememberChatTitle keeps the title of a Vael conversation in chats.json,
// as the agent, the user, or the first message names it.
func (a *app) rememberChatTitle(session string, tab *chatTab, title string) {
	if session == "" || tab == nil {
		return
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	meta := a.chatMetaOf(session, tab.agent)
	if !meta.CreatedByVael || meta.Title == title {
		return
	}
	meta.Title = title
	a.setChatMeta(session, meta, tab.agent)
}

// deleteChat removes a conversation from Vael's list: its tab closes, and
// the metadata that tied it to an Agent and an ACP session goes. The
// agent keeps the session itself, which can be imported again.
func (a *app) deleteChat(session, agent string, open *chatTab) {
	if open != nil {
		if i := a.chatIndexOf(open); i >= 0 {
			a.chatClose(i)
		}
	} else if session != "" {
		for i, tab := range a.chatTabs {
			current := tab.state.session
			if i == a.chatSel && a.agentSession != "" {
				current = a.agentSession
			}
			if current == session ||
				(tab.rt.pendingHistory != nil && tab.rt.pendingHistory.SessionID == session) {
				a.chatClose(i)
				break
			}
		}
	}
	if session == "" {
		return
	}
	if agent == "" {
		agent = a.chosenAgentName()
	}
	for key, meta := range a.chats {
		if key == session ||
			(meta.SessionID == session && (meta.Agent == "" || meta.Agent == agent)) {
			delete(a.chats, key)
		}
	}
	delete(a.chats, chatMetaKey(agent, session))
	kept := a.agentSessions[:0]
	for _, keptSession := range a.agentSessions {
		if keptSession.SessionID == session && (keptSession.Agent == agent || keptSession.Agent == "") {
			continue
		}
		kept = append(kept, keptSession)
	}
	a.agentSessions = kept
	if a.chatsPath != "" {
		a.report(workspace.SaveChats(a.chatsPath, a.chats))
	}
	a.reindexVaelSessions(nil)
	a.message, a.messageKind = "已从列表中删除会话。", "info"
}

// chatTitleOfSession is the name the history shows: the user's, the
// agent's, or the short ID.
func (a *app) chatTitleOfSession(session acpSessionInfo) string {
	if title := strings.TrimSpace(a.chatMetaOf(session.SessionID, session.Agent).Title); title != "" {
		return title
	}
	if title := strings.TrimSpace(session.Title); title != "" {
		return title
	}
	return shortSessionID(session.SessionID)
}

// toggleChatPin pins a conversation above the others in the history, or
// takes the pin back.
func (a *app) toggleChatPin(session string, agent ...string) {
	meta := a.chatMetaOf(session, agent...)
	meta.Pinned = !meta.Pinned
	a.setChatMeta(session, meta, agent...)
	a.sortChatTabs()
}

// sortChatTabs puts the pinned conversations first, as the history does,
// and keeps the chosen tab chosen.
func (a *app) sortChatTabs() {
	active := a.chatActive()
	var pinned, rest []*chatTab
	for _, tab := range a.chatTabs {
		if a.chatMetaOf(tab.state.session, tab.agent).Pinned {
			pinned = append(pinned, tab)
		} else {
			rest = append(rest, tab)
		}
	}
	a.chatTabs = append(pinned, rest...)
	if i := a.chatIndexOf(active); i >= 0 {
		a.chatSel = i
	}
}

// openHistorySession opens a past session in a new tab of the agent
// panel, then loads it: the agent replays it over session/update.
func (a *app) openHistorySession(session acpSessionInfo) {
	a.ensureChats()
	if a.agentConn != nil && a.agentActiveName == session.Agent && !a.agentCanLoad {
		a.message = "这个 Agent 不支持加载历史会话。"
		return
	}
	for _, tab := range a.chatTabs {
		if tab.state.session == session.SessionID {
			a.chatSelect(a.chatIndexOf(tab))
			a.openChatTab(tab)
			return
		}
	}
	a.chatSave()
	title := session.Title
	titled := strings.TrimSpace(title) != ""
	meta := a.chatMetaOf(session.SessionID, session.Agent)
	if meta.Title != "" {
		title, titled = meta.Title, true
	}
	if title == "" {
		title = shortSessionID(session.SessionID)
	}
	state := blankChatState()
	state.session, state.status = session.SessionID, "加载中…"
	updated := session.UpdatedAt
	if updated == "" {
		updated = time.Now().Format(time.RFC3339)
	}
	agent := session.Agent
	if agent == "" {
		agent = a.chosenAgentName()
	}
	if meta.ID == "" {
		meta.ID = a.nextChatID()
	}
	if meta.Title == "" {
		meta.Title = title
	}
	a.setChatMeta(session.SessionID, meta, agent)
	tab := &chatTab{id: meta.ID, title: title, agent: agent, titled: titled, renamed: meta.Title != "",
		updated: updated, state: state, worktreePath: meta.WorktreePath, worktreeBranch: meta.WorktreeBranch,
		worktreeRoot: meta.WorktreeRoot, worktreeBase: meta.WorktreeBase, isolated: meta.WorktreePath != ""}
	a.chatTabs = append(a.chatTabs, tab)
	a.sortChatTabs()
	a.chatActivate(a.chatIndexOf(tab))
	a.rightPanel, a.rightSection = true, "agent"
	a.openChatTab(tab)
	if a.agentConn == nil || a.agentActiveName != agent {
		a.agentPendingHistory = &session
		a.agentChosen = agent
		if a.agentConn != nil {
			a.stopAgent()
		}
		a.startAgent()
		return
	}
	a.loadAgentSession(session)
}

// vaelChatSessions keeps only sessions whose creation Vael recorded.
func (a *app) vaelChatSessions(sessions []acpSessionInfo) []acpSessionInfo {
	filtered := make([]acpSessionInfo, 0, len(sessions))
	for _, session := range sessions {
		if session.Agent == "" {
			session.Agent = a.agentActiveName
			if session.Agent == "" {
				session.Agent = a.chosenAgentName()
			}
		}
		if a.chatMetaOf(session.SessionID, session.Agent).CreatedByVael {
			filtered = append(filtered, session)
		}
	}
	return filtered
}
