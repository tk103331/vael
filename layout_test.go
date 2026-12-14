package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

func TestCompactWorkspaceControls(t *testing.T) {
	a, _ := testDispatchApp(t)
	name := strings.Repeat("long-project-", 6)
	a.root = "/projects/" + name
	a.repo = &workspace.Repository{Root: a.root, Branch: strings.Repeat("feature/", 12)}
	a.worktrees = []workspace.Worktree{{Path: a.root}}
	for i := range 12 {
		buf := editor.NewBuffer("")
		buf.Set("    edited")
		a.tabs = append(a.tabs, &fileTab{path: a.root + "/document-" + itoa(i) + ".go", state: &editor.State{Buffer: buf}})
	}
	a.selected = 0
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{
		"关闭窗口", "环境：本机环境", "项目：" + name, "Worktree：主工作区", "分支：" + a.repo.Branch,
		"快速打开文件…", "显示/隐藏侧栏", "显示/隐藏底部面板", "显示/隐藏结构面板",
		"全部标签页", "拆分编辑器", "空格: 4", "LF",
	} {
		r, ok := tt.Find(label)
		if !ok || r.W < 10 || r.H < 10 || r.H > 40 || r.X < 0 || r.Y < 0 || r.X+r.W > 640 || r.Y+r.H > 480 {
			t.Errorf("%s outside workspace: %+v", label, r)
		}
	}
	for _, label := range []string{"未保存", "行 1，列 1", "本地"} {
		r, ok := tt.Find(label)
		if !ok || r.H < 10 || r.W < 20 || r.H > 18 || r.Y < 452 || r.Y+r.H >= 480 {
			t.Errorf("%s wrapped or clipped in status bar: %+v", label, r)
		}
	}
	a.focusPaneTab(0, len(a.tabs)-1)
	tt.Frame()
	tt.Frame()
	if r, ok := tt.Find("关闭 document-11.go"); !ok || r.W < 15 {
		t.Errorf("selected tab not revealed: %+v", r)
	}
	if err := tt.Click("快速打开文件…"); err != nil || !a.quickOpen {
		t.Fatalf("quick open unavailable: %v", err)
	}
	tt.Frame()
	if r, ok := tt.Find("快速打开文件名"); !ok || r.X < 12 || r.X+r.W > 628 || r.W < 300 {
		t.Errorf("quick open is clipped: %+v", r)
	}
}

func TestNarrowAgentDraft(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	a.chat.draft = true
	side, share := a.sideWidth, a.rightShare
	for _, width := range []int{640, 880} {
		tt := ui.NewTester(a.view, width, 580)
		tt.Frame()
		tt.Frame()
		input, ok := tt.Find("Agent 输入")
		send, found := tt.Find("发送")
		start, visible := tt.Find("启动 Agent")
		if !ok || !found || !visible || input.W < 190 || send.W < 16 || start.W < 50 ||
			send.X < input.X || send.X+send.W > input.X+input.W || send.Y < input.Y || send.Y+send.H > input.Y+input.H {
			t.Errorf("%d: draft controls clipped: input=%+v send=%+v start=%+v", width, input, send, start)
		}
		for _, label := range []string{"导入会话", "新对话 · 选择 Agent"} {
			if r, ok := tt.Find(label); !ok || r.W < 22 || r.X < input.X+input.W {
				t.Errorf("%d: session action %s clipped: %+v", width, label, r)
			}
		}
	}
	if side != a.sideWidth || share != a.rightShare {
		t.Error("resizing overwrote the saved panel sizes")
	}
}

func TestWelcomeScrollsToLastProject(t *testing.T) {
	a, _ := testDispatchApp(t)
	for i := range 6 {
		a.environments.Recent = append(a.environments.Recent, workspace.Environment{Root: "/projects/project-" + itoa(i)})
	}
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	first, ok := tt.Find("/projects/project-0")
	if !ok || first.H < 40 || first.X < a.sideWidth || first.X+first.W > 640 {
		t.Fatalf("first project clipped: %+v", first)
	}
	tt.Scroll(first.X+10, first.Y+10, 0, 800)
	tt.Frame()
	if last, ok := tt.Find("/projects/project-5"); !ok || last.H != first.H || last.Y+last.H > 452 {
		t.Errorf("last project clipped: %+v", last)
	}
}

func TestTerminalHeaderWithManySessions(t *testing.T) {
	// Render only the header so the test doesn't need any shell processes.
	a := newApp()
	defer a.shutdown()
	for i := range 12 {
		a.terms = append(a.terms, &shellTab{name: "shell session " + itoa(i)})
	}
	defer func() { a.terms = nil }()
	a.termSelected = 11
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).FillWidth().Height(34).Children(func() { a.terminalHeader(c, a.colors()) })
	}, 340, 180)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"结束 shell session 11", "新建终端", "终端会话"} {
		if r, ok := tt.Find(label); !ok || r.W < 16 || r.X+r.W > 340 {
			t.Errorf("terminal header clipped %s: %+v", label, r)
		}
	}
	if err := tt.Click("终端会话"); err != nil || !a.termMenuOpen {
		t.Fatalf("session menu unavailable: %v", err)
	}
	tt.Frame()
	end, ok := tt.Find("结束当前终端")
	if !ok || end.H < 20 || end.Y+end.H > 180 {
		t.Fatalf("session menu extends past the window: %+v", end)
	}
	tt.Scroll(end.X+10, end.Y-15, 0, 800)
	tt.Frame()
	if after, ok := tt.Find("结束当前终端"); !ok || after != end {
		t.Error("end session action moved with the list")
	}
}

func TestCompactCommandPalette(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.paletteOpen = true
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	footer := "↑↓ 选择 · Enter 执行 · Esc 关闭 · " + itoa(len(a.commands())) + " 条结果"
	for _, label := range []string{"命令面板", footer} {
		if r, ok := tt.Find(label); !ok || r.H < 8 || r.X < 12 || r.Y < 12 || r.X+r.W > 628 || r.Y+r.H > 468 {
			t.Errorf("palette clipped %s: %+v", label, r)
		}
	}
}

func TestActivityButtonsAndBadges(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.repo = &workspace.Repository{}
	for _, size := range []int{24, 28, 32} {
		a.activitySize = size
		a.sidebar, a.section = true, "commit"
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Row(c).Fill().Children(func() {
				a.activityView(c, a.colors())
				a.bottomStrip(c, a.colors())
				a.rightBar(c, a.colors())
			})
		}, 160, 300)
		tt.Frame()
		for _, label := range []string{"Commit", "语言服务器", "设置", "显示/隐藏大纲", "面板：端口转发", "面板：调试"} {
			if r, ok := tt.Find(label); !ok || r.W != float32(size) || r.H != r.W {
				t.Errorf("size %d: %s button %+v", size, label, r)
			}
		}
		button, _ := tt.Find("Commit")
		for _, tc := range []struct {
			count int
			badge string
		}{{3, "3"}, {99, "99"}, {100, "99+"}, {12345, "99+"}} {
			a.repo.Changes = make([]workspace.Change, tc.count)
			tt.Frame()
			r, ok := tt.Find(tc.badge)
			if !ok || r.W < 5 || r.H < 9 || r.X < button.X || r.Y < button.Y || r.X+r.W > button.X+button.W || r.Y+r.H > button.Y+button.H {
				t.Errorf("size %d: count %d badge %+v outside %+v", size, tc.count, r, button)
			}
		}
		badge, _ := tt.Find("99+")
		tt.Move(badge.X+badge.W/2, badge.Y+badge.H/2)
		tt.Advance(time.Second)
		if !tt.HasText("Commit · 12345") {
			t.Error("hover did not reveal the full count")
		}
		if err := tt.Click("99+"); err != nil || a.sidebar {
			t.Fatalf("badge intercepted the panel click: %v", err)
		}
		a.repo.Changes = nil
		tt.Frame()
		if after, _ := tt.Find("Commit"); after != button || tt.HasText("99+") {
			t.Error("clearing the count moved the button or left a badge")
		}
	}
}

func TestShortBottomPanel(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.showTerminal()
	a.activitySize = 32
	tt := ui.NewTester(a.view, 860, 490)
	tt.Frame()
	first, ok := tt.Find("面板：终端")
	if !ok || first.H == 0 {
		t.Fatal("missing terminal panel")
	}
	tt.Scroll(first.X+10, first.Y+10, 0, 800)
	tt.Frame()
	if err := tt.Click("面板：调试"); err != nil || a.bottomTab != "debug" {
		t.Fatalf("last panel unreachable: %v", err)
	}
}

// TestTheConversationKeepsTheComposerInView checks that a long
// conversation scrolls in its own room, instead of pushing the box that
// asks the agent below the panel.
func TestTheConversationKeepsTheComposerInView(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.ensureChats()
	a.chatActive().draft = false
	a.chat.state.status = "已连接"
	for i := 0; i < 60; i++ {
		a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "agent", Text: strings.Repeat("长消息 ", 20)})
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	tt.Frame()
	send, ok := tt.Find("发送")
	if !ok || send.H == 0 || send.W == 0 {
		t.Fatalf("the send button is out of the panel: %v %+v", ok, send)
	}
	input, ok := tt.Find("Agent 输入")
	if !ok || input.H == 0 {
		t.Fatalf("the composer is out of the panel: %v %+v", ok, input)
	}
	// Two lines to write in, with the button inside the box.
	if input.H < 40 || input.H > 70 {
		t.Fatalf("the box is %v high, not two lines", input.H)
	}
	if send.X < input.X || send.X+send.W > input.X+input.W ||
		send.Y < input.Y || send.Y+send.H > input.Y+input.H {
		t.Fatalf("the button is not inside the box: %+v, %+v", send, input)
	}
	if a.chat.state.scroll.MaxY <= 0 {
		t.Fatalf("the conversation does not scroll: %+v", a.chat.state.scroll)
	}
}

func TestTheConversationGoesBackToItsEnd(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.ensureChats()
	a.chatActive().draft = false
	a.chat.state.status = "已连接"
	for i := 0; i < 60; i++ {
		a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "agent", Text: strings.Repeat("长消息 ", 20)})
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	tt.Frame()
	// At the end, the button is not there.
	a.chat.state.scroll.Y = math.MaxFloat32
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("回到底部"); ok {
		t.Fatal("the button shows at the end of the conversation")
	}
	a.chat.state.scroll.Y = 0
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("回到底部"); !ok {
		t.Fatalf("the button does not show above the conversation: %v", tt.Texts())
	}
	if err := tt.Click("回到底部"); err != nil {
		t.Fatal(err)
	}
	// The glide to the end moves the scroll over the frames that follow.
	for i := 0; i < 30 && a.chat.state.scroll.Y < a.chat.state.scroll.MaxY/2; i++ {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	if a.chat.state.scroll.Y < a.chat.state.scroll.MaxY/2 {
		t.Fatalf("the conversation did not go back: %v of %v", a.chat.state.scroll.Y, a.chat.state.scroll.MaxY)
	}
}

// TestTheComposerSwitchesItsButton checks the one button of the box: send
// when nothing runs, stop when a turn does.
func TestTheComposerSwitchesItsButton(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.chat.state.status = "已连接"
	a.chat.state.input = "问一句"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("发送"); !ok {
		t.Fatalf("the send is not drawn: %v", tt.Texts())
	}
	a.chat.state.busy = true
	tt.Frame()
	if _, ok := tt.Find("停止"); !ok {
		t.Fatalf("the stop is not drawn while a turn runs: %v", tt.Texts())
	}
	if _, ok := tt.Find("发送"); ok {
		t.Fatalf("the send is drawn while a turn runs: %v", tt.Texts())
	}
	a.chat.state.busy = false
	tt.Frame()
	if _, ok := tt.Find("发送"); !ok {
		t.Fatalf("the send came not back: %v", tt.Texts())
	}
}
