package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTheComposerShowsTheQueueAndPictures draws the panel with a waiting
// message and an attached picture, so that the chips of both hold.
func TestTheComposerShowsTheQueueAndPictures(t *testing.T) {
	a := newApp()
	defer func() {
		a.chat.rt.conn, a.chat.state.session = nil, ""
		a.shutdown()
	}()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.chat.rt.conn, a.chat.state.session, a.chat.state.status = &acpConn{}, "s1", "已连接"
	a.chat.state.busy = true
	a.chat.state.queue = []agentQueued{{Text: "排队的问题"}}

	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	a.addAgentImage(data.Bytes(), "shot.png")

	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if !tt.HasText("待发送 1 条") || !tt.HasText("排队的问题") {
		t.Fatalf("the queue is not there: %v", tt.Texts())
	}
	if !tt.HasText("shot.png · 4×3") {
		t.Fatalf("the picture is not there: %v", tt.Texts())
	}
}

// TestMessagesWaitWhileTheAgentWorks covers the queue of the composer:
// what is typed during a turn waits, with its references, and goes back
// to the box when the user wants to edit it.
func TestMessagesWaitWhileTheAgentWorks(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	// A connection that is there, and a turn that runs: nothing is sent,
	// so no agent process is needed.
	a.chat.rt.conn = &acpConn{}
	a.chat.state.session = "s1"
	a.chat.state.busy = true

	a.chat.state.input = "第二条"
	a.sendToAgent()
	if len(a.chat.state.queue) != 1 || a.chat.state.queue[0].Text != "第二条" {
		t.Fatalf("the queue: %+v", a.chat.state.queue)
	}
	if a.chat.state.input != "" {
		t.Fatalf("the box still holds %q", a.chat.state.input)
	}
	if agentSays(a.chat.state.lines, "you", "第二条") {
		t.Fatal("a message of the queue was shown as sent")
	}

	a.chat.state.input = "第三条"
	a.chat.state.refs = []agentRef{{Kind: "file", Path: "/p/main.go", Rel: "main.go"}}
	a.sendToAgent()
	if len(a.chat.state.queue) != 2 || len(a.chat.state.queue[1].Refs) != 1 {
		t.Fatalf("the second message: %+v", a.chat.state.queue)
	}
	if a.chat.state.refs != nil {
		t.Fatal("the references stayed in the box after queueing")
	}

	// A click takes the first message back, with its references.
	a.editQueuedAgent(0)
	if len(a.chat.state.queue) != 1 || a.chat.state.queue[0].Text != "第三条" {
		t.Fatalf("the queue after editing: %+v", a.chat.state.queue)
	}
	if a.chat.state.input != "第二条" {
		t.Fatalf("the box: %q", a.chat.state.input)
	}

	// The queue of a conversation goes with its tab.
	a.chat.rt.conn, a.chat.state.session, a.chat.state.busy = nil, "", false
	a.ensureChats()
	a.chatSyncTitle()
	a.chatNew()
	if len(a.chat.state.queue) != 0 {
		t.Fatalf("the new conversation inherited the queue: %+v", a.chat.state.queue)
	}
	a.chatSelect(0)
	if len(a.chat.state.queue) != 1 || a.chat.state.input != "第二条" {
		t.Fatalf("the old conversation lost its queue: %+v %q", a.chat.state.queue, a.chat.state.input)
	}
}

// TestTheQueueGoesWhenTheTurnEnds sends a message that waited, once the
// turn of the agent is free again.
func TestTheQueueGoesWhenTheTurnEnds(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	a.chat.state.queue = []agentQueued{{Text: "排队的问题"}}
	a.flushAgentQueue()
	pumpUntil(t, queue, func() bool {
		return !a.chat.state.busy && agentSays(a.chat.state.lines, "you", "排队的问题") &&
			agentSays(a.chat.state.lines, "agent", "你好")
	})
	if len(a.chat.state.queue) != 0 {
		t.Fatalf("the queue: %+v", a.chat.state.queue)
	}
}

// TestAPictureTravelsWithThePrompt attaches an image the way a paste
// does, and reads the content block the agent gets.
func TestAPictureTravelsWithThePrompt(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()

	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	a.addAgentImage(data.Bytes(), "shot.png")
	if len(a.chat.state.refs) != 1 {
		t.Fatalf("the references: %+v", a.chat.state.refs)
	}
	ref := a.chat.state.refs[0]
	if ref.Kind != "image" || ref.Mime != "image/png" || ref.Src == nil {
		t.Fatalf("the picture: %+v", ref)
	}
	if !strings.Contains(ref.Rel, "shot.png") || !strings.Contains(ref.Rel, "4×3") {
		t.Fatalf("the label: %q", ref.Rel)
	}

	blocks := a.agentPromptBlocks("看这张图")
	if len(blocks) != 2 {
		t.Fatalf("the blocks: %+v", blocks)
	}
	picture, ok := blocks[1].(map[string]any)
	if !ok || picture["type"] != "image" || picture["mimeType"] != "image/png" {
		t.Fatalf("the image block: %+v", blocks[1])
	}
	sent, err := base64.StdEncoding.DecodeString(picture["data"].(string))
	if err != nil || !bytes.Equal(sent, data.Bytes()) {
		t.Fatalf("the picture bytes: %v %d", err, len(sent))
	}

	// A picture on its own needs no words, and gets no empty text block.
	alone := a.agentPromptBlocksWith("", a.chat.state.refs)
	if len(alone) != 1 || alone[0].(map[string]any)["type"] != "image" {
		t.Fatalf("a picture alone: %+v", alone)
	}

	// The same picture is not attached twice.
	a.addAgentImage(data.Bytes(), "shot.png")
	if len(a.chat.state.refs) != 1 {
		t.Fatalf("the picture was duplicated: %+v", a.chat.state.refs)
	}
}
