package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"vael/internal/core"
)

const (
	terminalFollow = iota
	terminalLight
	terminalDark
)

func terminalColors(mode int) *terminal.Theme {
	switch mode {
	case terminalLight:
		return terminal.LightTheme()
	case terminalDark:
		return terminal.DarkTheme()
	default:
		return nil // MyGo follows the current window theme.
	}
}

func (a *app) setTerminalTheme(mode int) {
	if mode < terminalFollow || mode > terminalDark {
		mode = terminalFollow
	}
	a.terminalTheme = mode
	theme := terminalColors(mode)
	for _, tab := range a.terms {
		tab.term.SetTheme(theme, nil)
	}
}

type shellTab struct {
	term   *terminal.Terminal
	name   string
	script bool
	split  *terminalPair
}

// Both sessions stay in the tab strip. Selecting either brings its pair back
// with the same widths, and breaking the pair never ends a process.
type terminalPair struct {
	left, right *shellTab
	share       float32
}

func (a *app) currentTerminal() *shellTab {
	if a.termSelected < 0 || a.termSelected >= len(a.terms) {
		return nil
	}
	return a.terms[a.termSelected]
}

func (a *app) selectTerminal(i int) {
	a.termSelected, a.panelFocus = i, "terminal"
}

func (a *app) terminalPane(c *ui.Context, t *shellTab) {
	view := terminal.View(c.Key(t), t.term).Fill()
	if a.panelFocus == "terminal" {
		if t == a.currentTerminal() {
			view.Focus()
		}
	} else if view.Focused() && t != a.currentTerminal() {
		a.termSelected = slices.Index(a.terms, t)
	}
}

func (a *app) splitTerminal() {
	current := a.currentTerminal()
	if current == nil {
		a.message, a.messageKind = "请先打开一个终端。", "info"
		return
	}
	if pair := current.split; pair != nil {
		pair.left.split, pair.right.split = nil, nil
		a.showTerminal()
		return
	}
	a.startTerminal(nil, "", current)
}

func (a *app) newTerminal() {
	a.startTerminal(nil, "", nil)
}

// Programs get their own PTY. No script is pasted into a user's existing
// prompt, which might be running a command or be in a different directory.
func (a *app) startTerminal(argv []string, name string, beside *shellTab) {
	if !a.requireProject() {
		return
	}
	a.showTerminal()
	generation, project, mode := a.generation, a.projectCtx, a.terminalTheme
	opts := terminal.Options{
		Command: argv, Dir: a.root, ShellIntegration: len(argv) == 0,
		Theme:        terminalColors(mode),
		Padding:      terminal.Padding{X: 12, Y: 8},
		Font:         terminal.Font{Family: a.fontFamilyName(), Size: a.fontSize},
		CopyOnSelect: terminal.CopyOnSelectClipboard,
	}
	var remote core.Connection
	connected := false
	if a.connection != nil {
		remote = *a.connection
		remote.Root = a.root
		opts.Dir, opts.ShellIntegration = "", false
		connected = remote.Kind == core.KindDocker || (remote.Kind == core.KindSSH && remote.Auth != "")
		if !connected {
			command, err := remote.TerminalCommand(argv...)
			if err != nil {
				a.report(err)
				return
			}
			opts.Command = append([]string{command.Program}, command.Args...)
		}
	}
	go func() {
		if connected {
			ctx, cancel := context.WithTimeout(project, 20*time.Second)
			conn, err := remote.TerminalConn(ctx, argv...)
			cancel()
			if err != nil {
				a.update(func() {
					if generation == a.generation {
						a.report(err)
					}
				})
				return
			}
			opts.Conn = conn
		}
		if project.Err() != nil {
			if opts.Conn != nil {
				opts.Conn.Close()
			}
			return
		}
		t, err := terminal.New(opts)
		if err != nil && opts.Conn != nil {
			opts.Conn.Close()
		}
		dispose := func() {
			if t != nil {
				t.Close()
			}
		}
		a.update(func() {
			if generation != a.generation || project.Err() != nil ||
				beside != nil && (!slices.Contains(a.terms, beside) || beside.split != nil) {
				dispose()
				return
			}
			if err != nil {
				a.report(err)
				return
			}
			if mode != a.terminalTheme {
				t.SetTheme(terminalColors(a.terminalTheme), nil)
			}
			tab := &shellTab{term: t, name: name, script: len(argv) > 0}
			if name == "" {
				a.shellNumber++
				tab.name = fmt.Sprintf("shell %d", a.shellNumber)
			}
			a.terms = append(a.terms, tab)
			if beside != nil {
				pair := &terminalPair{left: beside, right: tab, share: 50}
				beside.split, tab.split = pair, pair
			}
			a.selectTerminal(len(a.terms) - 1)
		}, dispose)
	}()
}

func (a *app) closeTerminal(index int) {
	if index < 0 || index >= len(a.terms) {
		return
	}
	tab := a.terms[index]
	if pair := tab.split; pair != nil {
		pair.left.split, pair.right.split = nil, nil
		if index == a.termSelected {
			other := pair.left
			if tab == other {
				other = pair.right
			}
			a.termSelected = slices.Index(a.terms, other)
		}
	}
	tab.term.Close()
	a.terms = slices.Delete(a.terms, index, index+1)
	a.selectTerminal(selectionAfterClose(a.termSelected, index, len(a.terms)))
}
