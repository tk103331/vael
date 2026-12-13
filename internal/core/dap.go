package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"time"
)

// dialDAP makes a session of an adapter that listens on a port of the machine
// the core runs on, which the adapter named in what it said. The port is tried
// for a while, as the session listens after the adapter starts.
func dialDAP(ctx context.Context, host string, port int, wait time.Duration) (net.Conn, error) {
	if host == "" {
		host = "127.0.0.1"
	}
	address := fmt.Sprintf("%s:%d", host, port)
	deadline := time.Now().Add(wait)
	for {
		dialer := net.Dialer{Timeout: 2 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", address)
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return nil, fmt.Errorf("%s: %w", address, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// dialDAPStream connects the client to a debug session that a program of this
// machine listens for on a port.
func (s *Server) dialDAPStream(ctx context.Context, m Message) {
	var p struct {
		Port int `json:"port"`
		Wait int `json:"wait"` // milliseconds
	}
	if err := json.Unmarshal(m.Params, &p); err != nil {
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInvalid, Message: err.Error()}})
		return
	}
	if p.Port <= 0 || p.Port > 65535 {
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInvalid, Message: "端口无效"}})
		return
	}
	wait := time.Duration(p.Wait) * time.Millisecond
	if wait <= 0 {
		wait = 10 * time.Second
	}
	ctx, cancel := context.WithCancel(s.ctx)
	adapter, err := dialDAP(ctx, localhost, p.Port, wait)
	if err != nil {
		cancel()
		s.write(Message{Kind: KindError, ID: m.ID, Error: &Error{Code: CodeInternal, Message: err.Error()}})
		return
	}
	// Cancel the socket read even if the peer never sends another frame.
	context.AfterFunc(ctx, func() { _ = adapter.Close() })
	s.relayTool(m.ID, "dap", adapter, adapter, cancel, nil)
}

// localhost is the machine the core runs on, on which an adapter of it listens.
const localhost = "127.0.0.1"
