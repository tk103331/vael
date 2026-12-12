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
	conn    *acpConn
	cancel  context.CancelFunc
	canList bool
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

// probeAgent starts an Agent and keeps its ACP process, asking it who it
// is and what a new session offers; the settings and the import list reuse
// that process.
func (a *app) probeAgent(name string) {
	agent := a.agentByName(name)
	if agent == nil {
		return
	}
	if a.agentProbes == nil {
		a.agentProbes = map[string]*agentProbe{}
	}
	if old := a.agentProbes[name]; old != nil {
		if old.loading {
			return
		}
		a.closeAgentProbe(name)
	}
	probe := &agentProbe{loading: true}
	a.agentProbes[name] = probe
	if a.agentImportOpen && a.agentImportName == name {
		a.importStarting, a.importLoading = true, true
		a.importConn, a.importCanList, a.importSessions = nil, false, nil
		a.importErr = ""
	}
	cwd := a.root
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	copy := *agent
	connection := a.connection
	go func() {
		procCtx, procCancel := context.WithCancel(context.Background())
		ctx, cancel := context.WithTimeout(procCtx, 25*time.Second)
		defer cancel()
		handler := func(message acpMessage) {}
		var conn *acpConn
		var err error
		if connection != nil {
			var process core.Command
			process, err = connection.AgentCommand(copy.Command, copy.Env)
			if err == nil {
				conn, err = startACPProcess(procCtx, exec.CommandContext(procCtx, process.Program, process.Args...), handler)
			}
		} else {
			conn, err = startACP(procCtx, copy.Command, copy.Env, handler)
		}
		if err != nil {
			procCancel()
			a.update(func() { a.finishAgentProbe(name, probe, "", nil, nil, false, err) })
			return
		}
		var init acpInitialize
		err = conn.call(ctx, "initialize", map[string]any{
			"protocolVersion":    acpProtocolVersion,
			"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}},
			"clientInfo":         map[string]any{"name": "Vael", "version": core.Version},
		}, &init)
		if err != nil {
			conn.close()
			procCancel()
			a.update(func() { a.finishAgentProbe(name, probe, "", nil, nil, false, err) })
			return
		}
		canList := init.canListSessions()
		session, _, sessionErr := newAgentSession(ctx, conn, cwd, []any{})
		if sessionErr != nil {
			// The process still lists sessions; only the new-session
			// choices are unknown.
			a.update(func() {
				if a.agentProbes[name] != probe {
					conn.close()
					procCancel()
					return
				}
				probe.conn, probe.cancel, probe.canList = conn, procCancel, canList
				a.finishAgentProbe(name, probe, init.AgentInfo.Version, nil, nil, canList, sessionErr)
			})
			return
		}
		if session.SessionID != "" && init.canCloseSessions() {
			_ = conn.call(ctx, "session/close", map[string]any{"sessionId": session.SessionID}, nil)
		}
		a.update(func() {
			if a.agentProbes[name] != probe {
				conn.close()
				procCancel()
				return
			}
			probe.conn, probe.cancel = conn, procCancel
			a.finishAgentProbe(name, probe, init.AgentInfo.Version, session.ConfigOptions,
				session.Modes.AvailableModes, canList, nil)
		})
	}()
}

func (a *app) finishAgentProbe(name string, probe *agentProbe, version string, config []acpConfigOption, modes []acpMode, canList bool, err error) {
	if a.agentProbes[name] != probe || probe == nil {
		if probe != nil && probe.conn != nil {
			probe.conn.close()
		}
		return
	}
	probe.loading = false
	if version != "" {
		probe.version = version
	}
	probe.config, probe.modes, probe.canList = config, modes, canList
	if err != nil {
		probe.err = err.Error()
	} else {
		probe.err = ""
	}
	a.attachImportProbe(name)
}

// attachImportProbe lets the import list use the ACP process the probe
// keeps, for the Agent the list is showing.
func (a *app) attachImportProbe(name string) {
	if !a.agentImportOpen || a.agentImportName != name {
		return
	}
	probe := a.agentProbes[name]
	if probe == nil {
		return
	}
	a.importStarting = false
	if probe.conn == nil {
		a.importConn, a.importCanList, a.importLoading = nil, false, false
		a.importErr = probe.err
		return
	}
	a.importConn, a.importCanList = probe.conn, probe.canList
	a.importLoading = false
	a.importErr = ""
	if !probe.canList {
		return
	}
	if len(a.importSessions) == 0 {
		a.loadImportSessions()
	}
}

// closeAgentProbe ends the process a probe keeps and forgets it.
func (a *app) closeAgentProbe(name string) {
	probe := a.agentProbes[name]
	if probe == nil {
		return
	}
	if probe.conn != nil {
		probe.conn.close()
	}
	if probe.cancel != nil {
		probe.cancel()
	}
	delete(a.agentProbes, name)
}

// stopAgentProbes ends every ACP process kept for the settings and the
// import list.
func (a *app) stopAgentProbes() {
	for name := range a.agentProbes {
		a.closeAgentProbe(name)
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
