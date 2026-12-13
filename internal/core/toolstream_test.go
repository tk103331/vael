package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func toolReplies(t *testing.T) (*Server, func() Message) {
	replies := make(chan Message, 16)
	s := &Server{ctx: context.Background(), streams: map[uint64]*serverStream{}, write: func(m Message) error { replies <- m; return nil }}
	t.Cleanup(s.close)
	return s, func() Message {
		t.Helper()
		select {
		case m := <-replies:
			return m
		case <-time.After(3 * time.Second):
			t.Fatal("stream did not finish")
			return Message{}
		}
	}
}

func TestToolStreamsStopAndRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixtures")
	}
	for _, method := range []string{"lsp", "dap", "dap/tcp"} {
		t.Run(method, func(t *testing.T) {
			s, next := toolReplies(t)
			params := []byte(`{"text":"printf ready; exec sleep 60"}`)
			var peer net.Conn
			if method == "dap/tcp" {
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer listener.Close()
				params = []byte(fmt.Sprintf(`{"port":%d}`, listener.Addr().(*net.TCPAddr).Port))
				s.answer(s.ctx, Message{Method: method, Params: params})
				peer, err = listener.Accept()
				if err != nil {
					t.Fatal(err)
				}
				defer peer.Close()
			} else {
				s.answer(s.ctx, Message{Method: method, Params: params})
			}
			if m := next(); m.Kind != KindResponse {
				t.Fatalf("start: %+v", m)
			}
			if peer == nil {
				if m := next(); m.Method != method+"/output" {
					t.Fatalf("output: %+v", m)
				}
			}
			wrong := "lsp/write"
			if method == "lsp" {
				wrong = "dap/write"
			}
			s.answer(s.ctx, Message{Method: wrong, Params: json.RawMessage(`{"stream":1,"text":"wrong"}`)})
			if m := next(); m.Kind != KindError || m.Error.Code != CodeNotFound {
				t.Fatalf("cross protocol write: %+v", m)
			}
			s.stopWatch(Message{ID: 42, Params: json.RawMessage(`{"stream":1}`)})
			a, b := next(), next()
			if a.ID == 42 {
				a, b = b, a
			}
			if a.Method != strings.TrimSuffix(method, "/tcp")+"/exit" || b.ID != 42 {
				t.Fatalf("exit: %+v %+v", a, b)
			}
			if peer != nil {
				peer.SetReadDeadline(time.Now().Add(time.Second))
				if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
					t.Fatalf("socket not closed: %v", err)
				}
			}
			s.stopWatch(Message{Params: json.RawMessage(`{"stream":1}`)})
			if m := next(); m.Kind != KindResponse {
				t.Fatalf("repeat close: %+v", m)
			}
		})
	}
}

func TestToolOutputPreservesSplitUTF8(t *testing.T) {
	body := `{"text":"é中文🚀"}`
	wire := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	for _, protocol := range []string{"lsp", "dap"} {
		t.Run(protocol, func(t *testing.T) {
			s, next := toolReplies(t)
			output := iotest.OneByteReader(strings.NewReader(wire))
			s.relayTool(1, protocol, io.Discard, output, func() {}, nil)
			var got strings.Builder
			for {
				m := next()
				switch m.Method {
				case protocol + "/output":
					var data struct{ Data string }
					if err := json.Unmarshal(m.Params, &data); err != nil {
						t.Fatal(err)
					}
					got.WriteString(data.Data)
				case protocol + "/exit":
					if got.String() != wire {
						t.Fatalf("got %d bytes, want %d: %q", got.Len(), len(wire), got.String())
					}
					return
				}
			}
		})
	}
}

func TestToolOutputEOFReleasesProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	s, next := toolReplies(t)
	// A process can close the protocol pipe and still keep stderr open.
	s.answer(s.ctx, Message{Method: "lsp", Params: []byte(`{"text":"printf failed >&2; exec 1>&-; exec sleep 60"}`)})
	if m := next(); m.Kind != KindResponse {
		t.Fatalf("start: %+v", m)
	}
	if m := next(); m.Method != "lsp/exit" || !strings.Contains(string(m.Params), "failed") {
		t.Fatalf("exit: %+v", m)
	}
}

func TestToolLogKeepsProtocolLimits(t *testing.T) {
	for protocol, want := range map[string]int{"lsp": 40, "dap": 6} {
		if got := toolLog(strings.NewReader(strings.Repeat("line\n", 50)), protocol); strings.Count(got, "line") != want {
			t.Fatalf("%s: %q", protocol, got)
		}
	}
}
