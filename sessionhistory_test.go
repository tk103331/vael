package main

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"vael/internal/workspace"
)

func TestTheAgentHistoryListsAndLoads(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	if !a.agentCanList || !a.agentCanLoad {
		t.Fatalf("the capabilities: list=%v load=%v", a.agentCanList, a.agentCanLoad)
	}
	a.setChatMeta("session-old-123456789", workspace.Chat{CreatedByVael: true, Agent: "Helper"}, "Helper")
	a.rightPanel = true
	a.rightSection = "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	pumpUntil(t, queue, func() bool { return len(a.agentSessions) > 0 })
	tt.Frame()
	if _, ok := tt.Find("实现会话列表"); !ok {
		t.Fatalf("the history is not drawn: %v", tt.Texts())
	}
	if got := a.agentSessions[0].Title; got != "当前会话" {
		t.Fatalf("the newest session is %q", got)
	}
	if len(a.agentSessions) != 2 {
		t.Fatalf("the list holds more than Vael's sessions: %+v", a.agentSessions)
	}
	for _, session := range a.agentSessions {
		if session.SessionID == "session-no-title" {
			t.Fatalf("a session Vael did not make is in the list: %+v", a.agentSessions)
		}
	}
	if err := tt.Click("实现会话列表"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool {
		return a.agentSession == "session-old-123456789" && agentSays(a.agentLines, "agent", "旧回答") && !a.agentLoading
	})
	if !agentSays(a.agentLines, "you", "旧问题") {
		t.Fatalf("the replay lost what the user said: %+v", a.agentLines)
	}
	if a.agentLoading {
		t.Fatal("the session is still loading")
	}
	if a.agentStatus != "已连接" {
		t.Fatalf("the status: %q", a.agentStatus)
	}
	if configOf(a.agentConfig, "model") == nil {
		t.Fatalf("the loaded options: %+v", a.agentConfig)
	}
}

// TestAVaelConversationKeepsItsIDAndTitle covers what chats.json holds:
// the conversation ID Vael gave, the ACP session ID, the Agent, and the
// session's title.
func TestAVaelConversationKeepsItsIDAndTitle(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	tab := a.chatActive()
	meta := a.chatMetaOf("s1", "Helper")
	if meta.ID == "" || meta.ID != tab.id {
		t.Fatalf("the Vael ID: %+v, %q", meta, tab.id)
	}
	if meta.SessionID != "s1" || meta.Agent != "Helper" {
		t.Fatalf("the session and agent: %+v", meta)
	}
	pumpUntil(t, queue, func() bool {
		return a.chatMetaOf("s1", "Helper").Title == "助手会话"
	})
}

// TestChatIDsAreReservedFromTheFile covers the IDs across runs: the
// next conversation does not take one the file already holds, and a
// record saved before the IDs existed gets one of its own.
func TestChatIDsAreReservedFromTheFile(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.chats = workspace.Chats{
		"helper\x1fs1": {ID: "chat-7", CreatedByVael: true, Agent: "Helper", SessionID: "s1"},
		"helper\x1fs2": {CreatedByVael: true, Agent: "Helper", SessionID: "s2"},
	}
	a.prepareChatIDs()
	if got := a.nextChatID(); got != "chat-9" {
		t.Fatalf("the next Vael ID is %q", got)
	}
	if meta := a.chats["helper\x1fs2"]; meta.ID == "" {
		t.Fatal("the record saved without an ID got none")
	}
}

// TestTheImportAgentStartsOnce covers the cache of the import list: once
// an Agent was started for it, opening the list again or choosing the
// same Agent does not start another ACP instance.
func TestTheImportAgentStartsOnce(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	defer a.stopImportAgent()
	a.rightPanel, a.rightSection = true, "agent"
	a.agentImportOpen = true
	a.openImportAgent()
	pumpUntil(t, queue, func() bool { return a.importConn != nil && !a.importLoading })
	probe := a.agentProbes["Helper"]
	if probe == nil || probe.conn == nil || a.importConn != probe.conn {
		t.Fatal("the import list did not use the probed ACP process")
	}
	conn, run := a.importConn, a.importRun
	a.agentImportOpen = false
	a.agentImportOpen = true
	a.openImportAgent()
	if a.importConn != conn || a.importRun != run || a.importStarting {
		t.Fatal("opening the import list started the Agent again")
	}
	a.chooseImportAgent("Helper")
	if a.importConn != conn || a.importRun != run {
		t.Fatal("choosing the same Agent started it again")
	}
}

// TestDeletingASessionRemovesItFromTheList covers the delete action: the
// Vael record goes, the agent's session remains importable, and an open
// tab of the session closes.
func TestDeletingASessionRemovesItFromTheList(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	now := time.Now().Format(time.RFC3339)
	a.chats = workspace.Chats{
		"Helper\x1fa": {ID: "chat-1", CreatedByVael: true, Agent: "Helper", SessionID: "a", Title: "会话一", UpdatedAt: now},
		"Helper\x1fb": {ID: "chat-2", CreatedByVael: true, Agent: "Helper", SessionID: "b", Title: "会话二", UpdatedAt: now},
	}
	a.agentSessions = []acpSessionInfo{
		{SessionID: "a", Agent: "Helper", Title: "会话一", UpdatedAt: now},
		{SessionID: "b", Agent: "Helper", Title: "会话二", UpdatedAt: now},
	}
	a.prepareChatIDs()
	tab := &chatTab{id: "chat-1", title: "会话一", agent: "Helper", state: blankChatState()}
	tab.state.session = "a"
	a.chatTabs = []*chatTab{tab}
	a.chatSel = 0
	a.chatActivate(0)
	a.deleteChat("a", "Helper", tab)
	if _, ok := a.chats["Helper\x1fa"]; ok {
		t.Fatalf("the record stayed: %+v", a.chats)
	}
	if len(a.chatTabs) != 0 {
		t.Fatalf("the tab stayed: %+v", a.chatTabs)
	}
	for _, session := range a.vaelSessions {
		if session.SessionID == "a" {
			t.Fatalf("the deleted session stayed in the list: %+v", a.vaelSessions)
		}
	}
	for _, session := range a.agentSessions {
		if session.SessionID == "a" {
			t.Fatalf("the deleted session stayed in the tab's history: %+v", a.agentSessions)
		}
	}
}

func TestImportingAgentSessionRecordsItsAgentAndID(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	defer a.stopImportAgent()
	a.rightPanel = true
	a.rightSection = "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	pumpUntil(t, queue, func() bool { return len(a.agentAvailableSessions) > 0 })
	tt.Frame()
	if err := tt.Click("导入会话"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool { return len(a.importSessions) > 0 })
	if probe := a.agentProbes["Helper"]; probe == nil || probe.conn == nil || a.importConn != probe.conn {
		t.Fatal("the imported list did not keep the ACP process")
	}
	tt.Frame()
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()

	key := chatMetaKey("Helper", "session-old-123456789")
	meta := a.chats[key]
	if !meta.CreatedByVael || meta.Agent != "Helper" || meta.SessionID != "session-old-123456789" {
		t.Fatalf("the imported association: %+v", meta)
	}
	if meta.ID == "" {
		t.Fatalf("the imported session has no Vael ID: %+v", meta)
	}
	if len(a.agentSessions) < 2 {
		t.Fatalf("the imported session is missing from history: %+v", a.agentSessions)
	}
	found := false
	for _, session := range a.agentSessions {
		if session.SessionID == "session-old-123456789" && session.Agent == "Helper" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the imported session is missing from history: %+v", a.agentSessions)
	}

	other := acpSessionInfo{SessionID: "session-old-123456789", Title: "另一个 Agent 的会话", Agent: "Other"}
	a.setChatMeta(other.SessionID, workspace.Chat{CreatedByVael: true, Agent: "Other"}, other.Agent)
	if sessions := a.vaelChatSessions([]acpSessionInfo{other}); len(sessions) != 1 {
		t.Fatalf("the other Agent's imported session was lost: %+v", sessions)
	}
	if got := a.chatMetaOf("session-old-123456789", "Other").Agent; got != "Other" {
		t.Fatalf("session ID collided across Agents: %q", got)
	}
}

// TestTheImportListChoosesAnAgent covers the agent selector of the import
// list: sessions come from the chosen Agent, and are remembered under it.
func TestTheImportListChoosesAnAgent(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	defer a.stopImportAgent()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Other", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.rightPanel, a.rightSection = true, "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("导入会话"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool { return len(a.importSessions) > 0 })
	tt.Frame()
	if err := tt.Click("Agent：Helper"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("导入 Other"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool {
		return a.agentImportName == "Other" && len(a.importSessions) > 0 && !a.importLoading
	})
	tt.Frame()
	for _, session := range a.importSessions {
		if session.Agent != "Other" {
			t.Fatalf("a session came from another Agent: %+v", session)
		}
	}
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	found := false
	for _, meta := range a.chats {
		if meta.CreatedByVael && meta.Agent == "Other" && meta.SessionID != "" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("the imported session did not keep its Agent and ID: %+v", a.chats)
	}
}

// TestTheImportListFiltersSessions covers the search above the loaded
// sessions: the list scrolls, and keeps only the sessions that match.
func TestTheImportListFiltersSessions(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: "helper --acp"}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen, a.agentImportName = "Helper", "Helper"
	a.ensureChats()
	a.agentImportOpen = true
	a.importCanList = true
	a.importSessions = []acpSessionInfo{
		{SessionID: "session-login", Title: "修复登录", Agent: "Helper", UpdatedAt: time.Now().Format(time.RFC3339)},
		{SessionID: "session-deps", Title: "升级依赖", Agent: "Helper", UpdatedAt: time.Now().Format(time.RFC3339)},
	}
	a.importQuery = "登录"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("修复登录"); !ok {
		t.Fatalf("the matching session is missing: %v", tt.Texts())
	}
	if _, ok := tt.Find("升级依赖"); ok {
		t.Fatalf("the other session is still there: %v", tt.Texts())
	}
	if _, ok := tt.Find("搜索导入会话"); !ok {
		t.Fatalf("the sessions have no search: %v", tt.Texts())
	}
}

func TestTheAgentPanelHasNoStopAgentButton(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	a.rightPanel = true
	a.rightSection = "agent"
	a.agentBusy = true
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("取消本轮"); ok {
		t.Fatalf("the toolbar still cancels the turn: %v", tt.Texts())
	}
	if _, ok := tt.Find("停止 Agent"); ok {
		t.Fatalf("the panel still shows a stop-agent button: %v", tt.Texts())
	}
	if _, ok := tt.Find("停止"); !ok {
		t.Fatalf("the composer's stop is gone: %v", tt.Texts())
	}
	_ = queue
}

func TestTheHistoryWithoutTheListCapability(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	a.rightPanel = true
	a.rightSection = "agent"
	a.agentImportOpen = true
	a.agentImportName = "Helper"
	a.importStarting, a.importLoading = false, false
	a.importCanList = false
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("这个 Agent 不支持列出会话（session/list）。"); !ok {
		t.Fatalf("the note is not drawn: %v", tt.Texts())
	}
	_ = queue
}

func TestASessionIsNamedInShort(t *testing.T) {
	if got := shortSessionID("session-old-123456789"); got != "session-…6789" {
		t.Fatalf("the short ID: %q", got)
	}
	if got := shortSessionID("s1"); got != "s1" {
		t.Fatalf("a short ID was cut: %q", got)
	}
	if got := sessionWhen(""); got != "" {
		t.Fatalf("no date became %q", got)
	}
}
