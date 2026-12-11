package main

import (
	"context"
	"os"
	"os/exec"
	"time"

	"vael/internal/core"
)

// agentProbe is what Vael learned of an Agent without opening a
// conversation: its version, and the selectors a new session starts with.
type agentProbe struct {
	version string
	config  []acpConfigOption
	modes   []acpMode
	loading bool
	err     string
}

// probeAgents initializes the configured Agents in the background, so the
// settings can show their versions and new-session choices at once.
func (a *app) probeAgents() {
	for _, agent := range a.agents.Items {
		a.probeAgent(agent.Name)
	}
}

// ensureAgentProbes starts the probes the settings still need.
func (a *app) ensureAgentProbes() {
	if a.agentProbes == nil {
		a.agentProbes = map[string]*agentProbe{}
	}
	for _, agent := range a.agents.Items {
		if _, ok := a.agentProbes[agent.Name]; !ok {
			a.probeAgent(agent.Name)
		}
	}
}

// probeAgent starts an Agent only to ask it who it is and what a new
// session offers; the probe process is closed afterwards.
func (a *app) probeAgent(name string) {
	agent := a.agentByName(name)
	if agent == nil {
		return
	}
	if a.agentProbes == nil {
		a.agentProbes = map[string]*agentProbe{}
	}
	if probe := a.agentProbes[name]; probe != nil && probe.loading {
		return
	}
	a.agentProbes[name] = &agentProbe{loading: true}
	cwd := a.root
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	copy := *agent
	connection := a.connection
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		handler := func(message acpMessage) {}
		var conn *acpConn
		var err error
		if connection != nil {
			var process core.Command
			process, err = connection.AgentCommand(copy.Command, copy.Env)
			if err == nil {
				conn, err = startACPProcess(ctx, exec.CommandContext(ctx, process.Program, process.Args...), handler)
			}
		} else {
			conn, err = startACP(ctx, copy.Command, copy.Env, handler)
		}
		if err != nil {
			a.update(func() { a.finishAgentProbe(name, "", nil, nil, err) })
			return
		}
		defer conn.close()
		var init acpInitialize
		err = conn.call(ctx, "initialize", map[string]any{
			"protocolVersion":    acpProtocolVersion,
			"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}},
			"clientInfo":         map[string]any{"name": "Vael", "version": core.Version},
		}, &init)
		if err != nil {
			a.update(func() { a.finishAgentProbe(name, "", nil, nil, err) })
			return
		}
		a.update(func() {
			if probe := a.agentProbes[name]; probe != nil {
				probe.version = init.AgentInfo.Version
			}
		})
		session, _, err := newAgentSession(ctx, conn, cwd, []any{})
		if err != nil {
			a.update(func() { a.finishAgentProbe(name, init.AgentInfo.Version, nil, nil, err) })
			return
		}
		if session.SessionID != "" && init.canCloseSessions() {
			_ = conn.call(ctx, "session/close", map[string]any{"sessionId": session.SessionID}, nil)
		}
		a.update(func() {
			a.finishAgentProbe(name, init.AgentInfo.Version, session.ConfigOptions,
				session.Modes.AvailableModes, nil)
		})
	}()
}

func (a *app) finishAgentProbe(name, version string, config []acpConfigOption, modes []acpMode, err error) {
	probe := a.agentProbes[name]
	if probe == nil {
		probe = &agentProbe{}
		a.agentProbes[name] = probe
	}
	probe.loading = false
	if version != "" {
		probe.version = version
	}
	probe.config, probe.modes = config, modes
	if err != nil {
		probe.err = err.Error()
	} else {
		probe.err = ""
	}
}

// applyAgentDefaults makes a new session start with the choices the
// settings hold for its Agent, and returns the selectors the agent then
// reports.
func applyAgentDefaults(ctx context.Context, conn *acpConn, sessionID string, defaults map[string]any, options []acpConfigOption) []acpConfigOption {
	for _, option := range options {
		if option.ID == "" {
			continue
		}
		value, ok := defaults[option.ID]
		if !ok || value == nil {
			continue
		}
		var send any
		if option.IsBoolean() {
			on, ok := agentDefaultBool(value)
			if !ok || on == option.Bool() {
				continue
			}
			send = on
		} else {
			text, ok := value.(string)
			if !ok || text == "" || text == option.Value() {
				continue
			}
			send = text
		}
		var answer setConfigResult
		if err := conn.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": sessionID, "configId": option.ID, "value": send,
		}, &answer); err != nil {
			continue
		}
		if answer.ConfigOptions != nil {
			options = answer.ConfigOptions
		}
	}
	return options
}

func agentDefaultBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		switch typed {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

// agentDefaults returns what the settings chose for the Agent of a name.
func (a *app) agentDefaults(name string) map[string]any {
	if agent := a.agents.Chosen(name); agent != nil {
		return agent.Defaults
	}
	return nil
}
