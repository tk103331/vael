package core

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf8"

	"vael/internal/proc"
)

// LSP and DAP are opaque byte streams to the core. Keep the protocol on
// the subscription so a write can never reach a different kind of tool.
func (s *Server) startTool(m Message) {
	var p struct {
		Root string   `json:"root"`
		Text string   `json:"text"`
		Args []string `json:"args"`
	}
	if err := json.Unmarshal(m.Params, &p); err != nil {
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInvalid, Message: err.Error()}})
		return
	}
	if strings.TrimSpace(p.Text) == "" {
		message := "请输入语言服务器的命令"
		if m.Method == "dap" {
			message = "请输入调试适配器的命令"
		}
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInvalid, Message: message}})
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	fail := func(err error) {
		cancel()
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInternal, Message: err.Error()}})
	}
	line := strings.Join(append([]string{p.Text}, p.Args...), " ")
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/c", line)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", line)
	}
	cmd.Dir = p.Root
	proc.SetGroup(cmd)
	cmd.Cancel = func() error { proc.KillGroup(cmd); return nil }
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fail(err)
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		fail(err)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		stdin.Close()
		stdout.Close()
		fail(err)
		return
	}
	if err := cmd.Start(); err != nil {
		fail(err)
		return
	}
	// Drain both pipes before Wait. Only this goroutine reaps the process.
	log := make(chan string, 1)
	go func() { log <- toolLog(stderr, m.Method) }()
	s.relayTool(m.ID, m.Method, stdin, stdout, cancel, func() string {
		text := <-log
		_ = cmd.Wait()
		return text
	})
}

func toolLog(r io.Reader, protocol string) string {
	limit := 40
	if protocol == "dap" {
		limit = 6
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16<<10), 256<<10)
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
		if len(lines) > limit {
			lines = lines[1:]
		}
	}
	if scanner.Err() != nil {
		_, _ = io.Copy(io.Discard, r)
	}
	text := strings.Join(lines, "\n")
	if protocol == "dap" {
		return strings.TrimSpace(text)
	}
	return text
}

func (s *Server) relayTool(request uint64, protocol string, input io.Writer, output io.Reader, cancel context.CancelFunc, wait func() string) {
	s.mu.Lock()
	s.nextStream++
	id := s.nextStream
	s.streams[id] = &serverStream{id: id, cancel: cancel, protocol: protocol, input: input}
	s.mu.Unlock()
	result, _ := json.Marshal(map[string]uint64{"stream": id})
	s.write(Message{Kind: KindResponse, ID: request, Result: result})
	go func() {
		buffer := make([]byte, 32<<10)
		pending := 0
		for {
			n, err := output.Read(buffer[pending:])
			n += pending
			end := n
			if err == nil {
				end = completeUTF8Prefix(buffer[:n])
			}
			if end > 0 {
				s.notify(id, protocol+"/output", map[string]string{"data": string(buffer[:end])})
			}
			if err != nil {
				break
			}
			pending = copy(buffer, buffer[end:n])
		}
		s.mu.Lock()
		delete(s.streams, id)
		s.mu.Unlock()
		// EOF ends the protocol even if the tool still holds stderr open.
		cancel()
		text := ""
		if wait != nil {
			text = wait()
		}
		s.notify(id, protocol+"/exit", map[string]string{"log": text})
	}()
}

// JSON replaces partial UTF-8, changing the byte length in Content-Length.
// Only the last three bytes can be part of an unfinished rune.
func completeUTF8Prefix(data []byte) int {
	for i := len(data) - 1; i >= 0 && len(data)-i < utf8.UTFMax; i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				return i
			}
			break
		}
	}
	return len(data)
}

func (s *Server) writeTool(m Message) {
	var p struct {
		Stream uint64 `json:"stream"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(m.Params, &p); err != nil {
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInvalid, Message: err.Error()}})
		return
	}
	s.mu.Lock()
	stream := s.streams[p.Stream]
	s.mu.Unlock()
	protocol := strings.TrimSuffix(m.Method, "/write")
	if stream == nil || stream.protocol != protocol || stream.input == nil {
		message := "语言服务器已结束"
		if protocol == "dap" {
			message = "调试会话已结束"
		}
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeNotFound, Message: message}})
		return
	}
	if _, err := io.WriteString(stream.input, p.Text); err != nil {
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInternal, Message: err.Error()}})
		return
	}
	s.write(Message{Kind: KindResponse, ID: m.ID, Result: json.RawMessage("{}")})
}
