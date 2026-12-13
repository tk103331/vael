package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
	"vael/internal/workspace"
)

func TestTheAgentOffersItsCommands(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	pumpUntil(t, queue, func() bool { return len(a.chat.state.commands) > 0 })
	if a.chat.state.commands[0].Name != "review" {
		t.Fatalf("commands: %+v", a.chat.state.commands)
	}
	a.chat.state.input, a.chat.state.caret, a.chat.state.caretPending = "/rev", 4, 4
	a.updateAgentToken()
	candidates := a.agentCandidates()
	if len(candidates) == 0 {
		t.Fatal("the command was not offered for /rev")
	}
	a.rightPanel, a.rightSection = true, "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("插入 /review · 审查代码"); err != nil {
		t.Fatalf("the command chip is not there: %v (%v)", err, tt.Texts())
	}
	if !strings.HasPrefix(a.chat.state.input, "/review ") || a.chat.state.command != "review" {
		t.Fatalf("the command was not inserted: %q %q", a.chat.state.input, a.chat.state.command)
	}
	a.chat.state.input += "检查 main.go"
	a.sendToAgent()
	pumpUntil(t, queue, func() bool { return !a.chat.state.busy })
	if lines := a.chat.state.lines; len(lines) == 0 || lines[len(lines)-1].Kind != "agent" {
		t.Fatalf("the agent did not answer: %+v", lines)
	}
	if a.chat.state.refs != nil || a.chat.state.command != "" {
		t.Fatal("the command stayed after sending")
	}
}

func TestAnAtMentionCarriesTheFileToThePrompt(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = "/project"
	a.index.Files = []string{"main.go", "internal/store/store.go"}
	a.chat.state.input, a.chat.state.caret = "看看 @store", 10
	a.updateAgentToken()
	candidates := a.agentCandidates()
	if len(candidates) == 0 || !strings.Contains(candidates[0].label, "store.go") {
		t.Fatalf("candidates: %+v", candidates)
	}
	a.chooseAgentCandidate(candidates[0])
	if !strings.Contains(a.chat.state.input, "@internal/store/store.go") {
		t.Fatalf("the path was not inserted: %q", a.chat.state.input)
	}
	if len(a.chat.state.refs) != 1 || a.chat.state.refs[0].Path != "/project/internal/store/store.go" {
		t.Fatalf("the reference: %+v", a.chat.state.refs)
	}
	blocks := a.agentPromptBlocks(a.chat.state.input)
	if len(blocks) < 2 {
		t.Fatalf("no content blocks: %+v", blocks)
	}
	link, ok := blocks[1].(map[string]any)
	if !ok || link["type"] != "resource_link" || link["name"] != "internal/store/store.go" {
		t.Fatalf("the file block: %+v", blocks)
	}
	if !strings.Contains(link["uri"].(string), "internal/store/store.go") {
		t.Fatalf("the uri: %v", link["uri"])
	}
	// A mention written by hand also travels with the prompt.
	a.chat.state.refs = nil
	blocks = a.agentPromptBlocks("解释 @main.go")
	if len(blocks) < 2 || blocks[1].(map[string]any)["name"] != "main.go" {
		t.Fatalf("a typed mention was not sent: %+v", blocks)
	}
}

func TestSelectedCodeIsAddedToTheConversation(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	path := filepath.Join(a.root, "main.go")
	b := editor.NewBuffer("package main\n\nfunc main() {}\n")
	tab := &fileTab{path: path, state: &editor.State{Buffer: b}}
	tab.state.Select(14, 24)
	a.addSelectionToAgent(tab)
	if len(a.chat.state.refs) != 1 || a.chat.state.refs[0].Kind != "selection" {
		t.Fatalf("the reference: %+v", a.chat.state.refs)
	}
	if a.chat.state.refs[0].Line != "3" || !strings.Contains(a.chat.state.refs[0].Text, "func main") {
		t.Fatalf("the selected text: %+v", a.chat.state.refs[0])
	}
	if !a.rightPanel || a.rightSection != "agent" {
		t.Fatal("the conversation was not opened")
	}
	blocks := a.agentPromptBlocks("这段代码做什么？")
	if len(blocks) < 2 || !strings.Contains(blocks[1].(map[string]any)["text"].(string), "func main") {
		t.Fatalf("the selection did not travel: %+v", blocks)
	}
	// Adding the same selection twice keeps one chip.
	a.addSelectionToAgent(tab)
	if len(a.chat.state.refs) != 1 {
		t.Fatalf("the reference was duplicated: %+v", a.chat.state.refs)
	}
}

func TestFileTreeAddsAFileToTheConversation(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return len(a.entries[a.root]) > 0 })
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.RightClick("main.go"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("添加到对话"); err != nil {
		t.Fatal(err)
	}
	if len(a.chat.state.refs) != 1 || a.chat.state.refs[0].Path != filepath.Join(root, "main.go") {
		t.Fatalf("the tree file was not added: %+v", a.chat.state.refs)
	}
	tt.Frame()
	if _, ok := tt.Find("移除引用 main.go"); !ok {
		t.Fatalf("the chip is not shown: %v", tt.Texts())
	}
}

func TestTheAgentPanelKeepsConversationsAsItsOwnSessions(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	path := filepath.Join(a.root, "main.go")
	b := editor.NewBuffer("package main\n")
	a.tabs = []*fileTab{{path: path, state: &editor.State{Buffer: b}}}
	a.selected = 0
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	a.chat.state.status = "已连接"
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第一条对话"}}
	a.chatSyncTitle()
	a.chatNew()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第二条对话"}}
	a.chatSyncTitle()
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, text := range []string{"第一条对话", "第二条对话", "Agent 输入"} {
		if _, ok := tt.Find(text); !ok {
			t.Fatalf("%q is missing: %v", text, tt.Texts())
		}
	}
	// The conversations are tabs too, beside the file's.
	if len(a.tabs) != 2 || a.tabs[0].path != path || a.tabs[1].chat == nil {
		t.Fatalf("the conversations are not tabs of the editor: %+v", a.tabs)
	}
	if err := tt.Click("第一条对话"); err != nil {
		t.Fatal(err)
	}
	if len(a.chat.state.lines) != 1 || a.chat.state.lines[0].Text != "第一条对话" {
		t.Fatalf("the first tab did not come back: %+v", a.chat.state.lines)
	}
	if !a.chatTabShown(a.chatActive()) || len(a.tabs) != 3 {
		t.Fatalf("the session did not open its tab: %d", len(a.tabs))
	}
	if err := tt.Click("第二条对话"); err != nil {
		t.Fatal(err)
	}
	if a.chat.state.lines[0].Text != "第二条对话" {
		t.Fatalf("the second tab was lost: %+v", a.chat.state.lines)
	}
	if len(a.tabs) != 3 {
		t.Fatalf("the second session made another tab: %d", len(a.tabs))
	}
	// Closing a conversation takes its tab and leaves the others.
	first := a.chatIndexOf(a.chatTabs[0])
	a.chatClose(first)
	if len(a.chatTabs) != 1 || a.chatTabs[0].title != "第二条对话" {
		t.Fatalf("the tab did not close: %+v", a.chatTabs)
	}
	if len(a.tabs) != 2 || a.tabs[0].path != path {
		t.Fatalf("closing a conversation left its tab behind: %+v", a.tabs)
	}
}

func TestOpeningAFileLeavesTheAgentTabsAlone(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	path := filepath.Join(a.root, "main.go")
	b := editor.NewBuffer("package main\n")
	a.tabs = []*fileTab{{path: path, state: &editor.State{Buffer: b}}}
	a.selected = 0
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第一条对话"}}
	a.chatSyncTitle()
	a.chatNew()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第二条对话"}}
	a.chatSyncTitle()
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	before := a.chat
	a.focusTab(0)
	tt.Frame()
	if a.chat != before {
		t.Fatal("opening a file changed the chosen conversation")
	}
	if a.active() == nil || a.active().path != path {
		t.Fatal("the file did not take the editor")
	}
	if len(a.tabs) != 2 {
		t.Fatalf("opening a file dropped the conversation's tab: %d", len(a.tabs))
	}
	for _, text := range []string{"第一条对话", "第二条对话"} {
		if _, ok := tt.Find(text); !ok {
			t.Fatalf("the agent tab %q went away", text)
		}
	}
}

func TestAHistorySessionOpensInANewPanelTab(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	before := len(a.chatTabs)
	now := time.Now()
	// Anchor the days to noon, so a test near midnight still has a session
	// of today and one of yesterday.
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	noon := func(daysAgo int) time.Time {
		return startOfDay.AddDate(0, 0, -daysAgo).Add(12 * time.Hour)
	}
	a.vaelSessions = []acpSessionInfo{
		{SessionID: "session-today-123456", Title: "今天的会话", UpdatedAt: now.Format(time.RFC3339)},
		{SessionID: "session-old-123456789", Title: "昨天的会话", UpdatedAt: noon(1).Format(time.RFC3339)},
		{SessionID: "session-week-1234567", Title: "上周的会话", UpdatedAt: noon(4).Format(time.RFC3339)},
		{SessionID: "session-month-123456", Title: "上月的会话", UpdatedAt: noon(20).Format(time.RFC3339)},
	}
	a.chat.rt.sessionsLoaded = true
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, title := range []string{"今天的会话", "昨天的会话", "上周的会话", "上月的会话"} {
		if _, ok := tt.Find(title); !ok {
			t.Fatalf("the history session %q is missing: %v", title, tt.Texts())
		}
	}
	if err := tt.Click("昨天的会话"); err != nil {
		t.Fatalf("the history session is not listed: %v", err)
	}
	pumpUntil(t, queue, func() bool {
		return a.chatActive().state.session == "session-old-123456789" &&
			agentSays(a.chat.state.lines, "agent", "旧回答")
	})
	if len(a.chatTabs) != before+1 {
		t.Fatalf("the session did not get a tab: %+v", a.chatTabs)
	}
	if a.chatTabs[len(a.chatTabs)-1].state.session != "session-old-123456789" {
		t.Fatalf("the wrong tab was opened: %+v", a.chatTabs)
	}
	if len(a.tabs) == 0 || !a.chatTabShown(a.chatActive()) {
		t.Fatal("the session did not open a tab")
	}
	if a.chatActive().state.session != "session-old-123456789" {
		t.Fatalf("the wrong tab was opened: %+v", a.chatTabs)
	}
	meta := a.chatMetaOf("session-old-123456789", "Helper")
	if meta.ID == "" || a.chatActive().id != meta.ID {
		t.Fatalf("the tab lost the Vael ID of the session: %+v, %q", meta, a.chatActive().id)
	}
	if got, want := a.chatActive().updated, noon(1).Format(time.RFC3339); got != want {
		t.Fatalf("opening the session changed its time: %q, not %q", got, want)
	}
}

func TestChatEndedPeriodBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for days, want := range map[int]string{0: "今天", 1: "近 7 天", 6: "近 7 天", 7: "7 天前", 30: "7 天前"} {
		if got := chatEndedPeriod(now.AddDate(0, 0, -days), now); got != want {
			t.Errorf("%d days ago: %q, want %q", days, got, want)
		}
	}
}

func TestTheSessionListShowsEveryConversation(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	a.chat.state.status = "已连接"
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "唯一对话"}}
	a.chatSyncTitle()
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if !a.chatTabShown(a.chatActive()) {
		t.Fatal("the conversation did not open in the middle")
	}
	if _, ok := tt.Find("唯一对话"); !ok {
		t.Fatalf("the session is missing from the list: %v", tt.Texts())
	}
	a.chatNew()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第二对话"}}
	a.chatSyncTitle()
	tt.Frame()
	if _, ok := tt.Find("第二对话"); !ok {
		t.Fatalf("the second session is missing: %v", tt.Texts())
	}
	if len(a.chatTabs) != 2 {
		t.Fatalf("the sessions: %+v", a.chatTabs)
	}
}

func TestOpeningTheAgentPanelStartsTheChosenAgent(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.shutdown()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.rightPanel, a.rightSection = true, "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	if a.chat.rt.conn == nil || a.chat.state.session == "" {
		t.Fatalf("the agent did not start: %v %q", a.chat.rt.conn != nil, a.chat.state.session)
	}
}

func TestTheNewChatButtonListsTheAgentTypes(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	a.rightPanel, a.rightSection = true, "agent"
	if err := a.agents.Add(workspace.Agent{Name: "Other", Command: "other --acp"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("新对话 · 选择 Agent"); err != nil {
		t.Fatalf("the new chat button is missing: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"新对话 · Helper", "新对话 · Other", "在设置中添加…"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("%q is not in the floating panel: %v", want, tt.Texts())
		}
	}
	// The panel's title no longer closes it; the bar on the right does.
	if _, ok := tt.Find("关闭面板"); ok {
		t.Fatal("the title still has a close button")
	}
	pumpUntil(t, queue, func() bool { return a.chat.rt.conn != nil })
}

func TestTheAgentToolbarHasNewChatAndImportOrNotConnected(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, label := range []string{"新对话 · 选择 Agent", "导入会话"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("%q is missing before an agent starts: %v", label, tt.Texts())
		}
	}
	if err := tt.Click("导入会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("还没有配置 Agent"); !ok {
		t.Fatalf("the import panel says nothing with no agents: %v", tt.Texts())
	}
	if _, ok := tt.Find("会话历史"); ok {
		t.Fatal("the history button is still in the toolbar")
	}
}

func TestANewConversationTabStartsEmpty(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.ensureChats()
	a.chat.state.lines = []agentLine{{Kind: "you", Text: "第一条对话"}}
	a.chatSyncTitle()
	a.chatNew()
	if len(a.chat.state.lines) != 0 {
		t.Fatalf("the new conversation is not empty: %+v", a.chat.state.lines)
	}
	if len(a.chatTabs) != 2 {
		t.Fatalf("tabs: %d", len(a.chatTabs))
	}
	a.chatSelect(0)
	if a.chat.state.lines[0].Text != "第一条对话" {
		t.Fatalf("the first tab was lost: %+v", a.chat.state.lines)
	}
}
