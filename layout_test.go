package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
