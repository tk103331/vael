package main

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The session's selectors: the model, the mode, how much the agent
// thinks, and the other options it offers. They come with the session,
// change by session/set_config_option, and come back whole.
// https://agentclientprotocol.com/protocol/v1/session-config-options

// setAgentConfig asks the agent to change an option of the session. The
// answer holds the complete list, as one option may depend on another.
func (a *app) setAgentConfig(option acpConfigOption, value any) {
	if a.chat.rt.conn == nil || a.chat.state.session == "" {
		return
	}
	params := map[string]any{
		"sessionId": a.chat.state.session,
		"configId":  option.ID,
		"value":     value,
	}
	a.chat.state.optionOpen = ""
	tab := a.chatActive()
	conn, run := a.chat.rt.conn, a.chat.rt.run
	go func() {
		var answer setConfigResult
		err := conn.call(context.Background(), "session/set_config_option", params, &answer)
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run {
					return
				}
				if err != nil {
					a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: "设置失败：" + err.Error()})
					a.followAgent()
					return
				}
				if answer.ConfigOptions != nil {
					a.chat.state.config = answer.ConfigOptions
				}
			})
		})
	}()
}

// setAgentMode asks an agent of the older protocol, which names its modes
// rather than offering them as options, to work another way.
func (a *app) setAgentMode(modeID string) {
	if a.chat.rt.conn == nil || a.chat.state.session == "" || modeID == "" {
		return
	}
	a.chat.state.optionOpen = ""
	tab := a.chatActive()
	conn, run, session := a.chat.rt.conn, a.chat.rt.run, a.chat.state.session
	go func() {
		err := conn.call(context.Background(), "session/set_mode", map[string]any{
			"sessionId": session,
			"modeId":    modeID,
		}, nil)
		a.update(func() {
			a.chatWithTab(tab, func() {
				if run != a.chat.rt.run {
					return
				}
				if err != nil {
					a.chat.state.lines = append(a.chat.state.lines, agentLine{Kind: "error", Text: "切换模式失败：" + err.Error()})
					a.followAgent()
					return
				}
				a.chat.state.modeID = modeID
			})
		})
	}()
}

// agentConfigBar is the row of selectors above the composer: the model
// first, then the mode and what else the agent offers.
func (a *app) agentConfigBar(c *ui.Context, p palette) {
	ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
		shown := false
		for _, option := range agentConfigOrder(a.chat.state.config) {
			option := option
			if !agentConfigShown(option) {
				continue
			}
			shown = true
			a.agentConfigChip(c, p, option)
		}
		// The protocol's modes are what an agent offers before session
		// config options: an agent that offers those has no chip of its
		// own for them, and showing both doubles what they name.
		if !shown && len(a.chat.state.config) == 0 && len(a.chat.state.modes) > 0 && a.chat.state.modeID != "" {
			a.agentModeChip(c, p)
		}
	})
}

// agentConfigOrder is the options as the bar shows them: what chooses the
// model first, as the model is what one changes most, then the rest in
// the order the agent gave.
func agentConfigOrder(options []acpConfigOption) []acpConfigOption {
	ordered := make([]acpConfigOption, 0, len(options))
	for _, option := range options {
		if option.IsModel() {
			ordered = append(ordered, option)
		}
	}
	for _, option := range options {
		if !option.IsModel() {
			ordered = append(ordered, option)
		}
	}
	return ordered
}

// agentConfigShown tells whether an option is one the bar can show: a
// switch, or a choice the agent named. An option of a type this editor
// does not know is left to the agent's default.
func agentConfigShown(option acpConfigOption) bool {
	if option.ID == "" {
		return false
	}
	switch option.Type {
	case "", "select", "boolean":
		return true
	}
	return false
}

// agentConfigLabel names an option and the value it is on. A value the
// agent already names after the option, as "Thinking: medium", is not
// named twice.
func agentConfigLabel(option acpConfigOption) string {
	value := option.CurrentName()
	name := strings.TrimSpace(option.Name)
	if name == "" || value == "" {
		return value
	}
	lowerValue, lowerName := strings.ToLower(value), strings.ToLower(name)
	if strings.HasPrefix(lowerValue, lowerName+":") || strings.HasPrefix(lowerValue, lowerName+"：") {
		return value
	}
	return name + "：" + value
}

// agentConfigChip is one selector: its name and value, and a list of the
// values when it is clicked.
func (a *app) agentConfigChip(c *ui.Context, p palette, option acpConfigOption) {
	label := agentConfigLabel(option)
	open := a.chat.state.optionOpen == option.ID
	b := ui.ButtonBase(c).Height(22).Padding(0, 7).Radius(9).Gap(4).
		AlignItems(ui.Center).Label(label)
	if open {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(10).TextColor(p.text).SingleLine().Ellipsis("…")
		if !option.IsBoolean() {
			ui.Icon(c, chevronDownIcon).Size(8, 8).TextColor(p.muted)
		}
	})
	b.Tooltip(agentConfigTooltip(option))
	if b.Clicked() {
		if option.IsBoolean() {
			a.setAgentConfig(option, !option.Bool())
			return
		}
		if open {
			a.chat.state.optionOpen = ""
		} else {
			a.chat.state.optionOpen = option.ID
			a.agentConfigQuery = ""
		}
	}
	if option.IsBoolean() {
		return
	}
	wasOpen := open
	a.agentConfigPopover(c, p, b, &open, func() { a.agentConfigMenu(c, p, option) })
	// The window was open, and the user closed it by clicking away: the
	// click that opens it does not count as one.
	if wasOpen && !open {
		a.chat.state.optionOpen = ""
	}
}

// agentConfigPopover shows the values of a selector above its chip: the
// selectors sit under the conversation, by the box, so their lists open
// upward rather than over the words the user is writing.
func (a *app) agentConfigPopover(c *ui.Context, p palette, anchor ui.Element, open *bool, fn func()) {
	ui.PopoverBase(c, anchor, open, func(panel ui.Element) {
		panel.MinWidth(anchor.Bounds().W).Padding(6).Radius(10).
			Background(p.card).Border(1, p.edge).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18)).
			MarginBottom(6).
			AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart)
		fn()
	})
}

// agentConfigMenu lists the values a selector takes, the one it is on
// marked.
func (a *app) agentConfigMenu(c *ui.Context, p palette, option acpConfigOption) {
	ui.Column(c).Width(300).Padding(6).Gap(2).Children(func() {
		ui.Text(c, option.Name).FontSize(10.5).FontWeight(650).TextColor(p.muted).Padding(4, 4)
		if option.Description != "" {
			ui.Text(c, option.Description).FontSize(9.5).TextColor(p.muted).Padding(4, 0).MaxWidth(280)
		}
		choices := option.Options
		if len(option.Options) > 10 {
			ui.TextInput(c, &a.agentConfigQuery).FillWidth().Height(26).Padding(2, 6).
				Placeholder("过滤选项…").Label("过滤选项")
			choices = filterConfigChoices(choices, a.agentConfigQuery)
		}
		if len(choices) == 0 {
			ui.Text(c, "没有匹配的选项").FontSize(10).TextColor(p.muted).Padding(4, 4)
			return
		}
		ui.Scroll(c).FillWidth().MaxHeight(260).Children(func() {
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for _, choice := range choices {
					choice := choice
					chosen := choice.Value == option.Value()
					row := ui.ButtonBase(c).FillWidth().Height(34).Padding(0, 8).Gap(6).
						Radius(5).AlignItems(ui.Center).Label("选择 " + choice.Name)
					if row.Hovered() {
						row.Background(p.edge)
					}
					row.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, choice.Name).FontSize(11.5).TextColor(p.text).SingleLine().Ellipsis("…")
							if choice.Description != "" {
								ui.Text(c, choice.Description).FontSize(9.5).TextColor(p.muted).
									SingleLine().Ellipsis("…")
							}
						})
						if chosen {
							ui.Icon(c, checkIcon).Size(11, 11).TextColor(p.accent)
						}
					})
					if row.Clicked() {
						a.setAgentConfig(option, choice.Value)
					}
				}
			})
		})
	})
}

// filterConfigChoices keeps the values whose name, ID, or description
// holds the query.
func filterConfigChoices(choices []acpConfigChoice, query string) []acpConfigChoice {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return choices
	}
	filtered := make([]acpConfigChoice, 0, len(choices))
	for _, choice := range choices {
		if strings.Contains(strings.ToLower(choice.Name), query) ||
			strings.Contains(strings.ToLower(choice.Value), query) ||
			strings.Contains(strings.ToLower(choice.Description), query) {
			filtered = append(filtered, choice)
		}
	}
	return filtered
}

func filterConfigModes(modes []acpMode, query string) []acpMode {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return modes
	}
	filtered := make([]acpMode, 0, len(modes))
	for _, mode := range modes {
		if strings.Contains(strings.ToLower(mode.Name), query) ||
			strings.Contains(strings.ToLower(mode.ID), query) ||
			strings.Contains(strings.ToLower(mode.Description), query) {
			filtered = append(filtered, mode)
		}
	}
	return filtered
}

// agentModeChip is the mode of an agent that names its modes rather than
// offering them as options.
func (a *app) agentModeChip(c *ui.Context, p palette) {
	label := "模式：" + a.agentModeName()
	open := a.chat.state.optionOpen == "mode"
	b := ui.ButtonBase(c).Height(22).Padding(0, 7).Radius(9).Gap(4).
		AlignItems(ui.Center).Label(label)
	if open {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(10).TextColor(p.text).SingleLine().Ellipsis("…")
		ui.Icon(c, chevronDownIcon).Size(8, 8).TextColor(p.muted)
	})
	if b.Clicked() {
		if open {
			a.chat.state.optionOpen = ""
		} else {
			a.chat.state.optionOpen = "mode"
			a.agentConfigQuery = ""
		}
	}
	wasOpen := open
	a.agentConfigPopover(c, p, b, &open, func() {
		ui.Column(c).Width(280).Padding(6).Gap(2).Children(func() {
			ui.Text(c, "工作模式").FontSize(10.5).FontWeight(650).TextColor(p.muted).Padding(4, 4)
			modes := a.chat.state.modes
			if len(a.chat.state.modes) > 10 {
				ui.TextInput(c, &a.agentConfigQuery).FillWidth().Height(26).Padding(2, 6).
					Placeholder("过滤模式…").Label("过滤模式")
				modes = filterConfigModes(modes, a.agentConfigQuery)
			}
			if len(modes) == 0 {
				ui.Text(c, "没有匹配的模式").FontSize(10).TextColor(p.muted).Padding(4, 4)
				return
			}
			for _, mode := range modes {
				mode := mode
				chosen := mode.ID == a.chat.state.modeID
				row := ui.ButtonBase(c).FillWidth().Height(34).Padding(0, 8).Gap(6).
					Radius(5).AlignItems(ui.Center).Label("模式 " + mode.Name)
				if row.Hovered() {
					row.Background(p.edge)
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, mode.Name).FontSize(11.5).TextColor(p.text).SingleLine().Ellipsis("…")
						if mode.Description != "" {
							ui.Text(c, mode.Description).FontSize(9.5).TextColor(p.muted).
								SingleLine().Ellipsis("…")
						}
					})
					if chosen {
						ui.Icon(c, checkIcon).Size(11, 11).TextColor(p.accent)
					}
				})
				if row.Clicked() {
					a.setAgentMode(mode.ID)
				}
			}
		})
	})
	if wasOpen && !open {
		a.chat.state.optionOpen = ""
	}
}

// agentModeName is the name of the mode the agent works in.
func (a *app) agentModeName() string {
	for _, mode := range a.chat.state.modes {
		if mode.ID == a.chat.state.modeID {
			if mode.Name != "" {
				return mode.Name
			}
			return mode.ID
		}
	}
	if a.chat.state.modeID == "" {
		return "—"
	}
	return a.chat.state.modeID
}

// agentConfigTooltip says of an option what its row cannot.
func agentConfigTooltip(option acpConfigOption) string {
	text := option.Name
	if option.Description != "" {
		text += "：" + option.Description
	}
	return text
}
