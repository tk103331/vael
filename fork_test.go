package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestAnAgentCanForkAConversation covers session/fork: the agent's
// capability is read, a new session opens in a tab of its own, and the
// source conversation is left alone.
func TestAnAgentCanForkAConversation(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	if !a.chat.rt.canFork {
		t.Fatal("the agent said it can fork, but Vael did not read it")
	}
	parent := a.chatActive()
	a.forkAgentSession("s1")
	pumpUntil(t, queue, func() bool {
		return len(a.chatTabs) > 1 && a.chatActive().state.session == "forked1" &&
			a.chat.rt.conn != nil && !a.chat.state.loading && agentSays(a.chat.state.lines, "agent", "旧回答")
	})
	tab := a.chatActive()
	if tab.rt.conn == parent.rt.conn || parent.rt.forkPending != "" {
		t.Fatal("fork did not finish on an independent connection")
	}
	// The title of the fork comes from the agent's own update.
	pumpUntil(t, queue, func() bool { return tab.title == "分叉会话" })
	if !strings.Contains(tab.state.lines[0].Text, "已从「") ||
		!strings.Contains(tab.state.lines[0].Text, "」分叉出新会话") {
		t.Fatalf("the note of the fork: %+v", tab.state.lines)
	}
	if tab.state.config == nil || tab.state.modeID == "" {
		t.Fatalf("the selectors of the fork: %+v", tab.state)
	}
	// The source conversation is still there, with its own session.
	if a.chatTabs[0].state.session != "s1" {
		t.Fatalf("the source session changed: %+v", a.chatTabs[0].state.session)
	}
	if a.chat.rt.forkPending != "" {
		t.Fatal("the editor still thinks a fork is in flight")
	}
	// The fork is offered in the menu of the conversation.
	a.rightPanel, a.rightSection = true, "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if !tt.HasText("分叉会话") {
		t.Fatalf("the fork tab is not drawn: %v", tt.Texts())
	}
}

func TestForkUpdatesBeforeAndAfterResponse(t *testing.T) {
	a, q := testDispatchApp(t)
	parent := a.chatActive()
	parent.agent, parent.state.session = "test", "source"
	parent.rt.forkPending = "source"
	other := &chatTab{id: a.nextChatID(), agent: parent.agent, title: "unrelated", state: chatState{session: "fork"}}
	a.chatTabs = append(a.chatTabs, other)
	send := func(from *chatTab, params string) {
		t.Helper()
		a.incomingAgent(from, from.rt.run, acpMessage{Method: "session/update", Params: []byte(params)})
		done := false
		a.update(func() { done = true })
		pumpUntil(t, q, func() bool { return done })
	}
	send(parent, `{"sessionId":"fork","update":{"sessionUpdate":"session_info_update","title":"early"}}`)
	send(parent, `{"sessionId":"unrelated","update":{"sessionUpdate":"session_info_update","title":"wrong"}}`)
	parent.rt.forkPending = ""
	a.openForkedChat(parent, "source", acpSession{SessionID: "fork"})
	fork := a.chatActive()
	if fork.title != "early" || parent.title == "early" || other.title != "unrelated" {
		t.Fatal("early updates did not match the returned fork ID")
	}
	a.chatSelect(1)
	send(parent, `{"sessionId":"fork","update":{"sessionUpdate":"session_info_update","title":"late"}}`)
	fork.state.loading = true
	send(fork, `{"sessionId":"wrong","update":{"sessionUpdate":"session_info_update","title":"wrong"}}`)
	fork.state.loading = false
	send(parent, `{"sessionId":"fork","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"wrong"}}}`)
	a.stopAgentFor(parent)
	send(parent, `{"sessionId":"fork","update":{"sessionUpdate":"session_info_update","title":"wrong"}}`)
	if fork.title != "late" || agentSays(fork.state.lines, "agent", "wrong") || other.title != "unrelated" || a.chatActive() != other {
		t.Fatal("late updates crossed connection or selection boundaries")
	}
}

// TestAnAgentThatCannotForkSaysSo covers an agent that did not advertise
// the capability: Vael does not send a request it will not understand.
func TestAnAgentThatCannotForkSaysSo(t *testing.T) {
	a := newApp()
	defer func() {
		a.chat.rt.conn, a.chat.state.session = nil, ""
		a.shutdown()
	}()
	a.chat.rt.conn, a.chat.state.session = &acpConn{}, "s1"
	a.chat.rt.canFork = false
	a.forkAgentSession("s1")
	if !strings.Contains(a.message, "不支持分叉") {
		t.Fatalf("the message: %q", a.message)
	}
}
