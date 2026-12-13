package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"testing"
	"time"
)

// TestACPAgentHelper is the agent the test in acpConnSpeaks starts: a
// process that reads the protocol from its standard input, and answers
// it. It does nothing unless the test asked for it by name.
func TestACPAgentHelper(t *testing.T) {
	if os.Getenv("VAEL_ACP_AGENT") == "" {
		return
	}
	in := bufio.NewScanner(os.Stdin)
	out := os.Stdout
	const permissionID = 100
	promptID := 0
	model, mode := "fast", "ask"
	thinking := false
	configs := func() []any {
		return []any{
			map[string]any{"id": "model", "name": "模型", "category": "model", "type": "select",
				"currentValue": model, "options": []any{
					map[string]any{"value": "fast", "name": "Fast"},
					map[string]any{"value": "smart", "name": "Smart", "description": "更慢，更准"},
				}},
			map[string]any{"id": "mode", "name": "模式", "category": "mode", "type": "select",
				"currentValue": mode, "options": []any{
					map[string]any{"value": "ask", "name": "Ask"},
					map[string]any{"value": "code", "name": "Code"},
				}},
			map[string]any{"id": "thinking", "name": "思考", "category": "thought_level",
				"type": "boolean", "currentValue": thinking},
		}
	}
	write := func(message map[string]any) {
		data, _ := json.Marshal(message)
		out.Write(append(data, '\n'))
	}
	for in.Scan() {
		var message struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &message) != nil || message.ID == nil {
			continue
		}
		if message.Method == "" {
			// The answer to a request of its own: the turn that asked
			// for it ends now.
			if message.ID != nil && *message.ID == permissionID && promptID != 0 {
				write(map[string]any{
					"jsonrpc": "2.0", "id": promptID,
					"result": map[string]any{"stopReason": "end_turn"},
				})
			}
			continue
		}
		switch message.Method {
		case "initialize":
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"result": map[string]any{
					"protocolVersion": acpProtocolVersion,
					"agentCapabilities": map[string]any{
						"loadSession": true,
						"session":     map[string]any{"fork": map[string]any{}},
						"sessionCapabilities": map[string]any{
							"list": map[string]any{},
						},
					},
					"agentInfo": map[string]any{"name": "Helper", "version": "1"},
				},
			})
		case "session/new":
			if os.Getenv("VAEL_ACP_NO_ID") != "" {
				write(map[string]any{"jsonrpc": "2.0", "id": *message.ID, "result": map[string]any{}})
				continue
			}
			if os.Getenv("VAEL_ACP_FAIL_NEW") != "" {
				write(map[string]any{
					"jsonrpc": "2.0", "id": *message.ID,
					"error": map[string]any{"code": -32602, "message": "Invalid params"},
				})
				continue
			}
			if os.Getenv("VAEL_ACP_REJECT_MCP") != "" {
				var params struct {
					MCPServers []any `json:"mcpServers"`
				}
				json.Unmarshal(message.Params, &params)
				if len(params.MCPServers) > 0 {
					write(map[string]any{
						"jsonrpc": "2.0", "id": *message.ID,
						"error": map[string]any{"code": -32602, "message": "Invalid params"},
					})
					continue
				}
			}
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"result": map[string]any{
					"sessionId":     "s1",
					"configOptions": configs(),
					"modes": map[string]any{
						"currentModeId": mode,
						"availableModes": []any{
							map[string]any{"id": "ask", "name": "Ask", "description": "问一问"},
							map[string]any{"id": "code", "name": "Code", "description": "直接改"},
						},
					},
				},
			})
			write(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{
					"sessionId": "s1",
					"update": map[string]any{
						"sessionUpdate": "available_commands_update",
						"availableCommands": []any{
							map[string]any{"name": "review", "description": "审查代码"},
						},
					},
				},
			})
			write(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{
					"sessionId": "s1",
					"update": map[string]any{
						"sessionUpdate": "usage_update",
						"used":          53000, "size": 200000,
						"cost": map[string]any{"amount": 0.045, "currency": "USD"},
					},
				},
			})
			write(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{
					"sessionId": "s1",
					"update": map[string]any{
						"sessionUpdate": "session_info_update",
						"title":         "助手会话",
					},
				},
			})
		case "session/fork":
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"result": map[string]any{
					"sessionId":     "forked1",
					"configOptions": configs(),
					"modes": map[string]any{
						"currentModeId": mode,
						"availableModes": []any{
							map[string]any{"id": "ask", "name": "Ask"},
							map[string]any{"id": "code", "name": "Code"},
						},
					},
				},
			})
			write(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{
					"sessionId": "forked1",
					"update": map[string]any{
						"sessionUpdate": "session_info_update",
						"title":         "分叉会话",
					},
				},
			})
		case "session/list":
			if os.Getenv("VAEL_ACP_PAGES") != "" {
				var params struct{ Cursor, CWD string }
				json.Unmarshal(message.Params, &params)
				write(map[string]any{"jsonrpc": "2.0", "id": *message.ID, "result": acpSessionList{Sessions: []acpSessionInfo{{SessionID: "page-" + params.Cursor, CWD: params.CWD}}, Next: "next"}})
				continue
			}
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"result": map[string]any{"sessions": []any{
					map[string]any{"sessionId": "s1", "cwd": "/tmp", "title": "当前会话", "updatedAt": "2026-11-23T10:00:00Z"},
					map[string]any{"sessionId": "session-old-123456789", "cwd": "/tmp", "title": "实现会话列表", "updatedAt": "2026-11-22T10:00:00Z"},
					map[string]any{"sessionId": "session-no-title", "cwd": "/tmp"},
				}},
			})
		case "session/load":
			var params struct {
				SessionID string `json:"sessionId"`
			}
			json.Unmarshal(message.Params, &params)
			for _, words := range []struct{ kind, text string }{
				{"user_message_chunk", "旧问题"},
				{"agent_message_chunk", "旧回答"},
			} {
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": params.SessionID,
						"update": map[string]any{
							"sessionUpdate": words.kind,
							"content":       map[string]any{"type": "text", "text": words.text},
						},
					},
				})
			}
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"result": map[string]any{
					"sessionId":     params.SessionID,
					"configOptions": configs(),
					"modes": map[string]any{
						"currentModeId": mode,
						"availableModes": []any{
							map[string]any{"id": "ask", "name": "Ask"},
							map[string]any{"id": "code", "name": "Code"},
						},
					},
				},
			})
		case "session/set_config_option":
			if os.Getenv("VAEL_ACP_STRICT_CONFIG") != "" {
				var raw map[string]json.RawMessage
				json.Unmarshal(message.Params, &raw)
				if _, ok := raw["type"]; ok {
					write(map[string]any{
						"jsonrpc": "2.0", "id": *message.ID,
						"error": map[string]any{"code": -32602, "message": "Invalid params"},
					})
					continue
				}
			}
			var params struct {
				ConfigID string          `json:"configId"`
				Value    json.RawMessage `json:"value"`
			}
			json.Unmarshal(message.Params, &params)
			switch params.ConfigID {
			case "model":
				var words string
				if json.Unmarshal(params.Value, &words) == nil {
					model = words
				}
			case "mode":
				var words string
				if json.Unmarshal(params.Value, &words) == nil {
					mode = words
				}
			case "thinking":
				var on bool
				if json.Unmarshal(params.Value, &on) == nil {
					thinking = on
				}
			}
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"result": map[string]any{"configOptions": configs()},
			})
		case "session/set_mode":
			var params struct {
				ModeID string `json:"modeId"`
			}
			json.Unmarshal(message.Params, &params)
			if params.ModeID != "" {
				mode = params.ModeID
			}
			write(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{
					"sessionId": "s1",
					"update":    map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": mode},
				},
			})
			write(map[string]any{"jsonrpc": "2.0", "id": *message.ID, "result": map[string]any{}})
		case "session/prompt":
			if promptWants(message.Params, "subagent") {
				// The agent opens a child session, and the child sends a
				// message back to the parent.
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "subagent_update",
							"sessionId":     "child1",
							"title":         "子任务",
							"description":   "看看测试",
							"state":         "running",
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate":      "session_message",
							"messageId":          "m1",
							"senderSessionId":    "child1",
							"recipientSessionId": "s1",
							"content": []any{
								map[string]any{"type": "text", "text": "子任务做完了"},
							},
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": "子任务做完了"},
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "id": *message.ID,
					"result": map[string]any{"stopReason": "end_turn"},
				})
				continue
			}
			if promptWants(message.Params, "notice") {
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "notice",
							"severity":      "warning",
							"title":         "注意",
							"description":   "这里有一件要注意的事",
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "id": *message.ID,
					"result": map[string]any{"stopReason": "end_turn"},
				})
				continue
			}
			if promptWants(message.Params, "compact") {
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "compaction_update",
							"compactionId":  "c1",
							"status":        "completed",
							"summary": []any{
								map[string]any{"type": "text", "text": "留下了摘要"},
							},
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "id": *message.ID,
					"result": map[string]any{"stopReason": "end_turn"},
				})
				continue
			}
			if promptWants(message.Params, "plan") {
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "plan_update",
							"plan": map[string]any{
								"type": "items",
								"entries": []any{
									map[string]any{"content": "读代码", "priority": "high", "status": "completed"},
									map[string]any{"content": "改代码", "priority": "high", "status": "in_progress"},
								},
							},
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "id": *message.ID,
					"result": map[string]any{"stopReason": "end_turn"},
				})
				continue
			}
			if promptWantsTool(message.Params) {
				// A tool, its output, a plan, and a request for what the
				// user allows.
				promptID = *message.ID
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "tool_call",
							"toolCallId":    "t1",
							"title":         "运行 go test",
							"kind":          "execute",
							"status":        "in_progress",
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "tool_call_update",
							"toolCallId":    "t1",
							"status":        "completed",
							"content": []any{map[string]any{
								"type":    "content",
								"content": map[string]any{"type": "text", "text": "ok"},
							}},
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": "s1",
						"update": map[string]any{
							"sessionUpdate": "plan",
							"entries": []any{
								map[string]any{"content": "读代码", "priority": "high", "status": "completed"},
								map[string]any{"content": "改代码", "priority": "high", "status": "in_progress"},
								map[string]any{"content": "跑测试", "priority": "medium", "status": "pending"},
							},
						},
					},
				})
				write(map[string]any{
					"jsonrpc": "2.0", "id": permissionID,
					"method": "session/request_permission",
					"params": map[string]any{
						"sessionId": "s1",
						"toolCall": map[string]any{
							"toolCallId": "t2", "title": "写文件", "kind": "edit",
						},
						"options": []any{
							map[string]any{"optionId": "once", "name": "允许一次", "kind": "allow_once"},
							map[string]any{"optionId": "always", "name": "总是允许", "kind": "allow_always"},
							map[string]any{"optionId": "no", "name": "拒绝", "kind": "reject_once"},
						},
					},
				})
				continue
			}
			if promptWants(message.Params, "问题") {
				write(map[string]any{
					"jsonrpc": "2.0", "id": *message.ID,
					"result": map[string]any{"stopReason": "input_required"},
				})
				continue
			}
			write(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{
					"sessionId": "s1",
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content":       map[string]any{"type": "text", "text": "你好"},
					},
				},
			})
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"result": map[string]any{"stopReason": "end_turn"},
			})
		default:
			write(map[string]any{
				"jsonrpc": "2.0", "id": *message.ID,
				"error": map[string]any{"code": -32601, "message": "no"},
			})
		}
	}
	os.Exit(0)
}

func TestACPConnSpeaks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	updates := make(chan acpUpdate, 4)
	command := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	conn, err := startACP(ctx, nil, command, nil, func(message acpMessage) {
		if message.Method != "session/update" {
			return
		}
		var update acpUpdate
		if json.Unmarshal(message.Params, &update) == nil {
			updates <- update
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.close()
	var init acpInitialize
	if err := conn.call(ctx, "initialize", map[string]any{"protocolVersion": acpProtocolVersion}, &init); err != nil {
		t.Fatal(err)
	}
	if init.ProtocolVersion != acpProtocolVersion || init.AgentInfo.Name != "Helper" {
		t.Fatalf("initialize: %+v", init)
	}
	var session acpSession
	if err := conn.call(ctx, "session/new", map[string]any{"cwd": "/tmp", "mcpServers": []any{}}, &session); err != nil {
		t.Fatal(err)
	}
	if session.SessionID != "s1" {
		t.Fatalf("session: %+v", session)
	}
	var result acpPromptResult
	if err := conn.call(ctx, "session/prompt", map[string]any{
		"sessionId": "s1",
		"prompt":    []any{map[string]any{"type": "text", "text": "嗨"}},
	}, &result); err != nil {
		t.Fatal(err)
	}
	if result.StopReason != "end_turn" {
		t.Fatalf("prompt: %+v", result)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case update := <-updates:
			switch update.Update.SessionUpdate {
			case "available_commands_update":
				if len(update.Update.AvailableCommands) != 1 || update.Update.AvailableCommands[0].Name != "review" {
					t.Fatalf("commands: %+v", update.Update.AvailableCommands)
				}
				continue
			case "usage_update", "session_info_update":
				continue
			}
			if update.Update.SessionUpdate != "agent_message_chunk" || update.Words() != "你好" {
				t.Fatalf("update: %+v", update)
			}
			return
		case <-deadline:
			t.Fatal("the agent's update did not arrive")
		}
	}
}

// promptWantsTool tells whether the words of a prompt ask for the tool.
func promptWantsTool(params json.RawMessage) bool {
	return promptWants(params, "tool")
}

// promptWants tells whether a prompt holds the words.
func promptWants(params json.RawMessage, words string) bool {
	var body struct {
		Prompt []struct {
			Text string `json:"text"`
		} `json:"prompt"`
	}
	if json.Unmarshal(params, &body) != nil {
		return false
	}
	for _, block := range body.Prompt {
		if block.Text == words {
			return true
		}
	}
	return false
}

func TestACPUnansweredCallsAreReleased(t *testing.T) {
	for _, reason := range []string{"disconnect", "cancel", "write error", "encoding error"} {
		t.Run(reason, func(t *testing.T) {
			r, w := io.Pipe()
			defer r.Close()
			conn := &acpConn{stdin: w, wait: make(map[int]chan acpMessage)}
			defer conn.close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var params any
			switch reason {
			case "encoding error":
				params = make(chan int)
			case "write error":
				r.Close()
			default:
				go func() {
					if _, err := bufio.NewReader(r).ReadBytes('\n'); err != nil {
						return
					}
					if reason == "disconnect" {
						conn.close()
					} else {
						cancel()
					}
				}()
			}
			err := conn.call(ctx, "session/list", params, nil)
			if err == nil || err == context.DeadlineExceeded {
				t.Fatalf("unanswered request: %v", err)
			}
			conn.mu.Lock()
			defer conn.mu.Unlock()
			if len(conn.wait) != 0 {
				t.Fatalf("retained %d pending requests", len(conn.wait))
			}
		})
	}
}

func TestACPCloseInterruptsBlockedWrite(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	conn := &acpConn{stdin: w, wait: make(map[int]chan acpMessage)}
	done := make(chan error, 1)
	go func() { done <- conn.call(context.Background(), "session/list", nil, nil) }()
	// Reading just the first byte leaves the rest of the write blocked.
	if _, err := r.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	go conn.close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("partial write succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("close waited on the blocked writer")
	}
}

func TestACPListSessionsStopsOnRepeatedCursor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := startACP(ctx, nil, "VAEL_ACP_AGENT=1 VAEL_ACP_PAGES=1 "+os.Args[0]+" -test.run=TestACPAgentHelper", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.close()
	sessions, err := conn.listSessions("/project", "Helper")
	if err != nil || len(sessions) != 2 || sessions[0].SessionID != "page-" || sessions[1].SessionID != "page-next" || sessions[1].Agent != "Helper" || sessions[1].CWD != "/project" {
		t.Fatalf("pages: %+v, %v", sessions, err)
	}
	conn.close()
	if _, err := conn.listSessions("/project", "Helper"); err == nil {
		t.Fatal("disconnected agent returned a successful list")
	}
}
