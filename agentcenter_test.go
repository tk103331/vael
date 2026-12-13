package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

// TestTheAgentSessionsAreGroupedByStatusAndTime covers the list of the
// panel: the conversations that run, then the ones that ended under the
// day, the week, and what came before, the newest of each first.
// TestTheVaelSessionListIsStable covers the list before and after an
// agent answers session/list: the Vael records are there at once, and a
// refresh only fills in details instead of growing the list.
func TestTheVaelSessionListIsStable(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	now := time.Now().Format(time.RFC3339)
	a.chats = workspace.Chats{
		"Helper\x1fa": {CreatedByVael: true, Agent: "Helper", SessionID: "a", Title: "会话一", UpdatedAt: now},
		"Helper\x1fb": {CreatedByVael: true, Agent: "Helper", SessionID: "b", Title: "会话二", UpdatedAt: now},
	}
	a.prepareChatIDs()
	if got := len(chatGroupItems(a.chatGroups())); got != 2 {
		t.Fatalf("the list waits for the agent: %d sessions", got)
	}
	a.reindexVaelSessions([]acpSessionInfo{
		{SessionID: "a", Agent: "Helper", Title: "会话一", UpdatedAt: now},
		{SessionID: "b", Agent: "Helper", Title: "会话二", UpdatedAt: now},
		{SessionID: "other", Agent: "Helper", Title: "别人的会话", UpdatedAt: now},
	})
	if got := len(chatGroupItems(a.chatGroups())); got != 2 {
		t.Fatalf("the refresh changed the list: %d sessions", got)
	}
}

// TestOpeningAConversationDoesNotChangeItsTime covers the time of a
// conversation: choosing its tab leaves it, and only a message moves it.
func TestOpeningAConversationDoesNotChangeItsTime(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	old := "2026-01-01T00:00:00Z"
	a.chatTabs = []*chatTab{
		{id: "1", title: "会话一", updated: old, titled: true, state: chatState{}},
		{id: "2", title: "会话二", updated: old, titled: true, state: chatState{}},
	}
	a.chatSelect(0)
	a.chatSelect(1)
	a.chatSelect(0)
	for _, tab := range a.chatTabs {
		if tab.updated != old {
			t.Fatalf("opening the conversation changed its time: %+v", tab)
		}
	}
	a.sendAgentMessage("你好", nil)
	if a.chatTabs[0].updated == old {
		t.Fatal("sending a message did not move the conversation's time")
	}
}

func TestTheAgentSessionsAreGroupedByStatusAndTime(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	at := func(daysAgo, hour int) string {
		return startOfDay.AddDate(0, 0, -daysAgo).Add(time.Duration(hour) * time.Hour).Format(time.RFC3339)
	}
	a.chatTabs = []*chatTab{
		{id: "1", title: "忙碌", updated: at(0, 10),
			state: chatState{session: "s1", status: "已连接", busy: true}},
		{id: "2", title: "等待", updated: at(0, 12),
			state: chatState{session: "s2", status: "已连接", pending: []acpPending{{}}}},
		{id: "3", title: "草稿", updated: at(0, 11), state: chatState{}},
		{id: "4", title: "就绪", updated: at(0, 9),
			state: chatState{session: "s3", status: "已连接"}},
		{id: "5", title: "子任务", updated: at(0, 8),
			subagent: true, state: chatState{session: "s4", status: "子 Agent"}},
		{id: "6", title: "今天结束", updated: at(0, 13),
			state: chatState{session: "s5", status: "已停止"}},
		{id: "7", title: "今天较早结束", updated: at(0, 7),
			state: chatState{session: "s6", status: "连接已断开"}},
		{id: "8", title: "近七天结束", updated: at(3, 12),
			state: chatState{session: "s7", status: "已停止"}},
		{id: "9", title: "更早结束", updated: at(10, 12),
			state: chatState{session: "s8", status: "连接已断开"}},
	}
	groups := a.chatGroups()
	labels := make([]string, len(groups))
	for i, group := range groups {
		labels[i] = group.label
	}
	if len(labels) != 2 || labels[0] != "进行中" || labels[1] != "已结束" {
		t.Fatalf("groups: %v", labels)
	}
	active := groups[0].items
	wantActive := []string{"忙碌"}
	if len(active) != len(wantActive) {
		t.Fatalf("the running conversations: %+v", active)
	}
	for i, title := range wantActive {
		if active[i].tab.title != title {
			t.Fatalf("only a conversation the agent executes in runs: %+v", active)
		}
	}
	sections := groups[1].sections
	wantSections := []string{"今天", "近 7 天", "7 天前"}
	if len(sections) != len(wantSections) {
		t.Fatalf("the sections of the ended ones: %+v", sections)
	}
	for i, label := range wantSections {
		if sections[i].label != label {
			t.Fatalf("the sections of the ended ones: %+v", sections)
		}
	}
	today := sections[0].items
	wantToday := []string{"今天结束", "等待", "草稿", "就绪", "子任务", "今天较早结束"}
	if len(today) != len(wantToday) {
		t.Fatalf("today's ended conversations: %+v", today)
	}
	for i, title := range wantToday {
		if today[i].tab.title != title {
			t.Fatalf("today's ended conversations are ordered by time: %+v", today)
		}
	}
	if sections[1].items[0].tab.title != "近七天结束" || sections[2].items[0].tab.title != "更早结束" {
		t.Fatalf("the older ended conversations: %+v", sections)
	}
}

// TestANewConversationOpensInTheMiddle covers a new chat: the middle of the
// window shows a composer, centered, rather than only the list on the right.
func TestANewConversationOpensInTheMiddle(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	a.chatNew()
	if !a.chatTabShown(a.chatActive()) {
		t.Fatal("the new conversation did not open in the middle")
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, text := range []string{"开始新对话", "Agent 输入"} {
		if _, ok := tt.Find(text); !ok {
			t.Fatalf("%q is missing from the middle: %v", text, tt.Texts())
		}
	}
}

// TestOpeningASessionTakesTheMiddle covers clicking a session of the list:
// its messages show there, and the panel keeps listing the sessions.
func TestOpeningASessionTakesTheMiddle(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第一条"}}
	a.chatSyncTitle()
	a.chatNew()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第二条"}}
	a.chatSyncTitle()
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("第一条"); err != nil {
		t.Fatal(err)
	}
	if !a.chatTabShown(a.chatActive()) || len(a.chat.state.lines) != 1 || a.chat.state.lines[0].Text != "第一条" {
		t.Fatalf("the session did not open in the middle: %+v", a.chat.state.lines)
	}
	if err := tt.Click("第二条"); err != nil {
		t.Fatal(err)
	}
	if a.chat.state.lines[0].Text != "第二条" {
		t.Fatalf("the other session did not come back: %+v", a.chat.state.lines)
	}
	if _, ok := tt.Find("第一条"); !ok {
		t.Fatalf("the list lost the other session: %v", tt.Texts())
	}
}

// TestTheAgentListShowsEndedSessionsByDay covers the panel: the running
// sessions, then the ended ones under today, the week, and before it.
func TestTheAgentListShowsEndedSessionsByDay(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	now := time.Now()
	at := func(daysAgo int) string {
		return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location()).
			AddDate(0, 0, -daysAgo).Format(time.RFC3339)
	}
	a.chatTabs = []*chatTab{
		{id: "1", title: "运行中", updated: at(0),
			state: chatState{session: "s1", status: "已连接", busy: true}},
		{id: "2", title: "今天结束", updated: at(0),
			state: chatState{session: "s2", status: "已停止"}},
		{id: "3", title: "本周结束", updated: at(3),
			state: chatState{session: "s3", status: "已停止"}},
		{id: "4", title: "更早结束", updated: at(10),
			state: chatState{session: "s4", status: "已停止"}},
	}
	a.chatSelect(0)
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, text := range []string{"进行中", "已结束", "今天", "近 7 天", "7 天前"} {
		if _, ok := tt.Find(text); !ok {
			t.Fatalf("%q is missing from the list: %v", text, tt.Texts())
		}
	}
}

func chatGroupItems(groups []chatGroup) []chatListItem {
	var items []chatListItem
	for _, group := range groups {
		items = append(items, group.items...)
		for _, section := range group.sections {
			items = append(items, section.items...)
		}
	}
	return items
}

// TestTheAgentListSearchesTitlesAndHistory covers the search above the
// list: it keeps the conversations whose title, agent or words hold the
// query, and the sessions of the history too.
func TestTheAgentListSearchesTitlesAndHistory(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	now := time.Now().Format(time.RFC3339)
	a.chatTabs = []*chatTab{
		{id: "1", title: "修复登录", updated: now,
			state: chatState{lines: []agentLine{{Kind: "agent", Text: "看看会话的问题"}}}},
		{id: "2", title: "升级依赖", updated: now, state: chatState{}},
	}
	a.chatSelect(0)
	a.vaelSessions = []acpSessionInfo{
		{SessionID: "s-history", Title: "导入的历史", Agent: "Helper", UpdatedAt: now},
	}
	a.chat.rt.sessionsLoaded = true
	a.chatListQuery = "登录"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("修复登录"); !ok {
		t.Fatalf("the matching conversation is missing: %v", tt.Texts())
	}
	if groups := a.chatGroups(); len(chatGroupItems(groups)) != 1 ||
		chatItemTitle(chatGroupItems(groups)[0]) != "修复登录" {
		t.Fatalf("the list did not keep only the match: %+v", groups)
	}
	a.chatListQuery = "历史"
	tt.Frame()
	if _, ok := tt.Find("导入的历史"); !ok {
		t.Fatalf("the history does not match: %v", tt.Texts())
	}
	groups := a.chatGroups()
	items := chatGroupItems(groups)
	if len(items) != 1 || !items[0].history {
		t.Fatalf("the list did not keep only the history: %+v", groups)
	}
	a.chatListQuery = "没有这个会话"
	tt.Frame()
	if _, ok := tt.Find("没有匹配的会话"); !ok {
		t.Fatalf("the empty result says nothing: %v", tt.Texts())
	}
}

// TestAConversationIsATabBesideTheFiles covers the middle: a session opens
// as a tab of the editor, its tab closes without ending the session, and
// the list brings the same tab back rather than adding another.
func TestAConversationIsATabBesideTheFiles(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	path := filepath.Join(a.root, "main.go")
	a.tabs = []*fileTab{{path: path, state: &editor.State{Buffer: editor.NewBuffer("package main\n")}}}
	a.selected = 0
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "标签对话"}}
	a.chatSyncTitle()
	chat := a.chatActive()
	a.openChatCenter(a.chatIndexOf(chat))
	if len(a.tabs) != 2 {
		t.Fatalf("the conversation is missing from the tabs: %d", len(a.tabs))
	}
	if !a.chatTabShown(chat) {
		t.Fatal("the conversation's tab is not the one open")
	}
	a.closeTab(a.globalTabIndex(chatTabPrefix + chat.id))
	if len(a.tabs) != 1 || len(a.chatTabs) != 1 {
		t.Fatalf("closing the tab ended the session too: %d %d", len(a.tabs), len(a.chatTabs))
	}
	a.openChatCenter(0)
	if len(a.tabs) != 2 || !a.chatTabShown(chat) {
		t.Fatalf("the list made another tab: %d", len(a.tabs))
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("标签对话"); !ok {
		t.Fatalf("the conversation is missing from the middle: %v", tt.Texts())
	}
}

func TestSameSessionIDStaysWithOriginatingTab(t *testing.T) {
	a, q := testDispatchApp(t)
	one := &chatTab{id: "1", agent: "A", state: chatState{session: "same"}}
	two := &chatTab{id: "2", agent: "B", state: chatState{session: "same"}}
	a.chatTabs = []*chatTab{one, two}
	a.chatSelect(0)
	a.importAgentSession(acpSessionInfo{Agent: "C", SessionID: "same", Title: "third"})
	if len(chatGroupItems(a.chatGroups())) != 3 {
		t.Fatal("open session hid another Agent's history")
	}
	a.deleteChat("same", "C", nil)
	if len(a.chatTabs) != 2 {
		t.Fatal("deleted an unrelated open tab")
	}
	a.openHistorySession(acpSessionInfo{Agent: "B", SessionID: "same"})
	if a.chatActive() != two {
		t.Fatal("selected another Agent's tab")
	}
	a.chatSelect(0)
	id := 1
	msg := acpMessage{Method: "session/update", Params: []byte(`{"sessionId":"same","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"second"}}}`)}
	ask := acpMessage{ID: &id, Method: "session/request_permission", Params: []byte(`{"sessionId":"same","toolCall":{"title":"second tool"}}`)}
	a.incomingAgent(two, two.rt.run, msg)
	a.incomingAgent(two, two.rt.run, ask)
	pumpUntil(t, q, func() bool { return len(two.state.pending) > 0 })
	if a.chatActive() != one || len(a.chat.state.pending) != 0 || len(a.chat.state.lines) != 0 || !agentSays(two.state.lines, "agent", "second") {
		t.Fatal("message or approval crossed tabs")
	}
	a.chatClose(1)
	a.incomingAgent(two, one.rt.run, msg)
	a.incomingAgent(two, one.rt.run, ask)
	done := false
	a.update(func() { done = true })
	pumpUntil(t, q, func() bool { return done })
	if len(a.chat.state.lines) != 0 || len(a.chat.state.pending) != 0 || a.chatActive() != one {
		t.Fatal("late update applied to surviving tab")
	}
}
